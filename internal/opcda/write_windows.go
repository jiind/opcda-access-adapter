//go:build windows

package opcda

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

func (session *daThreadSession) writeValues(ctx context.Context, items []WriteItem, limits ArrayLimits) (resultsOut []WriteResult, errOut error) {
	results := make([]WriteResult, len(items))
	itemIDs := make([]DAItemID, 0, len(items))
	registrationPositions := make([]int, 0, len(items))
	for index, item := range items {
		results[index].ItemID = item.ItemID
		if required := item.RequiredConnectionGeneration; required != 0 && required != session.generation {
			results[index].ErrorCode = string(CodeRuntimeUnavailable)
			continue
		}
		itemIDs = append(itemIDs, item.ItemID)
		registrationPositions = append(registrationPositions, index)
	}
	if len(itemIDs) == 0 {
		return results, nil
	}
	registrations, registered, registrationResults, err := session.resolveRegistrations(ctx, itemIDs)
	if err != nil {
		return nil, err
	}

	handles := make([]uint32, 0, len(itemIDs))
	positions := make([]int, 0, len(itemIDs))
	values := make([]variant, 0, len(itemIDs))
	for offset, index := range registrationPositions {
		registrationResult := registrationResults[offset]
		results[index].HRESULT = registrationResult.HRESULT
		results[index].HRESULTPresent = registrationResult.HRESULTPresent
		results[index].ErrorCode = registrationResult.ErrorCode
		if !registered[offset] {
			continue
		}
		registration := registrations[offset]
		results[index].CanonicalType = registration.CanonicalType
		results[index].AccessRights = registration.AccessRights
		results[index].RegistrationVersion = registration.version()
		if registration.CanonicalType != items[index].VarType {
			results[index].ErrorCode = string(CodeTypeMismatch)
			continue
		}
		encoded, encodeErr := encodeWriteVariant(items[index].VarType, items[index].Value, limits)
		if encodeErr != nil {
			if clearErr := clearWriteVariants(values); clearErr != nil {
				return nil, fmt.Errorf("encode Write value: %v; clear prior values: %w", encodeErr, clearErr)
			}
			return nil, encodeErr
		}
		handles = append(handles, registration.ServerHandle)
		positions = append(positions, index)
		values = append(values, encoded)
	}
	if len(handles) == 0 {
		return results, nil
	}
	defer func() {
		if clearErr := clearWriteVariants(values); clearErr != nil && errOut == nil {
			resultsOut = nil
			errOut = fmt.Errorf("clear IOPCSyncIO::Write values: %w", clearErr)
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var errorPointer unsafe.Pointer
	var pin runtime.Pinner
	pin.Pin(&handles[0])
	pin.Pin(&values[0])
	pin.Pin(&errorPointer)
	defer pin.Unpin()
	methodResult, _, _ := syscall.SyscallN(
		session.syncIO.VTable.Write,
		uintptr(unsafe.Pointer(session.syncIO)),
		uintptr(len(handles)),
		uintptr(unsafe.Pointer(&handles[0])),
		uintptr(unsafe.Pointer(&values[0])),
		uintptr(unsafe.Pointer(&errorPointer)),
	)
	runtime.KeepAlive(session.syncIO)
	runtime.KeepAlive(handles)
	runtime.KeepAlive(values)
	defer coTaskMemFree(errorPointer)
	if hr := hresultFromCall(methodResult); hr.Failed() {
		return nil, &SourceError{Operation: "IOPCSyncIO::Write", HRESULT: hr}
	}
	if errorPointer == nil {
		return nil, fmt.Errorf("IOPCSyncIO::Write returned a nil error array")
	}

	itemErrors := unsafe.Slice((*int32)(errorPointer), len(handles))
	for writeIndex, resultIndex := range positions {
		itemHR := HRESULT(itemErrors[writeIndex])
		session.registrations.discardInvalidHandle(items[resultIndex].ItemID, handles[writeIndex], itemHR)
		results[resultIndex].HRESULT = itemHR
		results[resultIndex].HRESULTPresent = true
	}
	return results, nil
}

func encodeWriteVariant(varType DAVarType, value any, limits ArrayLimits) (variant, error) {
	if err := validateWriteValue(varType, value, limits); err != nil {
		return variant{}, err
	}
	encoded := variant{VT: uint16(varType)}
	if varType.IsArray() {
		// The SAFEARRAY belongs to the VARIANT from here on, so VariantClear
		// releases it along with everything else the batch allocated.
		array, err := encodeSafeArray(value.(DAArray))
		if err != nil {
			return variant{}, err
		}
		putVariantPointer(encoded.Data[:], array)
		return encoded, nil
	}
	switch varType.Base() {
	case VTEmpty, VTNull:
	case VTI1:
		encoded.Data[0] = byte(value.(int8))
	case VTUI1:
		encoded.Data[0] = value.(uint8)
	case VTI2:
		binary.LittleEndian.PutUint16(encoded.Data[:], uint16(value.(int16)))
	case VTUI2:
		binary.LittleEndian.PutUint16(encoded.Data[:], value.(uint16))
	case VTI4, VTInt, VTError:
		binary.LittleEndian.PutUint32(encoded.Data[:], uint32(value.(int32)))
	case VTUI4, VTUInt:
		binary.LittleEndian.PutUint32(encoded.Data[:], value.(uint32))
	case VTI8:
		binary.LittleEndian.PutUint64(encoded.Data[:], uint64(value.(int64)))
	case VTUI8:
		binary.LittleEndian.PutUint64(encoded.Data[:], value.(uint64))
	case VTR4:
		binary.LittleEndian.PutUint32(encoded.Data[:], math.Float32bits(value.(float32)))
	case VTR8:
		binary.LittleEndian.PutUint64(encoded.Data[:], math.Float64bits(value.(float64)))
	case VTBool:
		if value.(bool) {
			binary.LittleEndian.PutUint16(encoded.Data[:], 0xFFFF)
		}
	case VTBSTR:
		units := utf16.Encode([]rune(value.(string)))
		pointer, err := allocateBSTR(units)
		if err != nil {
			return variant{}, err
		}
		putVariantPointer(encoded.Data[:], pointer)
	default:
		return variant{}, NewAdapterError(CodeUnsupportedVarType, fmt.Sprintf("unsupported Write VARTYPE %s", varType))
	}
	return encoded, nil
}

func putVariantPointer(data []byte, pointer uintptr) {
	if unsafe.Sizeof(pointer) == 8 {
		binary.LittleEndian.PutUint64(data, uint64(pointer))
	} else {
		binary.LittleEndian.PutUint32(data, uint32(pointer))
	}
}

func clearWriteVariants(values []variant) error {
	var firstErr error
	for index := range values {
		if err := variantClear(&values[index]); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
