package opcua

import (
	"context"
	"fmt"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

// Read and Write follow OPC 10000-4 Tables 47, 53, 167 and 180.
const (
	ReadRequestEncodingID   uint32 = 631
	ReadResponseEncodingID  uint32 = 634
	WriteRequestEncodingID  uint32 = 673
	WriteResponseEncodingID uint32 = 676
)

// TimestampsToReturn values from OPC 10000-4 Table 180.
type TimestampsToReturn int32

const (
	TimestampsSource  TimestampsToReturn = 0
	TimestampsServer  TimestampsToReturn = 1
	TimestampsBoth    TimestampsToReturn = 2
	TimestampsNeither TimestampsToReturn = 3
	TimestampsInvalid TimestampsToReturn = 4
)

// Valid reports whether a TimestampsToReturn names timestamps to return. Table
// 180 defines five values, and INVALID is "no value specified" -- a request
// carrying it has not asked for anything, so it is refused alongside the values
// the table does not define at all.
func (t TimestampsToReturn) Valid() bool {
	return t >= TimestampsSource && t <= TimestampsNeither
}

// ReadValueID is OPC 10000-4 Table 167.
type ReadValueID struct {
	NodeID       NodeID
	AttributeID  uint32
	IndexRange   string
	DataEncoding QualifiedName
}

// WriteValue is the per-node request of Table 53.
type WriteValue struct {
	NodeID      NodeID
	AttributeID uint32
	IndexRange  string
	Value       DataValue
}

type ReadRequest struct {
	Header             RequestHeader
	MaxAge             float64
	TimestampsToReturn TimestampsToReturn
	NodesToRead        []ReadValueID
}

type ReadResponse struct {
	Header      ResponseHeader
	Results     []DataValue
	Diagnostics []DiagnosticInfo
}

type WriteRequest struct {
	Header       RequestHeader
	NodesToWrite []WriteValue
}

type WriteResponse struct {
	Header      ResponseHeader
	Results     []StatusCode
	Diagnostics []DiagnosticInfo
}

func (e *Encoder) WriteReadValueID(value ReadValueID) {
	e.WriteNodeID(value.NodeID)
	e.WriteUInt32(value.AttributeID)
	if value.IndexRange == "" {
		e.WriteNullString()
	} else {
		e.WriteString(value.IndexRange)
	}
	e.WriteQualifiedName(value.DataEncoding)
}

func (d *Decoder) ReadReadValueID() (ReadValueID, error) {
	var value ReadValueID
	var err error
	if value.NodeID, err = d.ReadNodeID(); err != nil {
		return ReadValueID{}, err
	}
	if value.AttributeID, err = d.ReadUInt32(); err != nil {
		return ReadValueID{}, err
	}
	indexRange, isNull, err := d.ReadString()
	if err != nil {
		return ReadValueID{}, err
	}
	if !isNull {
		value.IndexRange = indexRange
	}
	if value.DataEncoding, err = d.ReadQualifiedName(); err != nil {
		return ReadValueID{}, err
	}
	return value, nil
}

func (e *Encoder) WriteWriteValue(value WriteValue) {
	e.WriteNodeID(value.NodeID)
	e.WriteUInt32(value.AttributeID)
	if value.IndexRange == "" {
		e.WriteNullString()
	} else {
		e.WriteString(value.IndexRange)
	}
	e.WriteDataValue(value.Value)
}

func (d *Decoder) ReadWriteValue() (WriteValue, error) {
	var value WriteValue
	var err error
	if value.NodeID, err = d.ReadNodeID(); err != nil {
		return WriteValue{}, err
	}
	if value.AttributeID, err = d.ReadUInt32(); err != nil {
		return WriteValue{}, err
	}
	indexRange, isNull, err := d.ReadString()
	if err != nil {
		return WriteValue{}, err
	}
	if !isNull {
		value.IndexRange = indexRange
	}
	if value.Value, err = d.ReadDataValue(); err != nil {
		return WriteValue{}, err
	}
	return value, nil
}

func (e *Encoder) WriteReadRequest(request ReadRequest) {
	e.WriteServiceTypeID(ReadRequestEncodingID)
	e.WriteRequestHeader(request.Header)
	e.WriteDouble(request.MaxAge)
	e.WriteInt32(int32(request.TimestampsToReturn))
	e.WriteArrayLength(len(request.NodesToRead))
	for _, value := range request.NodesToRead {
		e.WriteReadValueID(value)
	}
}

func (d *Decoder) ReadReadRequest() (ReadRequest, error) {
	var request ReadRequest
	var err error
	if request.Header, err = d.ReadRequestHeader(); err != nil {
		return ReadRequest{}, err
	}
	if request.MaxAge, err = d.ReadDouble(); err != nil {
		return ReadRequest{}, err
	}
	timestamps, err := d.ReadInt32()
	if err != nil {
		return ReadRequest{}, err
	}
	// An undefined value is carried through rather than refused here. A
	// decoding failure drops the connection, and this message decoded
	// perfectly -- only one enumeration value is out of range. Table 48 has a
	// service result for exactly that, and answering with it lets a client
	// correct itself instead of losing every session on the channel.
	request.TimestampsToReturn = TimestampsToReturn(timestamps)
	// A ReadValueId is at least a NodeId, an attribute id, and two prefixes.
	length, isNull, err := d.ReadArrayLength(12)
	if err != nil {
		return ReadRequest{}, err
	}
	if !isNull {
		request.NodesToRead = make([]ReadValueID, 0, length)
		for index := 0; index < length; index++ {
			value, valueErr := d.ReadReadValueID()
			if valueErr != nil {
				return ReadRequest{}, valueErr
			}
			request.NodesToRead = append(request.NodesToRead, value)
		}
	}
	return request, nil
}

func (e *Encoder) WriteReadResponse(response ReadResponse) {
	e.WriteServiceTypeID(ReadResponseEncodingID)
	e.WriteResponseHeader(response.Header)
	e.WriteArrayLength(len(response.Results))
	for _, result := range response.Results {
		e.WriteDataValue(result)
	}
	e.WriteArrayLength(len(response.Diagnostics))
	for _, diagnostic := range response.Diagnostics {
		e.WriteDiagnosticInfo(diagnostic)
	}
}

func (d *Decoder) ReadReadResponse() (ReadResponse, error) {
	var response ReadResponse
	header, err := d.ReadResponseHeader()
	if err != nil {
		return ReadResponse{}, err
	}
	response.Header = header
	length, isNull, err := d.ReadArrayLength(1)
	if err != nil {
		return ReadResponse{}, err
	}
	if !isNull {
		response.Results = make([]DataValue, 0, length)
		for index := 0; index < length; index++ {
			value, valueErr := d.ReadDataValue()
			if valueErr != nil {
				return ReadResponse{}, valueErr
			}
			response.Results = append(response.Results, value)
		}
	}
	length, isNull, err = d.ReadArrayLength(1)
	if err != nil {
		return ReadResponse{}, err
	}
	if !isNull {
		response.Diagnostics = make([]DiagnosticInfo, 0, length)
		for index := 0; index < length; index++ {
			diagnostic, diagnosticErr := d.ReadDiagnosticInfo()
			if diagnosticErr != nil {
				return ReadResponse{}, diagnosticErr
			}
			response.Diagnostics = append(response.Diagnostics, diagnostic)
		}
	}
	return response, nil
}

func (e *Encoder) WriteWriteRequest(request WriteRequest) {
	e.WriteServiceTypeID(WriteRequestEncodingID)
	e.WriteRequestHeader(request.Header)
	e.WriteArrayLength(len(request.NodesToWrite))
	for _, value := range request.NodesToWrite {
		e.WriteWriteValue(value)
	}
}

func (d *Decoder) ReadWriteRequest() (WriteRequest, error) {
	var request WriteRequest
	header, err := d.ReadRequestHeader()
	if err != nil {
		return WriteRequest{}, err
	}
	request.Header = header
	length, isNull, err := d.ReadArrayLength(10)
	if err != nil {
		return WriteRequest{}, err
	}
	if !isNull {
		request.NodesToWrite = make([]WriteValue, 0, length)
		for index := 0; index < length; index++ {
			value, valueErr := d.ReadWriteValue()
			if valueErr != nil {
				return WriteRequest{}, valueErr
			}
			request.NodesToWrite = append(request.NodesToWrite, value)
		}
	}
	return request, nil
}

func (e *Encoder) WriteWriteResponse(response WriteResponse) {
	e.WriteServiceTypeID(WriteResponseEncodingID)
	e.WriteResponseHeader(response.Header)
	e.WriteArrayLength(len(response.Results))
	for _, result := range response.Results {
		e.WriteStatusCode(result)
	}
	e.WriteArrayLength(len(response.Diagnostics))
	for _, diagnostic := range response.Diagnostics {
		e.WriteDiagnosticInfo(diagnostic)
	}
}

func (d *Decoder) ReadWriteResponse() (WriteResponse, error) {
	var response WriteResponse
	header, err := d.ReadResponseHeader()
	if err != nil {
		return WriteResponse{}, err
	}
	response.Header = header
	length, isNull, err := d.ReadArrayLength(4)
	if err != nil {
		return WriteResponse{}, err
	}
	if !isNull {
		response.Results = make([]StatusCode, 0, length)
		for index := 0; index < length; index++ {
			status, statusErr := d.ReadStatusCode()
			if statusErr != nil {
				return WriteResponse{}, statusErr
			}
			response.Results = append(response.Results, status)
		}
	}
	length, isNull, err = d.ReadArrayLength(1)
	if err != nil {
		return WriteResponse{}, err
	}
	if !isNull {
		response.Diagnostics = make([]DiagnosticInfo, 0, length)
		for index := 0; index < length; index++ {
			diagnostic, diagnosticErr := d.ReadDiagnosticInfo()
			if diagnosticErr != nil {
				return WriteResponse{}, diagnosticErr
			}
			response.Diagnostics = append(response.Diagnostics, diagnostic)
		}
	}
	return response, nil
}

// DataAccessLimits bounds one Read or Write.
type DataAccessLimits struct {
	MaxNodesPerRead  int
	MaxNodesPerWrite int
	RequestTimeout   time.Duration
	// MaxNodes bounds the address space, including nodes created by addressing
	// a DA item directly rather than browsing to it.
	MaxNodes int
}

func DefaultDataAccessLimits() DataAccessLimits {
	return DataAccessLimits{
		MaxNodesPerRead:  100,
		MaxNodesPerWrite: 100,
		RequestTimeout:   30 * time.Second,
		MaxNodes:         DefaultPopulationLimits().MaxNodes,
	}
}

func (limits DataAccessLimits) validate() error {
	if limits.MaxNodesPerRead <= 0 || limits.MaxNodesPerWrite <= 0 ||
		limits.RequestTimeout <= 0 || limits.MaxNodes <= 0 {
		return fmt.Errorf("all data access limits must be positive")
	}
	return nil
}

func (limits DataAccessLimits) ValidateForConfiguration() error { return limits.validate() }

// DataAccessService answers Read and Write against the DA runtime.
type DataAccessService struct {
	space   *AddressSpace
	runtime opcda.Runtime
	limits  DataAccessLimits
}

func NewDataAccessService(space *AddressSpace, runtime opcda.Runtime, limits DataAccessLimits) (*DataAccessService, error) {
	if err := limits.validate(); err != nil {
		return nil, err
	}
	if space == nil || runtime == nil {
		return nil, fmt.Errorf("a data access service needs an address space and a DA runtime")
	}
	return &DataAccessService{space: space, runtime: runtime, limits: limits}, nil
}

// Read answers a Read request. The results match nodesToRead in size and order,
// so a node that cannot be read occupies its slot with a status rather than
// shortening the list.
func (s *DataAccessService) Read(ctx context.Context, request ReadRequest, now time.Time) (ReadResponse, error) {
	if len(request.NodesToRead) == 0 {
		return ReadResponse{}, uacpError(StatusBadNothingToDo, "the read request named no nodes")
	}
	if len(request.NodesToRead) > s.limits.MaxNodesPerRead {
		return ReadResponse{}, uacpError(StatusBadTooManyOperations,
			"the read request named %d nodes; the limit is %d",
			len(request.NodesToRead), s.limits.MaxNodesPerRead)
	}
	if request.MaxAge < 0 {
		// Table 47: negative values are invalid for maxAge. Table 48 names the
		// status for it, and naming the parameter is the difference between a
		// client that can fix its request and one that can only guess.
		return ReadResponse{}, uacpError(StatusBadMaxAgeInvalid, "maxAge must not be negative")
	}
	if !request.TimestampsToReturn.Valid() {
		return ReadResponse{}, uacpError(StatusBadTimestampsToReturnInvalid,
			"timestampsToReturn %d is not one of the four Table 180 values",
			int32(request.TimestampsToReturn))
	}

	connectionGeneration := s.runtime.Status(ctx).ConnectionGeneration
	results := make([]DataValue, len(request.NodesToRead))
	// Value reads go to the source in one batch, preserving the DA core's
	// per-item semantics; other attributes are answered from the address space.
	itemIDs := make([]opcda.DAItemID, 0, len(request.NodesToRead))
	positions := make([]int, 0, len(request.NodesToRead))
	readNodes := make([]*Node, 0, len(request.NodesToRead))
	// Table A.1 property reads are answered one at a time. Each names its own
	// item and its own DA property identifiers, and there is no DA call that
	// reads properties of several items at once.
	type propertyRead struct {
		index int
		itemPropertyTarget
	}
	var propertyTargets []propertyRead

	for index, target := range request.NodesToRead {
		// Array values are returned whole. The adapter does not slice DA values.
		if target.IndexRange != "" {
			results[index] = failedDataValue(StatusBadIndexRangeInvalid)
			continue
		}
		// A self-describing identifier can be read without prior Browse.
		node, kind := s.space.ResolveNode(target.NodeID, s.limits.MaxNodes)
		if kind == NodeKindUnknown {
			results[index] = failedDataValue(StatusBadNodeIdUnknown)
			continue
		}
		if kind == NodeKindItemProperty && target.AttributeID == AttributeValue {
			property, ok := propertyReadTarget(node, target.NodeID)
			if ok {
				propertyTargets = append(propertyTargets, propertyRead{index: index, itemPropertyTarget: property})
			} else {
				results[index] = failedDataValue(StatusBadNodeIdUnknown)
			}
			continue
		}
		if node == nil {
			results[index] = failedDataValue(StatusBadNodeIdUnknown)
			continue
		}
		if target.AttributeID != AttributeValue {
			results[index] = s.readAttribute(ctx, node, target.AttributeID, now, request.TimestampsToReturn, connectionGeneration)
			continue
		}
		if node.IsLocalVariable() {
			// A variable the server answers for itself, such as the standard
			// NamespaceArray. Its timestamps are this server's own, which is
			// not the synthesised source timestamp design §5 forbids: for this
			// node the server genuinely is the source, and no DA value is
			// involved.
			results[index] = localDataValue(node.LocalValue(now), request.TimestampsToReturn, now)
			continue
		}
		if kind != NodeKindItem {
			results[index] = failedDataValue(StatusBadAttributeIDInvalid)
			continue
		}
		// A right the source actually reported is enforced here; an unknown one
		// is left to the source, which answers OPC_E_BADRIGHTS if it does not
		// permit the read.
		if node.deniesAccess(AccessLevelCurrentRead, connectionGeneration) {
			results[index] = failedDataValue(StatusBadNotReadable)
			continue
		}
		itemIDs = append(itemIDs, node.ItemID)
		positions = append(positions, index)
		readNodes = append(readNodes, node)
	}

	if len(itemIDs) > 0 {
		s.readFromSource(ctx, itemIDs, positions, readNodes, results, request.TimestampsToReturn, now, connectionGeneration)
	}
	for _, target := range propertyTargets {
		results[target.index] = s.readItemProperty(ctx, target.itemID, target.binding, request.TimestampsToReturn, now)
	}
	return ReadResponse{
		Header: ResponseHeader{
			Timestamp: now, RequestHandle: request.Header.RequestHandle,
			ServiceResult: StatusGood, AdditionalHeader: NullExtensionObject(),
		},
		Results:     results,
		Diagnostics: []DiagnosticInfo{},
	}, nil
}

// localDataValue answers a variable the address space holds itself.
func localDataValue(value Variant, timestamps TimestampsToReturn, now time.Time) DataValue {
	result := DataValue{Value: value, Status: StatusGood}
	if timestamps == TimestampsSource || timestamps == TimestampsBoth {
		result.SourceTimestamp = now
	}
	if timestamps == TimestampsServer || timestamps == TimestampsBoth {
		result.ServerTimestamp = now
	}
	return result
}

func failedDataValue(status StatusCode) DataValue {
	// Table 131: when the status indicates an error the value is null.
	return DataValue{Value: NullVariant(), Status: status}
}

// readFromSource performs one device Read and maps each result. A method-level
// source failure gives every requested node the same status rather than
// pretending some succeeded.
func (s *DataAccessService) readFromSource(ctx context.Context, itemIDs []opcda.DAItemID, positions []int, nodes []*Node, results []DataValue, timestamps TimestampsToReturn, now time.Time, connectionGeneration uint64) {
	readCtx, cancel := context.WithTimeout(ctx, s.limits.RequestTimeout)
	defer cancel()

	sourceResults, err := s.runtime.ReadBatch(readCtx, opcda.ReadRequest{
		Items: itemIDs, Source: opcda.DADataSourceDevice,
	})
	if err != nil || len(sourceResults) != len(itemIDs) {
		status := StatusBadInternalError
		if err != nil {
			status = statusForRuntimeError(err)
		}
		for _, index := range positions {
			results[index] = failedDataValue(status)
		}
		s.space.releaseUnconfirmedItems(nodes)
		return
	}
	for offset, index := range positions {
		results[index] = dataValueForRead(sourceResults[offset], timestamps, now)
	}
	s.space.observeValueReads(nodes, sourceResults, connectionGeneration, s.limits.MaxNodes)
}

// dataValueForRead maps one DA result onto a DataValue using the Part 8
// mapping: the HRESULT and quality decide the status, the DA timestamp is the
// SourceTimestamp, and the adapter's own time is the ServerTimestamp.
func dataValueForRead(result opcda.ReadResult, timestamps TimestampsToReturn, now time.Time) DataValue {
	value := DataValue{Value: NullVariant(), Status: StatusGood}

	if result.HRESULTPresent && result.HRESULT.Failed() {
		value.Status = StatusCodeForReadError(result.HRESULT)
	} else if result.ErrorCode != "" || result.Value == nil {
		value.Status = StatusBadInternalError
	} else {
		value.Status = StatusCodeForQuality(result.Value.QualityRaw)
		variant, conversion := variantForDAValue(*result.Value)
		if conversion.IsBad() {
			// A value the mapping cannot express is reported rather than
			// coerced into something it is not.
			value.Status = conversion
		} else if !value.Status.IsBad() {
			value.Value = variant
		}
	}

	// A DA timestamp becomes the SourceTimestamp, and its absence is preserved
	// rather than filled in with the adapter's own clock.
	if timestamps == TimestampsSource || timestamps == TimestampsBoth {
		if metadata, present := result.SourceSampleMetadata(); present && metadata.TimestampPresent {
			value.SourceTimestamp = metadata.Timestamp
		}
	}
	if timestamps == TimestampsServer || timestamps == TimestampsBoth {
		value.ServerTimestamp = now
	}
	return value
}

// variantForDAValue converts a decoded DA value into a Variant, or reports the
// status that says why it cannot. The Go type the DA core produced decides the
// built-in type, so a width is never widened or narrowed on the way out.
func variantForDAValue(value opcda.DAValue) (Variant, StatusCode) {
	if array, ok := value.Value.(opcda.DAArray); ok {
		return variantForDAArray(array)
	}
	switch typed := value.Value.(type) {
	case nil:
		return NullVariant(), StatusGood
	case bool:
		return Variant{Type: BuiltInBoolean, Value: typed}, StatusGood
	case int8:
		return Variant{Type: BuiltInSByte, Value: typed}, StatusGood
	case uint8:
		return Variant{Type: BuiltInByte, Value: typed}, StatusGood
	case int16:
		return Variant{Type: BuiltInInt16, Value: typed}, StatusGood
	case uint16:
		return Variant{Type: BuiltInUInt16, Value: typed}, StatusGood
	case int32:
		return Variant{Type: BuiltInInt32, Value: typed}, StatusGood
	case uint32:
		return Variant{Type: BuiltInUInt32, Value: typed}, StatusGood
	case int64:
		return Variant{Type: BuiltInInt64, Value: typed}, StatusGood
	case uint64:
		return Variant{Type: BuiltInUInt64, Value: typed}, StatusGood
	case float32:
		return Variant{Type: BuiltInFloat, Value: typed}, StatusGood
	case float64:
		return Variant{Type: BuiltInDouble, Value: typed}, StatusGood
	case string:
		return Variant{Type: BuiltInString, Value: typed}, StatusGood
	default:
		return Variant{}, StatusBadTypeMismatch
	}
}

// variantForDAArray converts a DA array into a Variant, or says why it cannot.
//
// A UA Variant carries an array as the array bit, a length prefix and an
// optional ArrayDimensions field of lengths (OPC 10000-6 Tables 25 and 26).
// There is no lower bound anywhere in it, so an array that does not start at
// zero has no lossless UA representation.
//
// ADR-0019 decision 7 refuses that rather than re-basing it. A UA client cannot
// tell a re-based array from one that was always zero-based, which would leave
// this adapter the only party knowing the value it published is not the value
// the source holds -- the same defect as returning last-good data, reached
// through the encoder instead of through a cache.
func variantForDAArray(array opcda.DAArray) (Variant, StatusCode) {
	for _, dimension := range array.Dimensions {
		if dimension.LowerBound != 0 {
			return Variant{}, StatusBadNotSupported
		}
	}
	if len(array.Dimensions) == 0 {
		return Variant{}, StatusBadTypeMismatch
	}
	elements, builtIn, ok := uaArrayElements(array)
	if !ok {
		return Variant{}, StatusBadTypeMismatch
	}
	variant := Variant{Type: builtIn, Value: elements, IsArray: true}
	// Table 26 wants every dimension when the field is present, and a single
	// dimension is already the length prefix, so only a multidimensional array
	// carries one.
	if len(array.Dimensions) > 1 {
		variant.ArrayDimensions = make([]int32, len(array.Dimensions))
		for index, dimension := range array.Dimensions {
			variant.ArrayDimensions[index] = int32(dimension.Length)
		}
	}
	return variant, StatusGood
}

// uaArrayElements collects the elements into the typed slice the encoder
// writes, refusing an element whose Go type is not the one its element VARTYPE
// produces rather than coercing it.
func uaArrayElements(array opcda.DAArray) (any, BuiltInTypeID, bool) {
	switch array.ElementType {
	case opcda.VTBool:
		return collectArrayElements[bool](array, BuiltInBoolean)
	case opcda.VTI1:
		return collectArrayElements[int8](array, BuiltInSByte)
	case opcda.VTUI1:
		return collectArrayElements[byte](array, BuiltInByte)
	case opcda.VTI2:
		return collectArrayElements[int16](array, BuiltInInt16)
	case opcda.VTUI2:
		return collectArrayElements[uint16](array, BuiltInUInt16)
	case opcda.VTI4, opcda.VTInt, opcda.VTError:
		return collectArrayElements[int32](array, BuiltInInt32)
	case opcda.VTUI4, opcda.VTUInt:
		return collectArrayElements[uint32](array, BuiltInUInt32)
	case opcda.VTI8:
		return collectArrayElements[int64](array, BuiltInInt64)
	case opcda.VTUI8:
		return collectArrayElements[uint64](array, BuiltInUInt64)
	case opcda.VTR4:
		return collectArrayElements[float32](array, BuiltInFloat)
	case opcda.VTR8:
		return collectArrayElements[float64](array, BuiltInDouble)
	case opcda.VTBSTR:
		return collectArrayElements[string](array, BuiltInString)
	default:
		return nil, 0, false
	}
}

func collectArrayElements[T any](array opcda.DAArray, builtIn BuiltInTypeID) (any, BuiltInTypeID, bool) {
	elements := make([]T, len(array.Elements))
	for index, element := range array.Elements {
		typed, ok := element.(T)
		if !ok {
			return nil, 0, false
		}
		elements[index] = typed
	}
	return elements, builtIn, true
}

// readAttribute answers a non-Value attribute from the address space.
// readItemProperty answers one OPC 10000-8 Table A.1 property by reading the DA
// properties it is built from, every time it is asked. Nothing is cached: a
// property this adapter remembered would be a value it could still be serving
// after the source stopped reporting it.
func (s *DataAccessService) readItemProperty(ctx context.Context, itemID opcda.DAItemID, binding itemPropertyBinding, timestamps TimestampsToReturn, now time.Time) DataValue {
	values, err := s.runtime.ItemProperties(ctx, opcda.ItemPropertiesRequest{
		ItemID: string(itemID), Properties: binding.Sources,
	})
	if err != nil {
		return failedDataValue(statusForRuntimeError(err))
	}
	if len(values) != len(binding.Sources) {
		return failedDataValue(StatusBadInternalError)
	}
	variant, status := binding.build(s.space, values)
	if status != StatusGood {
		return failedDataValue(status)
	}
	// Reading a property is the moment the adapter learns what it says, so it
	// is the moment a semantic change can be noticed. The Read itself never
	// carries the bit -- clause 5.2 puts it in notifications only -- but a
	// monitored item on this item will carry it once.
	s.space.NoteSemanticProperty(itemID, binding.BrowseName, variant)
	// A property is metadata the adapter read now, not a process value with a
	// source timestamp. The server timestamp is this server's own time for the
	// operation, and no source timestamp is invented for it.
	value := DataValue{Value: variant, Status: StatusGood}
	if timestamps == TimestampsServer || timestamps == TimestampsBoth {
		value.ServerTimestamp = now
	}
	return value
}

func (s *DataAccessService) readAttribute(ctx context.Context, node *Node, attributeID uint32, now time.Time, timestamps TimestampsToReturn, connectionGeneration uint64) DataValue {
	var variant Variant
	switch attributeID {
	case AttributeNodeID:
		variant = Variant{Type: BuiltInNodeID, Value: node.ID}
	case AttributeNodeClass:
		variant = Variant{Type: BuiltInInt32, Value: int32(node.Class)}
	case AttributeBrowseName:
		variant = Variant{Type: BuiltInQualifiedName, Value: node.BrowseName}
	case AttributeDisplayName:
		variant = Variant{Type: BuiltInLocalizedText, Value: node.DisplayName}
	case AttributeEventNotifier:
		// OPC 10000-3 Table 11 makes this mandatory for an Object, and its
		// attribute matrix gives it to no other node class this adapter
		// exposes.
		if node.Class != NodeClassObject {
			return failedDataValue(StatusBadAttributeIDInvalid)
		}
		// Table 43: bit 0 clear means the node "cannot be used to subscribe to
		// Events", and bits 2 and 3 clear mean its event history is neither
		// readable nor writeable. All three are true here -- this adapter
		// serves no events and keeps no history, and design forbids a
		// historian -- so the honest value is zero rather than an absent
		// attribute a client reads as a defect.
		variant = Variant{Type: BuiltInByte, Value: byte(0)}
	case AttributeDataType:
		if node.Class != NodeClassVariable {
			return failedDataValue(StatusBadAttributeIDInvalid)
		}
		_, dataType, _ := node.typeAtGeneration(connectionGeneration)
		variant = Variant{Type: BuiltInNodeID, Value: dataType}
	case AttributeValueRank:
		if node.Class != NodeClassVariable {
			return failedDataValue(StatusBadAttributeIDInvalid)
		}
		_, _, valueRank := node.typeAtGeneration(connectionGeneration)
		variant = Variant{Type: BuiltInInt32, Value: valueRank}
	case AttributeAccessLevel, AttributeUserAccessLevel:
		if node.Class != NodeClassVariable {
			return failedDataValue(StatusBadAttributeIDInvalid)
		}
		// The two attributes answer alike, which A.3.1.3 asks for after
		// mapping OPC_READABLE and OPC_WRITABLE onto AccessLevel: "note that
		// the same values are also set for the UserAccessLevel in the COM UA
		// Wrapper". They can only differ where a server restricts a node per
		// user, and this adapter has no user model to restrict it by: OPC DA
		// reports one set of access rights per item, and every session sees
		// the item the source described. Answering a narrower UserAccessLevel
		// would be inventing a restriction the source never stated.
		//
		// That is also why no operation here answers Bad_UserAccessDenied. A
		// refusal is always the item's own rights, which is Bad_NotReadable or
		// Bad_NotWritable, never this user's.
		level, _ := node.accessLevelAtGeneration(connectionGeneration)
		variant = Variant{Type: BuiltInByte, Value: level}
	case AttributeDescription:
		// Table A.1 maps Item Description onto this attribute. The node knows
		// only that the source offers it; the text is read now, so a
		// description the source has changed is the one a client sees.
		if !node.DescriptionOffered || node.ItemID == "" {
			return failedDataValue(StatusBadAttributeIDInvalid)
		}
		values, err := s.runtime.ItemProperties(ctx, opcda.ItemPropertiesRequest{
			ItemID: string(node.ItemID), Properties: []opcda.PropertyID{opcda.PropertyDescription},
		})
		if err != nil {
			return failedDataValue(statusForRuntimeError(err))
		}
		if len(values) != 1 {
			return failedDataValue(StatusBadInternalError)
		}
		if status := propertyStatus(values[0]); status != StatusGood {
			return failedDataValue(status)
		}
		text, ok := values[0].Value.(string)
		if !ok {
			return failedDataValue(StatusBadTypeMismatch)
		}
		variant = Variant{Type: BuiltInLocalizedText, Value: LocalizedText{Text: text}}
	case AttributeMinimumSamplingInterval:
		// A.3.1.3 assigns the DA Scan Rate to this attribute. An item whose
		// Scan Rate the source has not stated has no interval to report, and
		// zero would claim the server samples as fast as possible.
		if node.Class != NodeClassVariable || !node.MinimumSamplingIntervalKnown || !node.hasCurrentProperties(connectionGeneration) {
			return failedDataValue(StatusBadAttributeIDInvalid)
		}
		variant = Variant{Type: BuiltInDouble, Value: node.MinimumSamplingInterval}
	case AttributeHistorizing:
		if node.Class != NodeClassVariable {
			return failedDataValue(StatusBadAttributeIDInvalid)
		}
		// The adapter stores no history, which is a fact about the adapter
		// rather than an unsupported attribute.
		variant = Variant{Type: BuiltInBoolean, Value: false}
	default:
		return failedDataValue(StatusBadAttributeIDInvalid)
	}
	value := DataValue{Value: variant, Status: StatusGood}
	if timestamps == TimestampsServer || timestamps == TimestampsBoth {
		value.ServerTimestamp = now
	}
	return value
}

// Write answers a Write request. The results match nodesToWrite in size and
// order.
func (s *DataAccessService) Write(ctx context.Context, request WriteRequest, now time.Time) (WriteResponse, error) {
	if len(request.NodesToWrite) == 0 {
		return WriteResponse{}, uacpError(StatusBadNothingToDo, "the write request named no nodes")
	}
	if len(request.NodesToWrite) > s.limits.MaxNodesPerWrite {
		return WriteResponse{}, uacpError(StatusBadTooManyOperations,
			"the write request named %d nodes; the limit is %d",
			len(request.NodesToWrite), s.limits.MaxNodesPerWrite)
	}

	connectionGeneration := s.runtime.Status(ctx).ConnectionGeneration
	results := make([]StatusCode, len(request.NodesToWrite))
	items := make([]opcda.WriteItem, 0, len(request.NodesToWrite))
	positions := make([]int, 0, len(request.NodesToWrite))
	var provisional []*Node
	var writeNodes []*Node

	for index, target := range request.NodesToWrite {
		if target.IndexRange != "" {
			// Table 53: a server returns Bad_WriteNotSupported when an
			// indexRange is given and writing one is not possible.
			results[index] = StatusBadWriteNotSupported
			continue
		}
		// Table 53: a server returns Bad_WriteNotSupported if it does not
		// support writing timestamps. The DA core writes values only.
		if !target.Value.SourceTimestamp.IsZero() || !target.Value.ServerTimestamp.IsZero() {
			results[index] = StatusBadWriteNotSupported
			continue
		}
		// A status code cannot be written to a DA item either.
		if target.Value.Status != StatusGood {
			results[index] = StatusBadWriteNotSupported
			continue
		}
		node, kind := s.space.ResolveNode(target.NodeID, s.limits.MaxNodes)
		if node != nil && node.unconfirmedDirectItem {
			provisional = append(provisional, node)
		}
		if kind == NodeKindUnknown {
			results[index] = StatusBadNodeIdUnknown
			continue
		}
		if target.AttributeID != AttributeValue {
			// Every other attribute this adapter exposes is read-only.
			results[index] = StatusBadNotWritable
			continue
		}
		// A property describes an item and is not a place to put a value --
		// unless the source exposes it as an item of its own, which A.3.1.4
		// says makes it writable. Then the write goes to that item, which is
		// the ItemID the node carries.
		propertyItem := kind == NodeKindItemProperty && node != nil && node.OwnItemID
		if kind == NodeKindItemProperty && !propertyItem {
			results[index] = StatusBadNotWritable
			continue
		}
		if propertyItem && node.populationGeneration != connectionGeneration {
			results[index] = StatusBadNotConnected
			continue
		}
		if kind != NodeKindItem && !propertyItem {
			results[index] = StatusBadAttributeIDInvalid
			continue
		}
		if node.deniesAccess(AccessLevelCurrentWrite, connectionGeneration) {
			results[index] = StatusBadNotWritable
			continue
		}
		item, ok := writeItemForNode(node, target.Value.Value, connectionGeneration)
		if !ok {
			results[index] = StatusBadTypeMismatch
			continue
		}
		if propertyItem {
			item.RequiredConnectionGeneration = connectionGeneration
		}
		items = append(items, item)
		positions = append(positions, index)
		writeNodes = append(writeNodes, node)
	}

	if len(items) > 0 {
		s.writeToSource(ctx, items, positions, writeNodes, results, connectionGeneration)
	}
	s.space.releaseUnconfirmedItems(provisional)
	return WriteResponse{
		Header: ResponseHeader{
			Timestamp: now, RequestHandle: request.Header.RequestHandle,
			ServiceResult: StatusGood, AdditionalHeader: NullExtensionObject(),
		},
		Results:     results,
		Diagnostics: []DiagnosticInfo{},
	}, nil
}

func (s *DataAccessService) writeToSource(ctx context.Context, items []opcda.WriteItem, positions []int, nodes []*Node, results []StatusCode, connectionGeneration uint64) {
	writeCtx, cancel := context.WithTimeout(ctx, s.limits.RequestTimeout)
	defer cancel()

	sourceResults, err := s.runtime.WriteBatch(writeCtx, items)
	if err != nil {
		status := statusForRuntimeError(err)
		for _, index := range positions {
			results[index] = status
		}
		return
	}
	if len(sourceResults) != len(items) {
		for _, index := range positions {
			results[index] = StatusBadInternalError
		}
		return
	}
	for offset, index := range positions {
		result := sourceResults[offset]
		matched := result.ItemID == items[offset].ItemID
		if matched && result.HRESULTPresent && result.HRESULT == OPCEInvalidHandle && !nodes[offset].IsItemPropertyNode() {
			s.space.retireItemRegistration(nodes[offset].ID, result.RegistrationVersion)
		}
		registered := matched && result.RegistrationVersion.Sequence != 0 &&
			!(result.HRESULTPresent && sourceRejectedItem(result.HRESULT)) && !nodes[offset].IsItemPropertyNode()
		if registered {
			s.space.observeItemRegistration(nodes[offset], &result.CanonicalType, &result.AccessRights, connectionGeneration, result.RegistrationVersion, s.limits.MaxNodes)
		}
		if result.HRESULTPresent && result.HRESULT.Failed() {
			results[index] = StatusCodeForWriteError(result.HRESULT)
			continue
		}
		if result.ErrorCode == string(opcda.CodeRuntimeUnavailable) {
			results[index] = StatusBadNotConnected
			continue
		}
		if result.ErrorCode != "" {
			results[index] = StatusBadTypeMismatch
			continue
		}
		if !registered && result.HRESULTPresent && matched {
			s.space.observeItemRegistration(nodes[offset], nil, nil, connectionGeneration, opcda.ItemRegistrationVersion{}, s.limits.MaxNodes)
		}
		results[index] = StatusGood
	}
}

// writeItemForNode builds the strictly typed DA write.
//
// A known canonical DA VARTYPE is used exactly, even when several DA types
// share a UA scalar type. Until AddItems has supplied it, the UA Variant
// determines the requested VARTYPE and the DA runtime checks it against the
// source's canonical type before issuing the Write.
func writeItemForNode(node *Node, variant Variant, connectionGeneration uint64) (opcda.WriteItem, bool) {
	canonicalType, _, valueRank := node.typeAtGeneration(connectionGeneration)
	// An array node's DataType describes its elements. A matching scalar
	// Variant still cannot write that node.
	if variant.IsNull() || variant.IsArray || valueRank >= ValueRankOneOrMoreDimensions {
		return opcda.WriteItem{}, false
	}
	if canonicalType != nil {
		varType := *canonicalType
		if !variantMatchesVarType(variant, varType) {
			return opcda.WriteItem{}, false
		}
		return opcda.WriteItem{ItemID: node.ItemID, VarType: varType, Value: variant.Value}, true
	}
	varType, ok := varTypeForVariant(variant)
	if !ok {
		return opcda.WriteItem{}, false
	}
	return opcda.WriteItem{ItemID: node.ItemID, VarType: varType, Value: variant.Value}, true
}

// varTypeForVariant maps a client's Variant onto the VARTYPE that represents
// the same width, so nothing is widened or narrowed on the way to the source.
func varTypeForVariant(variant Variant) (opcda.DAVarType, bool) {
	switch variant.Type {
	case BuiltInBoolean:
		return opcda.VTBool, true
	case BuiltInSByte:
		return opcda.VTI1, true
	case BuiltInByte:
		return opcda.VTUI1, true
	case BuiltInInt16:
		return opcda.VTI2, true
	case BuiltInUInt16:
		return opcda.VTUI2, true
	case BuiltInInt32:
		return opcda.VTI4, true
	case BuiltInUInt32:
		return opcda.VTUI4, true
	case BuiltInInt64:
		return opcda.VTI8, true
	case BuiltInUInt64:
		return opcda.VTUI8, true
	case BuiltInFloat:
		return opcda.VTR4, true
	case BuiltInDouble:
		return opcda.VTR8, true
	case BuiltInString:
		return opcda.VTBSTR, true
	default:
		return 0, false
	}
}

// variantMatchesVarType checks the same scalar representation the DA core uses.
func variantMatchesVarType(variant Variant, varType opcda.DAVarType) bool {
	mapped, ok := varTypeForVariant(variant)
	return ok && varType == varType.Base() && mapped == varType.DecodesAs()
}

// statusForRuntimeError maps a DA runtime failure onto a UA status. A source
// method failure keeps its HRESULT mapping; adapter errors map by their code.
func statusForRuntimeError(err error) StatusCode {
	if sourceError, ok := opcda.AsSourceError(err); ok {
		return StatusCodeForReadError(sourceError.HRESULT)
	}
	adapterError, ok := opcda.AsAdapterError(err)
	if !ok {
		return StatusBadInternalError
	}
	switch adapterError.Code {
	case opcda.CodeRuntimeUnavailable, opcda.CodeSubscriptionInvalidated:
		return StatusBadNotConnected
	case opcda.CodeRuntimeDeadline:
		return StatusBadTimeout
	case opcda.CodeWriteDisabled:
		return StatusBadNotWritable
	case opcda.CodeQueueFull, opcda.CodeRequestLimitExceeded, opcda.CodeRegisteredItemLimit:
		return StatusBadTooManyOperations
	case opcda.CodeTypeMismatch, opcda.CodeInvalidValue:
		return StatusBadTypeMismatch
	case opcda.CodeUnsupportedVarType:
		return StatusBadDataTypeIDUnknown
	case opcda.CodeBrowseUnsupported, opcda.CodeSubscribeUnsupported,
		opcda.CodePropertiesUnsupported:
		// The DA 2.05a Browse, callback and item-property interfaces are all
		// optional, so a source lacking one is reporting a capability rather
		// than failing. IOPCItemProperties was missing from this list, which
		// left the third optional interface answering Bad_InternalError while
		// the other two answered a capability. No client reaches it today --
		// EnsureItemProperties treats an absent interface as "no properties"
		// and every property read is of a node population attached -- so this
		// was a trap for the next path rather than a live defect.
		return StatusBadServiceUnsupported
	default:
		return StatusBadInternalError
	}
}
