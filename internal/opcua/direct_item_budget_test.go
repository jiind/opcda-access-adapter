package opcua

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestMissingDirectItemDoesNotRetainAnAddressSpaceSlot(t *testing.T) {
	const missing opcda.DAItemID = "Vendor/Absent"
	const present opcda.DAItemID = "Vendor/Present"
	runtime := &stubRuntime{readResults: []opcda.ReadResult{{
		ItemID: missing, HRESULT: OPCEUnknownItemID, HRESULTPresent: true,
	}}}
	space := testAddressSpace(t)
	limits := DefaultDataAccessLimits()
	limits.MaxNodes = 1
	service, err := NewDataAccessService(space, runtime, limits)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	result, err := service.Read(ctx, readRequestFor(readValue(ItemNodeID(missing))), now)
	if err != nil || result.Results[0].Status != StatusBadNodeIdUnknown {
		t.Fatalf("missing item result = %+v, err = %v", result.Results, err)
	}
	canonical := opcda.VTI4
	runtime.readResults = []opcda.ReadResult{{
		ItemID: present, HRESULTPresent: true, CanonicalType: &canonical,
		Value: &opcda.DAValue{ItemID: present, VarType: canonical, Value: int32(7), QualityRaw: 0xc0},
	}}
	result, err = service.Read(ctx, readRequestFor(readValue(ItemNodeID(present))), now)
	if err != nil || result.Results[0].Status != StatusGood {
		t.Errorf("present item result = %+v, err = %v", result.Results, err)
	}
	if !slices.Equal(runtime.readRequest.Items, []opcda.DAItemID{present}) {
		t.Errorf("DA received %v on the second Read, want only %q", runtime.readRequest.Items, present)
	}
	if _, exists := space.Node(ItemNodeID(missing)); exists {
		t.Error("source-rejected item remains in the address space")
	}
}

func TestInvalidDirectItemReadPreservesBrowseDiscovery(t *testing.T) {
	const item opcda.DAItemID = "Vendor/Item"
	space := testAddressSpace(t)
	id := ItemNodeID(item)
	provisional, ok := space.ResolveVariable(id, 1)
	if !ok {
		t.Fatal("could not resolve the direct item")
	}
	if err := space.PopulateBranch(nil, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, ItemID: itemID(string(item)), Name: "DA name",
	}}); err != nil {
		t.Fatal(err)
	}
	space.observeValueReads([]*Node{provisional}, []opcda.ReadResult{{
		ItemID: item, HRESULT: OPCEInvalidItemID, HRESULTPresent: true,
	}}, 1, 1)
	node, ok := space.Node(id)
	if !ok || node.DisplayName.Text != "DA name" || len(node.References) == 0 {
		t.Fatal("an earlier direct Read removed the already discovered item")
	}
}

func TestOverlappingDirectReadCanConfirmAReleasedSlotWithinTheBudget(t *testing.T) {
	const item opcda.DAItemID = "Vendor/Item"
	space := testAddressSpace(t)
	id := ItemNodeID(item)
	provisional, ok := space.ResolveVariable(id, 1)
	if !ok {
		t.Fatal("could not resolve the direct item")
	}
	observed := []*Node{provisional}
	rejected := []opcda.ReadResult{{ItemID: item, HRESULT: OPCEInvalidItemID, HRESULTPresent: true}}
	space.observeValueReads(observed, rejected, 1, 1)
	if _, ok := space.Node(id); ok {
		t.Fatal("the source's invalid ItemID result did not release the provisional slot")
	}

	canonical := opcda.VTI4
	confirmed := []opcda.ReadResult{{ItemID: item, HRESULTPresent: true, CanonicalType: &canonical}}
	space.observeValueReads(observed, confirmed, 1, 1)
	space.observeValueReads(observed, rejected, 1, 1)
	node, ok := space.Node(id)
	if !ok || !node.DataType.Equal(NumericNodeID(0, NodeIDInt32)) || node.unconfirmedDirectItem {
		t.Fatal("the positive source result did not keep the confirmed node")
	}
}
