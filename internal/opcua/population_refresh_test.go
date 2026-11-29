package opcua

import (
	"context"
	"testing"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func testRefreshBrowse(t *testing.T, runtime *browsingRuntime) (*BrowseService, *AddressSpace) {
	t.Helper()
	limits := DefaultPopulationLimits()
	limits.RefreshInterval = time.Minute
	populator, space := newTestPopulator(t, runtime, limits)
	browse, err := NewBrowseService(space, DefaultBrowseLimits())
	if err != nil {
		t.Fatal(err)
	}
	browse.AttachPopulator(populator)
	return browse, space
}

func browseAt(t *testing.T, browse *BrowseService, id NodeID, offset time.Duration) BrowseResult {
	t.Helper()
	result, err := browse.Browse(context.Background(), testSession, browseRequest(browseAll(id)), channelEpoch.Add(offset))
	if err != nil || len(result.Results) != 1 {
		t.Fatalf("Browse at %s: %d results, error %v", offset, len(result.Results), err)
	}
	return result.Results[0]
}

func requireBrowseTarget(t *testing.T, result BrowseResult, id NodeID) ReferenceDescription {
	t.Helper()
	if result.StatusCode != StatusGood {
		t.Fatalf("Browse status = %s, want Good", result.StatusCode.Hex())
	}
	for _, reference := range result.References {
		if reference.NodeID.NodeID.Equal(id) {
			return reference
		}
	}
	t.Fatalf("Browse did not return %s", id)
	return ReferenceDescription{}
}

func TestAncestorRefreshKeepsRecentlyBrowsedChildren(t *testing.T) {
	runtime := newBrowsingRuntime()
	runtime.connectionGeneration = 1
	path := []string{"Line"}
	line := BranchNodeID(path, nil)
	sensor := ItemNodeID("Line/Sensor")
	runtime.setEntries(nil, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryBranch, Name: "Line"}})
	runtime.setEntries(path, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryItem, Name: "Sensor", ItemID: itemID("Line/Sensor")}})
	browse, space := testRefreshBrowse(t, runtime)
	requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 0), line)
	requireBrowseTarget(t, browseAt(t, browse, line, 40*time.Second), sensor)
	requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 61*time.Second), line)
	requireBrowseTarget(t, browseAt(t, browse, line, 62*time.Second), sensor)
	if got := runtime.calls.Load(); got != 3 {
		t.Fatalf("DA Browse calls = %d, want 3", got)
	}
}

func TestParentRefreshKeepsDiscoveredAnalogProperties(t *testing.T) {
	runtime := newBrowsingRuntime()
	runtime.connectionGeneration = 1
	const item opcda.DAItemID = "Fixture/Analog"
	nodeID := ItemNodeID(item)
	runtime.setEntries(nil, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryItem, Name: "Analog", ItemID: itemID(string(item)), CanonicalType: varType(opcda.VTR4)}})
	runtime.available = map[string][]opcda.AvailableProperty{
		string(item): {{ID: opcda.PropertyLowEU}, {ID: opcda.PropertyHighEU}, {ID: opcda.PropertyScanRate}},
	}
	runtime.propertyValues = map[opcda.PropertyID]opcda.ItemPropertyValue{
		opcda.PropertyScanRate: {OK: true, ValuePresent: true, Value: float32(250)},
	}
	browse, space := testRefreshBrowse(t, runtime)
	requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 0), nodeID)
	rangeID := ItemPropertyNodeID(item, "EURange")
	requireBrowseTarget(t, browseAt(t, browse, nodeID, 40*time.Second), rangeID)
	entry := requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 41*time.Second), nodeID)
	if !entry.TypeDefinition.NodeID.Equal(NumericNodeID(0, NodeIDAnalogItemType)) {
		t.Fatalf("cached parent Browse reported type %s, want AnalogItemType", entry.TypeDefinition.NodeID)
	}
	requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 61*time.Second), nodeID)
	requireBrowseTarget(t, browseAt(t, browse, nodeID, 62*time.Second), rangeID)
	if got := runtime.availableCalls; got != 1 {
		t.Fatalf("DA property inventory calls = %d, want 1", got)
	}
	entry = requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 63*time.Second), nodeID)
	if !entry.TypeDefinition.NodeID.Equal(NumericNodeID(0, NodeIDAnalogItemType)) {
		t.Fatalf("parent Browse reported type %s, want AnalogItemType", entry.TypeDefinition.NodeID)
	}
	node, _ := space.Node(nodeID)
	if !node.MinimumSamplingIntervalKnown || node.MinimumSamplingInterval != 250 {
		t.Fatal("parent Browse dropped the source scan rate")
	}

	runtime.connectionGeneration++
	runtime.available = map[string][]opcda.AvailableProperty{}
	data, err := NewDataAccessService(space, runtime, DefaultDataAccessLimits())
	if err != nil {
		t.Fatal(err)
	}
	interval, err := data.Read(context.Background(), readRequestFor(ReadValueID{
		NodeID: nodeID, AttributeID: AttributeMinimumSamplingInterval,
	}), channelEpoch.Add(64*time.Second))
	if err != nil || len(interval.Results) != 1 || interval.Results[0].Status != StatusBadAttributeIDInvalid {
		t.Fatal("the new connection exposed the previous scan rate")
	}
	requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 64*time.Second), nodeID)
	result := browseAt(t, browse, nodeID, 65*time.Second)
	requireBrowseTarget(t, result, NumericNodeID(0, NodeIDDataItemType))
	for _, reference := range result.References {
		if reference.NodeID.NodeID.Equal(rangeID) {
			t.Fatal("item Browse returned a property from the previous DA connection")
		}
	}
	node, _ = space.Node(nodeID)
	if node.MinimumSamplingIntervalKnown || runtime.availableCalls != 2 {
		t.Fatal("the new DA connection did not supply a fresh property inventory")
	}
}

type reconnectingBrowseRuntime struct {
	*browsingRuntime
	reconnectOnBrowse bool
}

func (r *reconnectingBrowseRuntime) Browse(ctx context.Context, request opcda.BrowseRequest) (opcda.BrowseResult, error) {
	result, err := r.browsingRuntime.Browse(ctx, request)
	if r.reconnectOnBrowse {
		r.connectionGeneration++
		r.reconnectOnBrowse = false
	}
	return result, err
}

func TestBranchResultFromOldConnectionIsDiscarded(t *testing.T) {
	runtime := &reconnectingBrowseRuntime{browsingRuntime: newBrowsingRuntime(), reconnectOnBrowse: true}
	runtime.setEntries(nil, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryItem, Name: "Old", ItemID: itemID("Old")}})
	populator, space := newTestPopulator(t, runtime, DefaultPopulationLimits())
	ctx := context.Background()
	err := populator.EnsureBranch(ctx, nil, channelEpoch)
	if err == nil || codecStatus(t, err) != StatusBadNotConnected {
		t.Fatalf("Browse crossing a reconnect returned %v", err)
	}
	if space.SourceNodeCount() != 0 || populator.BrowsedBranchCount() != 0 {
		t.Fatal("the old Browse result changed the address space or cache")
	}
	runtime.setEntries(nil, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryItem, Name: "New", ItemID: itemID("New")}})
	if err := populator.EnsureBranch(ctx, nil, channelEpoch); err != nil {
		t.Fatal(err)
	}
	if _, ok := space.Node(ItemNodeID("New")); !ok || space.SourceNodeCount() != 1 {
		t.Fatal("the new connection did not publish its Browse result")
	}
}

func TestBrowseBranchAndPropertyCacheUseSeparateKeys(t *testing.T) {
	runtime := newBrowsingRuntime()
	path := []string{"properties", "Meter"}
	runtime.setEntries(nil, []opcda.BrowseEntry{
		{Kind: opcda.BrowseEntryBranch, Name: path[0]},
		{Kind: opcda.BrowseEntryItem, Name: "Meter", ItemID: itemID(path[1])},
	})
	runtime.setEntries(path[:1], []opcda.BrowseEntry{{Kind: opcda.BrowseEntryBranch, Name: path[1]}})
	runtime.setEntries(path, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryItem, Name: "Nested", ItemID: itemID("Nested")}})
	browse, space := testRefreshBrowse(t, runtime)
	parent := BranchNodeID(path[:1], nil)
	child := BranchNodeID(path, nil)
	requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 0), parent)
	requireBrowseTarget(t, browseAt(t, browse, parent, 0), child)
	if result := browseAt(t, browse, ItemNodeID("Meter"), 0); result.StatusCode != StatusGood {
		t.Fatalf("Browse item properties returned %s", result.StatusCode.Hex())
	}
	requireBrowseTarget(t, browseAt(t, browse, child, 0), ItemNodeID("Nested"))
}

func TestReplacedBranchIdentityBrowsesNewSourceChildren(t *testing.T) {
	runtime := newBrowsingRuntime()
	runtime.connectionGeneration = 1
	path := []string{"Line"}
	oldID, newID := itemID("Line-1"), itemID("Line-2")
	oldBranch, newBranch := BranchNodeID(path, oldID), BranchNodeID(path, newID)
	runtime.setEntries(nil, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryBranch, Name: "Line", ItemID: oldID}})
	runtime.setEntries(path, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryItem, Name: "Old", ItemID: itemID("Old")}})
	browse, space := testRefreshBrowse(t, runtime)
	requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 0), oldBranch)
	requireBrowseTarget(t, browseAt(t, browse, oldBranch, 40*time.Second), ItemNodeID("Old"))
	runtime.setEntries(nil, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryBranch, Name: "Line", ItemID: newID}})
	runtime.setEntries(path, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryItem, Name: "New", ItemID: itemID("New")}})
	requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 61*time.Second), newBranch)
	requireBrowseTarget(t, browseAt(t, browse, newBranch, 62*time.Second), ItemNodeID("New"))
	if result := browseAt(t, browse, oldBranch, 63*time.Second); result.StatusCode != StatusBadNodeIdUnknown {
		t.Fatalf("old branch Browse returned %s, want Bad_NodeIdUnknown", result.StatusCode.Hex())
	}
}
