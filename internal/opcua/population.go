package opcua

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

// The address space is populated from DA Browse lazily: a branch is browsed the
// first time a client browses its node, not when the server starts.
//
// This matters for the reasons design §35.2 and Annex A both raise. A DA
// address space can be large and can change while the server runs, so browsing
// it all at startup would delay startup, hold a snapshot that drifts, and do
// work for branches no client ever visits. Browsing on demand also keeps every
// DA call on the request path where its failure can be reported to the client
// that caused it.

// PopulationLimits bounds what browsing on demand can cost.
type PopulationLimits struct {
	// MaxNodes caps the whole address space, so a source with a very large or
	// cyclic-looking hierarchy cannot exhaust memory.
	MaxNodes int
	// MaxDepth caps how deep a client can drive the adapter into the source.
	MaxDepth int
	// RefreshInterval is how long a populated branch is reused before it is
	// browsed again. A DA address space can change while the server runs.
	RefreshInterval time.Duration
	// RequestTimeout bounds one DA Browse call.
	RequestTimeout time.Duration
}

func DefaultPopulationLimits() PopulationLimits {
	return PopulationLimits{
		MaxNodes:        50_000,
		MaxDepth:        32,
		RefreshInterval: time.Minute,
		RequestTimeout:  30 * time.Second,
	}
}

func (limits PopulationLimits) validate() error {
	if limits.MaxNodes <= 0 || limits.MaxDepth <= 0 ||
		limits.RefreshInterval <= 0 || limits.RequestTimeout <= 0 {
		return fmt.Errorf("all address space population limits must be positive")
	}
	return nil
}

func (limits PopulationLimits) ValidateForConfiguration() error { return limits.validate() }

type populationRecord struct {
	at time.Time
	// A property's mapping can change once Read learns the item's type.
	itemType *opcda.DAVarType
}

// Populator fills the address space from DA Browse on demand.
type Populator struct {
	space   *AddressSpace
	runtime opcda.Runtime
	limits  PopulationLimits

	mu       sync.Mutex
	browsed  map[string]populationRecord
	inflight map[string]chan struct{}
}

func NewPopulator(space *AddressSpace, runtime opcda.Runtime, limits PopulationLimits) (*Populator, error) {
	if err := limits.validate(); err != nil {
		return nil, err
	}
	if space == nil || runtime == nil {
		return nil, fmt.Errorf("a populator needs an address space and a DA runtime")
	}
	return &Populator{
		space:    space,
		runtime:  runtime,
		limits:   limits,
		browsed:  make(map[string]populationRecord),
		inflight: make(map[string]chan struct{}),
	}, nil
}

// pathKey renders a browse path as a map key. A separator no DA name can
// contain keeps two different paths from colliding.
func pathKey(path []string) string {
	key := ""
	for index, segment := range path {
		if index > 0 {
			key += "\x1f"
		}
		key += segment
	}
	return key
}

// EnsureBranch browses the DA path behind a node if it has not been browsed
// recently, and returns once the address space reflects it.
//
// A DA Browse is serialized on the runtime's owning thread, so concurrent
// clients asking for the same branch wait on one call rather than queueing
// several identical ones.
func (p *Populator) EnsureBranch(ctx context.Context, path []string, now time.Time) error {
	if len(path) > p.limits.MaxDepth {
		return uacpError(StatusBadTooManyOperations,
			"browse depth %d exceeds the %d limit", len(path), p.limits.MaxDepth)
	}
	key := pathKey(path)

	p.mu.Lock()
	if browsedAt, ok := p.browsed[key]; ok && now.Sub(browsedAt.at) < p.limits.RefreshInterval {
		p.mu.Unlock()
		return nil
	}
	if waiting, running := p.inflight[key]; running {
		p.mu.Unlock()
		// Another caller is already browsing this branch. Waiting for it costs
		// one DA call instead of several identical ones queued behind each
		// other on the runtime's owning thread.
		select {
		case <-waiting:
		case <-ctx.Done():
			return uacpError(StatusBadTimeout, "waiting for a concurrent browse was cancelled")
		}
		// Re-check rather than assuming the other caller succeeded.
		p.mu.Lock()
		browsedAt, ok := p.browsed[key]
		p.mu.Unlock()
		if ok && now.Sub(browsedAt.at) < p.limits.RefreshInterval {
			return nil
		}
		return uacpError(StatusBadNotConnected, "a concurrent browse of this branch did not succeed")
	}

	done := make(chan struct{})
	p.inflight[key] = done
	p.mu.Unlock()

	err := p.browse(ctx, path, key, now)
	p.mu.Lock()
	delete(p.inflight, key)
	p.mu.Unlock()
	close(done)
	return err
}

func (p *Populator) browse(ctx context.Context, path []string, key string, now time.Time) error {
	browseCtx, cancel := context.WithTimeout(ctx, p.limits.RequestTimeout)
	defer cancel()

	connectionGeneration := p.runtime.Status(browseCtx).ConnectionGeneration
	result, err := p.runtime.Browse(browseCtx, opcda.BrowseRequest{
		Path: path, Filter: opcda.BrowseFilterAll,
	})
	if err != nil {
		return err
	}
	// The node budget is checked before the entries are added, so a large
	// branch cannot push the space past its bound and then be trimmed.
	if p.space.SourceNodeCount()+len(result.Entries) > p.limits.MaxNodes {
		return uacpError(StatusBadTooManyOperations,
			"the address space would exceed its %d node limit", p.limits.MaxNodes)
	}
	if err := p.space.populateBranch(path, result.Entries, connectionGeneration); err != nil {
		return uacpError(StatusBadInternalError, "%s", err.Error())
	}

	p.mu.Lock()
	p.browsed[key] = populationRecord{at: now}
	p.mu.Unlock()
	return nil
}

// PathForNode recovers the DA browse path a node stands for. The source folder
// is the empty path; a branch carries its path in its identifier. An item has
// no browse path of its own, and neither does anything outside this adapter's
// namespace.
func PathForNode(id NodeID) ([]string, bool) {
	if id.Namespace != AdapterNamespaceIndex || id.Type != NodeIDTypeString {
		return nil, false
	}
	const branchPrefix = "branch:"
	if len(id.StringID) >= len(branchPrefix) && id.StringID[:len(branchPrefix)] == branchPrefix {
		encoded := id.StringID[len(branchPrefix):]
		// A branch identifier may carry the ItemID the source gave it after
		// the path. The path is what navigates, so the ItemID is trimmed here.
		if cut := strings.Index(encoded, branchItemIDSeparator); cut >= 0 {
			encoded = encoded[:cut]
		}
		if encoded == "" {
			return nil, false
		}
		return splitBranchPath(encoded), true
	}
	return nil, false
}

func splitBranchPath(encoded string) []string {
	segments := make([]string, 0, 4)
	current := ""
	for _, character := range encoded {
		if character == '\x1f' {
			segments = append(segments, current)
			current = ""
			continue
		}
		current += string(character)
	}
	return append(segments, current)
}

// Invalidate forgets what has been browsed, so the next browse of each branch
// goes back to the source. A reconnect invalidates the whole space, because a
// new connection generation may expose a different address space.
func (p *Populator) Invalidate() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.browsed = make(map[string]populationRecord)
}

// BrowsedBranchCount reports how many branches are cached, for diagnostics.
func (p *Populator) BrowsedBranchCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.browsed)
}

// itemPropertiesKey namespaces a discovery in the same map branch browses use.
// A branch key is a path and an item key is an ItemID, and the prefix keeps a
// path from ever colliding with an ItemID that spells the same thing.
func itemPropertiesKey(itemID opcda.DAItemID) string { return "properties\x1f" + string(itemID) }

// EnsureItemProperties asks the source which OPC 10000-8 Table A.1 properties
// an item has and attaches the corresponding property nodes.
//
// A source that does not implement IOPCItemProperties is not an error. It has
// no properties to offer, the item simply has none, and browsing it succeeds
// with the references it does have.
func (p *Populator) EnsureItemProperties(ctx context.Context, itemID opcda.DAItemID, now time.Time) error {
	key := itemPropertiesKey(itemID)

	for {
		itemType := p.itemCanonicalType(itemID)
		p.mu.Lock()
		if record, ok := p.browsed[key]; ok && now.Sub(record.at) < p.limits.RefreshInterval &&
			sameCanonicalType(record.itemType, itemType) {
			p.mu.Unlock()
			return nil
		}
		if waiting, running := p.inflight[key]; running {
			p.mu.Unlock()
			select {
			case <-waiting:
			case <-ctx.Done():
				return uacpError(StatusBadTimeout, "waiting for a concurrent property discovery was cancelled")
			}
			p.mu.Lock()
			record, ok := p.browsed[key]
			p.mu.Unlock()
			if !ok || now.Sub(record.at) >= p.limits.RefreshInterval {
				return uacpError(StatusBadNotConnected, "a concurrent property discovery did not succeed")
			}
			continue
		}

		done := make(chan struct{})
		p.inflight[key] = done
		p.mu.Unlock()

		err := p.discoverItemProperties(ctx, itemID, key, now)
		p.mu.Lock()
		delete(p.inflight, key)
		p.mu.Unlock()
		close(done)
		return err
	}
}

func (p *Populator) itemCanonicalType(itemID opcda.DAItemID) *opcda.DAVarType {
	if node, ok := p.space.Node(ItemNodeID(itemID)); ok {
		return node.canonicalType
	}
	return nil
}

func sameCanonicalType(a, b *opcda.DAVarType) bool {
	return a == b || (a != nil && b != nil && *a == *b)
}

func (p *Populator) discoverItemProperties(ctx context.Context, itemID opcda.DAItemID, key string, now time.Time) error {
	discoveryCtx, cancel := context.WithTimeout(ctx, p.limits.RequestTimeout)
	defer cancel()

	available, err := p.runtime.AvailableItemProperties(discoveryCtx, string(itemID))
	if err != nil {
		if adapterErr, ok := opcda.AsAdapterError(err); ok && adapterErr.Code == opcda.CodePropertiesUnsupported {
			// The source offers no properties. Recording the answer stops the
			// adapter asking again for every browse of every item.
			itemType := p.itemCanonicalType(itemID)
			p.mu.Lock()
			p.browsed[key] = populationRecord{at: now, itemType: itemType}
			p.mu.Unlock()
			return nil
		}
		return err
	}
	// Annex A.3.1.3 chooses the VariableType partly from the EU Type property's
	// value, not merely from its presence, so it is read when the source offers
	// it. An item that does not offer it needs no read.
	// A.3.1.3 also assigns the Scan Rate property to MinimumSamplingInterval,
	// and it is a value rather than a presence too. Both are read in one call
	// when the source offers them, because both are needed at the same moment.
	wanted := make([]opcda.PropertyID, 0, 2)
	if offersProperty(available, opcda.PropertyEUType) {
		wanted = append(wanted, opcda.PropertyEUType)
	}
	if offersProperty(available, opcda.PropertyScanRate) {
		wanted = append(wanted, opcda.PropertyScanRate)
	}
	euType := opcda.EUTypeNoEnum
	if len(wanted) > 0 {
		euType = p.readItemFacts(ctx, itemID, wanted)
	}
	itemType, err := p.space.attachItemProperties(itemID, available, euType, p.limits.MaxNodes)
	if err != nil {
		// The discovery is not recorded, so the next browse tries again rather
		// than serving whatever partial answer a truncation would have left.
		return uacpError(StatusBadTooManyOperations, "%s", err.Error())
	}
	p.mu.Lock()
	p.browsed[key] = populationRecord{at: now, itemType: itemType}
	p.mu.Unlock()
	return nil
}

func offersProperty(available []opcda.AvailableProperty, id opcda.PropertyID) bool {
	for _, property := range available {
		if property.ID == id {
			return true
		}
	}
	return false
}

// readItemFacts reads the property values the address space needs as values
// rather than as presences: the EU Type that chooses a VariableType, and the
// Scan Rate that becomes MinimumSamplingInterval.
//
// A source that offers a property but will not answer it is not a failure. The
// item falls to the type it would have had without it, and carries no sampling
// interval rather than a made-up one.
func (p *Populator) readItemFacts(ctx context.Context, itemID opcda.DAItemID, wanted []opcda.PropertyID) opcda.EUType {
	readCtx, cancel := context.WithTimeout(ctx, p.limits.RequestTimeout)
	defer cancel()
	values, err := p.runtime.ItemProperties(readCtx, opcda.ItemPropertiesRequest{
		ItemID: string(itemID), Properties: wanted,
	})
	if err != nil || len(values) != len(wanted) {
		return opcda.EUTypeNoEnum
	}
	euType := opcda.EUTypeNoEnum
	for index, value := range values {
		if !value.OK || !value.ValuePresent {
			continue
		}
		switch wanted[index] {
		case opcda.PropertyEUType:
			switch typed := value.Value.(type) {
			case int32:
				euType = opcda.EUType(typed)
			case int16:
				euType = opcda.EUType(typed)
			case uint32:
				euType = opcda.EUType(typed)
			}
		case opcda.PropertyScanRate:
			if rate, ok := scanRateMilliseconds(value.Value); ok {
				p.space.NoteScanRate(itemID, rate)
			}
		}
	}
	return euType
}

// scanRateMilliseconds accepts the numeric types a source may state a scan rate
// with. OPC DA declares it FLOAT; a source using a wider or narrower numeric
// type is stating the same thing.
func scanRateMilliseconds(value any) (float64, bool) {
	switch typed := value.(type) {
	case float32:
		return float64(typed), true
	case float64:
		return typed, true
	case int16:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case uint16:
		return float64(typed), true
	case uint32:
		return float64(typed), true
	default:
		return 0, false
	}
}
