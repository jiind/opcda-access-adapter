//go:build windows

package opcda

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

var iidIOPCItemProperties = guid{
	Data1: 0x39C13A72, Data2: 0x011E, Data3: 0x11D0,
	Data4: [8]byte{0x96, 0x75, 0x00, 0x20, 0xAF, 0xD8, 0xAD, 0xB3},
}

type iopcItemProperties struct {
	VTable *iopcItemPropertiesVTable
}

type iopcItemPropertiesVTable struct {
	iUnknownVTable
	QueryAvailableProperties uintptr
	GetItemProperties        uintptr
	LookupItemIDs            uintptr
}

func (properties *iopcItemProperties) release() uint32 {
	if properties == nil || properties.VTable == nil {
		return 0
	}
	return releaseCOM(unsafe.Pointer(properties), properties.VTable.Release)
}

// queryPropertiesInterface asks the source for IOPCItemProperties. Not
// implementing it is a capability, not a failure: E_NOINTERFACE means the
// source has no properties to offer and every property path answers so.
func queryPropertiesInterface(server *iopcServer) (*iopcItemProperties, bool, error) {
	var properties *iopcItemProperties
	result, _, _ := syscall.SyscallN(
		server.VTable.QueryInterface,
		uintptr(unsafe.Pointer(server)),
		uintptr(unsafe.Pointer(&iidIOPCItemProperties)),
		uintptr(unsafe.Pointer(&properties)),
	)
	runtime.KeepAlive(server)
	hr := hresultFromCall(result)
	if hr == ENoInterface {
		return nil, false, nil
	}
	if hr.Failed() {
		return nil, false, &SourceError{Operation: "IOPCServer::QueryInterface(IOPCItemProperties)", HRESULT: hr}
	}
	if properties == nil || properties.VTable == nil {
		return nil, false, fmt.Errorf("QueryInterface(IOPCItemProperties) returned a nil interface")
	}
	return properties, true, nil
}

func (session *daThreadSession) requireItemProperties() error {
	if session.properties != nil {
		return nil
	}
	if session.propertiesCapability == "unsupported" {
		return NewAdapterError(CodePropertiesUnsupported, propertiesUnsupported)
	}
	return NewAdapterError(CodeRuntimeUnavailable, "OPC DA item properties are unavailable")
}

// queryAvailableProperties reports which properties the source offers for one
// item. It answers what the source said, in the source's order; the adapter
// adds nothing and removes nothing.
func (session *daThreadSession) queryAvailableProperties(itemID string, limits Limits) ([]AvailableProperty, error) {
	if err := session.requireItemProperties(); err != nil {
		return nil, err
	}
	wide, err := syscall.UTF16PtrFromString(itemID)
	if err != nil {
		return nil, NewAdapterError(CodeInvalidRequest, "itemId is not valid UTF-16")
	}

	var count uint32
	var identifiers *uint32
	var descriptions **uint16
	var varTypes *uint16
	result, _, _ := syscall.SyscallN(
		session.properties.VTable.QueryAvailableProperties,
		uintptr(unsafe.Pointer(session.properties)),
		uintptr(unsafe.Pointer(wide)),
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&identifiers)),
		uintptr(unsafe.Pointer(&descriptions)),
		uintptr(unsafe.Pointer(&varTypes)),
	)
	runtime.KeepAlive(session.properties)
	runtime.KeepAlive(wide)
	if hr := hresultFromCall(result); hr.Failed() {
		return nil, &SourceError{Operation: "IOPCItemProperties::QueryAvailableProperties", HRESULT: hr}
	}
	// Every out array is the server's to allocate and ours to free, including
	// each description string inside its array.
	defer func() {
		if descriptions != nil {
			for index := uint32(0); index < count; index++ {
				pointer := *(**uint16)(unsafe.Add(unsafe.Pointer(descriptions), uintptr(index)*unsafe.Sizeof(uintptr(0))))
				coTaskMemFree(unsafe.Pointer(pointer))
			}
		}
		coTaskMemFree(unsafe.Pointer(descriptions))
		coTaskMemFree(unsafe.Pointer(identifiers))
		coTaskMemFree(unsafe.Pointer(varTypes))
	}()
	if count == 0 {
		return nil, nil
	}
	if identifiers == nil || varTypes == nil {
		return nil, fmt.Errorf("QueryAvailableProperties reported %d properties with a nil array", count)
	}
	if int(count) > limits.MaxItemProperties {
		return nil, NewAdapterError(CodeRequestLimitExceeded, "source reported more item properties than the configured limit")
	}

	available := make([]AvailableProperty, 0, count)
	for index := uint32(0); index < count; index++ {
		property := AvailableProperty{
			ID:      PropertyID(*(*uint32)(unsafe.Add(unsafe.Pointer(identifiers), uintptr(index)*unsafe.Sizeof(uint32(0))))),
			VarType: DAVarType(*(*uint16)(unsafe.Add(unsafe.Pointer(varTypes), uintptr(index)*unsafe.Sizeof(uint16(0))))),
		}
		if descriptions != nil {
			pointer := *(**uint16)(unsafe.Add(unsafe.Pointer(descriptions), uintptr(index)*unsafe.Sizeof(uintptr(0))))
			if pointer != nil {
				description, err := decodeTaskString(pointer, limits.MaxBSTRCodeUnits)
				if err != nil {
					return nil, err
				}
				property.Description = description
			}
		}
		available = append(available, property)
	}
	// A.3.1.4 needs to know which of these are DA items in their own right,
	// and the caller always needs both answers, so one discovery makes both
	// calls rather than leaving the second for somebody to remember.
	if len(available) == 0 {
		return available, nil
	}
	wanted := make([]PropertyID, len(available))
	for index, property := range available {
		wanted[index] = property.ID
	}
	owned, err := session.lookupItemIDs(ItemPropertiesRequest{ItemID: itemID, Properties: wanted}, limits)
	if err != nil {
		return nil, err
	}
	for index := range available {
		if index < len(owned) && owned[index].Present {
			available[index].ItemID = owned[index].ItemID
			available[index].ItemIDPresent = true
		}
	}
	return available, nil
}

// getItemProperties reads property values for one item. Results match the
// requested identifiers in size and order, and a per-property HRESULT stays a
// result rather than failing the batch.
func (session *daThreadSession) getItemProperties(request ItemPropertiesRequest, limits Limits) ([]ItemPropertyValue, error) {
	if err := session.requireItemProperties(); err != nil {
		return nil, err
	}
	wide, err := syscall.UTF16PtrFromString(request.ItemID)
	if err != nil {
		return nil, NewAdapterError(CodeInvalidRequest, "itemId is not valid UTF-16")
	}
	identifiers := make([]uint32, len(request.Properties))
	for index, property := range request.Properties {
		identifiers[index] = uint32(property)
	}

	var pinner runtime.Pinner
	defer pinner.Unpin()
	pinner.Pin(&identifiers[0])

	var data *variant
	var errors *HRESULT
	result, _, _ := syscall.SyscallN(
		session.properties.VTable.GetItemProperties,
		uintptr(unsafe.Pointer(session.properties)),
		uintptr(unsafe.Pointer(wide)),
		uintptr(len(identifiers)),
		uintptr(unsafe.Pointer(&identifiers[0])),
		uintptr(unsafe.Pointer(&data)),
		uintptr(unsafe.Pointer(&errors)),
	)
	runtime.KeepAlive(session.properties)
	runtime.KeepAlive(wide)
	if hr := hresultFromCall(result); hr.Failed() {
		return nil, &SourceError{Operation: "IOPCItemProperties::GetItemProperties", HRESULT: hr}
	}
	if errors == nil {
		coTaskMemFree(unsafe.Pointer(data))
		return nil, fmt.Errorf("GetItemProperties returned a nil error array")
	}
	defer coTaskMemFree(unsafe.Pointer(errors))
	if data == nil {
		return nil, fmt.Errorf("GetItemProperties returned a nil value array")
	}

	values := make([]ItemPropertyValue, len(identifiers))
	var cleanupErr error
	for index := range identifiers {
		itemHR := *(*HRESULT)(unsafe.Add(unsafe.Pointer(errors), uintptr(index)*unsafe.Sizeof(HRESULT(0))))
		value := (*variant)(unsafe.Add(unsafe.Pointer(data), uintptr(index)*unsafe.Sizeof(variant{})))
		values[index] = ItemPropertyValue{
			ID:             request.Properties[index],
			HRESULT:        itemHR,
			HRESULTPresent: true,
			OK:             itemHR.Succeeded(),
		}
		if itemHR.Succeeded() {
			varType := DAVarType(value.VT)
			values[index].VarType = varType
			values[index].VarTypePresent = true
			decoded, decodeErr := decodeVariant(value, limits.ArrayLimits())
			if decodeErr != nil {
				// A property the adapter cannot represent is reported as such
				// for that property alone. The rest of the batch is unaffected,
				// and the source's own HRESULT is still carried.
				values[index].OK = false
				values[index].ErrorCode = string(CodeUnsupportedVarType)
				if adapterErr, ok := AsAdapterError(decodeErr); ok {
					values[index].ErrorCode = string(adapterErr.Code)
				}
			} else {
				values[index].Value = decoded
				values[index].ValuePresent = decoded != nil
			}
		}
		// Every returned VARIANT is cleared whether or not it decoded, and
		// whether or not its HRESULT succeeded: the server allocated it.
		if err := variantClear(value); err != nil && cleanupErr == nil {
			cleanupErr = err
		}
	}
	coTaskMemFree(unsafe.Pointer(data))
	if cleanupErr != nil {
		return nil, cleanupErr
	}
	return values, nil
}

// lookupItemIDs asks the source whether each named property is also a DA item
// in its own right.
//
// OPC 10000-8 A.3.1.4 makes a property writable when it has its own ItemID,
// and this is the call that answers. A source may implement
// IOPCItemProperties without implementing this -- E_NOTIMPL is an answer, not
// a failure, and means no property has one.
func (session *daThreadSession) lookupItemIDs(request ItemPropertiesRequest, limits Limits) ([]PropertyItemID, error) {
	if err := session.requireItemProperties(); err != nil {
		return nil, err
	}
	wide, err := syscall.UTF16PtrFromString(request.ItemID)
	if err != nil {
		return nil, NewAdapterError(CodeInvalidRequest, "itemId is not valid UTF-16")
	}
	identifiers := make([]uint32, len(request.Properties))
	for index, property := range request.Properties {
		identifiers[index] = uint32(property)
	}

	var pinner runtime.Pinner
	defer pinner.Unpin()
	pinner.Pin(&identifiers[0])

	var newItemIDs **uint16
	var errors *HRESULT
	result, _, _ := syscall.SyscallN(
		session.properties.VTable.LookupItemIDs,
		uintptr(unsafe.Pointer(session.properties)),
		uintptr(unsafe.Pointer(wide)),
		uintptr(len(identifiers)),
		uintptr(unsafe.Pointer(&identifiers[0])),
		uintptr(unsafe.Pointer(&newItemIDs)),
		uintptr(unsafe.Pointer(&errors)),
	)
	runtime.KeepAlive(session.properties)
	runtime.KeepAlive(wide)
	if hr := hresultFromCall(result); hr.Failed() {
		if hr == ENotImpl {
			// The source has properties but does not give them ItemIDs.
			return make([]PropertyItemID, len(identifiers)), nil
		}
		return nil, &SourceError{Operation: "IOPCItemProperties::LookupItemIDs", HRESULT: hr}
	}
	defer func() {
		if newItemIDs != nil {
			for index := range identifiers {
				pointer := *(**uint16)(unsafe.Add(unsafe.Pointer(newItemIDs), uintptr(index)*unsafe.Sizeof(uintptr(0))))
				coTaskMemFree(unsafe.Pointer(pointer))
			}
		}
		coTaskMemFree(unsafe.Pointer(newItemIDs))
		coTaskMemFree(unsafe.Pointer(errors))
	}()
	if newItemIDs == nil || errors == nil {
		return nil, fmt.Errorf("LookupItemIDs returned a nil array")
	}

	found := make([]PropertyItemID, len(identifiers))
	for index := range identifiers {
		found[index].ID = request.Properties[index]
		itemHR := *(*HRESULT)(unsafe.Add(unsafe.Pointer(errors), uintptr(index)*unsafe.Sizeof(HRESULT(0))))
		if itemHR.Failed() {
			// The source refused this one property. That is a result about the
			// property, not a failure of the call.
			continue
		}
		pointer := *(**uint16)(unsafe.Add(unsafe.Pointer(newItemIDs), uintptr(index)*unsafe.Sizeof(uintptr(0))))
		if pointer == nil {
			continue
		}
		itemID, err := decodeTaskString(pointer, limits.MaxBSTRCodeUnits)
		if err != nil {
			return nil, err
		}
		if itemID == "" || len([]byte(itemID)) > limits.MaxItemIDBytes {
			continue
		}
		found[index].ItemID = DAItemID(itemID)
		found[index].Present = true
	}
	return found, nil
}
