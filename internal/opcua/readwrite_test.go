package opcua

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

// stubRuntime stands in for the DA runtime so the mapping can be exercised
// without a DA server.
type stubRuntime struct {
	available            map[string][]opcda.AvailableProperty
	propertyValues       map[opcda.PropertyID]opcda.ItemPropertyValue
	propertyErr          error
	availableCalls       int
	propertyCalls        int
	connectionGeneration uint64

	readRequest  opcda.ReadRequest
	readCalls    int
	writeCalls   int
	readResults  []opcda.ReadResult
	readErr      error
	writeItems   []opcda.WriteItem
	writeResults []opcda.WriteResult
	writeErr     error
}

func (r *stubRuntime) Status(context.Context) opcda.RuntimeStatus {
	return opcda.RuntimeStatus{ConnectionGeneration: r.connectionGeneration}
}
func (r *stubRuntime) Browse(context.Context, opcda.BrowseRequest) (opcda.BrowseResult, error) {
	return opcda.BrowseResult{}, nil
}
func (r *stubRuntime) ReadBatch(_ context.Context, request opcda.ReadRequest) ([]opcda.ReadResult, error) {
	r.readRequest = request
	r.readCalls++
	return r.readResults, r.readErr
}
func (r *stubRuntime) WriteBatch(_ context.Context, items []opcda.WriteItem) ([]opcda.WriteResult, error) {
	r.writeItems = items
	r.writeCalls++
	return r.writeResults, r.writeErr
}
func (r *stubRuntime) Subscribe(context.Context, opcda.SubscribeRequest) (opcda.Subscription, error) {
	return nil, opcda.NewAdapterError(opcda.CodeSubscribeUnsupported, "not used here")
}
func (r *stubRuntime) Unsubscribe(context.Context, opcda.SubscriptionID) error { return nil }
func (r *stubRuntime) Shutdown(context.Context) error                          { return nil }

func testDataService(t *testing.T, runtime *stubRuntime) (*DataAccessService, *AddressSpace) {
	t.Helper()
	space := testAddressSpace(t)
	rights := &opcda.DAAccessRights{Raw: 3, Read: true, Write: true}
	readOnly := &opcda.DAAccessRights{Raw: 1, Read: true}
	noAccess := &opcda.DAAccessRights{Raw: 0}
	if err := space.PopulateBranch(nil, []opcda.BrowseEntry{
		{Kind: opcda.BrowseEntryItem, Name: "Int32", ItemID: itemID("Test/Int32"),
			CanonicalType: varType(opcda.VTI4), AccessRights: rights},
		{Kind: opcda.BrowseEntryItem, Name: "Float", ItemID: itemID("Test/Float"),
			CanonicalType: varType(opcda.VTR4), AccessRights: rights},
		{Kind: opcda.BrowseEntryItem, Name: "String", ItemID: itemID("Test/String"),
			CanonicalType: varType(opcda.VTBSTR), AccessRights: readOnly},
		{Kind: opcda.BrowseEntryItem, Name: "Closed", ItemID: itemID("Test/Closed"),
			CanonicalType: varType(opcda.VTI4), AccessRights: noAccess},
		// OPC DA carries access rights in AddItems, not in Browse, so a browsed
		// item normally arrives without them.
		{Kind: opcda.BrowseEntryItem, Name: "Unknown", ItemID: itemID("Test/Unknown"),
			CanonicalType: varType(opcda.VTI4)},
		{Kind: opcda.BrowseEntryBranch, Name: "Folder"},
	}); err != nil {
		t.Fatal(err)
	}
	service, err := NewDataAccessService(space, runtime, DefaultDataAccessLimits())
	if err != nil {
		t.Fatalf("NewDataAccessService: %v", err)
	}
	return service, space
}

func readValue(node NodeID) ReadValueID {
	return ReadValueID{NodeID: node, AttributeID: AttributeValue}
}

func readRequestFor(values ...ReadValueID) ReadRequest {
	return ReadRequest{
		Header:             RequestHeader{RequestHandle: 1, AdditionalHeader: NullExtensionObject()},
		TimestampsToReturn: TimestampsBoth,
		NodesToRead:        values,
	}
}

func TestReadWriteIdentifiersAndEnums(t *testing.T) {
	ids := map[uint32]uint32{
		ReadRequestEncodingID: 631, ReadResponseEncodingID: 634,
		WriteRequestEncodingID: 673, WriteResponseEncodingID: 676,
	}
	for got, want := range ids {
		if got != want {
			t.Fatalf("encoding id %d, want %d", got, want)
		}
	}
	timestamps := map[TimestampsToReturn]int32{
		TimestampsSource: 0, TimestampsServer: 1, TimestampsBoth: 2,
		TimestampsNeither: 3, TimestampsInvalid: 4,
	}
	for value, want := range timestamps {
		if int32(value) != want {
			t.Fatalf("TimestampsToReturn %d, want %d", int32(value), want)
		}
	}
}

// The Part 8 mapping decides the status: the DA quality becomes the UA status
// and the DA timestamp becomes the SourceTimestamp.
func TestReadMapsDAValueQualityAndTimestamp(t *testing.T) {
	sourceTime := time.Date(2026, time.August, 26, 1, 2, 3, 400, time.UTC)
	runtime := &stubRuntime{}
	service, space := testDataService(t, runtime)

	varTypeI4 := opcda.VTI4
	runtime.readResults = []opcda.ReadResult{{
		ItemID: "Test/Int32", VarType: &varTypeI4, HRESULT: opcda.SOK, HRESULTPresent: true,
		Value: &opcda.DAValue{
			ItemID: "Test/Int32", VarType: varTypeI4, Value: int32(4242),
			QualityRaw: QualityGood, Timestamp: sourceTime, TimestampPresent: true,
		},
	}}

	now := time.Date(2026, time.August, 26, 12, 0, 0, 0, time.UTC)
	node := ItemNodeID("Test/Int32")
	response, err := service.Read(context.Background(), readRequestFor(readValue(node)), now)
	if err != nil {
		t.Fatal(err)
	}
	// The DA core is asked for a device read, never a cache read.
	if runtime.readRequest.Source != opcda.DADataSourceDevice {
		t.Fatalf("source = %s, want device", runtime.readRequest.Source)
	}
	if len(runtime.readRequest.Items) != 1 || runtime.readRequest.Items[0] != "Test/Int32" {
		t.Fatalf("items = %v", runtime.readRequest.Items)
	}

	result := response.Results[0]
	if result.Status != StatusGood {
		t.Fatalf("status = %s", result.Status.Hex())
	}
	if result.Value.Type != BuiltInInt32 || result.Value.Value != int32(4242) {
		t.Fatalf("value = %+v", result.Value)
	}
	if !result.SourceTimestamp.Equal(sourceTime) {
		t.Fatalf("source timestamp = %s, want the DA timestamp", result.SourceTimestamp)
	}
	if !result.ServerTimestamp.Equal(now) {
		t.Fatalf("server timestamp = %s, want the adapter's time", result.ServerTimestamp)
	}
	_ = space
}

// An absent DA timestamp is preserved rather than filled in with the adapter's
// own clock.
func TestReadPreservesAbsentSourceTimestamp(t *testing.T) {
	runtime := &stubRuntime{}
	service, _ := testDataService(t, runtime)
	varTypeI4 := opcda.VTI4
	runtime.readResults = []opcda.ReadResult{{
		ItemID: "Test/Int32", VarType: &varTypeI4, HRESULT: opcda.SOK, HRESULTPresent: true,
		Value: &opcda.DAValue{
			ItemID: "Test/Int32", VarType: varTypeI4, Value: int32(1),
			QualityRaw: QualityGood, TimestampPresent: false,
		},
	}}
	now := time.Now().UTC()
	response, err := service.Read(context.Background(), readRequestFor(readValue(ItemNodeID("Test/Int32"))), now)
	if err != nil {
		t.Fatal(err)
	}
	if !response.Results[0].SourceTimestamp.IsZero() {
		t.Fatalf("an absent source timestamp was filled in: %s", response.Results[0].SourceTimestamp)
	}
	if response.Results[0].ServerTimestamp.IsZero() {
		t.Fatal("the server timestamp is missing")
	}
}

// Non-Good quality maps through Part 8 Table A.3 and a bad status carries no
// value, as Table 131 requires.
func TestReadMapsNonGoodQuality(t *testing.T) {
	cases := []struct {
		name     string
		quality  uint16
		want     StatusCode
		hasValue bool
	}{
		{"good", QualityGood, StatusGood, true},
		{"uncertain", QualityUncertain, StatusUncertain, true},
		{"last usable", QualityLastUsable, StatusUncertainLastUsableValue, true},
		{"bad", QualityBad, StatusBad, false},
		{"comm failure", QualityCommFailure, StatusBadNoCommunication, false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			runtime := &stubRuntime{}
			service, _ := testDataService(t, runtime)
			varTypeI4 := opcda.VTI4
			runtime.readResults = []opcda.ReadResult{{
				ItemID: "Test/Int32", VarType: &varTypeI4, HRESULT: opcda.SOK, HRESULTPresent: true,
				Value: &opcda.DAValue{
					ItemID: "Test/Int32", VarType: varTypeI4, Value: int32(7),
					QualityRaw: testCase.quality,
				},
			}}
			response, err := service.Read(context.Background(),
				readRequestFor(readValue(ItemNodeID("Test/Int32"))), time.Now().UTC())
			if err != nil {
				t.Fatal(err)
			}
			result := response.Results[0]
			if result.Status != testCase.want {
				t.Fatalf("status = %s, want %s", result.Status.Hex(), testCase.want.Hex())
			}
			if result.Value.IsNull() == testCase.hasValue {
				t.Fatalf("value presence = %t for status %s", !result.Value.IsNull(), result.Status.Hex())
			}
		})
	}
}

// A per-item DA HRESULT maps through Part 8 Table A.4.
func TestReadMapsPerItemHRESULT(t *testing.T) {
	runtime := &stubRuntime{}
	service, _ := testDataService(t, runtime)
	runtime.readResults = []opcda.ReadResult{{
		ItemID: "Test/Int32", HRESULT: OPCEUnknownItemID, HRESULTPresent: true,
		ErrorCode: "OPC_E_UNKNOWNITEMID",
	}}
	response, err := service.Read(context.Background(),
		readRequestFor(readValue(ItemNodeID("Test/Int32"))), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0].Status != StatusBadNodeIdUnknown {
		t.Fatalf("status = %s, want Bad_NodeIdUnknown", response.Results[0].Status.Hex())
	}
	if !response.Results[0].Value.IsNull() {
		t.Fatal("a failed read carried a value")
	}
}

// Scalar widths survive the mapping: the Go type the DA core produced decides
// the built-in type, so nothing is widened or narrowed.
func TestReadPreservesScalarWidths(t *testing.T) {
	cases := []struct {
		name  string
		value any
		want  BuiltInTypeID
	}{
		{"int8", int8(-5), BuiltInSByte},
		{"uint8", uint8(200), BuiltInByte},
		{"int16", int16(-300), BuiltInInt16},
		{"uint16", uint16(60000), BuiltInUInt16},
		{"int32", int32(-70000), BuiltInInt32},
		{"uint32", uint32(4000000000), BuiltInUInt32},
		{"int64", int64(-5000000000), BuiltInInt64},
		{"uint64", uint64(18000000000000000000), BuiltInUInt64},
		{"float32", float32(1.5), BuiltInFloat},
		{"float64", float64(2.25), BuiltInDouble},
		{"bool", true, BuiltInBoolean},
		{"string", "text", BuiltInString},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			runtime := &stubRuntime{}
			service, _ := testDataService(t, runtime)
			varTypeI4 := opcda.VTI4
			runtime.readResults = []opcda.ReadResult{{
				ItemID: "Test/Int32", VarType: &varTypeI4, HRESULT: opcda.SOK, HRESULTPresent: true,
				Value: &opcda.DAValue{ItemID: "Test/Int32", Value: testCase.value, QualityRaw: QualityGood},
			}}
			response, err := service.Read(context.Background(),
				readRequestFor(readValue(ItemNodeID("Test/Int32"))), time.Now().UTC())
			if err != nil {
				t.Fatal(err)
			}
			result := response.Results[0]
			if result.Value.Type != testCase.want {
				t.Fatalf("built-in type = %d, want %d", result.Value.Type, testCase.want)
			}
			if result.Value.Value != testCase.value {
				t.Fatalf("value = %v, want %v", result.Value.Value, testCase.value)
			}
		})
	}
}

// The results match nodesToRead in size and order, so a node that cannot be
// read occupies its slot rather than shortening the list.
func TestReadResultsKeepRequestOrder(t *testing.T) {
	runtime := &stubRuntime{}
	service, _ := testDataService(t, runtime)
	varTypeI4 := opcda.VTI4
	runtime.readResults = []opcda.ReadResult{{
		ItemID: "Test/Int32", VarType: &varTypeI4, HRESULT: opcda.SOK, HRESULTPresent: true,
		Value: &opcda.DAValue{ItemID: "Test/Int32", Value: int32(1), QualityRaw: QualityGood},
	}}

	response, err := service.Read(context.Background(), readRequestFor(
		readValue(StringNodeID(AdapterNamespaceIndex, "not-an-item")),
		readValue(ItemNodeID("Test/Int32")),
		readValue(ItemNodeID("Test/Closed")),
	), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Results) != 3 {
		t.Fatalf("results = %d, want 3", len(response.Results))
	}
	if response.Results[0].Status != StatusBadNodeIdUnknown {
		t.Fatalf("unknown node = %s", response.Results[0].Status.Hex())
	}
	if response.Results[1].Status != StatusGood {
		t.Fatalf("readable node = %s", response.Results[1].Status.Hex())
	}
	// A right the source actually reported is enforced without asking it again.
	if response.Results[2].Status != StatusBadNotReadable {
		t.Fatalf("unreadable node = %s, want Bad_NotReadable", response.Results[2].Status.Hex())
	}
	// Only the readable node reached the source.
	if len(runtime.readRequest.Items) != 1 {
		t.Fatalf("the source was asked for %d items", len(runtime.readRequest.Items))
	}
}

// An item whose rights the source never reported is read anyway: the adapter
// imposes no restriction it cannot verify, and the source answers
// OPC_E_BADRIGHTS if it does not permit the read.
func TestReadAsksTheSourceWhenRightsAreUnknown(t *testing.T) {
	runtime := &stubRuntime{}
	service, _ := testDataService(t, runtime)
	varTypeI4 := opcda.VTI4
	runtime.readResults = []opcda.ReadResult{{
		ItemID: "Test/Unknown", VarType: &varTypeI4, HRESULT: opcda.SOK, HRESULTPresent: true,
		Value: &opcda.DAValue{ItemID: "Test/Unknown", Value: int32(5), QualityRaw: QualityGood},
	}}
	response, err := service.Read(context.Background(),
		readRequestFor(readValue(ItemNodeID("Test/Unknown"))), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0].Status != StatusGood {
		t.Fatalf("status = %s, want the source's answer", response.Results[0].Status.Hex())
	}
	if len(runtime.readRequest.Items) != 1 {
		t.Fatal("the read was refused locally instead of reaching the source")
	}

	// When the source does refuse, its HRESULT decides.
	runtime.readResults = []opcda.ReadResult{{
		ItemID: "Test/Unknown", HRESULT: OPCEBadRights, HRESULTPresent: true,
	}}
	response, err = service.Read(context.Background(),
		readRequestFor(readValue(ItemNodeID("Test/Unknown"))), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0].Status != StatusBadNotReadable {
		t.Fatalf("status = %s, want the source's refusal", response.Results[0].Status.Hex())
	}
}

// The same rule applies to Write.
func TestWriteAsksTheSourceWhenRightsAreUnknown(t *testing.T) {
	runtime := &stubRuntime{}
	service, _ := testDataService(t, runtime)
	runtime.writeResults = []opcda.WriteResult{{
		ItemID: "Test/Unknown", HRESULT: opcda.SOK, HRESULTPresent: true,
	}}
	response, err := service.Write(context.Background(), WriteRequest{
		Header: RequestHeader{AdditionalHeader: NullExtensionObject()},
		NodesToWrite: []WriteValue{{
			NodeID: ItemNodeID("Test/Unknown"), AttributeID: AttributeValue,
			Value: DataValue{Value: Variant{Type: BuiltInInt32, Value: int32(1)}},
		}},
	}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0] != StatusGood {
		t.Fatalf("status = %s", response.Results[0].Hex())
	}
	if len(runtime.writeItems) != 1 {
		t.Fatal("the write was refused locally instead of reaching the source")
	}
}

func TestReadNonValueAttributes(t *testing.T) {
	runtime := &stubRuntime{}
	service, _ := testDataService(t, runtime)
	node := ItemNodeID("Test/Int32")

	cases := []struct {
		attribute uint32
		check     func(*testing.T, DataValue)
	}{
		{AttributeNodeClass, func(t *testing.T, value DataValue) {
			if value.Value.Value != int32(NodeClassVariable) {
				t.Fatalf("node class = %v", value.Value.Value)
			}
		}},
		{AttributeBrowseName, func(t *testing.T, value DataValue) {
			name, ok := value.Value.Value.(QualifiedName)
			if !ok || name.Name != "Int32" {
				t.Fatalf("browse name = %v", value.Value.Value)
			}
		}},
		{AttributeDataType, func(t *testing.T, value DataValue) {
			id, ok := value.Value.Value.(NodeID)
			if !ok || id.Numeric != NodeIDInt32 {
				t.Fatalf("data type = %v", value.Value.Value)
			}
		}},
		{AttributeValueRank, func(t *testing.T, value DataValue) {
			if value.Value.Value != ValueRankScalar {
				t.Fatalf("value rank = %v", value.Value.Value)
			}
		}},
		{AttributeAccessLevel, func(t *testing.T, value DataValue) {
			level, ok := value.Value.Value.(byte)
			if !ok || level&AccessLevelCurrentRead == 0 {
				t.Fatalf("access level = %v", value.Value.Value)
			}
		}},
	}
	for _, testCase := range cases {
		response, err := service.Read(context.Background(),
			readRequestFor(ReadValueID{NodeID: node, AttributeID: testCase.attribute}), time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		if response.Results[0].Status != StatusGood {
			t.Fatalf("attribute %d = %s", testCase.attribute, response.Results[0].Status.Hex())
		}
		testCase.check(t, response.Results[0])
	}
	// A non-Value attribute never reaches the source.
	if len(runtime.readRequest.Items) != 0 {
		t.Fatal("an attribute read reached the DA source")
	}

	// An attribute this adapter does not expose is refused.
	response, err := service.Read(context.Background(),
		readRequestFor(ReadValueID{NodeID: node, AttributeID: 9999}), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0].Status != StatusBadAttributeIDInvalid {
		t.Fatalf("unknown attribute = %s", response.Results[0].Status.Hex())
	}
	// A variable-only attribute on a folder is refused too.
	response, err = service.Read(context.Background(), readRequestFor(
		ReadValueID{NodeID: BranchNodeID([]string{"Folder"}, nil), AttributeID: AttributeDataType},
	), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0].Status != StatusBadAttributeIDInvalid {
		t.Fatalf("folder data type = %s", response.Results[0].Status.Hex())
	}
}

// Read returns whole DA values and rejects index ranges.
func TestReadRefusesAnIndexRange(t *testing.T) {
	runtime := &stubRuntime{}
	service, _ := testDataService(t, runtime)
	response, err := service.Read(context.Background(), readRequestFor(
		ReadValueID{NodeID: ItemNodeID("Test/Int32"), AttributeID: AttributeValue, IndexRange: "0:1"},
	), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0].Status != StatusBadIndexRangeInvalid {
		t.Fatalf("status = %s", response.Results[0].Status.Hex())
	}
}

// A method-level source failure gives every requested node the same status
// rather than pretending some succeeded.
func TestReadMapsSourceFailure(t *testing.T) {
	runtime := &stubRuntime{
		readErr: opcda.NewAdapterError(opcda.CodeRuntimeUnavailable, "not connected"),
	}
	service, _ := testDataService(t, runtime)
	response, err := service.Read(context.Background(), readRequestFor(
		readValue(ItemNodeID("Test/Int32")),
		readValue(ItemNodeID("Test/Float")),
	), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	for index, result := range response.Results {
		if result.Status != StatusBadNotConnected {
			t.Fatalf("result %d = %s, want Bad_NotConnected", index, result.Status.Hex())
		}
	}
}

func TestReadRefusesInvalidRequests(t *testing.T) {
	runtime := &stubRuntime{}
	service, _ := testDataService(t, runtime)
	node := readValue(ItemNodeID("Test/Int32"))

	if _, err := service.Read(context.Background(), readRequestFor(), time.Now().UTC()); err == nil {
		t.Fatal("an empty read was accepted")
	} else if got := codecStatus(t, err); got != StatusBadNothingToDo {
		t.Fatalf("status = %s", got.Hex())
	}

	// Table 47: negative values are invalid for maxAge.
	request := readRequestFor(node)
	request.MaxAge = -1
	if _, err := service.Read(context.Background(), request, time.Now().UTC()); err == nil {
		t.Fatal("a negative maxAge was accepted")
	}

	request = readRequestFor(node)
	request.TimestampsToReturn = TimestampsInvalid
	if _, err := service.Read(context.Background(), request, time.Now().UTC()); err == nil {
		t.Fatal("an invalid timestampsToReturn was accepted")
	}

	limits := DefaultDataAccessLimits()
	limits.MaxNodesPerRead = 1
	bounded, err := NewDataAccessService(testAddressSpace(t), runtime, limits)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bounded.Read(context.Background(), readRequestFor(node, node), time.Now().UTC()); err == nil {
		t.Fatal("an oversized read was accepted")
	} else if got := codecStatus(t, err); got != StatusBadTooManyOperations {
		t.Fatalf("status = %s", got.Hex())
	}
}

// The node's canonical DataType decides the VARTYPE and the Variant must
// already carry exactly that type: nothing is widened, narrowed, or converted.
func TestWriteIsStrictlyTyped(t *testing.T) {
	runtime := &stubRuntime{}
	service, _ := testDataService(t, runtime)
	runtime.writeResults = []opcda.WriteResult{{ItemID: "Test/Int32", HRESULT: opcda.SOK, HRESULTPresent: true}}

	request := WriteRequest{
		Header: RequestHeader{RequestHandle: 1, AdditionalHeader: NullExtensionObject()},
		NodesToWrite: []WriteValue{{
			NodeID: ItemNodeID("Test/Int32"), AttributeID: AttributeValue,
			Value: DataValue{Value: Variant{Type: BuiltInInt32, Value: int32(99)}},
		}},
	}
	response, err := service.Write(context.Background(), request, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0] != StatusGood {
		t.Fatalf("status = %s", response.Results[0].Hex())
	}
	if len(runtime.writeItems) != 1 {
		t.Fatalf("write items = %d", len(runtime.writeItems))
	}
	item := runtime.writeItems[0]
	if item.ItemID != "Test/Int32" || item.VarType != opcda.VTI4 || item.Value != int32(99) {
		t.Fatalf("write item = %+v", item)
	}

	// A Double for an Int32 node is a type mismatch, not a conversion.
	request.NodesToWrite[0].Value.Value = Variant{Type: BuiltInDouble, Value: float64(99)}
	response, err = service.Write(context.Background(), request, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0] != StatusBadTypeMismatch {
		t.Fatalf("status = %s, want Bad_TypeMismatch", response.Results[0].Hex())
	}
	// A narrower type is refused too, rather than widened.
	request.NodesToWrite[0].Value.Value = Variant{Type: BuiltInInt16, Value: int16(99)}
	response, err = service.Write(context.Background(), request, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0] != StatusBadTypeMismatch {
		t.Fatalf("narrower type = %s", response.Results[0].Hex())
	}
}

func TestUAWritePreservesCanonicalAliasAfterRead(t *testing.T) {
	const id opcda.DAItemID = "Test/CanonicalType"
	for _, fixture := range []struct {
		sourceType opcda.DAVarType
		wireType   BuiltInTypeID
		value      any
	}{
		{opcda.VTInt, BuiltInInt32, int32(-42)},
		{opcda.VTUInt, BuiltInUInt32, uint32(42)},
		{opcda.VTError, BuiltInInt32, int32(-23)},
	} {
		t.Run(fixture.sourceType.String(), func(t *testing.T) {
			runtime := &stubRuntime{
				readResults: []opcda.ReadResult{{
					ItemID: id, VarType: &fixture.sourceType, CanonicalType: &fixture.sourceType,
					Value: &opcda.DAValue{
						ItemID: id, VarType: fixture.sourceType, Value: fixture.value, QualityRaw: QualityGood,
					},
					HRESULT: opcda.SOK, HRESULTPresent: true,
				}},
				writeResults: []opcda.WriteResult{{ItemID: id, HRESULT: opcda.SOK, HRESULTPresent: true}},
			}
			service, space := testDataService(t, runtime)
			node := ItemNodeID(id)
			now := time.Now().UTC()
			response, err := service.Read(context.Background(), readRequestFor(readValue(node)), now)
			if err != nil {
				t.Fatal(err)
			}
			row := response.Results[0]
			if row.Status != StatusGood || row.Value.Type != fixture.wireType || row.Value.Value != fixture.value {
				t.Fatal("Read did not expose the source value in its expected UA scalar type")
			}

			// DA Browse omits the canonical type that the Read learned.
			if err := space.PopulateBranch(nil, []opcda.BrowseEntry{{
				Kind: opcda.BrowseEntryItem, Name: "CanonicalType", ItemID: itemID(string(id)),
			}}); err != nil {
				t.Fatal(err)
			}

			write := WriteRequest{NodesToWrite: []WriteValue{{
				NodeID: node, AttributeID: AttributeValue, Value: DataValue{Value: row.Value},
			}}}
			result, err := service.Write(context.Background(), write, now)
			if err != nil {
				t.Fatal(err)
			}
			if result.Results[0] != StatusGood || len(runtime.writeItems) != 1 {
				t.Fatal("the corresponding UA scalar Write did not reach the DA runtime")
			}
			item := runtime.writeItems[0]
			if item.ItemID != id || item.VarType != fixture.sourceType || item.Value != fixture.value {
				t.Fatalf("typed Write used %s, want source VARTYPE %s", item.VarType, fixture.sourceType)
			}

			updatedType := fixture.sourceType.DecodesAs()
			runtime.readResults[0].CanonicalType = &updatedType
			runtime.readResults[0].VarType = &updatedType
			runtime.readResults[0].Value.VarType = updatedType
			if _, err := service.Read(context.Background(), readRequestFor(readValue(node)), now); err != nil {
				t.Fatal(err)
			}
			result, err = service.Write(context.Background(), write, now)
			if err != nil {
				t.Fatal(err)
			}
			if result.Results[0] != StatusGood || runtime.writeCalls != 2 || runtime.writeItems[0].VarType != updatedType {
				t.Fatalf("Write did not use the refreshed canonical VARTYPE %s", updatedType)
			}
		})
	}
}

// Table 53: a server returns Bad_WriteNotSupported if it cannot write
// timestamps or an indexRange. The DA core writes values only.
func TestWriteRefusesTimestampsStatusAndIndexRange(t *testing.T) {
	runtime := &stubRuntime{}
	service, _ := testDataService(t, runtime)
	base := WriteValue{
		NodeID: ItemNodeID("Test/Int32"), AttributeID: AttributeValue,
		Value: DataValue{Value: Variant{Type: BuiltInInt32, Value: int32(1)}},
	}
	cases := map[string]func(*WriteValue){
		"source timestamp": func(v *WriteValue) { v.Value.SourceTimestamp = time.Now().UTC() },
		"server timestamp": func(v *WriteValue) { v.Value.ServerTimestamp = time.Now().UTC() },
		"status code":      func(v *WriteValue) { v.Value.Status = StatusUncertain },
		"index range":      func(v *WriteValue) { v.IndexRange = "0" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			value := base
			mutate(&value)
			response, err := service.Write(context.Background(), WriteRequest{
				Header:       RequestHeader{AdditionalHeader: NullExtensionObject()},
				NodesToWrite: []WriteValue{value},
			}, time.Now().UTC())
			if err != nil {
				t.Fatal(err)
			}
			if response.Results[0] != StatusBadWriteNotSupported {
				t.Fatalf("status = %s, want Bad_WriteNotSupported", response.Results[0].Hex())
			}
			if len(runtime.writeItems) != 0 {
				t.Fatal("a refused write reached the source")
			}
		})
	}
}

func TestWriteRefusesUnwritableTargets(t *testing.T) {
	runtime := &stubRuntime{}
	service, _ := testDataService(t, runtime)
	cases := []struct {
		name  string
		value WriteValue
		want  StatusCode
	}{
		{"read-only item", WriteValue{
			NodeID: ItemNodeID("Test/String"), AttributeID: AttributeValue,
			Value: DataValue{Value: Variant{Type: BuiltInString, Value: "x"}},
		}, StatusBadNotWritable},
		// A node identifier that names no DA item at all is unknown; one that
		// names an item reaches the source instead, which is the authority on
		// whether that item exists.
		{"a node identifier that is not an item", WriteValue{
			NodeID: StringNodeID(AdapterNamespaceIndex, "not-an-item"), AttributeID: AttributeValue,
			Value: DataValue{Value: Variant{Type: BuiltInInt32, Value: int32(1)}},
		}, StatusBadNodeIdUnknown},
		{"a folder", WriteValue{
			NodeID: BranchNodeID([]string{"Folder"}, nil), AttributeID: AttributeValue,
			Value: DataValue{Value: Variant{Type: BuiltInInt32, Value: int32(1)}},
		}, StatusBadAttributeIDInvalid},
		{"a non-Value attribute", WriteValue{
			NodeID: ItemNodeID("Test/Int32"), AttributeID: AttributeBrowseName,
			Value: DataValue{Value: Variant{Type: BuiltInInt32, Value: int32(1)}},
		}, StatusBadNotWritable},
		{"a null value", WriteValue{
			NodeID: ItemNodeID("Test/Int32"), AttributeID: AttributeValue,
			Value: DataValue{Value: NullVariant()},
		}, StatusBadTypeMismatch},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			response, err := service.Write(context.Background(), WriteRequest{
				Header:       RequestHeader{AdditionalHeader: NullExtensionObject()},
				NodesToWrite: []WriteValue{testCase.value},
			}, time.Now().UTC())
			if err != nil {
				t.Fatal(err)
			}
			if response.Results[0] != testCase.want {
				t.Fatalf("status = %s, want %s", response.Results[0].Hex(), testCase.want.Hex())
			}
		})
	}
}

// A per-item DA write HRESULT maps through Part 8 Table A.5.
func TestWriteMapsPerItemHRESULT(t *testing.T) {
	runtime := &stubRuntime{}
	service, _ := testDataService(t, runtime)
	runtime.writeResults = []opcda.WriteResult{{
		ItemID: "Test/Int32", HRESULT: OPCEBadRights, HRESULTPresent: true,
	}}
	response, err := service.Write(context.Background(), WriteRequest{
		Header: RequestHeader{AdditionalHeader: NullExtensionObject()},
		NodesToWrite: []WriteValue{{
			NodeID: ItemNodeID("Test/Int32"), AttributeID: AttributeValue,
			Value: DataValue{Value: Variant{Type: BuiltInInt32, Value: int32(1)}},
		}},
	}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0] != StatusBadNotWritable {
		t.Fatalf("status = %s, want Bad_NotWritable", response.Results[0].Hex())
	}
}

// Write disabled in the DA core surfaces as Bad_NotWritable rather than a
// generic failure.
func TestWriteMapsDisabledWrite(t *testing.T) {
	runtime := &stubRuntime{
		writeErr: opcda.NewAdapterError(opcda.CodeWriteDisabled, "write is disabled"),
	}
	service, _ := testDataService(t, runtime)
	response, err := service.Write(context.Background(), WriteRequest{
		Header: RequestHeader{AdditionalHeader: NullExtensionObject()},
		NodesToWrite: []WriteValue{{
			NodeID: ItemNodeID("Test/Int32"), AttributeID: AttributeValue,
			Value: DataValue{Value: Variant{Type: BuiltInInt32, Value: int32(1)}},
		}},
	}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0] != StatusBadNotWritable {
		t.Fatalf("status = %s", response.Results[0].Hex())
	}
}

func TestReadWriteRoundTrip(t *testing.T) {
	limits := DefaultBinaryLimits()
	encoder := newTestEncoder(t, limits)
	encoder.WriteReadRequest(readRequestFor(readValue(ItemNodeID("Test/Float"))))
	encoded, err := encoder.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	decoder := newTestDecoder(t, encoded, limits)
	identifier, err := decoder.ReadServiceTypeID()
	if err != nil || identifier != ReadRequestEncodingID {
		t.Fatalf("TypeId = %d, %v", identifier, err)
	}
	request, err := decoder.ReadReadRequest()
	if err != nil {
		t.Fatal(err)
	}
	if request.TimestampsToReturn != TimestampsBoth || len(request.NodesToRead) != 1 {
		t.Fatalf("request = %+v", request)
	}
	// The exact DA ItemID survives inside the NodeId.
	if request.NodesToRead[0].NodeID.StringID != "item:Test/Float" {
		t.Fatalf("node id = %q", request.NodesToRead[0].NodeID.StringID)
	}

	encoder = newTestEncoder(t, limits)
	encoder.WriteWriteRequest(WriteRequest{
		Header: RequestHeader{AdditionalHeader: NullExtensionObject()},
		NodesToWrite: []WriteValue{{
			NodeID: ItemNodeID("Test/Float"), AttributeID: AttributeValue,
			Value: DataValue{Value: Variant{Type: BuiltInFloat, Value: float32(1.5)}},
		}},
	})
	encoded, err = encoder.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	decoder = newTestDecoder(t, encoded, limits)
	if _, err := decoder.ReadServiceTypeID(); err != nil {
		t.Fatal(err)
	}
	write, err := decoder.ReadWriteRequest()
	if err != nil {
		t.Fatal(err)
	}
	if write.NodesToWrite[0].Value.Value.Value != float32(1.5) {
		t.Fatalf("value = %v", write.NodesToWrite[0].Value.Value.Value)
	}
}

func TestDataAccessLimitsValidation(t *testing.T) {
	if err := DefaultDataAccessLimits().ValidateForConfiguration(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*DataAccessLimits){
		"zero reads":   func(l *DataAccessLimits) { l.MaxNodesPerRead = 0 },
		"zero writes":  func(l *DataAccessLimits) { l.MaxNodesPerWrite = 0 },
		"zero timeout": func(l *DataAccessLimits) { l.RequestTimeout = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			limits := DefaultDataAccessLimits()
			mutate(&limits)
			if err := limits.ValidateForConfiguration(); err == nil {
				t.Fatal("invalid limits were accepted")
			}
		})
	}
	// A service needs both an address space and a runtime.
	if _, err := NewDataAccessService(nil, &stubRuntime{}, DefaultDataAccessLimits()); err == nil {
		t.Fatal("a service was built with no address space")
	}
	if _, err := NewDataAccessService(testAddressSpace(t), nil, DefaultDataAccessLimits()); err == nil {
		t.Fatal("a service was built with no runtime")
	}
}

// OPC DA reports an item's canonical type and access rights in the AddItems
// result, which Browse never produces, so a browsed node starts knowing
// neither. A Read is the source telling us, and the node records it.
func TestReadTeachesTheAddressSpace(t *testing.T) {
	runtime := &stubRuntime{}
	space := testAddressSpace(t)
	// A browsed item, exactly as DA Browse delivers one: a name and an ItemID
	// and nothing else.
	if err := space.PopulateBranch(nil, []opcda.BrowseEntry{
		{Kind: opcda.BrowseEntryItem, Name: "Float", ItemID: itemID("Test/Float")},
	}); err != nil {
		t.Fatal(err)
	}
	service, err := NewDataAccessService(space, runtime, DefaultDataAccessLimits())
	if err != nil {
		t.Fatal(err)
	}

	node, _ := space.Node(ItemNodeID("Test/Float"))
	if node.DataTypeKnown || node.AccessRightsKnown {
		t.Fatal("a browsed item claimed to know its type or rights")
	}
	if node.DataType.Numeric != NodeIDBaseDataType {
		t.Fatalf("an unknown type reported %s rather than the abstract base type", node.DataType)
	}

	canonical := opcda.VTR4
	actual := opcda.VTR4
	runtime.readResults = []opcda.ReadResult{{
		ItemID: "Test/Float", VarType: &actual, CanonicalType: &canonical,
		AccessRights:   &opcda.DAAccessRights{Raw: 3, Read: true, Write: true},
		HRESULT:        opcda.SOK,
		HRESULTPresent: true,
		Value: &opcda.DAValue{
			ItemID: "Test/Float", VarType: actual, Value: float32(1.5), QualityRaw: QualityGood,
		},
	}}
	if _, err := service.Read(context.Background(),
		readRequestFor(readValue(ItemNodeID("Test/Float"))), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	node, _ = space.Node(ItemNodeID("Test/Float"))
	if !node.DataTypeKnown || node.DataType.Numeric != NodeIDFloat {
		t.Fatalf("the node did not learn its type: known=%t type=%s", node.DataTypeKnown, node.DataType)
	}
	if !node.AccessRightsKnown || node.AccessLevel&AccessLevelCurrentWrite == 0 {
		t.Fatalf("the node did not learn its rights: known=%t level=%d",
			node.AccessRightsKnown, node.AccessLevel)
	}
}

func TestAccessRightsSurviveBrowseAndRefreshAfterReconnect(t *testing.T) {
	item := opcda.DAItemID("Fixture/Rights")
	readOnly := opcda.DAAccessRights{Raw: 1, Read: true}
	writeOnly := opcda.DAAccessRights{Raw: 2, Write: true}
	canonical := opcda.VTI4
	goodRead := opcda.ReadResult{
		ItemID: item, HRESULT: opcda.SOK, HRESULTPresent: true,
		CanonicalType: &canonical, AccessRights: &readOnly,
		Value: &opcda.DAValue{ItemID: item, VarType: canonical, Value: int32(1), QualityRaw: QualityGood},
	}
	runtime := &stubRuntime{
		connectionGeneration: 1,
		readResults:          []opcda.ReadResult{goodRead},
		writeResults:         []opcda.WriteResult{{ItemID: item, HRESULT: opcda.SOK, HRESULTPresent: true}},
	}
	service, space := testDataService(t, runtime)
	entries := []opcda.BrowseEntry{{Kind: opcda.BrowseEntryItem, Name: "Rights", ItemID: &item}}
	ctx := context.Background()
	now := time.Now().UTC()
	node := ItemNodeID(item)
	read := func(want StatusCode) {
		t.Helper()
		result, err := service.Read(ctx, readRequestFor(readValue(node)), now)
		if err != nil || len(result.Results) != 1 {
			t.Fatalf("generation %d: Read returned %d results, error %v",
				runtime.connectionGeneration, len(result.Results), err)
		}
		if got := result.Results[0].Status; got != want {
			t.Fatalf("generation %d: Read status %s, want %s",
				runtime.connectionGeneration, got.Hex(), want.Hex())
		}
	}
	assertAccess := func(want byte) {
		t.Helper()
		result, err := service.Read(ctx, readRequestFor(
			ReadValueID{NodeID: node, AttributeID: AttributeAccessLevel},
			ReadValueID{NodeID: node, AttributeID: AttributeUserAccessLevel},
		), now)
		if err != nil || len(result.Results) != 2 {
			t.Fatalf("reading access attributes: %v", err)
		}
		for _, attribute := range result.Results {
			if attribute.Status != StatusGood || attribute.Value.Value != want {
				t.Fatalf("generation %d: access flags %v, want %d",
					runtime.connectionGeneration, attribute.Value.Value, want)
			}
		}
	}
	write := func(want StatusCode, calls int) {
		t.Helper()
		result, err := service.Write(ctx, WriteRequest{NodesToWrite: []WriteValue{{
			NodeID: node, AttributeID: AttributeValue,
			Value: DataValue{Value: Variant{Type: BuiltInInt32, Value: int32(2)}},
		}}}, now)
		if err != nil || len(result.Results) != 1 || result.Results[0] != want || runtime.writeCalls != calls {
			t.Fatalf("generation %d: Write results %v, want %s, source calls %d, want %d, error %v",
				runtime.connectionGeneration, result.Results, want.Hex(), runtime.writeCalls, calls, err)
		}
	}
	if _, _, err := space.populateBranch(nil, nil, entries, 1_000, runtime.connectionGeneration); err != nil {
		t.Fatal(err)
	}
	read(StatusGood)
	if _, _, err := space.populateBranch(nil, nil, entries, 1_000, runtime.connectionGeneration); err != nil {
		t.Fatal(err)
	}
	assertAccess(AccessLevelCurrentRead)
	write(StatusBadNotWritable, 0)

	runtime.connectionGeneration++
	runtime.readResults = []opcda.ReadResult{{
		ItemID: item, HRESULT: OPCEBadRights, HRESULTPresent: true, AccessRights: &writeOnly,
	}}
	write(StatusGood, 1)
	read(StatusBadNotReadable)
	assertAccess(AccessLevelCurrentWrite)

	runtime.connectionGeneration++
	runtime.readResults = []opcda.ReadResult{goodRead}
	read(StatusGood)
	space.LearnFromRead(node, opcda.ReadResult{AccessRights: &writeOnly}, runtime.connectionGeneration-1)
	assertAccess(AccessLevelCurrentRead)
}

// A browsed item whose canonical type is unknown is still writable: the client's
// Variant decides the VARTYPE and the source is the authority.
func TestWriteAsksTheSourceWhenTheTypeIsUnknown(t *testing.T) {
	runtime := &stubRuntime{}
	space := testAddressSpace(t)
	if err := space.PopulateBranch(nil, []opcda.BrowseEntry{
		{Kind: opcda.BrowseEntryItem, Name: "Float", ItemID: itemID("Test/Float")},
	}); err != nil {
		t.Fatal(err)
	}
	service, err := NewDataAccessService(space, runtime, DefaultDataAccessLimits())
	if err != nil {
		t.Fatal(err)
	}
	runtime.writeResults = []opcda.WriteResult{{
		ItemID: "Test/Float", HRESULT: opcda.SOK, HRESULTPresent: true,
	}}

	response, err := service.Write(context.Background(), WriteRequest{
		Header: RequestHeader{AdditionalHeader: NullExtensionObject()},
		NodesToWrite: []WriteValue{{
			NodeID: ItemNodeID("Test/Float"), AttributeID: AttributeValue,
			Value: DataValue{Value: Variant{Type: BuiltInFloat, Value: float32(2.5)}},
		}},
	}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0] != StatusGood {
		t.Fatalf("status = %s", response.Results[0].Hex())
	}
	if len(runtime.writeItems) != 1 {
		t.Fatal("the write was refused locally instead of reaching the source")
	}
	// The client's Variant width decides the VARTYPE; nothing is widened.
	if runtime.writeItems[0].VarType != opcda.VTR4 {
		t.Fatalf("VARTYPE = %s, want VT_R4", runtime.writeItems[0].VarType)
	}

	// Once the type is known it is enforced locally again.
	canonical := opcda.VTR4
	space.LearnFromRead(ItemNodeID("Test/Float"), opcda.ReadResult{CanonicalType: &canonical}, 0)
	response, err = service.Write(context.Background(), WriteRequest{
		Header: RequestHeader{AdditionalHeader: NullExtensionObject()},
		NodesToWrite: []WriteValue{{
			NodeID: ItemNodeID("Test/Float"), AttributeID: AttributeValue,
			Value: DataValue{Value: Variant{Type: BuiltInDouble, Value: float64(2.5)}},
		}},
	}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0] != StatusBadTypeMismatch {
		t.Fatalf("a known type did not reject the wrong width: %s", response.Results[0].Hex())
	}
}

// The DA 2.05a Browse interface is optional. A client of a source that does not
// implement it knows its ItemIDs from elsewhere, and a node identifier carries
// the ItemID verbatim, so the item can be read without any browsing.
func TestReadAnItemThatWasNeverBrowsed(t *testing.T) {
	runtime := &stubRuntime{}
	space := testAddressSpace(t)
	service, err := NewDataAccessService(space, runtime, DefaultDataAccessLimits())
	if err != nil {
		t.Fatal(err)
	}
	actual := opcda.VTI4
	runtime.readResults = []opcda.ReadResult{{
		ItemID: "Vendor/Tag", VarType: &actual, HRESULT: opcda.SOK, HRESULTPresent: true,
		Value: &opcda.DAValue{ItemID: "Vendor/Tag", Value: int32(9), QualityRaw: QualityGood},
	}}

	response, err := service.Read(context.Background(),
		readRequestFor(readValue(ItemNodeID("Vendor/Tag"))), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0].Status != StatusGood {
		t.Fatalf("status = %s", response.Results[0].Status.Hex())
	}
	// The exact ItemID reached the source unchanged.
	if len(runtime.readRequest.Items) != 1 || runtime.readRequest.Items[0] != "Vendor/Tag" {
		t.Fatalf("source items = %v", runtime.readRequest.Items)
	}

	// The source stays the authority on whether the item exists: its
	// OPC_E_UNKNOWNITEMID maps to exactly the Bad_NodeIdUnknown a client
	// expects for a node that is not there.
	runtime.readResults = []opcda.ReadResult{{
		ItemID: "Vendor/Absent", HRESULT: OPCEUnknownItemID, HRESULTPresent: true,
	}}
	response, err = service.Read(context.Background(),
		readRequestFor(readValue(ItemNodeID("Vendor/Absent"))), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0].Status != StatusBadNodeIdUnknown {
		t.Fatalf("status = %s, want the source's answer", response.Results[0].Status.Hex())
	}
}

// Addressing items directly must not let a client grow the address space
// without limit.
func TestDirectlyAddressedItemsAreBounded(t *testing.T) {
	const first opcda.DAItemID = "Vendor/First"
	canonical := opcda.VTI4
	runtime := &stubRuntime{readResults: []opcda.ReadResult{{
		ItemID: first, HRESULTPresent: true, CanonicalType: &canonical,
		Value: &opcda.DAValue{ItemID: first, VarType: canonical, Value: int32(1), QualityRaw: QualityGood},
	}}}
	space := testAddressSpace(t)
	limits := DefaultDataAccessLimits()
	// One directly addressed item fits; the next must not. The budget counts
	// what the source contributed, so the server's own standard nodes leave it
	// untouched.
	limits.MaxNodes = 1
	service, err := NewDataAccessService(space, runtime, limits)
	if err != nil {
		t.Fatal(err)
	}
	response, err := service.Read(context.Background(),
		readRequestFor(readValue(ItemNodeID(first))), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0].Status != StatusGood {
		t.Fatalf("the first directly addressed item returned %s, want Good", response.Results[0].Status.Hex())
	}
	if len(runtime.readRequest.Items) != 1 {
		t.Fatalf("the source saw %d items, want the first one", len(runtime.readRequest.Items))
	}

	runtime.readRequest = opcda.ReadRequest{}
	response, err = service.Read(context.Background(),
		readRequestFor(readValue(ItemNodeID("Vendor/Second"))), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if response.Results[0].Status != StatusBadNodeIdUnknown {
		t.Fatalf("status = %s", response.Results[0].Status.Hex())
	}
	if len(runtime.readRequest.Items) != 0 {
		t.Fatal("a node beyond the budget still reached the source")
	}
}

// A source that does not implement Browse is reporting a capability, not
// failing, so it is not an internal error.
func TestOptionalCapabilitiesMapToServiceUnsupported(t *testing.T) {
	cases := map[opcda.ErrorCode]StatusCode{
		opcda.CodeBrowseUnsupported:    StatusBadServiceUnsupported,
		opcda.CodeSubscribeUnsupported: StatusBadServiceUnsupported,
	}
	for code, want := range cases {
		got := statusForRuntimeError(opcda.NewAdapterError(code, "optional interface"))
		if got != want {
			t.Fatalf("%s mapped to %s, want %s", code, got.Hex(), want.Hex())
		}
	}
}

// The write type check must accept what the DA core accepts. The core reads and
// writes VT_INT and VT_ERROR through VT_I4's int32 and VT_UINT through
// VT_UI4's uint32 — validateWriteValue groups them exactly that way — so a
// client writing an Int32 to a VT_INT item is writing something the source will
// take. Deriving the check from Table A.2 alone, which has no row for those
// VARTYPEs, refused the write as a type mismatch the core would never have
// raised.
func TestTheWriteTypeCheckAcceptsWhatTheCoreAccepts(t *testing.T) {
	for _, testCase := range []struct {
		varType opcda.DAVarType
		variant Variant
	}{
		{opcda.VTInt, Variant{Type: BuiltInInt32, Value: int32(5)}},
		{opcda.VTError, Variant{Type: BuiltInInt32, Value: int32(5)}},
		{opcda.VTUInt, Variant{Type: BuiltInUInt32, Value: uint32(5)}},
		{opcda.VTI4, Variant{Type: BuiltInInt32, Value: int32(5)}},
		{opcda.VTUI4, Variant{Type: BuiltInUInt32, Value: uint32(5)}},
	} {
		t.Run(testCase.varType.Name(), func(t *testing.T) {
			if !variantMatchesVarType(testCase.variant, testCase.varType) {
				t.Fatalf("a built-in type %d write to a %s item was refused",
					testCase.variant.Type, testCase.varType)
			}
		})
	}

	// A width the core would reject is still refused, so this widened nothing.
	if variantMatchesVarType(Variant{Type: BuiltInInt64, Value: int64(5)}, opcda.VTInt) {
		t.Fatal("an Int64 was accepted for a VT_INT item")
	}
	if variantMatchesVarType(Variant{Type: BuiltInInt32, Value: int32(5)}, opcda.VTCY) {
		t.Fatal("a VARTYPE the core cannot write was accepted")
	}
}

// By default this source offers no OPC DA item properties, which is the answer
// a real source without IOPCItemProperties gives. A test that needs properties
// sets available and propertyValues.
func (r *stubRuntime) AvailableItemProperties(_ context.Context, itemID string) ([]opcda.AvailableProperty, error) {
	if r.available == nil {
		return nil, opcda.NewAdapterError(opcda.CodePropertiesUnsupported, "this source offers no item properties")
	}
	r.availableCalls++
	return r.available[itemID], nil
}

func (r *stubRuntime) ItemProperties(_ context.Context, request opcda.ItemPropertiesRequest) ([]opcda.ItemPropertyValue, error) {
	if r.propertyValues == nil {
		return nil, opcda.NewAdapterError(opcda.CodePropertiesUnsupported, "this source offers no item properties")
	}
	r.propertyCalls++
	if r.propertyErr != nil {
		return nil, r.propertyErr
	}
	values := make([]opcda.ItemPropertyValue, 0, len(request.Properties))
	for _, id := range request.Properties {
		value, ok := r.propertyValues[id]
		if !ok {
			value = opcda.ItemPropertyValue{ID: id, HRESULT: -1073479674, HRESULTPresent: true}
		}
		value.ID = id
		values = append(values, value)
	}
	return values, nil
}

// OPC 10000-4 Table 47 gives maxAge three rules. Two are met exactly and the
// third is a recorded deviation, so what the adapter does with each is pinned
// rather than left to be inferred from the absence of code.
func TestMaxAgeFollowsTableForty7(t *testing.T) {
	runtime := &stubRuntime{readResults: []opcda.ReadResult{{
		ItemID: "Test/Int32", HRESULT: opcda.SOK, HRESULTPresent: true,
		Value: &opcda.DAValue{ItemID: "Test/Int32", VarType: opcda.VTI4,
			Value: int32(1), QualityRaw: QualityGood, HRESULT: opcda.SOK},
	}}}
	service, _ := testDataService(t, runtime)

	// "Negative values are invalid for maxAge."
	request := readRequestFor(readValue(ItemNodeID("Test/Int32")))
	request.MaxAge = -1
	if _, err := service.Read(context.Background(), request, time.Now()); err == nil {
		t.Fatal("a negative maxAge was accepted")
	}

	// The OPC 10000-8 A.3.3 wrapper uses Device Read for DA 2.05a across
	// valid maxAge values, including the generic UA cache threshold.
	for _, maxAge := range []float64{0, 500, math.MaxInt32, math.MaxInt32 * 2} {
		runtime.readRequest = opcda.ReadRequest{}
		request := readRequestFor(readValue(ItemNodeID("Test/Int32")))
		request.MaxAge = maxAge
		response, err := service.Read(context.Background(), request, time.Now())
		if err != nil {
			t.Fatalf("maxAge %v: %v", maxAge, err)
		}
		if response.Results[0].Status != StatusGood {
			t.Fatalf("maxAge %v answered %s", maxAge, response.Results[0].Status.Hex())
		}
		if len(runtime.readRequest.Items) != 1 {
			t.Fatalf("maxAge %v did not reach the source", maxAge)
		}
		// Every one of them is a device read: the adapter has no cache.
		if runtime.readRequest.Source != opcda.DADataSourceDevice {
			t.Fatalf("maxAge %v read from %q", maxAge, runtime.readRequest.Source)
		}
	}
}

// Table 48 names two result codes for Read that Bad_InvalidArgument does not
// replace: each says which parameter was wrong, which is the difference between
// a client that can fix its request and one that can only guess.
func TestReadNamesTheParameterItRefuses(t *testing.T) {
	runtime := &stubRuntime{}
	service, _ := testDataService(t, runtime)

	request := readRequestFor(readValue(ItemNodeID("Test/Int32")))
	request.MaxAge = -1
	_, err := service.Read(context.Background(), request, time.Now())
	if status := statusOfError(t, err); status != StatusBadMaxAgeInvalid {
		t.Fatalf("negative maxAge = %s, want Bad_MaxAgeInvalid", status.Hex())
	}
	if len(runtime.readRequest.Items) != 0 {
		t.Fatal("negative maxAge reached the DA runtime")
	}

	// Table 180 defines four values that name timestamps. INVALID is "no value
	// specified", and anything past it is not in the table at all.
	for _, timestamps := range []TimestampsToReturn{TimestampsInvalid, 5, -1} {
		request := readRequestFor(readValue(ItemNodeID("Test/Int32")))
		request.TimestampsToReturn = timestamps
		_, err := service.Read(context.Background(), request, time.Now())
		if status := statusOfError(t, err); status != StatusBadTimestampsToReturnInvalid {
			t.Fatalf("timestampsToReturn %d = %s, want Bad_TimestampsToReturnInvalid",
				timestamps, status.Hex())
		}
	}

	// The four the table does define are all accepted.
	for _, timestamps := range []TimestampsToReturn{
		TimestampsSource, TimestampsServer, TimestampsBoth, TimestampsNeither,
	} {
		runtime.readResults = []opcda.ReadResult{{
			ItemID: "Test/Int32", HRESULT: opcda.SOK, HRESULTPresent: true,
			Value: &opcda.DAValue{ItemID: "Test/Int32", VarType: opcda.VTI4,
				Value: int32(1), QualityRaw: QualityGood, HRESULT: opcda.SOK},
		}}
		request := readRequestFor(readValue(ItemNodeID("Test/Int32")))
		request.TimestampsToReturn = timestamps
		if _, err := service.Read(context.Background(), request, time.Now()); err != nil {
			t.Fatalf("timestampsToReturn %d was refused: %v", timestamps, err)
		}
	}
}

// An out-of-range enumeration is a service fault, not a dropped connection.
// The message decoded perfectly; only one value is out of range, and a decoding
// failure would take every session on the channel down with it.
func TestAnUndefinedTimestampsToReturnDecodes(t *testing.T) {
	encoder, err := NewEncoder(DefaultBinaryLimits())
	if err != nil {
		t.Fatal(err)
	}
	encoder.WriteReadRequest(ReadRequest{
		Header:             RequestHeader{AdditionalHeader: NullExtensionObject()},
		TimestampsToReturn: 9,
		NodesToRead:        []ReadValueID{readValue(ItemNodeID("Test/Int32"))},
	})
	encoded, err := encoder.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	decoder, err := NewDecoder(encoded, DefaultBinaryLimits())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decoder.ReadServiceTypeID(); err != nil {
		t.Fatal(err)
	}
	decoded, err := decoder.ReadReadRequest()
	if err != nil {
		t.Fatalf("an out-of-range timestampsToReturn failed decoding: %v", err)
	}
	if decoded.TimestampsToReturn != 9 {
		t.Fatalf("timestampsToReturn = %d", decoded.TimestampsToReturn)
	}
	if decoded.TimestampsToReturn.Valid() {
		t.Fatal("9 was accepted as a Table 180 value")
	}
}

func statusOfError(t *testing.T, err error) StatusCode {
	t.Helper()
	if err == nil {
		t.Fatal("the request was accepted")
	}
	var codecErr *CodecError
	if !errors.As(err, &codecErr) {
		t.Fatalf("error carries no status: %v", err)
	}
	return codecErr.Status
}

// A.3.1.3: "note that the same values are also set for the UserAccessLevel in
// the COM UA Wrapper". They can differ only where a server restricts a node per
// user, and this adapter has no user model -- so a divergence would be a
// restriction invented here rather than one the source stated.
func TestUserAccessLevelMatchesAccessLevel(t *testing.T) {
	runtime := &stubRuntime{}
	service, _ := testDataService(t, runtime)

	for _, item := range []string{"Test/Int32", "Test/ReadOnly", "Test/Closed"} {
		response, err := service.Read(context.Background(), readRequestFor(
			ReadValueID{NodeID: ItemNodeID(opcda.DAItemID(item)), AttributeID: AttributeAccessLevel},
			ReadValueID{NodeID: ItemNodeID(opcda.DAItemID(item)), AttributeID: AttributeUserAccessLevel},
		), time.Now().UTC())
		if err != nil {
			t.Fatalf("%s: %v", item, err)
		}
		access, user := response.Results[0], response.Results[1]
		if access.Status != user.Status {
			t.Fatalf("%s: statuses differ, %s and %s", item,
				access.Status.Hex(), user.Status.Hex())
		}
		if access.Status != StatusGood {
			continue
		}
		if access.Value.Value != user.Value.Value {
			t.Fatalf("%s: AccessLevel %v but UserAccessLevel %v", item,
				access.Value.Value, user.Value.Value)
		}
	}
}

// OPC 10000-3's attribute matrix (clause 5.9) says which attributes each node
// class shall have. This adapter exposes two of the eight classes, so its whole
// obligation is those two columns, and a mandatory attribute that answers
// Bad_AttributeIdInvalid is a node that is not the class it claims to be.
func TestEveryMandatoryAttributeIsAnswered(t *testing.T) {
	runtime := &stubRuntime{}
	runtime.readResults = []opcda.ReadResult{{
		ItemID: "Test/Int32", HRESULT: opcda.SOK, HRESULTPresent: true,
		Value: &opcda.DAValue{ItemID: "Test/Int32", VarType: opcda.VTI4,
			Value: int32(1), QualityRaw: QualityGood, HRESULT: opcda.SOK},
	}}
	service, space := testDataService(t, runtime)

	// Column "Variable" of the matrix, in its own order.
	variable := map[string]uint32{
		"AccessLevel": AttributeAccessLevel, "BrowseName": AttributeBrowseName,
		"DataType": AttributeDataType, "DisplayName": AttributeDisplayName,
		"Historizing": AttributeHistorizing, "NodeClass": AttributeNodeClass,
		"NodeId": AttributeNodeID, "UserAccessLevel": AttributeUserAccessLevel,
		"Value": AttributeValue, "ValueRank": AttributeValueRank,
	}
	// Column "Object". EventNotifier is the one this adapter did not answer.
	object := map[string]uint32{
		"BrowseName": AttributeBrowseName, "DisplayName": AttributeDisplayName,
		"EventNotifier": AttributeEventNotifier, "NodeClass": AttributeNodeClass,
		"NodeId": AttributeNodeID,
	}

	read := func(node NodeID, attribute uint32) DataValue {
		t.Helper()
		response, err := service.Read(context.Background(), readRequestFor(
			ReadValueID{NodeID: node, AttributeID: attribute}), time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		return response.Results[0]
	}

	for name, attribute := range variable {
		if got := read(ItemNodeID("Test/Int32"), attribute); got.Status != StatusGood {
			t.Errorf("a Variable answers %s with %s, and 10000-3 makes it mandatory",
				name, got.Status.Hex())
		}
	}
	for name, attribute := range object {
		if got := read(space.SourceFolderID(), attribute); got.Status != StatusGood {
			t.Errorf("an Object answers %s with %s, and 10000-3 makes it mandatory",
				name, got.Status.Hex())
		}
	}

	// Table 43: every bit of EventNotifier is zero here. Bit 0 clear says the
	// node cannot be used to subscribe to Events, bits 2 and 3 that its event
	// history is neither readable nor writeable, and all three are true.
	notifier := read(space.SourceFolderID(), AttributeEventNotifier)
	if got, ok := notifier.Value.Value.(byte); !ok || got != 0 {
		t.Fatalf("EventNotifier = %#v, want a zero Byte", notifier.Value.Value)
	}
	if notifier.Value.Type != BuiltInByte {
		t.Fatalf("EventNotifier type = %d, want Byte", notifier.Value.Type)
	}

	// The matrix gives EventNotifier to Objects and Views only, and this
	// adapter publishes no Views.
	if got := read(ItemNodeID("Test/Int32"), AttributeEventNotifier); got.Status != StatusBadAttributeIDInvalid {
		t.Fatalf("a Variable answered EventNotifier with %s", got.Status.Hex())
	}
}
