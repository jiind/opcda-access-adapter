//go:build windows

package opcda

import (
	"encoding/binary"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"
)

//go:noinline
func growCOMCallbackStack(depth int) byte {
	var page [4096]byte
	if depth == 0 {
		return touchCOMCallbackPage(&page)
	}
	return growCOMCallbackStack(depth-1) ^ touchCOMCallbackPage(&page)
}

//go:noinline
func touchCOMCallbackPage(page *[4096]byte) byte {
	page[0]++
	return page[0]
}

func copyCOMTestArray[T any](values []T) unsafe.Pointer {
	address, _, _ := ole32.NewProc("CoTaskMemAlloc").Call(uintptr(len(values)) * unsafe.Sizeof(values[0]))
	if address == 0 {
		return nil
	}
	pointer := comPointer(address)
	copy(unsafe.Slice((*T)(pointer), len(values)), values)
	return pointer
}

func replyCOMTestArrays(resultsOut, errorsOut uintptr, results, itemErrors unsafe.Pointer, result HRESULT) uintptr {
	if results == nil || itemErrors == nil {
		coTaskMemFree(results)
		coTaskMemFree(itemErrors)
		return uintptr(0x8007000E) // E_OUTOFMEMORY
	}
	*(*unsafe.Pointer)(comPointer(resultsOut)) = results
	*(*unsafe.Pointer)(comPointer(errorsOut)) = itemErrors
	return callResult(result)
}

func TestSubscriptionGroupArgumentsSurviveCOMReentry(t *testing.T) {
	const name = "Line Ω"
	const itemID = "Line Ω.Hold"
	for _, tc := range []struct {
		name     string
		deadband float32
	}{
		{name: "default"},
		{name: "percent", deadband: 2.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			group := &iopcItemMgt{VTable: &iopcItemMgtVTable{
				AddItems: syscall.NewCallback(func(_, count, definitions, resultsOut, errorsOut uintptr) uintptr {
					growCOMCallbackStack(96)
					if count != 1 {
						return eInvalidArg
					}
					definition := (*opcItemDef)(comPointer(definitions))
					if definition.ItemID == nil {
						return eInvalidArg
					}
					resolved, err := decodeTaskString(definition.ItemID, 128)
					if err != nil || resolved != itemID || definition.Active != opcActiveState ||
						definition.ClientHandle != 1 || definition.RequestedDataType != uint16(VTEmpty) {
						return eInvalidArg
					}
					results := copyCOMTestArray([]opcItemResult{{
						ServerHandle: 101, CanonicalDataType: uint16(VTR4), AccessRights: 3,
					}})
					return replyCOMTestArrays(resultsOut, errorsOut, results, copyCOMTestArray([]int32{0}), SOK)
				}),
			}}
			var pin runtime.Pinner
			pin.Pin(group)
			pin.Pin(group.VTable)
			defer pin.Unpin()
			server := &iopcServer{VTable: &iopcServerVTable{
				AddGroup: syscall.NewCallback(func(_, groupName, active, rate, client, bias, deadband, lcid, handleOut, rateOut, iid, itemOut uintptr) uintptr {
					growCOMCallbackStack(32)
					resolved, err := decodeTaskString((*uint16)(comPointer(groupName)), 128)
					if err != nil || resolved != name || active != 1 || rate != 200 || client != 2 ||
						bias != 0 || lcid != 0 || *(*guid)(comPointer(iid)) != iidIOPCItemMgt {
						return eInvalidArg
					}
					if tc.deadband == 0 {
						if deadband != 0 {
							return eInvalidArg
						}
					} else if deadband == 0 || *(*float32)(comPointer(deadband)) != tc.deadband {
						return eInvalidArg
					}
					*(*uint32)(comPointer(handleOut)) = 11
					*(*uint32)(comPointer(rateOut)) = 250
					*(**iopcItemMgt)(comPointer(itemOut)) = group
					return sOK
				}),
			}}
			handle, rate, items, err := addSubscriptionGroup(server, name, 200*time.Millisecond, tc.deadband, 2)
			if err != nil || handle != 11 || rate != 250 || items != group {
				t.Fatalf("AddGroup = %d, %d, %p, %v", handle, rate, items, err)
			}
			session := &daThreadSession{generation: 3}
			handles, attempts, err := session.addActiveItems(items, []DAItemID{itemID})
			if err != nil || !slices.Equal(handles, []uint32{1}) || len(attempts) != 1 {
				t.Fatalf("AddItems = %v, %v, %v", handles, attempts, err)
			}
			attempt := attempts[0]
			want := itemRegistration{
				ItemID: itemID, ServerHandle: 101, CanonicalType: VTR4, Generation: 3, Sequence: 1,
				AccessRights: DAAccessRights{Raw: 3, Read: true, Write: true},
			}
			if !attempt.ok || !attempt.hresultSet || attempt.hresult != SOK || attempt.registration != want {
				t.Fatalf("AddItems registration = %+v, want %+v", attempt, want)
			}
		})
	}
}

func TestBrowseEnumerationKeepsItsOutputsAcrossCOMReentry(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const name = "Pump Ω"
	calls := 0
	enumerator := &iEnumString{VTable: &iEnumStringVTable{
		Next: syscall.NewCallback(func(_, count, nameOut, fetchedOut uintptr) uintptr {
			growCOMCallbackStack(64)
			calls++
			if count != 1 || *(*uint32)(comPointer(fetchedOut)) != 0 ||
				*(**uint16)(comPointer(nameOut)) != nil {
				return eInvalidArg
			}
			if calls == 2 {
				return callResult(SFalse)
			}
			value := copyCOMTestArray(append(utf16.Encode([]rune(name)), 0))
			if value == nil {
				return uintptr(0x8007000E) // E_OUTOFMEMORY
			}
			*(**uint16)(comPointer(nameOut)) = (*uint16)(value)
			*(*uint32)(comPointer(fetchedOut)) = 1
			return sOK
		}),
	}}
	var pin runtime.Pinner
	pin.Pin(enumerator)
	pin.Pin(enumerator.VTable)
	defer pin.Unpin()
	browse := &iopcBrowseServerAddressSpace{VTable: &iopcBrowseServerAddressSpaceVTable{
		BrowseOPCItemIDs: syscall.NewCallback(func(_, filter, _, _, _, enumOut uintptr) uintptr {
			growCOMCallbackStack(16)
			if filter != opcBrowseLeaf {
				return eInvalidArg
			}
			*(**iEnumString)(comPointer(enumOut)) = enumerator
			return sOK
		}),
	}}
	names, err := browse.enumerateNames(opcBrowseLeaf, 2, 128)
	if err != nil || calls != 2 || !slices.Equal(names, []string{name}) {
		t.Fatalf("enumerateNames = %v, %v, calls = %d", names, err, calls)
	}
}

func TestPropertyReadArgumentsSurviveCOMReentry(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const itemID = "Pump Ω.Hold"
	ids := []PropertyID{5001, 5002}
	session := &daThreadSession{
		properties: &iopcItemProperties{VTable: &iopcItemPropertiesVTable{
			GetItemProperties: syscall.NewCallback(func(_, name, count, propertyIDs, dataOut, errorsOut uintptr) uintptr {
				growCOMCallbackStack(64)
				resolved, err := decodeTaskString((*uint16)(comPointer(name)), 128)
				if err != nil || resolved != itemID || count != 2 {
					return eInvalidArg
				}
				requested := unsafe.Slice((*uint32)(comPointer(propertyIDs)), int(count))
				if requested[0] != uint32(ids[0]) || requested[1] != uint32(ids[1]) {
					return eInvalidArg
				}
				samples := []variant{{VT: uint16(VTI4)}, {}}
				binary.LittleEndian.PutUint32(samples[0].Data[:], 71)
				statuses := []int32{0, int32(ENotImpl)}
				return replyCOMTestArrays(dataOut, errorsOut, copyCOMTestArray(samples), copyCOMTestArray(statuses), SFalse)
			}),
		}},
	}
	values, err := session.getItemProperties(ItemPropertiesRequest{ItemID: itemID, Properties: ids}, DefaultLimits())
	if err != nil || len(values) != 2 {
		t.Fatalf("GetItemProperties = %+v, %v", values, err)
	}
	first, second := values[0], values[1]
	if first.ID != ids[0] || !first.OK || !first.HRESULTPresent || first.HRESULT != SOK ||
		!first.ValuePresent || !first.VarTypePresent || first.VarType != VTI4 || first.Value != int32(71) ||
		second.ID != ids[1] || second.OK || !second.HRESULTPresent || second.HRESULT != ENotImpl || second.ValuePresent {
		t.Fatalf("GetItemProperties lost result ordering or metadata: %+v", values)
	}
}
