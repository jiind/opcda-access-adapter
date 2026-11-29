package opcua

import (
	"context"
	"testing"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestBrowsePagesContainOnlyUniqueDAReferences(t *testing.T) {
	runtime := newBrowsingRuntime()
	const item opcda.DAItemID = "Fixture/Flow"
	const secondItem opcda.DAItemID = "Fixture/Level"
	const rack = "Rack"
	rackID := opcda.DAItemID("Fixture/Rack")
	rackEntry := opcda.BrowseEntry{Kind: opcda.BrowseEntryBranch, Name: rack, ItemID: &rackID}
	readOnly := opcda.DAAccessRights{Read: true, Raw: 1}
	runtime.setEntries(nil, []opcda.BrowseEntry{
		rackEntry, rackEntry,
		{Kind: opcda.BrowseEntryItem, Name: "Flow", ItemID: itemID(string(item)),
			CanonicalType: varType(opcda.VTR4), AccessRights: &readOnly},
		{Kind: opcda.BrowseEntryItem, Name: "Flow measured", ItemID: itemID(string(item))},
		{Kind: opcda.BrowseEntryItem, Name: "Level", ItemID: itemID(string(secondItem))},
	})
	limits := DefaultPopulationLimits()
	limits.MaxNodes = 3
	populator, space := newTestPopulator(t, runtime, limits)
	browse, err := NewBrowseService(space, DefaultBrowseLimits())
	if err != nil {
		t.Fatal(err)
	}
	browse.AttachPopulator(populator)
	ctx := context.Background()
	parent := space.SourceFolderID()
	description := browseAll(parent)
	description.ReferenceTypeID = NumericNodeID(0, NodeIDHierarchicalRefs)
	description.IncludeSubtypes = true
	request := browseRequest(description)
	request.RequestedMaxReferencesPerNode = 2
	page, err := browse.Browse(ctx, testSession, request, channelEpoch)
	if err != nil || len(page.Results) != 1 || page.Results[0].StatusCode != StatusGood {
		t.Fatalf("Browse failed: %v", err)
	}
	first := page.Results[0]
	if len(first.References) != 2 || len(first.ContinuationPoint) == 0 {
		t.Fatal("the first page should contain two references and a continuation point")
	}
	rackNode := BranchNodeID([]string{rack}, &rackID)
	if !first.References[0].NodeID.NodeID.Equal(rackNode) ||
		!first.References[1].NodeID.NodeID.Equal(ItemNodeID(item)) {
		t.Error("the first page did not contain the first two distinct targets")
	}
	flow, ok := space.Node(ItemNodeID(item))
	if !ok || !flow.AccessRightsKnown || flow.AccessLevel != AccessLevelCurrentRead ||
		!flow.DataType.Equal(NumericNodeID(0, NodeIDFloat)) {
		t.Fatal("the item did not retain the DA type and access rights")
	}
	if first.References[1].BrowseName != flow.BrowseName || first.References[1].DisplayName.Text != "Flow measured" {
		t.Error("the reference did not carry the same name as the final DA node")
	}

	next, err := browse.BrowseNext(testSession, BrowseNextRequest{
		ContinuationPoints: [][]byte{first.ContinuationPoint},
	}, channelEpoch)
	if err != nil || len(next.Results) != 1 || next.Results[0].StatusCode != StatusGood {
		t.Fatalf("BrowseNext failed: %v", err)
	}
	last := next.Results[0]
	if len(last.References) != 1 || len(last.ContinuationPoint) != 0 ||
		!last.References[0].NodeID.NodeID.Equal(ItemNodeID(secondItem)) {
		t.Error("the continuation did not return exactly the third distinct target")
	}
	if count := space.SourceNodeCount(); count != limits.MaxNodes {
		t.Errorf("the source used %d nodes, want %d", count, limits.MaxNodes)
	}
	for _, child := range []NodeID{rackNode, ItemNodeID(item)} {
		inverse := description
		inverse.NodeID = child
		inverse.BrowseDirection = BrowseDirectionInverse
		result, err := browse.Browse(ctx, testSession, browseRequest(inverse), channelEpoch)
		if err != nil || len(result.Results) != 1 || result.Results[0].StatusCode != StatusGood {
			t.Fatalf("inverse Browse failed: %v", err)
		}
		refs := result.Results[0].References
		if len(refs) != 1 || !refs[0].NodeID.NodeID.Equal(parent) {
			t.Error("the child did not have exactly one inverse reference to its parent")
		}
	}
}
