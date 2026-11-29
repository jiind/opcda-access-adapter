package opcua

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestUnconfirmedDirectReadReleasesItsAddressSpaceSlot(t *testing.T) {
	const attempted opcda.DAItemID = "Vendor/First"
	const present opcda.DAItemID = "Vendor/Second"
	for _, testCase := range []struct {
		name    string
		results []opcda.ReadResult
		err     error
		status  StatusCode
	}{
		{
			name:    "unknown ItemID",
			results: []opcda.ReadResult{{ItemID: attempted, HRESULT: OPCEUnknownItemID, HRESULTPresent: true}},
			status:  StatusBadNodeIdUnknown,
		},
		{
			name:   "DA connection unavailable",
			err:    opcda.NewAdapterError(opcda.CodeRuntimeUnavailable, "source is reconnecting"),
			status: StatusBadNotConnected,
		},
		{
			name:   "DA deadline elapsed",
			err:    opcda.NewAdapterError(opcda.CodeRuntimeDeadline, "device Read did not complete"),
			status: StatusBadTimeout,
		},
		{
			name:    "registration limit",
			results: []opcda.ReadResult{{ItemID: attempted, ErrorCode: string(opcda.CodeRegisteredItemLimit)}},
			status:  StatusBadInternalError,
		},
		{
			name:   "runtime returned no results",
			status: StatusBadInternalError,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			runtime := &stubRuntime{readResults: testCase.results, readErr: testCase.err}
			space := testAddressSpace(t)
			limits := DefaultDataAccessLimits()
			limits.MaxNodes = 1
			service, err := NewDataAccessService(space, runtime, limits)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			now := time.Now().UTC()
			result, err := service.Read(ctx, readRequestFor(readValue(ItemNodeID(attempted))), now)
			if err != nil || len(result.Results) != 1 || result.Results[0].Status != testCase.status {
				t.Fatalf("first Read returned %+v, err = %v, want %s", result.Results, err, testCase.status.Hex())
			}
			if _, exists := space.Node(ItemNodeID(attempted)); exists {
				t.Error("the unconfirmed item still occupies the address-space slot")
			}

			canonical := opcda.VTI4
			runtime.readErr = nil
			runtime.readResults = []opcda.ReadResult{{
				ItemID: present, HRESULTPresent: true, CanonicalType: &canonical,
				Value: &opcda.DAValue{ItemID: present, VarType: canonical, Value: int32(7), QualityRaw: 0xc0},
			}}
			result, err = service.Read(ctx, readRequestFor(readValue(ItemNodeID(present))), now)
			if err != nil || len(result.Results) != 1 || result.Results[0].Status != StatusGood {
				t.Errorf("second Read returned %+v, err = %v, want Good", result.Results, err)
			}
			if !slices.Equal(runtime.readRequest.Items, []opcda.DAItemID{present}) {
				t.Errorf("DA received %v on the second Read, want only %q", runtime.readRequest.Items, present)
			}
		})
	}
}

func TestUnconfirmedDirectReadPreservesOverlappingBrowseDiscovery(t *testing.T) {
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
	space.observeValueReads([]*Node{provisional}, nil, 1, 1)
	node, ok := space.Node(id)
	if !ok || node.DisplayName.Text != "DA name" || len(node.References) == 0 {
		t.Fatal("an earlier unconfirmed Read removed the already discovered item")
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
	space.observeValueReads(observed, nil, 1, 1)
	if _, ok := space.Node(id); ok {
		t.Fatal("the incomplete Read did not release the provisional slot")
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

func TestDirectReadConfirmsAnUndecodedSample(t *testing.T) {
	const item opcda.DAItemID = "Vendor/Date"
	actual := opcda.VTDate
	now := time.Now().UTC()
	runtime := &stubRuntime{readResults: []opcda.ReadResult{{
		ItemID: item, VarType: &actual, CanonicalType: &actual, HRESULTPresent: true,
		AccessRights: &opcda.DAAccessRights{Raw: 1, Read: true},
		ErrorCode:    string(opcda.CodeUnsupportedVarType),
		UndecodedSample: &opcda.DASampleMetadata{
			Timestamp: now, TimestampPresent: true, QualityRaw: QualityGood,
		},
	}}}
	space := testAddressSpace(t)
	limits := DefaultDataAccessLimits()
	limits.MaxNodes = 1
	service, err := NewDataAccessService(space, runtime, limits)
	if err != nil {
		t.Fatal(err)
	}
	id := ItemNodeID(item)
	response, err := service.Read(context.Background(), readRequestFor(readValue(id)), now)
	if err != nil || len(response.Results) != 1 || response.Results[0].Status != StatusBadInternalError {
		t.Fatalf("undecoded Read returned %+v, err = %v", response.Results, err)
	}
	node, exists := space.Node(id)
	if !exists || node.unconfirmedDirectItem || !node.DataTypeKnown || !node.DataType.Equal(NumericNodeID(0, NodeIDDouble)) ||
		!node.AccessRightsKnown || node.AccessLevel != AccessLevelCurrentRead {
		t.Fatal("the undecoded sample did not confirm the type and rights returned by DA")
	}
}
