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
	key populationKey
	at  time.Time
	// A property's mapping can change once Read learns the item's type.
	itemType *opcda.DAVarType
}

type populationKey struct {
	node       string
	generation uint64
	branch     *browseBranch
}

type populationFlight struct {
	done chan struct{}
	err  error
	node *Node
}

func (flight *populationFlight) wait(ctx context.Context, operation string) error {
	select {
	case <-flight.done:
		return flight.err
	case <-ctx.Done():
		return uacpError(StatusBadTimeout, "waiting for a concurrent %s was cancelled", operation)
	}
}

// Populator fills the address space from DA Browse on demand.
type Populator struct {
	space   *AddressSpace
	runtime opcda.Runtime
	limits  PopulationLimits

	mu       sync.Mutex
	browsed  map[string]populationRecord
	inflight map[populationKey]*populationFlight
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
		inflight: make(map[populationKey]*populationFlight),
	}, nil
}

// EnsureBranch browses the DA path behind a node if it has not been browsed
// recently, and returns once the address space reflects it.
//
// A DA Browse is serialized on the runtime's owning thread, so concurrent
// clients asking for the same branch wait on one call rather than queueing
// several identical ones.
func (p *Populator) EnsureBranch(ctx context.Context, path []string, now time.Time) error {
	_, err := p.ensureBranch(ctx, path, NodeID{}, now)
	return err
}

func (p *Populator) ensureBranch(ctx context.Context, path []string, expected NodeID, now time.Time) (*Node, error) {
	if len(path) > p.limits.MaxDepth {
		return nil, uacpError(StatusBadTooManyOperations,
			"browse depth %d exceeds the %d limit", len(path), p.limits.MaxDepth)
	}
	// The branch snapshot and its cache entry are published under this lock.
	p.mu.Lock()
	node := p.space.branchNode(path)
	if node == nil || (!expected.IsNull() && !node.ID.Equal(expected)) {
		p.mu.Unlock()
		return nil, uacpError(StatusBadNodeIdUnknown, "browse path %v has no matching node", path)
	}
	generation := p.runtime.Status(ctx).ConnectionGeneration
	key := populationKey{node: nodeKey(node.ID), generation: generation, branch: node.branch}
	if _, ok := p.recent(key, now); ok {
		p.mu.Unlock()
		return node, nil
	}
	if flight, running := p.inflight[key]; running {
		p.mu.Unlock()
		// Another caller is already browsing this branch. Waiting for it costs
		// one DA call instead of several identical ones queued behind each
		// other on the runtime's owning thread.
		if err := flight.wait(ctx, "browse"); err != nil {
			return nil, err
		}
		return flight.node, nil
	}

	flight := &populationFlight{done: make(chan struct{})}
	p.inflight[key] = flight
	p.mu.Unlock()

	node, err := p.browse(ctx, path, key, now)
	p.finishFlight(key, flight, node, err)
	return node, err
}

func (p *Populator) finishFlight(key populationKey, flight *populationFlight, node *Node, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// Closing done publishes the same source result to every waiting caller.
	flight.node = node
	flight.err = err
	delete(p.inflight, key)
	close(flight.done)
}

// recent looks up the current cache record while the populator lock is held.
func (p *Populator) recent(key populationKey, now time.Time) (populationRecord, bool) {
	record, ok := p.browsed[key.node]
	return record, ok && record.key == key && now.Sub(record.at) < p.limits.RefreshInterval
}

func (p *Populator) populationKeyFor(ctx context.Context, id NodeID) populationKey {
	return populationKey{node: nodeKey(id), generation: p.runtime.Status(ctx).ConnectionGeneration}
}

func (p *Populator) checkGeneration(ctx context.Context, key populationKey) error {
	if p.runtime.Status(ctx).ConnectionGeneration != key.generation {
		return uacpError(StatusBadNotConnected, "the DA connection changed during address space discovery")
	}
	return nil
}

func (p *Populator) browse(ctx context.Context, path []string, key populationKey, now time.Time) (*Node, error) {
	browseCtx, cancel := context.WithTimeout(ctx, p.limits.RequestTimeout)
	defer cancel()

	result, err := p.runtime.Browse(browseCtx, opcda.BrowseRequest{
		Path: path, Filter: opcda.BrowseFilterAll,
	})
	if err != nil {
		return nil, err
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.checkGeneration(browseCtx, key); err != nil {
		return nil, err
	}
	node, retired, err := p.space.populateBranch(path, key.branch, result.Entries, p.limits.MaxNodes, key.generation)
	if err != nil {
		return nil, err
	}
	for _, branch := range retired {
		id := nodeKey(branch.ID)
		if record, ok := p.browsed[id]; ok && record.key.branch == branch.branch {
			delete(p.browsed, id)
		}
	}
	p.browsed[key.node] = populationRecord{key: key, at: now}
	return node, nil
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

// EnsureItemProperties asks the source which OPC 10000-8 Table A.1 properties
// an item has and attaches the corresponding property nodes.
//
// A source that does not implement IOPCItemProperties is not an error. It has
// no properties to offer, the item simply has none, and browsing it succeeds
// with the references it does have.
func (p *Populator) EnsureItemProperties(ctx context.Context, itemID opcda.DAItemID, now time.Time) error {
	id := ItemNodeID(itemID)

	for {
		key := p.populationKeyFor(ctx, id)
		node, exists := p.space.Node(id)
		if !exists {
			return uacpError(StatusBadNodeIdUnknown, "no DA item node for %q", itemID)
		}
		p.mu.Lock()
		if record, ok := p.recent(key, now); ok &&
			node.hasCurrentProperties(key.generation) &&
			sameCanonicalType(record.itemType, node.canonicalType) {
			p.mu.Unlock()
			return nil
		}
		if flight, running := p.inflight[key]; running {
			p.mu.Unlock()
			if err := flight.wait(ctx, "property discovery"); err != nil {
				return err
			}
			p.mu.Lock()
			_, ok := p.recent(key, now)
			p.mu.Unlock()
			if !ok {
				return uacpError(StatusBadNotConnected, "a concurrent property discovery did not succeed")
			}
			continue
		}

		flight := &populationFlight{done: make(chan struct{})}
		p.inflight[key] = flight
		p.mu.Unlock()

		err := p.discoverItemProperties(ctx, itemID, key, now)
		p.finishFlight(key, flight, nil, err)
		return err
	}
}

func sameCanonicalType(a, b *opcda.DAVarType) bool {
	return a == b || (a != nil && b != nil && *a == *b)
}

func (p *Populator) discoverItemProperties(ctx context.Context, itemID opcda.DAItemID, key populationKey, now time.Time) error {
	discoveryCtx, cancel := context.WithTimeout(ctx, p.limits.RequestTimeout)
	defer cancel()

	available, err := p.runtime.AvailableItemProperties(discoveryCtx, string(itemID))
	if err != nil {
		adapterErr, ok := opcda.AsAdapterError(err)
		if !ok || adapterErr.Code != opcda.CodePropertiesUnsupported {
			return err
		}
		// Cache the empty property inventory for this item.
		available = nil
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
	facts := itemPropertyFacts{euType: opcda.EUTypeNoEnum}
	if len(wanted) > 0 {
		facts, err = p.readItemFacts(ctx, itemID, wanted)
		if err != nil {
			return err
		}
	}
	if err := p.checkGeneration(discoveryCtx, key); err != nil {
		return err
	}
	itemType, err := p.space.attachItemProperties(itemID, available, facts, p.limits.MaxNodes, key.generation)
	if err != nil {
		// The discovery is not recorded, so the next browse tries again rather
		// than serving whatever partial answer a truncation would have left.
		return err
	}
	p.mu.Lock()
	if record := p.browsed[key.node]; record.key.generation <= key.generation {
		p.browsed[key.node] = populationRecord{key: key, at: now, itemType: itemType}
	}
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
// A per-property failure leaves that fact unset. A failed DA request leaves
// the discovery available for retry.
func (p *Populator) readItemFacts(ctx context.Context, itemID opcda.DAItemID, wanted []opcda.PropertyID) (itemPropertyFacts, error) {
	readCtx, cancel := context.WithTimeout(ctx, p.limits.RequestTimeout)
	defer cancel()
	values, err := p.runtime.ItemProperties(readCtx, opcda.ItemPropertiesRequest{
		ItemID: string(itemID), Properties: wanted,
	})
	if err != nil {
		return itemPropertyFacts{}, err
	}
	if len(values) != len(wanted) {
		return itemPropertyFacts{}, uacpError(StatusBadInternalError, "DA property lookup returned %d results for %d properties", len(values), len(wanted))
	}
	facts := itemPropertyFacts{euType: opcda.EUTypeNoEnum}
	for index, value := range values {
		if !value.OK || !value.ValuePresent {
			continue
		}
		switch wanted[index] {
		case opcda.PropertyEUType:
			switch typed := value.Value.(type) {
			case int32:
				facts.euType = opcda.EUType(typed)
			case int16:
				facts.euType = opcda.EUType(typed)
			case uint32:
				facts.euType = opcda.EUType(typed)
			}
		case opcda.PropertyScanRate:
			facts.scanRate, facts.scanRateKnown = scanRateMilliseconds(value.Value)
		}
	}
	return facts, nil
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
