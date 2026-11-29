package opcua

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestVendorPropertyBrowseNamesRespectBoundsAndAvoidCollisions(t *testing.T) {
	const owner opcda.DAItemID = "Test/Float"
	browse, space := testBrowseService(t, DefaultBrowseLimits())
	if err := space.PopulateBranch(nil, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: "Float", ItemID: itemID(string(owner)),
	}}); err != nil {
		t.Fatal(err)
	}
	numericType := opcda.VTI4
	offered := []opcda.AvailableProperty{
		{ID: 5001, Description: "Loop Gain", VarType: numericType},
		{ID: 5002, Description: "Loop Gain", VarType: numericType},
		{ID: 5003, Description: "Loop Gain (5001)", VarType: numericType},
		{ID: 5004, VarType: numericType},
		{ID: 5005, Description: "Property5004", VarType: numericType},
		{ID: 5006, Description: "Property5004 (1)", VarType: numericType},
		{ID: 5007, Description: "Calibration\toffset\u0085", VarType: numericType},
		{ID: 5008, Description: strings.Repeat("온", 513), VarType: numericType},
		{ID: 5009, Description: strings.Repeat("온", 512), VarType: numericType},
	}
	displayNames := make(map[opcda.PropertyID]string, len(offered))
	for _, property := range offered {
		description := property.Description
		if description == "" {
			description = "Property5004"
		}
		displayNames[property.ID] = description
	}

	namesAfterDiscovery := func() map[opcda.PropertyID]QualifiedName {
		t.Helper()
		if err := space.AttachItemProperties(owner, offered, opcda.EUTypeNoEnum, testNodeBudget); err != nil {
			t.Fatal(err)
		}
		description := browseAll(ItemNodeID(owner))
		description.ReferenceTypeID = NumericNodeID(0, NodeIDHasProperty)
		result, err := browse.Browse(context.Background(), testSession, browseRequest(description), channelEpoch)
		if err != nil || len(result.Results) != 1 || result.Results[0].StatusCode != StatusGood {
			t.Fatalf("Browse of item properties failed: %v", err)
		}
		refs := result.Results[0].References
		if len(refs) != len(displayNames) {
			t.Fatalf("Browse returned %d properties, want %d", len(refs), len(displayNames))
		}
		usedNames := make(map[QualifiedName]opcda.PropertyID, len(refs))
		names := make(map[opcda.PropertyID]QualifiedName, len(refs))
		for _, ref := range refs {
			actualOwner, id, ok := OtherPropertyForNode(ref.NodeID.NodeID)
			if !ok || actualOwner != owner {
				t.Fatal("Browse did not return a property of the exact owner")
			}
			name := ref.BrowseName
			if name.Namespace != AdapterNamespaceIndex || name.Name == "" || !utf8.ValidString(name.Name) ||
				utf8.RuneCountInString(name.Name) > 512 || strings.ContainsFunc(name.Name, unicode.IsControl) {
				t.Errorf("property %d has a name outside QualifiedName bounds", id)
			}
			if previous, duplicated := usedNames[name]; duplicated {
				t.Errorf("properties %d and %d share a BrowseName", previous, id)
			}
			if ref.DisplayName.Text != displayNames[id] {
				t.Errorf("property %d did not keep its display text", id)
			}
			usedNames[name] = id
			names[id] = name
		}
		return names
	}

	first := namesAfterDiscovery()
	for _, id := range []opcda.PropertyID{5003, 5005, 5006, 5009} {
		if first[id].Name != displayNames[id] {
			t.Errorf("property %d lost its unique representable DA description", id)
		}
	}
	if first[5002].Name != "Loop Gain (5002)" {
		t.Error("an existing collision-free disambiguation changed")
	}
	slices.Reverse(offered)
	if !maps.Equal(first, namesAfterDiscovery()) {
		t.Error("reordering the same property inventory changed its BrowseNames")
	}
	offered = append(offered, opcda.AvailableProperty{ID: 5003, Description: "Property5004", VarType: numericType})
	if !maps.Equal(first, namesAfterDiscovery()) {
		t.Error("a repeated PropertyID changed the names of the accepted properties")
	}
}
