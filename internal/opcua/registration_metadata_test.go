package opcua

import (
	"context"
	"testing"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestDirectReadRefreshesAccessAfterSourceReregistersItem(t *testing.T) {
	const item opcda.DAItemID = "Vendor/Tag"
	canonical := opcda.VTI4
	original := &opcda.DAAccessRights{Raw: 1, Read: true}
	current := &opcda.DAAccessRights{Raw: 3, Read: true, Write: true}
	runtime := &stubRuntime{
		connectionGeneration: 1,
		writeResults:         []opcda.WriteResult{{ItemID: item, HRESULTPresent: true}},
	}
	space := testAddressSpace(t)
	service := dataServiceWithOneDAItem(t, space, runtime)
	ctx := context.Background()
	now := time.Now().UTC()
	id := ItemNodeID(item)

	read := func(daResult opcda.ReadResult, want StatusCode) {
		t.Helper()
		runtime.readResults = []opcda.ReadResult{daResult}
		response, err := service.Read(ctx, readRequestFor(readValue(id)), now)
		if err != nil || len(response.Results) != 1 || response.Results[0].Status != want {
			t.Fatalf("Read status differs, response %v, err %v", response.Header.ServiceResult, err)
		}
	}
	initial := opcda.ReadResult{
		ItemID: item, CanonicalType: &canonical, HRESULTPresent: true, AccessRights: original,
		RegistrationVersion: opcda.ItemRegistrationVersion{ConnectionGeneration: 1, Sequence: 1},
		Value:               &opcda.DAValue{ItemID: item, VarType: canonical, Value: int32(3), QualityRaw: QualityGood},
	}
	read(initial, StatusGood)
	read(opcda.ReadResult{ItemID: item, CanonicalType: &canonical, HRESULTPresent: true, HRESULT: OPCEInvalidHandle, AccessRights: original, RegistrationVersion: initial.RegistrationVersion}, StatusBadNodeIdUnknown)
	reregistered := initial
	reregistered.AccessRights = current
	reregistered.RegistrationVersion.Sequence = 2
	read(reregistered, StatusGood)

	response, err := service.Read(ctx, readRequestFor(ReadValueID{NodeID: id, AttributeID: AttributeAccessLevel}), now)
	if err != nil || len(response.Results) != 1 {
		t.Fatalf("AccessLevel read failed: %v", err)
	}
	if got := response.Results[0].Value.Value; got != AccessLevelCurrentRead|AccessLevelCurrentWrite {
		t.Errorf("the current registration's rights were not reflected in AccessLevel: %v", got)
	}
	write, err := service.Write(ctx, directWriteForTest(item, AttributeValue), now)
	if err != nil || len(write.Results) != 1 || write.Results[0] != StatusGood || runtime.writeCalls != 1 {
		t.Errorf("an explicit typed Write did not reach DA after re-registration: results %v, calls %d, err %v", write.Results, runtime.writeCalls, err)
	}
}

func TestDirectWriteRefreshesAccessFromTheCurrentRegistration(t *testing.T) {
	const item opcda.DAItemID = "Vendor/Tag"
	canonical := opcda.VTI4
	oldRights := opcda.DAAccessRights{Raw: 2, Write: true}
	oldVersion := opcda.ItemRegistrationVersion{ConnectionGeneration: 1, Sequence: 1}
	newVersion := opcda.ItemRegistrationVersion{ConnectionGeneration: 1, Sequence: 2}
	runtime := &stubRuntime{
		connectionGeneration: 1,
		readResults: []opcda.ReadResult{{
			ItemID: item, HRESULT: OPCEBadRights, HRESULTPresent: true,
			CanonicalType: &canonical, AccessRights: &oldRights, RegistrationVersion: oldVersion,
		}},
	}
	service := dataServiceWithOneDAItem(t, testAddressSpace(t), runtime)
	ctx := context.Background()
	now := time.Now().UTC()
	id := ItemNodeID(item)
	read, err := service.Read(ctx, readRequestFor(readValue(id)), now)
	if err != nil || len(read.Results) != 1 || read.Results[0].Status != StatusBadNotReadable {
		t.Fatalf("initial Read returned %v, error %v", read.Results, err)
	}

	runtime.writeResults = []opcda.WriteResult{{
		ItemID: item, HRESULT: OPCEInvalidHandle, HRESULTPresent: true,
		CanonicalType: canonical, AccessRights: oldRights, RegistrationVersion: oldVersion,
	}}
	write := func(want StatusCode, calls int) {
		t.Helper()
		response, err := service.Write(ctx, directWriteForTest(item, AttributeValue), now)
		if err != nil || len(response.Results) != 1 || response.Results[0] != want || runtime.writeCalls != calls {
			t.Fatalf("Write returned %v, calls %d, error %v, want %s and %d calls", response.Results, runtime.writeCalls, err, want.Hex(), calls)
		}
	}
	write(StatusBadNodeIdUnknown, 1)
	newRights := opcda.DAAccessRights{Raw: 3, Read: true, Write: true}
	runtime.writeResults = []opcda.WriteResult{{
		ItemID: item, HRESULTPresent: true, CanonicalType: canonical,
		AccessRights: newRights, RegistrationVersion: newVersion,
	}}
	write(StatusGood, 2)

	runtime.readResults = []opcda.ReadResult{{
		ItemID: item, HRESULTPresent: true, CanonicalType: &canonical,
		AccessRights: &newRights, RegistrationVersion: newVersion,
		Value: &opcda.DAValue{ItemID: item, VarType: canonical, Value: int32(2), QualityRaw: QualityGood},
	}}
	read, err = service.Read(ctx, readRequestFor(readValue(id)), now)
	if err != nil || len(read.Results) != 1 || read.Results[0].Status != StatusGood || runtime.readCalls != 2 {
		t.Errorf("Read after Write re-registration returned %v, calls %d, error %v", read.Results, runtime.readCalls, err)
	}
}

func TestOlderDARegistrationCannotReplaceConfirmedMetadata(t *testing.T) {
	const item opcda.DAItemID = "Vendor/Tag"
	space := testAddressSpace(t)
	id := ItemNodeID(item)
	if _, ok := space.ResolveVariable(id, 1); !ok {
		t.Fatal("could not reserve the item")
	}
	readOnly := &opcda.DAAccessRights{Raw: 1, Read: true}
	readWrite := &opcda.DAAccessRights{Raw: 3, Read: true, Write: true}
	earlier := opcda.ReadResult{
		ItemID: item, CanonicalType: varType(opcda.VTI4), AccessRights: readOnly,
		RegistrationVersion: opcda.ItemRegistrationVersion{ConnectionGeneration: 2, Sequence: 1},
	}
	latest := opcda.ReadResult{
		ItemID: item, CanonicalType: varType(opcda.VTR4), AccessRights: readWrite,
		RegistrationVersion: opcda.ItemRegistrationVersion{ConnectionGeneration: 2, Sequence: 2},
	}
	space.LearnFromRead(id, earlier, 2)
	// The source's registration identifies the connection that processed Read.
	space.LearnFromRead(id, latest, 1)
	// A delayed notification or Browse can still carry the earlier facts.
	space.LearnFromRead(id, earlier, 2)
	if _, _, err := space.populateBranch(nil, nil, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: "Tag", ItemID: itemID(string(item)),
		CanonicalType: earlier.CanonicalType, AccessRights: earlier.AccessRights,
	}}, 1, 2); err != nil {
		t.Fatal(err)
	}
	earlier.RegistrationVersion = opcda.ItemRegistrationVersion{ConnectionGeneration: 1, Sequence: 99}
	space.LearnFromRead(id, earlier, 2)

	node, ok := space.Node(id)
	if !ok || !node.DataType.Equal(NumericNodeID(0, NodeIDFloat)) ||
		node.AccessLevel != AccessLevelCurrentRead|AccessLevelCurrentWrite || node.accessGeneration != 2 {
		t.Fatal("an earlier registration replaced current type or access metadata")
	}
}
