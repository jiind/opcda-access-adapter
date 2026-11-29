package opcua

import (
	"context"
	"testing"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestVendorPropertyRefreshReplacesMetadataAndRetiresRemovedNode(t *testing.T) {
	const item opcda.DAItemID = "Fixture/Sensor"
	const property opcda.PropertyID = 5010
	runtime := newBrowsingRuntime()
	runtime.setEntries(nil, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryItem, Name: "Sensor", ItemID: itemID(string(item))}})
	runtime.available = map[string][]opcda.AvailableProperty{
		string(item): {{ID: property, Description: "Old Property Label", VarType: opcda.VTI4}},
	}
	browse, space := testRefreshBrowse(t, runtime)
	id := ItemNodeID(item)
	propertyID := OtherPropertyNodeID(item, property)
	requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 0), id)
	requireBrowseTarget(t, browseAt(t, browse, id, time.Second), propertyID)

	runtime.available[string(item)] = []opcda.AvailableProperty{
		{ID: property, Description: "New Property Label", VarType: opcda.VTR4},
	}
	reference := requireBrowseTarget(t, browseAt(t, browse, id, 62*time.Second), propertyID)
	if reference.BrowseName.Name != "New Property Label" {
		t.Errorf("property BrowseName = %q after the source changed it", reference.BrowseName.Name)
	}
	if node, ok := space.Node(propertyID); !ok || !node.DataType.Equal(NumericNodeID(0, NodeIDFloat)) {
		t.Error("property DataType did not follow the current DA VARTYPE")
	}

	runtime.available[string(item)] = nil
	if result := browseAt(t, browse, id, 123*time.Second); result.StatusCode != StatusGood {
		t.Fatalf("refresh after removal returned %s", result.StatusCode.Hex())
	}
	if result := browseAt(t, browse, propertyID, 124*time.Second); result.StatusCode != StatusBadNodeIdUnknown {
		t.Errorf("removed property Browse returned %s, want Bad_NodeIdUnknown", result.StatusCode.Hex())
	}
	if count := space.SourceNodeCount(); count != 1 {
		t.Errorf("source has %d nodes after property removal, want only the item", count)
	}
}

func TestVendorPropertyReplacementReusesRetiredSlot(t *testing.T) {
	const item opcda.DAItemID = "Fixture/Sensor"
	runtime := newBrowsingRuntime()
	runtime.connectionGeneration = 1
	runtime.setEntries(nil, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryItem, Name: "Sensor", ItemID: itemID(string(item))}})
	runtime.available = map[string][]opcda.AvailableProperty{
		string(item): {{ID: 5010, Description: "Initial", VarType: opcda.VTI4}},
	}
	limits := DefaultPopulationLimits()
	limits.MaxNodes = 2
	pop, space := newTestPopulator(t, runtime, limits)
	ctx := context.Background()
	if err := pop.EnsureBranch(ctx, nil, channelEpoch); err != nil {
		t.Fatal(err)
	}
	if err := pop.EnsureItemProperties(ctx, item, channelEpoch); err != nil {
		t.Fatal(err)
	}
	runtime.connectionGeneration++
	pop.Invalidate()
	refresh := channelEpoch.Add(time.Second)
	if err := pop.EnsureBranch(ctx, nil, refresh); err != nil {
		t.Fatal(err)
	}
	oldID := OtherPropertyNodeID(item, 5010)
	replacement := opcda.AvailableProperty{ID: 5011, Description: "Replacement", VarType: opcda.VTR4}
	replacementID := OtherPropertyNodeID(item, 5011)
	runtime.available[string(item)] = []opcda.AvailableProperty{
		replacement, {ID: 5012, Description: "Excess", VarType: opcda.VTI4},
	}
	if err := pop.EnsureItemProperties(ctx, item, refresh); err == nil || codecStatus(t, err) != StatusBadTooManyOperations {
		t.Fatalf("oversized refresh returned %v, want Bad_TooManyOperations", err)
	}
	if _, ok := space.Node(oldID); !ok {
		t.Fatal("refused refresh retired the previous property")
	}
	if _, ok := space.Node(replacementID); ok {
		t.Fatal("refused refresh attached a replacement property")
	}
	runtime.available[string(item)] = []opcda.AvailableProperty{replacement}
	if err := pop.EnsureItemProperties(ctx, item, refresh); err != nil {
		t.Fatalf("replacement at the node budget returned %v", err)
	}
	if _, ok := space.Node(oldID); ok {
		t.Error("old property was retained")
	}
	if _, ok := space.Node(replacementID); !ok {
		t.Error("replacement property was not attached")
	}
}
