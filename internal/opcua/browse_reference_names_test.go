package opcua

import (
	"context"
	"testing"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestBrowseReferencesUseTheSharedItemsCurrentNames(t *testing.T) {
	const item opcda.DAItemID = "Fixture/Pressure"
	const firstName = "Pressure"
	const secondName = "Pressure\tPanel"
	runtime := newBrowsingRuntime()
	runtime.setEntries(nil, []opcda.BrowseEntry{
		{Kind: opcda.BrowseEntryBranch, Name: "Rack"},
		{Kind: opcda.BrowseEntryBranch, Name: "Panel"},
	})
	runtime.setEntries([]string{"Rack"}, []opcda.BrowseEntry{
		{Kind: opcda.BrowseEntryItem, Name: "Temperature", ItemID: itemID("Fixture/Temperature")},
		{Kind: opcda.BrowseEntryItem, Name: firstName, ItemID: itemID(string(item))},
	})
	runtime.setEntries([]string{"Panel"}, []opcda.BrowseEntry{
		{Kind: opcda.BrowseEntryItem, Name: secondName, ItemID: itemID(string(item))},
	})
	browse, space := testRefreshBrowse(t, runtime)
	browseAt(t, browse, space.SourceFolderID(), 0)
	rack := BranchNodeID([]string{"Rack"}, nil)
	panel := BranchNodeID([]string{"Panel"}, nil)
	shared := ItemNodeID(item)
	ctx := context.Background()
	rackBrowse := browseAll(rack)
	rackBrowse.ReferenceTypeID = NumericNodeID(0, NodeIDHasComponent)
	request := browseRequest(rackBrowse)
	request.RequestedMaxReferencesPerNode = 1
	original, err := browse.Browse(ctx, testSession, request, channelEpoch)
	if err != nil || len(original.Results) != 1 || original.Results[0].StatusCode != StatusGood ||
		len(original.Results[0].ContinuationPoint) == 0 {
		t.Fatalf("Browse of the first parent did not return a continuation point: %v", err)
	}
	updatedName := QualifiedName{Namespace: 1, Name: "Pressure%09Panel"}
	newest := requireBrowseTarget(t, browseAt(t, browse, panel, 0), shared)
	if newest.BrowseName != updatedName || newest.DisplayName.Text != secondName {
		t.Fatal("Browse of the second parent did not use the source's new names")
	}
	read, err := NewDataAccessService(space, runtime, DefaultDataAccessLimits())
	if err != nil {
		t.Fatal(err)
	}
	attributes, err := read.Read(ctx, readRequestFor(
		ReadValueID{NodeID: shared, AttributeID: AttributeBrowseName},
		ReadValueID{NodeID: shared, AttributeID: AttributeDisplayName},
	), channelEpoch)
	if err != nil || len(attributes.Results) != 2 || attributes.Results[0].Status != StatusGood || attributes.Results[1].Status != StatusGood {
		t.Fatalf("Read did not return the shared item's name attributes: %v", err)
	}
	readName, ok := attributes.Results[0].Value.Value.(QualifiedName)
	readDisplay, displayOK := attributes.Results[1].Value.Value.(LocalizedText)
	if !ok || !displayOK || readName != newest.BrowseName || readDisplay != newest.DisplayName {
		t.Fatal("Read and the second parent's Browse names disagree")
	}
	for _, mask := range []uint32{ResultMaskBrowseName, ResultMaskDisplayName, ResultMaskAll} {
		rackBrowse.ResultMask = mask
		result, err := browse.Browse(ctx, testSession, browseRequest(rackBrowse), channelEpoch)
		if err != nil || len(result.Results) != 1 {
			t.Fatalf("Browse of the cached first parent failed: %v", err)
		}
		ref := requireBrowseTarget(t, result.Results[0], shared)
		var wantName QualifiedName
		var wantDisplay LocalizedText
		if mask&ResultMaskBrowseName != 0 {
			wantName = readName
		}
		if mask&ResultMaskDisplayName != 0 {
			wantDisplay = readDisplay
		}
		if ref.BrowseName != wantName || ref.DisplayName != wantDisplay {
			t.Errorf("the cached parent did not publish the current requested names for mask %d", mask)
		}
	}
	next, err := browse.BrowseNext(testSession, BrowseNextRequest{
		ContinuationPoints: [][]byte{original.Results[0].ContinuationPoint},
	}, channelEpoch)
	if err != nil || len(next.Results) != 1 {
		t.Fatalf("BrowseNext failed: %v", err)
	}
	earlier := requireBrowseTarget(t, next.Results[0], shared)
	if earlier.BrowseName != (QualifiedName{Namespace: AdapterNamespaceIndex, Name: firstName}) ||
		earlier.DisplayName.Text != firstName {
		t.Error("BrowseNext did not retain the name from its original Browse")
	}
	if calls := runtime.calls.Load(); calls != 3 {
		t.Errorf("DA Browse calls = %d, want 3", calls)
	}
}
