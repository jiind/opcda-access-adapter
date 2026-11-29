//go:build windows

package opcda

import (
	"context"
	"encoding/binary"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"unicode/utf16"
	"unsafe"
)

const invalidSyncHandle HRESULT = -1073479679 // OPC_E_INVALIDHANDLE
const changingFixtureItemID = "Changing.Item"

func TestSyncIORevalidatesAnInvalidHandleOnTheNextRequest(t *testing.T) {
	for _, operation := range []string{"Read", "Write"} {
		t.Run(operation, func(t *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			fixture := newSyncHandleFixture()
			ctx := context.Background()
			limits := DefaultLimits().ArrayLimits()
			items := []DAItemID{changingFixtureItemID, "Stable.Item"}

			perform := func() []HRESULT {
				t.Helper()
				if operation == "Read" {
					results, err := fixture.session.readDevice(ctx, items, limits)
					if err != nil || len(results) != len(items) {
						t.Fatalf("Read returned %d results, err = %v", len(results), err)
					}
					for i, result := range results {
						valuePresent := result.Value != nil
						if result.ItemID != items[i] || !result.HRESULTPresent || valuePresent != result.HRESULT.Succeeded() {
							t.Fatalf("Read lost the expected item result at position %d", i)
						}
					}
					return []HRESULT{results[0].HRESULT, results[1].HRESULT}
				}
				writes := []WriteItem{
					{ItemID: items[0], VarType: VTI4, Value: int32(11)},
					{ItemID: items[1], VarType: VTI4, Value: int32(12)},
				}
				results, err := fixture.session.writeValues(ctx, writes, limits)
				if err != nil || len(results) != len(items) {
					t.Fatalf("Write returned %d results, err = %v", len(results), err)
				}
				for i, result := range results {
					if result.ItemID != items[i] || !result.HRESULTPresent {
						t.Fatalf("Write lost the expected item result at position %d", i)
					}
				}
				return []HRESULT{results[0].HRESULT, results[1].HRESULT}
			}

			if got := perform(); !slices.Equal(got, []HRESULT{invalidSyncHandle, SOK}) {
				t.Fatalf("first request returned HRESULTs %v, want OPC_E_INVALIDHANDLE and S_OK", got)
			}
			if fixture.adds != 0 || len(fixture.calls) != 1 || !slices.Equal(fixture.calls[0], []uint32{11, 12}) {
				t.Fatal("the request that got the invalid handle was retried")
			}
			if got := perform(); !slices.Equal(got, []HRESULT{SOK, SOK}) {
				t.Fatalf("next explicit request returned HRESULTs %v, want both successful", got)
			}
			if fixture.adds != 1 || len(fixture.calls) != 2 || !slices.Equal(fixture.calls[1], []uint32{21, 12}) {
				t.Fatal("the next request did not refresh only the stale handle")
			}
			if fixture.session.registrations.remaining() != 0 {
				t.Fatal("the replacement did not use the original registration slot")
			}
		})
	}
}

type syncHandleFixture struct {
	session *daThreadSession
	adds    int
	calls   [][]uint32
}

func newSyncHandleFixture() *syncHandleFixture {
	cache := newRegistrationCache(2, 1)
	rights := DAAccessRights{Raw: 3, Read: true, Write: true}
	cache.put(itemRegistration{ItemID: changingFixtureItemID, ServerHandle: 11, CanonicalType: VTI4, AccessRights: rights, Generation: 1})
	cache.put(itemRegistration{ItemID: "Stable.Item", ServerHandle: 12, CanonicalType: VTI4, AccessRights: rights, Generation: 1})
	fixture := &syncHandleFixture{session: &daThreadSession{generation: 1, registrations: cache}}
	fixture.session.itemMgt = &iopcItemMgt{VTable: &iopcItemMgtVTable{
		AddItems: syscall.NewCallback(func(_, count, definitions, resultsOut, errorsOut uintptr) uintptr {
			fixture.adds++
			if count != 1 {
				return eInvalidArg
			}
			// Exercise a Go callback that grows the caller's stack while COM
			// still holds its output addresses.
			growSyncFixtureStack(96)
			definition := (*opcItemDef)(comPointer(definitions))
			if definition.ItemID == nil {
				return eInvalidArg
			}
			units := unsafe.Slice(definition.ItemID, len(changingFixtureItemID)+1)
			if units[len(changingFixtureItemID)] != 0 || string(utf16.Decode(units[:len(changingFixtureItemID)])) != changingFixtureItemID {
				return eInvalidArg
			}
			results := copySyncFixtureArray([]opcItemResult{{ServerHandle: 21, CanonicalDataType: uint16(VTI4), AccessRights: 3}})
			errors := copySyncFixtureArray([]int32{0})
			return replySyncFixturePair(resultsOut, errorsOut, results, errors, SOK)
		}),
	}}
	fixture.session.syncIO = &iopcSyncIO{VTable: &iopcSyncIOVTable{
		Read: syscall.NewCallback(func(_, source, count, requested, resultsOut, errorsOut uintptr) uintptr {
			if source != opcDataSourceDevice || count != 2 {
				return eInvalidArg
			}
			growSyncFixtureStack(32)
			handles, itemErrors, overall := fixture.syncResult(count, requested)
			states := make([]opcItemState, len(handles))
			for i, handle := range handles {
				if HRESULT(itemErrors[i]).Succeeded() {
					states[i].Quality = 0xC0
					states[i].Value.VT = uint16(VTI4)
					binary.LittleEndian.PutUint32(states[i].Value.Data[:], handle)
				}
			}
			return replySyncFixturePair(resultsOut, errorsOut, copySyncFixtureArray(states), copySyncFixtureArray(itemErrors), overall)
		}),
		Write: syscall.NewCallback(func(_, count, requested, values, errorsOut uintptr) uintptr {
			if count != 2 {
				return eInvalidArg
			}
			growSyncFixtureStack(32)
			samples := unsafe.Slice((*variant)(comPointer(values)), int(count))
			if samples[0].VT != uint16(VTI4) || samples[1].VT != uint16(VTI4) {
				return eInvalidArg
			}
			_, itemErrors, overall := fixture.syncResult(count, requested)
			pointer := copySyncFixtureArray(itemErrors)
			if pointer == nil {
				return uintptr(0x8007000E) // E_OUTOFMEMORY
			}
			*(*unsafe.Pointer)(comPointer(errorsOut)) = pointer
			return callResult(overall)
		}),
	}}
	return fixture
}

//go:noinline
func growSyncFixtureStack(depth int) byte {
	var page [4096]byte
	if depth == 0 {
		return touchSyncFixturePage(&page)
	}
	return growSyncFixtureStack(depth-1) ^ touchSyncFixturePage(&page)
}

//go:noinline
func touchSyncFixturePage(page *[4096]byte) byte {
	page[0]++
	return page[0]
}

func (fixture *syncHandleFixture) syncResult(count, requested uintptr) ([]uint32, []int32, HRESULT) {
	handles := slices.Clone(unsafe.Slice((*uint32)(comPointer(requested)), int(count)))
	fixture.calls = append(fixture.calls, handles)
	errors := make([]int32, len(handles))
	overall := SOK
	for i, handle := range handles {
		if handle == 11 {
			errors[i] = int32(invalidSyncHandle)
			overall = SFalse
		}
	}
	return handles, errors, overall
}

func copySyncFixtureArray[T any](values []T) unsafe.Pointer {
	address, _, _ := ole32.NewProc("CoTaskMemAlloc").Call(uintptr(len(values)) * unsafe.Sizeof(values[0]))
	if address == 0 {
		return nil
	}
	pointer := comPointer(address)
	copy(unsafe.Slice((*T)(pointer), len(values)), values)
	return pointer
}

func replySyncFixturePair(resultsOut, errorsOut uintptr, results, itemErrors unsafe.Pointer, result HRESULT) uintptr {
	if results == nil || itemErrors == nil {
		coTaskMemFree(results)
		coTaskMemFree(itemErrors)
		return uintptr(0x8007000E) // E_OUTOFMEMORY
	}
	*(*unsafe.Pointer)(comPointer(resultsOut)) = results
	*(*unsafe.Pointer)(comPointer(errorsOut)) = itemErrors
	return callResult(result)
}
