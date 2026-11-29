package opcua

import (
	"context"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestDirectItemBrowseNameFitsQualifiedName(t *testing.T) {
	cases := []struct {
		name   string
		itemID string
		exact  bool
	}{
		{name: "ordinary", itemID: "Floor 1.Valve ", exact: true},
		{name: "unicode boundary", itemID: strings.Repeat("온", 512), exact: true},
		{name: "over unicode boundary", itemID: strings.Repeat("온", 513)},
		{name: "C0 control", itemID: "Floor\tValve"},
		{name: "C1 control", itemID: "Floor\u0085Valve"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			itemID := opcda.DAItemID(test.itemID)
			runtime := &stubRuntime{readResults: []opcda.ReadResult{{
				ItemID: itemID, HRESULTPresent: true,
				Value: &opcda.DAValue{ItemID: itemID, Value: float32(1), QualityRaw: 0xC0},
			}}}
			space := testAddressSpace(t)
			service, err := NewDataAccessService(space, runtime, DefaultDataAccessLimits())
			if err != nil {
				t.Fatal(err)
			}
			directID := ItemNodeID(itemID)
			read := func(id NodeID, displayName string) QualifiedName {
				t.Helper()
				response, err := service.Read(context.Background(), readRequestFor(
					ReadValueID{NodeID: id, AttributeID: AttributeBrowseName},
					ReadValueID{NodeID: id, AttributeID: AttributeDisplayName},
					readValue(id),
				), channelEpoch)
				if err != nil || len(response.Results) != 3 {
					t.Fatalf("Read did not return the expected results: %v", err)
				}
				name, display, value := response.Results[0], response.Results[1], response.Results[2]
				browseName, ok := name.Value.Value.(QualifiedName)
				if name.Status != StatusGood || !ok || browseName.Namespace != AdapterNamespaceIndex {
					t.Fatal("Read did not return an adapter BrowseName")
				}
				displayText, ok := display.Value.Value.(LocalizedText)
				if display.Status != StatusGood || !ok || displayText.Text != displayName {
					t.Error("Read did not return the exact display text")
				}
				if value.Status != StatusGood || value.Value.Type != BuiltInFloat ||
					len(runtime.readRequest.Items) != 1 || runtime.readRequest.Items[0] != itemID {
					t.Error("Read did not reach the exact DA ItemID and return a Float")
				}
				return browseName
			}

			name := read(directID, test.itemID)
			if name.Name == "" || !utf8.ValidString(name.Name) || utf8.RuneCountInString(name.Name) > 512 ||
				strings.ContainsFunc(name.Name, unicode.IsControl) {
				t.Error("direct BrowseName falls outside QualifiedName bounds")
			}
			if test.exact && name.Name != test.itemID {
				t.Error("direct BrowseName changed representable text")
			}
			previous, ok := space.Node(directID)
			if !ok {
				t.Fatal("direct Read did not create the item")
			}

			const sourceName = "온도. Valve "
			if err := space.PopulateBranch(nil, []opcda.BrowseEntry{{
				Kind: opcda.BrowseEntryItem, Name: sourceName, ItemID: &itemID,
			}}); err != nil {
				t.Fatal(err)
			}
			if actual := read(previous.ID, sourceName); actual.Name != sourceName {
				t.Error("the BrowseName did not use the discovered DA name")
			}
			if space.SourceNodeCount() != 1 {
				t.Error("Browse did not reuse the variable created by direct Read")
			}
		})
	}
}
