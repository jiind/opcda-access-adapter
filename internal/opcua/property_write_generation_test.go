package opcua

import (
	"context"
	"testing"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestWriteToPropertyDoesNotReuseAnEarlierConnectionItemID(t *testing.T) {
	const (
		item           opcda.DAItemID   = "Test/Float"
		previousTarget opcda.DAItemID   = "Test/OldPropertyValue"
		currentTarget  opcda.DAItemID   = "Test/CurrentPropertyValue"
		property       opcda.PropertyID = 5010
	)
	runtime := &stubRuntime{
		connectionGeneration: 1,
		writeResults:         []opcda.WriteResult{{ItemID: previousTarget, HRESULT: opcda.SOK, HRESULTPresent: true}},
	}
	service, space := testDataService(t, runtime)
	available := []opcda.AvailableProperty{{
		ID: property, Description: "Vendor property", VarType: opcda.VTI4,
		ItemID: previousTarget, ItemIDPresent: true,
	}}
	if _, err := space.attachItemProperties(item, available, itemPropertyFacts{}, testNodeBudget, 1, nil); err != nil {
		t.Fatal(err)
	}
	runtime.connectionGeneration = 2
	request := WriteRequest{
		NodesToWrite: []WriteValue{{
			NodeID: OtherPropertyNodeID(item, property), AttributeID: AttributeValue,
			Value: DataValue{Value: Variant{Type: BuiltInInt32, Value: int32(1)}, Status: StatusGood},
		}},
	}
	response, err := service.Write(context.Background(), request, channelEpoch)
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0] != StatusBadNotConnected {
		t.Errorf("property Write = %s, want Bad_NotConnected", response.Results[0].Hex())
	}
	if runtime.writeCalls != 0 {
		t.Errorf("the source received %d writes with an older property mapping", runtime.writeCalls)
	}

	available[0].ItemID = currentTarget
	if _, err := space.attachItemProperties(item, available, itemPropertyFacts{}, testNodeBudget, 2, nil); err != nil {
		t.Fatal(err)
	}
	runtime.writeResults = []opcda.WriteResult{{ItemID: currentTarget, HRESULT: opcda.SOK, HRESULTPresent: true}}
	response, err = service.Write(context.Background(), request, channelEpoch)
	if err != nil || len(response.Results) != 1 || response.Results[0] != StatusGood {
		t.Fatalf("Write after property discovery returned %+v, %v", response.Results, err)
	}
	if len(runtime.writeItems) != 1 || runtime.writeItems[0].ItemID != currentTarget ||
		runtime.writeItems[0].RequiredConnectionGeneration != 2 {
		t.Error("the Write did not use the current property ItemID and connection")
	}

	// The native runtime can discover a connection change after the frontend
	// has validated the request and while it is waiting on the DA thread.
	runtime.writeResults = []opcda.WriteResult{{ItemID: currentTarget, ErrorCode: string(opcda.CodeRuntimeUnavailable)}}
	response, err = service.Write(context.Background(), request, channelEpoch)
	if err != nil || len(response.Results) != 1 || response.Results[0] != StatusBadNotConnected {
		t.Fatalf("a refused queued Write returned %+v, %v", response.Results, err)
	}
}
