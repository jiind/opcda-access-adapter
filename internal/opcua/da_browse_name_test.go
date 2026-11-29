package opcua

import (
	"context"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestDABrowseNamesFitQualifiedNamesAndPreserveSourceIdentity(t *testing.T) {
	const sourceBranch = "Line\tNorth\u0085"
	const escapedBranch = "Line%09North%C2%85"
	const sourceItem opcda.DAItemID = "Fixture/Float"
	longName := strings.Repeat("센", 513)
	runtime := newBrowsingRuntime()
	runtime.setEntries(nil, []opcda.BrowseEntry{
		{Kind: opcda.BrowseEntryBranch, Name: sourceBranch},
		{Kind: opcda.BrowseEntryBranch, Name: escapedBranch},
	})
	runtime.setEntries([]string{sourceBranch}, []opcda.BrowseEntry{
		{Kind: opcda.BrowseEntryItem, Name: longName, ItemID: itemID(string(sourceItem))},
	})
	runtime.readResults = []opcda.ReadResult{{
		ItemID: sourceItem, HRESULTPresent: true,
		Value: &opcda.DAValue{ItemID: sourceItem, Value: float32(1), QualityRaw: 0xC0},
	}}
	populator, space := newTestPopulator(t, runtime, DefaultPopulationLimits())
	browse, err := NewBrowseService(space, DefaultBrowseLimits())
	if err != nil {
		t.Fatal(err)
	}
	browse.AttachPopulator(populator)
	read, err := NewDataAccessService(space, runtime, DefaultDataAccessLimits())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	children := func(id NodeID) []ReferenceDescription {
		t.Helper()
		description := browseAll(id)
		description.ReferenceTypeID = NumericNodeID(0, NodeIDHierarchicalRefs)
		description.IncludeSubtypes = true
		response, err := browse.Browse(ctx, testSession, browseRequest(description), channelEpoch)
		if err != nil || len(response.Results) != 1 || response.Results[0].StatusCode != StatusGood {
			t.Fatalf("Browse did not return the expected result: %v", err)
		}
		return response.Results[0].References
	}
	checkAttributes := func(ref ReferenceDescription) {
		t.Helper()
		id := ref.NodeID.NodeID
		result, err := read.Read(ctx, readRequestFor(
			ReadValueID{NodeID: id, AttributeID: AttributeBrowseName},
			ReadValueID{NodeID: id, AttributeID: AttributeDisplayName},
		), channelEpoch)
		if err != nil || len(result.Results) != 2 {
			t.Fatalf("Read did not return BrowseName and DisplayName: %v", err)
		}
		name, hasName := result.Results[0].Value.Value.(QualifiedName)
		displayName, hasDisplay := result.Results[1].Value.Value.(LocalizedText)
		if !hasName || result.Results[0].Status != StatusGood || name != ref.BrowseName ||
			!hasDisplay || result.Results[1].Status != StatusGood || displayName != ref.DisplayName {
			t.Error("Browse and Read metadata disagree")
		}
	}

	roots := children(space.SourceFolderID())
	if len(roots) != 2 || roots[0].DisplayName.Text != sourceBranch || roots[1].DisplayName.Text != escapedBranch {
		t.Fatal("the source's two branches or their exact display names were lost")
	}
	if name := roots[0].BrowseName; name != (QualifiedName{Namespace: 1, Name: escapedBranch}) {
		t.Error("the encoded branch must use the local server's namespace")
	}
	if name := roots[1].BrowseName; name != (QualifiedName{Namespace: AdapterNamespaceIndex, Name: escapedBranch}) {
		t.Error("the literal DA name must use the source namespace")
	}
	checkAttributes(roots[0])
	checkAttributes(roots[1])
	branch := roots[0].NodeID.NodeID
	if !branch.Equal(BranchNodeID([]string{sourceBranch}, nil)) {
		t.Error("the branch NodeID changed")
	}
	items := children(branch)
	if len(items) != 1 || items[0].DisplayName.Text != longName {
		t.Fatal("Browse did not return the item and its exact long display name")
	}
	name := items[0].BrowseName
	if name.Namespace != 1 || !strings.HasPrefix(name.Name, "#") || utf8.RuneCountInString(name.Name) > 512 ||
		strings.ContainsFunc(name.Name, unicode.IsControl) {
		t.Error("the long DA name needs a bounded digest in the local server's namespace")
	}
	checkAttributes(items[0])
	pathCalls := runtime.browsedPaths()
	if len(pathCalls) != 2 || !slices.Equal(pathCalls[1], []string{sourceBranch}) {
		t.Error("the encoded branch name reached the DA source instead of its exact path")
	}
	id := items[0].NodeID.NodeID
	result, err := read.Read(ctx, readRequestFor(readValue(id)), channelEpoch)
	if err != nil || len(result.Results) != 1 || result.Results[0].Status != StatusGood ||
		result.Results[0].Value.Type != BuiltInFloat || !id.Equal(ItemNodeID(sourceItem)) ||
		!slices.Equal(runtime.readRequest.Items, []opcda.DAItemID{sourceItem}) {
		t.Fatalf("typed Read did not use the original node and DA ItemID: %v", err)
	}
}
