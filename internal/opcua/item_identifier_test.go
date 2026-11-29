package opcua

import (
	"context"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestPublishedItemIdentifierPreservesExactDAIdentity(t *testing.T) {
	const item opcda.DAItemID = "Fixture/유량 %2F?\u0085"
	space := testAddressSpace(t)
	if err := space.PopulateBranch(nil, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: "Flow", ItemID: itemID(string(item)),
	}}); err != nil {
		t.Fatal(err)
	}
	root, _ := space.Node(space.SourceFolderID())
	var canonical NodeID
	for _, link := range root.References {
		if link.IsForward && link.NodeClass == NodeClassVariable {
			canonical = link.TargetID.NodeID
		}
	}
	if canonical.IsNull() || strings.ContainsFunc(canonical.StringID, unicode.IsControl) {
		t.Error("the published item identifier is empty or contains a Unicode control character")
	}
	if actual, ok := ItemIDForNode(canonical); !ok || actual != item {
		t.Error("the published identifier did not recover the exact DA ItemID")
	}
	if node, ok := space.Node(ItemNodeID(item)); !ok || !node.ID.Equal(canonical) {
		t.Error("the direct item address did not resolve to the published node")
	}
	for _, name := range []string{canonical.StringID, "Source\u0085Name", strings.Repeat("x", 4097)} {
		named := addressSpaceWithSourceName(t, name)
		id := named.SourceFolderID()
		folder, ok := named.Node(id)
		if !ok || id.Type != NodeIDTypeNumeric || folder.DisplayName.Text != name {
			t.Error("the source folder did not keep its display text with a distinct numeric NodeID")
		}
	}
}

func TestLongItemReadAndBrowseShareOneBoundedNode(t *testing.T) {
	item := opcda.DAItemID(strings.Repeat("Device/", 620) + "Flow")
	runtime := &stubRuntime{readResults: []opcda.ReadResult{{
		ItemID: item, HRESULT: opcda.SOK, HRESULTPresent: true,
		Value: &opcda.DAValue{ItemID: item, Value: float32(1), QualityRaw: 0xC0},
	}}}
	space := testAddressSpace(t)
	service, err := NewDataAccessService(space, runtime, DefaultDataAccessLimits())
	if err != nil {
		t.Fatal(err)
	}
	direct := ItemNodeID(item)
	ctx := context.Background()
	readExact := func(id NodeID) {
		t.Helper()
		response, err := service.Read(ctx, readRequestFor(readValue(id)), channelEpoch)
		if err != nil || len(response.Results) != 1 {
			t.Fatalf("typed Read failed: %v", err)
		}
		if result := response.Results[0]; result.Status != StatusGood || result.Value.Type != BuiltInFloat {
			t.Fatalf("typed Read returned status %s and type %d", result.Status.Hex(), result.Value.Type)
		}
		if len(runtime.readRequest.Items) != 1 || runtime.readRequest.Items[0] != item {
			t.Error("Read did not send the exact DA ItemID to the source")
		}
	}
	readExact(direct)
	unbrowsed, ok := space.Node(direct)
	if !ok {
		t.Fatal("direct Read did not establish an item node")
	}
	if utf8.RuneCountInString(unbrowsed.ID.StringID) > 4096 {
		t.Error("the established item NodeID exceeds 4,096 characters")
	}
	if err := space.PopulateBranch(nil, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: "Flow", ItemID: &item,
	}}); err != nil {
		t.Fatal(err)
	}
	known, ok := space.Node(unbrowsed.ID)
	if !ok || known.BrowseName.Name != "Flow" || space.SourceNodeCount() != 1 {
		t.Fatal("Browse did not reuse the node established by direct Read")
	}
	readExact(known.ID)
	if err := space.AttachItemProperties(item, []opcda.AvailableProperty{{
		ID: 5010, Description: "Vendor Property", VarType: opcda.VTI4,
	}}, opcda.EUTypeNoEnum, testNodeBudget); err != nil {
		t.Fatal(err)
	}
	if _, ok := space.Node(OtherPropertyNodeID(item, 5010)); !ok {
		t.Error("property discovery did not use the published item identity")
	}

	space.LearnFromRead(known.ID, opcda.ReadResult{AccessRights: &opcda.DAAccessRights{Write: true}}, runtime.connectionGeneration)
	denied, err := service.Read(ctx, readRequestFor(readValue(known.ID)), channelEpoch)
	if err != nil || len(denied.Results) != 1 || denied.Results[0].Status != StatusBadNotReadable {
		t.Fatalf("the item did not use the current connection's DA access rights: %v", err)
	}
	runtime.connectionGeneration++
	readExact(known.ID)
}
