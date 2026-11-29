package opcua

import (
	"context"
	"testing"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func addressSpaceWithSourceName(t *testing.T, name string) *AddressSpace {
	t.Helper()
	space, err := NewAddressSpace(AddressSpaceConfig{
		NamespaceURI: "urn:fixture:source", ApplicationURI: "urn:fixture:adapter", SourceFolderName: name,
	})
	if err != nil {
		t.Fatal(err)
	}
	return space
}

func TestSourceFolderNameDoesNotCollideWithDAItemNodeID(t *testing.T) {
	const item opcda.DAItemID = "Fixture/Sensor"
	itemNode := ItemNodeID(item)
	space := addressSpaceWithSourceName(t, itemNode.StringID)
	if err := space.PopulateBranch(nil, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: "Sensor", ItemID: itemID(string(item)),
	}}); err != nil {
		t.Fatal(err)
	}
	rootID := space.SourceFolderID()
	if rootID.Equal(itemNode) {
		t.Error("the configured source folder has the DA item's NodeID")
	}
	root, ok := space.Node(rootID)
	if !ok || root.Class != NodeClassObject || root.BrowseName.Name != itemNode.StringID {
		t.Fatal("the source folder lost its configured BrowseName or class")
	}
	if actual, ok := space.VariableItemID(itemNode); !ok || actual != item {
		t.Errorf("the variable resolved to ItemID %q, present = %t", actual, ok)
	}
}

func TestSourceFolderNameDoesNotCollideWithDABranchNodeID(t *testing.T) {
	path := []string{"Line"}
	line := BranchNodeID(path, nil)
	const item opcda.DAItemID = "Fixture/Sensor"
	runtime := newBrowsingRuntime()
	runtime.setEntries(nil, []opcda.BrowseEntry{{Kind: opcda.BrowseEntryBranch, Name: "Line"}})
	runtime.setEntries(path, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: "Sensor", ItemID: itemID(string(item)),
	}})
	space := addressSpaceWithSourceName(t, line.StringID)
	populator, err := NewPopulator(space, runtime, DefaultPopulationLimits())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := populator.EnsureBranch(ctx, nil, channelEpoch); err != nil {
		t.Fatal(err)
	}
	if space.SourceFolderID().Equal(line) {
		t.Error("the configured source folder has the DA branch's NodeID")
	}
	if err := populator.EnsureBranch(ctx, path, channelEpoch); err != nil {
		t.Fatal(err)
	}
	if _, ok := space.Node(ItemNodeID(item)); !ok {
		t.Error("browsing the DA branch did not discover its item")
	}
}

func TestSourceFolderIDsAvoidPropertyIDsAndKeepOrdinaryNames(t *testing.T) {
	const item opcda.DAItemID = "Fixture/Sensor"
	for _, property := range []NodeID{
		ItemPropertyNodeID(item, "EURange"),
		OtherPropertyNodeID(item, 5010),
	} {
		space := addressSpaceWithSourceName(t, property.StringID)
		if space.SourceFolderID().Equal(property) {
			t.Error("the configured source folder has the DA property's NodeID")
		}
	}
	const name = "Source"
	space := addressSpaceWithSourceName(t, name)
	if expected := StringNodeID(AdapterNamespaceIndex, name); !space.SourceFolderID().Equal(expected) {
		t.Errorf("the ordinary folder name has NodeID %s, want %s", space.SourceFolderID(), expected)
	}
}
