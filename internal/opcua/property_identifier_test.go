package opcua

import (
	"context"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestPropertyIdentifiersKeepTheExactOwner(t *testing.T) {
	const owner opcda.DAItemID = "Fixture/밸브 %2F?\x1f"
	const property opcda.PropertyID = 5010
	named := ItemPropertyNodeID(owner, "EURange")
	raw := OtherPropertyNodeID(owner, property)
	for _, id := range []NodeID{named, raw} {
		if strings.ContainsFunc(id.StringID, unicode.IsControl) {
			t.Error("published property identifier contains a Unicode control character")
		}
	}
	for _, id := range []NodeID{named, StringNodeID(AdapterNamespaceIndex, "property:EURange\x1f"+string(owner))} {
		actual, binding, ok := ItemPropertyForNode(id)
		if !ok || actual != owner || binding.BrowseName != "EURange" {
			t.Error("the named property did not round-trip its exact owner and binding")
		}
	}
	for _, id := range []NodeID{raw, StringNodeID(AdapterNamespaceIndex, "daproperty:5010\x1f"+string(owner))} {
		actual, propertyID, ok := OtherPropertyForNode(id)
		if !ok || actual != owner || propertyID != property {
			t.Error("the raw property did not round-trip its exact owner and property ID")
		}
	}
}

type propertyIdentifierRuntime struct {
	stubRuntime
	requests []opcda.ItemPropertiesRequest
}

func (r *propertyIdentifierRuntime) ItemProperties(ctx context.Context, request opcda.ItemPropertiesRequest) ([]opcda.ItemPropertyValue, error) {
	r.requests = append(r.requests, request)
	return r.stubRuntime.ItemProperties(ctx, request)
}

func TestLongPropertyIdentifiersReadTheDiscoveredOwner(t *testing.T) {
	owner := opcda.DAItemID(strings.Repeat("Device/", 620) + "Sensor")
	const property opcda.PropertyID = 5010
	const separateItem opcda.DAItemID = "Fixture/SeparateProperty"
	runtime := &propertyIdentifierRuntime{stubRuntime: stubRuntime{
		propertyValues: map[opcda.PropertyID]opcda.ItemPropertyValue{
			opcda.PropertyLowEU:  {OK: true, ValuePresent: true, Value: float64(0)},
			opcda.PropertyHighEU: {OK: true, ValuePresent: true, Value: float64(20)},
			property:             {OK: true, ValuePresent: true, Value: int32(7)},
		},
		writeResults: []opcda.WriteResult{{ItemID: separateItem, HRESULT: opcda.SOK, HRESULTPresent: true}},
	}}
	space := testAddressSpace(t)
	float := opcda.VTR4
	if err := space.PopulateBranch(nil, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: "Sensor", ItemID: &owner, CanonicalType: &float,
	}}); err != nil {
		t.Fatal(err)
	}
	service, err := NewDataAccessService(space, runtime, DefaultDataAccessLimits())
	if err != nil {
		t.Fatal(err)
	}
	legacyRange := StringNodeID(AdapterNamespaceIndex, "property:EURange\x1f"+string(owner))
	rangeID := ItemPropertyNodeID(owner, "EURange")
	rawID := OtherPropertyNodeID(owner, property)

	ctx := context.Background()
	before, err := service.Read(ctx, readRequestFor(readValue(legacyRange)), channelEpoch)
	if err != nil || len(before.Results) != 1 || before.Results[0].Status != StatusGood {
		t.Fatalf("direct legacy property Read failed: %v", err)
	}
	if err := space.AttachItemProperties(owner, []opcda.AvailableProperty{
		{ID: opcda.PropertyLowEU}, {ID: opcda.PropertyHighEU},
		{ID: property, Description: "Owned property", VarType: opcda.VTI4, ItemID: separateItem, ItemIDPresent: true},
	}, opcda.EUTypeNoEnum, testNodeBudget); err != nil {
		t.Fatal(err)
	}
	for _, id := range []NodeID{rangeID, rawID} {
		if utf8.RuneCountInString(id.StringID) > 4096 {
			t.Error("published property identifier exceeds 4,096 characters")
		}
	}
	after, err := service.Read(ctx, readRequestFor(readValue(rangeID), readValue(rawID)), channelEpoch)
	if err != nil || len(after.Results) != 2 || after.Results[0].Status != StatusGood || after.Results[1].Status != StatusGood ||
		after.Results[0].Value.Type != BuiltInExtensionObject || after.Results[1].Value.Type != BuiltInInt32 {
		t.Fatalf("discovered property Reads failed: %v", err)
	}
	for _, request := range runtime.requests {
		if request.ItemID != string(owner) {
			t.Error("the property reached a different DA owner")
		}
	}
	if node, ok := space.Node(legacyRange); !ok || !node.ID.Equal(rangeID) {
		t.Error("the earlier property NodeID did not resolve to the published property")
	}

	written, err := service.Write(ctx, WriteRequest{NodesToWrite: []WriteValue{{
		NodeID: rawID, AttributeID: AttributeValue,
		Value: DataValue{Value: Variant{Type: BuiltInInt32, Value: int32(8)}, Status: StatusGood},
	}}}, channelEpoch)
	if err != nil || len(written.Results) != 1 || written.Results[0] != StatusGood ||
		len(runtime.writeItems) != 1 || runtime.writeItems[0].ItemID != separateItem {
		t.Fatalf("owned property Write did not reach its separate DA ItemID: %v", err)
	}
}
