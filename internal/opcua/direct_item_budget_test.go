package opcua

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func dataServiceWithOneDAItem(t *testing.T, space *AddressSpace, runtime opcda.Runtime) *DataAccessService {
	t.Helper()
	limits := DefaultDataAccessLimits()
	limits.MaxNodes = 1
	service, err := NewDataAccessService(space, runtime, limits)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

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
			service := dataServiceWithOneDAItem(t, space, runtime)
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
	space.releaseUnconfirmedItems([]*Node{provisional})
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
	space.releaseUnconfirmedItems(observed)
	if _, ok := space.Node(id); ok {
		t.Fatal("the incomplete Read did not release the provisional slot")
	}

	canonical := opcda.VTI4
	confirmed := []opcda.ReadResult{{ItemID: item, HRESULTPresent: true, CanonicalType: &canonical}}
	space.observeValueReads(observed, confirmed, 1, 1)
	space.observeValueReads(observed, rejected, 1, 1)
	space.releaseUnconfirmedItems(observed)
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
	service := dataServiceWithOneDAItem(t, space, runtime)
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

func directWriteForTest(item opcda.DAItemID, attribute uint32) WriteRequest {
	return WriteRequest{NodesToWrite: []WriteValue{{
		NodeID: ItemNodeID(item), AttributeID: attribute,
		Value: DataValue{Value: Variant{Type: BuiltInInt32, Value: int32(2)}},
	}}}
}

func TestRejectedDirectWriteReleasesUnconfirmedItem(t *testing.T) {
	const first opcda.DAItemID = "Vendor/First"
	const second opcda.DAItemID = "Vendor/Second"
	canonical := opcda.VTI4
	for _, testCase := range []struct {
		name      string
		attribute uint32
		writeErr  error
		calls     int
	}{
		{"Write disabled", AttributeValue, opcda.NewAdapterError(opcda.CodeWriteDisabled, "Write is disabled"), 1},
		{"read-only attribute", AttributeDisplayName, nil, 0},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			runtime := &stubRuntime{
				writeErr: testCase.writeErr,
				readResults: []opcda.ReadResult{{
					ItemID: second, HRESULTPresent: true, CanonicalType: &canonical,
					Value: &opcda.DAValue{ItemID: second, VarType: canonical, Value: int32(7), QualityRaw: QualityGood},
				}},
			}
			space := testAddressSpace(t)
			service := dataServiceWithOneDAItem(t, space, runtime)
			ctx := context.Background()
			now := time.Now().UTC()
			write, err := service.Write(ctx, directWriteForTest(first, testCase.attribute), now)
			if err != nil || len(write.Results) != 1 || write.Results[0] != StatusBadNotWritable || runtime.writeCalls != testCase.calls {
				t.Fatalf("rejected Write returned %v, error %v, calls %d", write.Results, err, runtime.writeCalls)
			}
			if _, exists := space.Node(ItemNodeID(first)); exists {
				t.Error("rejected Write retained an unconfirmed node")
			}
			read, err := service.Read(ctx, readRequestFor(readValue(ItemNodeID(second))), now)
			if err != nil || len(read.Results) != 1 || read.Results[0].Status != StatusGood || runtime.readCalls != 1 {
				t.Errorf("valid Read did not reach DA after rejected Write, error %v, calls %d", err, runtime.readCalls)
			}
		})
	}
}

func TestSuccessfulDirectWriteConfirmsItem(t *testing.T) {
	const item opcda.DAItemID = "Vendor/First"
	runtime := &stubRuntime{
		writeResults: []opcda.WriteResult{{ItemID: item, HRESULTPresent: true, HRESULT: opcda.SOK}},
		readErr:      opcda.NewAdapterError(opcda.CodeRuntimeUnavailable, "source is reconnecting"),
	}
	space := testAddressSpace(t)
	service := dataServiceWithOneDAItem(t, space, runtime)
	ctx := context.Background()
	now := time.Now().UTC()
	write, err := service.Write(ctx, directWriteForTest(item, AttributeValue), now)
	if err != nil || len(write.Results) != 1 || write.Results[0] != StatusGood || runtime.writeCalls != 1 {
		t.Fatalf("Write returned %v, error %v, calls %d", write.Results, err, runtime.writeCalls)
	}
	id := ItemNodeID(item)
	node, exists := space.Node(id)
	if !exists || node.unconfirmedDirectItem {
		t.Error("source success left the written item unconfirmed")
	}
	read, err := service.Read(ctx, readRequestFor(readValue(id)), now)
	if err != nil || len(read.Results) != 1 || read.Results[0].Status != StatusBadNotConnected {
		t.Fatalf("Read during reconnect returned %+v, error %v", read.Results, err)
	}
	if _, exists := space.Node(id); !exists {
		t.Error("an unavailable Read removed the source-confirmed item")
	}
}

func TestDirectMonitorKeepsSourceConfirmedItems(t *testing.T) {
	const rejected opcda.DAItemID = "Vendor/First"
	const accepted opcda.DAItemID = "Vendor/Second"
	canonical := opcda.VTI4
	runtime := &subscribingRuntime{
		stubRuntime: stubRuntime{readErr: opcda.NewAdapterError(opcda.CodeRuntimeUnavailable, "source is reconnecting")},
		itemResults: map[opcda.DAItemID]opcda.SubscriptionItemStatus{
			rejected: {HRESULT: OPCEUnknownItemID, HRESULTPresent: true},
			accepted: {Active: true, HRESULTPresent: true, CanonicalType: &canonical,
				AccessRights: &opcda.DAAccessRights{Raw: 1, Read: true}},
		},
	}
	space := testAddressSpace(t)
	limits := DefaultSubscriptionLimits()
	limits.MaxNodes = 1
	subscriptions, err := NewSubscriptionService(space, runtime, limits, 100)
	if err != nil {
		t.Fatal(err)
	}
	id := createSubscription(t, subscriptions)
	if result := monitorItem(t, subscriptions, id, ItemNodeID(rejected), 1); result.StatusCode != StatusBadNodeIdUnknown {
		t.Fatalf("rejected monitor status = %s", result.StatusCode.Hex())
	}
	if _, exists := space.Node(ItemNodeID(rejected)); exists {
		t.Error("rejected monitor retained an unconfirmed item")
	}
	acceptedID := ItemNodeID(accepted)
	if result := monitorItem(t, subscriptions, id, acceptedID, 2); result.StatusCode != StatusGood {
		t.Fatalf("accepted monitor status = %s", result.StatusCode.Hex())
	}
	node, exists := space.Node(acceptedID)
	if !exists || node.unconfirmedDirectItem || !node.DataTypeKnown || !node.DataType.Equal(NumericNodeID(0, NodeIDInt32)) ||
		!node.AccessRightsKnown || node.AccessLevel != AccessLevelCurrentRead {
		t.Error("the DA registration did not confirm the monitored item before its first sample")
	}
	service := dataServiceWithOneDAItem(t, space, runtime)
	read, err := service.Read(context.Background(), readRequestFor(readValue(acceptedID)), time.Now().UTC())
	if err != nil || len(read.Results) != 1 || read.Results[0].Status != StatusBadNotConnected {
		t.Fatalf("Read during reconnect returned %+v, error %v", read.Results, err)
	}
	if _, exists := space.Node(acceptedID); !exists {
		t.Error("an unavailable Read removed the source-confirmed monitored item")
	}
}
