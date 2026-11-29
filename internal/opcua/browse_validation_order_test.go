package opcua

import (
	"context"
	"testing"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestBrowseValidatesDescriptionsBeforePopulatingDA(t *testing.T) {
	cases := []struct {
		name        string
		sourceErr   error
		validStatus StatusCode
	}{
		{name: "connected", validStatus: StatusGood},
		{name: "disconnected", sourceErr: opcda.NewAdapterError(opcda.CodeRuntimeUnavailable, "DA source disconnected"), validStatus: StatusBadNotConnected},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			runtime := newBrowsingRuntime()
			runtime.err = test.sourceErr
			runtime.setEntries(nil, []opcda.BrowseEntry{{
				Kind: opcda.BrowseEntryItem, Name: "Float", ItemID: itemID("Fixture/Float"),
			}})
			populator, space := newTestPopulator(t, runtime, DefaultPopulationLimits())
			browse, err := NewBrowseService(space, DefaultBrowseLimits())
			if err != nil {
				t.Fatal(err)
			}
			browse.AttachPopulator(populator)

			valid := browseAll(space.SourceFolderID())
			valid.ReferenceTypeID = NumericNodeID(0, NodeIDHierarchicalRefs)
			valid.IncludeSubtypes = true
			wrongDirection := valid
			wrongDirection.BrowseDirection = BrowseDirectionInvalid
			wrongType := valid
			wrongType.ReferenceTypeID = NumericNodeID(0, NodeIDObjectsFolder)
			missing := wrongType
			missing.NodeID = NumericNodeID(0, 65001)

			checkStatuses := func(response BrowseResponse, err error, want ...StatusCode) {
				t.Helper()
				if err != nil || response.Header.ServiceResult != StatusGood || len(response.Results) != len(want) {
					t.Fatalf("Browse did not return per-node results: %v", err)
				}
				for index, expected := range want {
					if actual := response.Results[index].StatusCode; actual != expected {
						t.Errorf("result %d has status %s, want %s", index, actual.Hex(), expected.Hex())
					}
				}
			}

			ctx := context.Background()
			response, err := browse.Browse(ctx, testSession, browseRequest(wrongDirection, wrongType, missing), channelEpoch)
			checkStatuses(response, err, StatusBadBrowseDirectionInvalid, StatusBadReferenceTypeIDInvalid, StatusBadNodeIdUnknown)
			if runtime.calls.Load() != 0 || space.SourceNodeCount() != 0 {
				t.Error("Browse consulted the DA source for a rejected description")
			}

			response, err = browse.Browse(ctx, testSession, browseRequest(wrongDirection, valid, wrongType), channelEpoch)
			checkStatuses(response, err, StatusBadBrowseDirectionInvalid, test.validStatus, StatusBadReferenceTypeIDInvalid)
			if runtime.calls.Load() != 1 {
				t.Error("the mixed request did not consult the DA source exactly once")
			}
			if test.validStatus == StatusGood {
				refs := response.Results[1].References
				if len(refs) != 1 || !refs[0].NodeID.NodeID.Equal(ItemNodeID("Fixture/Float")) {
					t.Error("the valid description did not discover the exact DA item")
				}
			}

			item := ItemNodeID("Fixture/Float")
			if _, ok := space.ResolveVariable(item, testNodeBudget); !ok {
				t.Fatal("the known item did not fit in the address space")
			}
			propertyBrowse := wrongType
			propertyBrowse.NodeID = item
			response, err = browse.Browse(ctx, testSession, browseRequest(propertyBrowse), channelEpoch)
			checkStatuses(response, err, StatusBadReferenceTypeIDInvalid)
			if runtime.availableCalls != 0 {
				t.Error("a rejected item Browse consulted the DA property interface")
			}
		})
	}
}
