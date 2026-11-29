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

func TestInvalidHandleLetsNextExplicitWriteUseCurrentType(t *testing.T) {
	const item opcda.DAItemID = "Vendor/Setpoint"
	oldType := opcda.VTI4
	oldRights := opcda.DAAccessRights{Raw: 2, Write: true}
	oldVersion := opcda.ItemRegistrationVersion{ConnectionGeneration: 1, Sequence: 1}
	runtime := &stubRuntime{
		connectionGeneration: 1,
		readResults: []opcda.ReadResult{{
			ItemID: item, HRESULT: OPCEBadRights, HRESULTPresent: true,
			CanonicalType: &oldType, AccessRights: &oldRights, RegistrationVersion: oldVersion,
		}},
		writeResults: []opcda.WriteResult{{
			ItemID: item, HRESULT: OPCEInvalidHandle, HRESULTPresent: true,
			CanonicalType: oldType, AccessRights: oldRights, RegistrationVersion: oldVersion,
		}},
	}
	space := testAddressSpace(t)
	service := dataServiceWithOneDAItem(t, space, runtime)
	ctx := context.Background()
	now := time.Now().UTC()
	id := ItemNodeID(item)
	read, err := service.Read(ctx, readRequestFor(readValue(id)), now)
	if err != nil || len(read.Results) != 1 || read.Results[0].Status != StatusBadNotReadable {
		t.Fatalf("Read of the write-only item returned %v, error %v", read.Results, err)
	}
	write, err := service.Write(ctx, directWriteForTest(item, AttributeValue), now)
	if err != nil || len(write.Results) != 1 || write.Results[0] != StatusBadNodeIdUnknown || runtime.writeCalls != 1 {
		t.Fatalf("Write with the old registration returned %v, calls %d, error %v", write.Results, runtime.writeCalls, err)
	}

	node, exists := space.Node(id)
	if !exists || node.DataTypeKnown || node.AccessRightsKnown || node.canonicalType != nil {
		t.Fatal("the retired registration still decides the type or access level")
	}
	space.LearnFromRead(id, opcda.ReadResult{
		ItemID: item, CanonicalType: &oldType, AccessRights: &oldRights, RegistrationVersion: oldVersion,
	}, 1)
	node, _ = space.Node(id)
	if node.DataTypeKnown || node.AccessRightsKnown {
		t.Fatal("a delayed sample restored metadata after the registration was retired")
	}

	if _, _, err := space.populateBranch(nil, nil, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: "Setpoint", ItemID: itemID(string(item)),
		CanonicalType: &oldType, AccessRights: &oldRights,
	}}, 1, 1); err != nil {
		t.Fatal(err)
	}
	node, _ = space.Node(id)
	if node.DataTypeKnown || node.AccessRightsKnown {
		t.Fatal("Browse restored metadata from the retired registration")
	}

	// A later explicit request supplies the VARTYPE of the replacement item.
	runtime.writeResults = []opcda.WriteResult{{
		ItemID: item, HRESULTPresent: true, CanonicalType: opcda.VTR4, AccessRights: oldRights,
		RegistrationVersion: opcda.ItemRegistrationVersion{ConnectionGeneration: 1, Sequence: 2},
	}}
	request := directWriteForTest(item, AttributeValue)
	request.NodesToWrite[0].Value.Value = Variant{Type: BuiltInFloat, Value: float32(2)}
	write, err = service.Write(ctx, request, now)
	if err != nil || len(write.Results) != 1 || write.Results[0] != StatusGood || runtime.writeCalls != 2 {
		t.Errorf("the next explicit Write did not reach DA with the replacement type: results %v, calls %d, error %v", write.Results, runtime.writeCalls, err)
	}
}

func TestInvalidHandleFromEarlierRegistrationKeepsCurrentMetadata(t *testing.T) {
	const item opcda.DAItemID = "Vendor/Setpoint"
	currentType := opcda.VTR4
	currentRights := &opcda.DAAccessRights{Raw: 3, Read: true, Write: true}
	currentVersion := opcda.ItemRegistrationVersion{ConnectionGeneration: 1, Sequence: 2}
	runtime := &stubRuntime{
		connectionGeneration: 1,
		readResults: []opcda.ReadResult{{
			ItemID: item, CanonicalType: &currentType, AccessRights: currentRights,
			HRESULTPresent: true, RegistrationVersion: currentVersion,
			Value: &opcda.DAValue{ItemID: item, VarType: currentType, Value: float32(1), QualityRaw: QualityGood},
		}},
		writeResults: []opcda.WriteResult{{
			ItemID: item, HRESULTPresent: true, HRESULT: OPCEInvalidHandle,
			RegistrationVersion: opcda.ItemRegistrationVersion{ConnectionGeneration: 1, Sequence: 1},
		}},
	}
	space := testAddressSpace(t)
	service := dataServiceWithOneDAItem(t, space, runtime)
	ctx := context.Background()
	now := time.Now().UTC()
	id := ItemNodeID(item)
	read, err := service.Read(ctx, readRequestFor(readValue(id)), now)
	if err != nil || len(read.Results) != 1 || read.Results[0].Status != StatusGood {
		t.Fatalf("Read returned %v, error %v", read.Results, err)
	}
	request := directWriteForTest(item, AttributeValue)
	request.NodesToWrite[0].Value.Value = Variant{Type: BuiltInFloat, Value: float32(2)}
	write, err := service.Write(ctx, request, now)
	if err != nil || len(write.Results) != 1 || write.Results[0] != StatusBadNodeIdUnknown {
		t.Fatalf("Write returned %v, error %v", write.Results, err)
	}
	node, ok := space.Node(id)
	if !ok || node.registrationVersion != currentVersion || !node.DataTypeKnown || !node.AccessRightsKnown {
		t.Fatal("an invalid handle for the earlier registration cleared the current metadata")
	}
}

func TestInvalidHandleFromReadRetiresRegistrationMetadata(t *testing.T) {
	const item opcda.DAItemID = "Vendor/ReadOnly"
	originalType := opcda.VTI4
	newType := opcda.VTR4
	readOnly := &opcda.DAAccessRights{Raw: 1, Read: true}
	original := opcda.ItemRegistrationVersion{ConnectionGeneration: 1, Sequence: 1}
	replacement := opcda.ItemRegistrationVersion{ConnectionGeneration: 1, Sequence: 2}
	runtime := &stubRuntime{connectionGeneration: 1}
	space := testAddressSpace(t)
	service := dataServiceWithOneDAItem(t, space, runtime)
	ctx := context.Background()
	now := time.Now().UTC()
	id := ItemNodeID(item)

	read := func(source opcda.ReadResult, want StatusCode) {
		t.Helper()
		runtime.readResults = []opcda.ReadResult{source}
		response, err := service.Read(ctx, readRequestFor(readValue(id)), now)
		if err != nil || len(response.Results) != 1 || response.Results[0].Status != want {
			t.Fatalf("Read returned %v, error %v, want %s", response.Results, err, want.Hex())
		}
	}
	read(opcda.ReadResult{
		ItemID: item, CanonicalType: &originalType, AccessRights: readOnly,
		HRESULTPresent: true, RegistrationVersion: original,
		Value: &opcda.DAValue{ItemID: item, VarType: originalType, Value: int32(1), QualityRaw: QualityGood},
	}, StatusGood)
	read(opcda.ReadResult{
		ItemID: item, CanonicalType: &originalType, AccessRights: readOnly,
		HRESULTPresent: true, HRESULT: OPCEInvalidHandle, RegistrationVersion: original,
	}, StatusBadNodeIdUnknown)
	node, exists := space.Node(id)
	if !exists || node.DataTypeKnown || node.AccessRightsKnown || node.registrationVersion != original {
		t.Fatal("Read did not retire the registration's type and access metadata")
	}
	read(opcda.ReadResult{
		ItemID: item, CanonicalType: &newType, AccessRights: readOnly,
		HRESULTPresent: true, RegistrationVersion: replacement,
		Value: &opcda.DAValue{ItemID: item, VarType: newType, Value: float32(1), QualityRaw: QualityGood},
	}, StatusGood)
	node, exists = space.Node(id)
	if !exists || !node.DataTypeKnown || !node.DataType.Equal(NumericNodeID(0, NodeIDFloat)) ||
		!node.AccessRightsKnown || node.registrationVersion != replacement || runtime.readCalls != 3 {
		t.Fatal("the next explicit Read did not learn the replacement registration")
	}
}

func TestRetiredAnalogMetadataCannotAuthorizePercentDeadband(t *testing.T) {
	const item opcda.DAItemID = "Test/Int32"
	id := ItemNodeID(item)
	rangeID := ItemPropertyNodeID(item, "EURange")
	rights := &opcda.DAAccessRights{Raw: 3, Read: true, Write: true}
	initial := opcda.ReadResult{
		ItemID: item, CanonicalType: varType(opcda.VTI4), AccessRights: rights, HRESULTPresent: true,
		RegistrationVersion: opcda.ItemRegistrationVersion{ConnectionGeneration: 1, Sequence: 2},
		Value:               &opcda.DAValue{ItemID: item, VarType: opcda.VTI4, Value: int32(1), QualityRaw: QualityGood},
	}
	invalid := initial
	invalid.HRESULT = OPCEInvalidHandle
	invalid.Value = nil
	replaced := initial
	replaced.RegistrationVersion.Sequence++
	replaced.CanonicalType = varType(opcda.VTBSTR)
	replaced.Value = &opcda.DAValue{ItemID: item, VarType: opcda.VTBSTR, Value: "ready", QualityRaw: QualityGood}
	for _, testCase := range []struct {
		name   string
		result opcda.ReadResult
		status StatusCode
	}{
		{"invalid handle", invalid, StatusBadNodeIdUnknown},
		{"different canonical type", replaced, StatusGood},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := context.Background()
			runtime := &subscribingRuntime{stubRuntime: stubRuntime{connectionGeneration: 1}}
			subscriptions, space := testSubscriptionService(t, runtime)
			data := dataServiceWithOneDAItem(t, space, runtime)
			read := func(result opcda.ReadResult, want StatusCode) {
				t.Helper()
				runtime.readResults = []opcda.ReadResult{result}
				response, err := data.Read(ctx, readRequestFor(readValue(id)), channelEpoch)
				if err != nil || len(response.Results) != 1 || response.Results[0].Status != want {
					t.Fatalf("Read status = %v, error = %v, want %s", response.Results, err, want.Hex())
				}
			}
			earlier := initial
			earlier.RegistrationVersion.Sequence--
			read(earlier, StatusGood)

			available := []opcda.AvailableProperty{{ID: opcda.PropertyLowEU}, {ID: opcda.PropertyHighEU}}
			if _, err := space.attachItemProperties(item, available, itemPropertyFacts{}, testNodeBudget, 1, nil); err != nil {
				t.Fatal(err)
			}
			read(initial, StatusGood)
			browse, err := NewBrowseService(space, DefaultBrowseLimits())
			if err != nil {
				t.Fatal(err)
			}
			entry := requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 0), id)
			if entry.TypeDefinition.NodeID.Numeric != NodeIDAnalogItemType {
				t.Fatal("the initial item did not have its discovered AnalogItemType")
			}
			if _, exists := space.Node(rangeID); !exists {
				t.Fatal("the initial item did not have its discovered EURange")
			}

			read(testCase.result, testCase.status)
			response, err := subscriptions.CreateMonitoredItems(ctx, testSession, CreateMonitoredItemsRequest{
				Header:             RequestHeader{AdditionalHeader: NullExtensionObject()},
				SubscriptionID:     createSubscription(t, subscriptions),
				TimestampsToReturn: TimestampsBoth,
				ItemsToCreate: []MonitoredItemCreateRequest{{
					ItemToMonitor:  readValue(id),
					MonitoringMode: MonitoringModeReporting,
					RequestedParameters: MonitoringParameters{
						ClientHandle: 40, SamplingInterval: 250, QueueSize: 1,
						Filter: dataChangeFilter(t, DataChangeTriggerStatusValue, DeadbandPercent, 5),
					},
				}},
			}, channelEpoch)
			if err != nil || len(response.Results) != 1 || response.Results[0].StatusCode != StatusBadDeadbandFilterInvalid {
				t.Errorf("CreateMonitoredItems results = %v, error = %v, want Bad_DeadbandFilterInvalid", response.Results, err)
			}
			if len(runtime.subscribeRequests()) != 0 {
				t.Error("the previous EURange authorized a new DA group")
			}
			entry = requireBrowseTarget(t, browseAt(t, browse, space.SourceFolderID(), 0), id)
			if entry.TypeDefinition.NodeID.Numeric != NodeIDDataItemType {
				t.Error("the parent Browse still reports the previous AnalogItemType")
			}
			if _, exists := space.Node(rangeID); exists {
				t.Error("the previous EURange node is still published")
			}
		})
	}
}

func TestWriteAfterReconnectUsesTheCurrentCanonicalType(t *testing.T) {
	const item opcda.DAItemID = "Vendor/Reconfigured"
	id := ItemNodeID(item)
	rights := opcda.DAAccessRights{Raw: 3, Read: true, Write: true}
	oldType := opcda.VTI4 | opcda.VTArray
	runtime := &stubRuntime{
		connectionGeneration: 1,
		readResults: []opcda.ReadResult{{
			ItemID: item, CanonicalType: &oldType, AccessRights: &rights, HRESULTPresent: true,
			RegistrationVersion: opcda.ItemRegistrationVersion{ConnectionGeneration: 1, Sequence: 1},
			Value: &opcda.DAValue{
				ItemID: item, VarType: oldType, QualityRaw: QualityGood,
				Value: daArray(opcda.VTI4, []opcda.DADimension{{Length: 1}}, int32(1)),
			},
		}},
		writeResults: []opcda.WriteResult{{
			ItemID: item, HRESULTPresent: true, CanonicalType: opcda.VTR4, AccessRights: rights,
			RegistrationVersion: opcda.ItemRegistrationVersion{ConnectionGeneration: 2, Sequence: 1},
		}},
	}
	space := testAddressSpace(t)
	service := dataServiceWithOneDAItem(t, space, runtime)
	ctx := context.Background()
	read, err := service.Read(ctx, readRequestFor(readValue(id)), channelEpoch)
	if err != nil || len(read.Results) != 1 || read.Results[0].Status != StatusGood {
		t.Fatalf("initial array Read failed, error %v", err)
	}
	metadata := func(wantType uint32, wantRank int32) {
		t.Helper()
		response, err := service.Read(ctx, readRequestFor(
			ReadValueID{NodeID: id, AttributeID: AttributeDataType},
			ReadValueID{NodeID: id, AttributeID: AttributeValueRank},
		), channelEpoch)
		if err != nil || len(response.Results) != 2 {
			t.Fatalf("reading type attributes: %v", err)
		}
		gotType, ok := response.Results[0].Value.Value.(NodeID)
		if !ok || response.Results[0].Status != StatusGood || !gotType.Equal(NumericNodeID(0, wantType)) {
			t.Errorf("DataType = %v, want %d", response.Results[0].Value.Value, wantType)
		}
		if response.Results[1].Status != StatusGood || response.Results[1].Value.Value != wantRank {
			t.Errorf("ValueRank = %v, want %d", response.Results[1].Value.Value, wantRank)
		}
	}
	metadata(NodeIDInt32, ValueRankOneOrMoreDimensions)

	runtime.connectionGeneration = 2
	metadata(NodeIDBaseDataType, ValueRankAny)
	request := directWriteForTest(item, AttributeValue)
	request.NodesToWrite[0].Value.Value = Variant{Type: BuiltInFloat, Value: float32(1)}
	write, err := service.Write(ctx, request, channelEpoch)
	if err != nil || len(write.Results) != 1 || write.Results[0] != StatusGood || runtime.writeCalls != 1 {
		t.Fatalf("explicit scalar Write after reconnect returned %v after %d source calls, error %v", write.Results, runtime.writeCalls, err)
	}
	if len(runtime.writeItems) != 1 || runtime.writeItems[0].ItemID != item || runtime.writeItems[0].VarType != opcda.VTR4 {
		t.Fatal("the explicit Write did not carry the exact new type and item")
	}
	metadata(NodeIDFloat, ValueRankScalar)
}

func TestPropertyMappingUsesTheCurrentConnectionType(t *testing.T) {
	const item opcda.DAItemID = "Vendor/Analog"
	id := ItemNodeID(item)
	runtime := &stubRuntime{
		connectionGeneration: 1,
		available: map[string][]opcda.AvailableProperty{
			string(item): {
				{ID: opcda.PropertyLowEU, VarType: opcda.VTR8},
				{ID: opcda.PropertyHighEU, VarType: opcda.VTR8},
			},
		},
	}
	populator, space := newTestPopulator(t, runtime, DefaultPopulationLimits())
	entries := []opcda.BrowseEntry{{Kind: opcda.BrowseEntryItem, Name: "Analog", ItemID: itemID(string(item))}}
	if _, _, err := space.populateBranch(nil, nil, entries, testNodeBudget, 1); err != nil {
		t.Fatal(err)
	}
	initial := opcda.ReadResult{
		ItemID: item, CanonicalType: varType(opcda.VTR4),
		RegistrationVersion: opcda.ItemRegistrationVersion{ConnectionGeneration: 1, Sequence: 1},
	}
	space.LearnFromRead(id, initial, 1)
	discover := func(wantType uint32, wantCalls int) {
		t.Helper()
		if err := populator.EnsureItemProperties(context.Background(), item, channelEpoch); err != nil {
			t.Fatal(err)
		}
		node, exists := space.Node(id)
		if !exists || node.TypeDefinition.Numeric != wantType || runtime.availableCalls != wantCalls {
			t.Fatalf("the property mapping did not report type %d after %d calls", wantType, wantCalls)
		}
	}
	discover(NodeIDAnalogItemType, 1)

	runtime.connectionGeneration = 2
	if _, _, err := space.populateBranch(nil, nil, entries, testNodeBudget, 2); err != nil {
		t.Fatal(err)
	}
	discover(NodeIDDataItemType, 2)
	initial.RegistrationVersion.ConnectionGeneration = 2
	space.LearnFromRead(id, initial, 2)
	discover(NodeIDAnalogItemType, 3)
}
