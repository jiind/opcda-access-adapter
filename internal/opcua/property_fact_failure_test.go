package opcua

import (
	"testing"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestPropertyValueLookupFailureLeavesDiscoveryRetryable(t *testing.T) {
	for _, testCase := range []struct {
		name string
		code opcda.ErrorCode
		want StatusCode
	}{
		{"source disconnected", opcda.CodeRuntimeUnavailable, StatusBadNotConnected},
		{"source deadline", opcda.CodeRuntimeDeadline, StatusBadTimeout},
		{"source queue full", opcda.CodeQueueFull, StatusBadTooManyOperations},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			const item opcda.DAItemID = "Fixture/Analog"
			runtime := newBrowsingRuntime()
			runtime.connectionGeneration = 1
			runtime.setEntries(nil, []opcda.BrowseEntry{{
				Kind: opcda.BrowseEntryItem, Name: "Analog", ItemID: itemID(string(item)),
				CanonicalType: varType(opcda.VTR4),
			}})
			runtime.available = map[string][]opcda.AvailableProperty{string(item): {
				{ID: opcda.PropertyScanRate}, {ID: opcda.PropertyLowEU}, {ID: opcda.PropertyHighEU},
				{ID: opcda.PropertyEUType},
			}}
			runtime.propertyValues = map[opcda.PropertyID]opcda.ItemPropertyValue{
				opcda.PropertyScanRate: {OK: true, ValuePresent: true, Value: float32(250)},
			}
			runtime.propertyErr = opcda.NewAdapterError(testCase.code, testCase.name)
			browse, space := testRefreshBrowse(t, runtime)
			id := ItemNodeID(item)
			requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 0), id)

			if failure := browseAt(t, browse, id, time.Second); failure.StatusCode != testCase.want {
				t.Errorf("Browse status = %s, want %s", failure.StatusCode.Hex(), testCase.want.Hex())
			}
			node, _ := space.Node(id)
			if node.hasCurrentProperties(1) {
				t.Error("failed property read was published as current discovery")
			}
			runtime.propertyErr = nil
			requireBrowseTarget(t, browseAt(t, browse, id, 2*time.Second), ItemPropertyNodeID(item, "EURange"))
			node, _ = space.Node(id)
			if runtime.propertyCalls != 2 || !node.MinimumSamplingIntervalKnown || node.MinimumSamplingInterval != 250 {
				t.Errorf("retry made %d property reads, sampling interval present = %t",
					runtime.propertyCalls, node.MinimumSamplingIntervalKnown)
			}
		})
	}
}
