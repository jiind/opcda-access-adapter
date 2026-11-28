package opcua

import (
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func connectForResponseLimit(t *testing.T, listener *Listener, transportLimit uint32) (*testClient, ChannelSecurityToken) {
	t.Helper()
	server, conn := net.Pipe()
	served := make(chan struct{})
	go func() {
		defer close(served)
		defer server.Close()
		listener.serveConnection(server)
	}()
	t.Cleanup(func() {
		_ = conn.Close()
		<-served
	})
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	client := &testClient{t: t, conn: conn, limits: DefaultBinaryLimits()}
	client.helloWithMaxMessage(transportLimit)
	channel, err := client.openChannel(0, TokenRequestIssue, 1)
	if err != nil {
		t.Fatal(err)
	}
	return client, channel.SecurityToken
}

func callForResponseLimit(t *testing.T, client *testClient, channel ChannelSecurityToken, requestID uint32, write func(*Encoder)) (uint32, *Decoder) {
	t.Helper()
	encoder, err := NewEncoder(client.limits)
	if err != nil {
		t.Fatal(err)
	}
	write(encoder)
	request, err := encoder.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	identifier, decoder, err := client.callService(channel, requestID, request)
	if err != nil {
		t.Fatalf("request %d did not receive a service response: %v", requestID, err)
	}
	return identifier, decoder
}

func createWithResponseLimit(t *testing.T, client *testClient, channel ChannelSecurityToken, handle, limit uint32) (uint32, *Decoder) {
	t.Helper()
	return callForResponseLimit(t, client, channel, handle, func(encoder *Encoder) {
		encoder.WriteCreateSessionRequest(CreateSessionRequest{
			Header:                  requestHeaderFor(NumericNodeID(0, 0), handle),
			ClientNonce:             testClientNonce(),
			RequestedSessionTimeout: 60_000,
			MaxResponseMessageSize:  limit,
		})
	})
}

func activateWithResponseLimit(t *testing.T, client *testClient, channel ChannelSecurityToken, handle, limit uint32) NodeID {
	t.Helper()
	identifier, decoder := createWithResponseLimit(t, client, channel, handle, limit)
	if identifier != CreateSessionResponseEncodingID {
		t.Fatalf("CreateSession service = %d for limit %d", identifier, limit)
	}
	created, err := decoder.ReadCreateSessionResponse()
	if err != nil || created.Header.ServiceResult != StatusGood {
		t.Fatalf("CreateSession status = %s, error = %v", created.Header.ServiceResult.Hex(), err)
	}
	if _, err := client.activateSession(channel, handle+1, created.AuthenticationToken, NullExtensionObject()); err != nil {
		t.Fatal(err)
	}
	return created.AuthenticationToken
}

func requireResponseSizeFault(t *testing.T, identifier uint32, decoder *Decoder, handle uint32) {
	t.Helper()
	if identifier != ServiceFaultEncodingID {
		t.Fatalf("request %d received service %d, want ServiceFault", handle, identifier)
	}
	header, err := decoder.ReadResponseHeader()
	if err != nil || header.ServiceResult != StatusBadResponseTooLarge || header.RequestHandle != handle || !decoder.Done() {
		t.Fatalf("response fault = %s, handle = %d, error = %v", header.ServiceResult.Hex(), header.RequestHandle, err)
	}
}

func TestCreateSessionResponseLimitRollsBackSession(t *testing.T) {
	config := testListenerConfig()
	config.Endpoint.ApplicationName = strings.Repeat("a", 9_216)
	config.Sessions.MaxSessions = 1
	listener, err := NewListener(config, 1000, 2000)
	if err != nil {
		t.Fatal(err)
	}
	transportClient, transportChannel := connectForResponseLimit(t, listener, 8_192)
	_, err = transportClient.createSession(transportChannel, 2, testClientNonce())
	if !isResponseTooLarge(err) {
		t.Fatalf("transport limit did not refuse CreateSession: %v", err)
	}
	if count := listener.sessions.Count(); count != 0 {
		t.Fatalf("unsent CreateSession left %d sessions", count)
	}

	client, channel := connectForResponseLimit(t, listener, 1<<20)
	for index, limit := range []uint32{8_192, 1} {
		handle := uint32(2 + index)
		identifier, decoder := createWithResponseLimit(t, client, channel, handle, limit)
		requireResponseSizeFault(t, identifier, decoder, handle)
		if count := listener.sessions.Count(); count != 0 {
			t.Fatalf("failed CreateSession left %d sessions", count)
		}
	}
	activateWithResponseLimit(t, client, channel, 4, 16_384)
}

func TestResponseBodyLimitIsPerSessionAndSurvivesReactivation(t *testing.T) {
	listener, err := NewListenerWithRuntime(testListenerConfig(), &stubRuntime{}, 1000, 2000)
	if err != nil {
		t.Fatal(err)
	}
	client, channel := connectForResponseLimit(t, listener, 0)
	read := func(client *testClient, channel ChannelSecurityToken, session NodeID, handle uint32, count int) (uint32, *Decoder) {
		t.Helper()
		return callForResponseLimit(t, client, channel, handle, func(encoder *Encoder) {
			encoder.WriteReadRequest(ReadRequest{
				Header:             requestHeaderFor(session, handle),
				TimestampsToReturn: TimestampsServer,
				NodesToRead:        slices.Repeat([]ReadValueID{readValue(NumericNodeID(0, NodeIDServerStatusState))}, count),
			})
		})
	}
	verifyRead := func(identifier uint32, decoder *Decoder, count int) uint32 {
		t.Helper()
		if identifier != ReadResponseEncodingID {
			t.Fatalf("Read service = %d", identifier)
		}
		response, err := decoder.ReadReadResponse()
		if err != nil || len(response.Results) != count || response.Header.ServiceResult != StatusGood {
			t.Fatalf("Read returned %d results with status %s and error %v", len(response.Results), response.Header.ServiceResult.Hex(), err)
		}
		return uint32(len(decoder.buffer))
	}
	unlimited := activateWithResponseLimit(t, client, channel, 2, 0)
	identifier, decoder := read(client, channel, unlimited, 4, 100)
	size := verifyRead(identifier, decoder, 100)
	exact := activateWithResponseLimit(t, client, channel, 5, size)
	identifier, decoder = read(client, channel, exact, 7, 100)
	if got := verifyRead(identifier, decoder, 100); got != size {
		t.Fatalf("exact-limit body = %d bytes, want %d", got, size)
	}
	limited := activateWithResponseLimit(t, client, channel, 8, size-1)
	identifier, decoder = read(client, channel, limited, 10, 100)
	requireResponseSizeFault(t, identifier, decoder, 10)
	identifier, decoder = read(client, channel, unlimited, 11, 100)
	verifyRead(identifier, decoder, 100)

	_ = client.conn.Close()
	reconnected, nextChannel := connectForResponseLimit(t, listener, 0)
	if _, err := reconnected.activateSession(nextChannel, 2, limited, NullExtensionObject()); err != nil {
		t.Fatal(err)
	}
	identifier, decoder = read(reconnected, nextChannel, limited, 3, 100)
	requireResponseSizeFault(t, identifier, decoder, 3)
	identifier, decoder = read(reconnected, nextChannel, limited, 4, 1)
	verifyRead(identifier, decoder, 1)
}

func TestOversizedBrowseLeavesContinuationPointsUsable(t *testing.T) {
	config := testListenerConfig()
	config.Browse.MaxContinuationPoints = 2
	listener, err := NewListener(config, 1000, 2000)
	if err != nil {
		t.Fatal(err)
	}
	entries := make([]opcda.BrowseEntry, 40)
	for i := range entries {
		name := fmt.Sprintf("Item%03d", i)
		entries[i] = opcda.BrowseEntry{Kind: opcda.BrowseEntryItem, Name: name, ItemID: itemID(name)}
	}
	if err := listener.AddressSpace().PopulateBranch(nil, entries); err != nil {
		t.Fatal(err)
	}
	client, channel := connectForResponseLimit(t, listener, 0)
	session := activateWithResponseLimit(t, client, channel, 2, 1_024)
	browse := func(handle uint32, count int) (uint32, *Decoder) {
		t.Helper()
		return callForResponseLimit(t, client, channel, handle, func(encoder *Encoder) {
			encoder.WriteBrowseRequest(BrowseRequest{
				Header:                        requestHeaderFor(session, handle),
				RequestedMaxReferencesPerNode: 12,
				NodesToBrowse: slices.Repeat([]BrowseDescription{
					browseAll(listener.AddressSpace().SourceFolderID()),
				}, count),
			})
		})
	}
	points := make([][]byte, 0, 2)
	for _, handle := range []uint32{4, 5} {
		identifier, decoder := browse(handle, 1)
		if identifier != BrowseResponseEncodingID {
			t.Fatalf("single Browse service = %d", identifier)
		}
		response, err := decoder.ReadBrowseResponse()
		if err != nil || len(response.Results) != 1 || len(response.Results[0].ContinuationPoint) == 0 {
			t.Fatalf("single Browse did not return a continuation point: %v", err)
		}
		points = append(points, response.Results[0].ContinuationPoint)
	}
	identifier, decoder := browse(6, 2)
	requireResponseSizeFault(t, identifier, decoder, 6)
	next := func(handle uint32, requested [][]byte) (uint32, *Decoder) {
		t.Helper()
		return callForResponseLimit(t, client, channel, handle, func(encoder *Encoder) {
			encoder.WriteBrowseNextRequest(BrowseNextRequest{
				Header: requestHeaderFor(session, handle), ContinuationPoints: requested,
			})
		})
	}
	identifier, decoder = next(7, points)
	requireResponseSizeFault(t, identifier, decoder, 7)
	if count := listener.browse.ContinuationPointCount(); count != 2 {
		t.Fatalf("oversized response left %d points, want the two original points", count)
	}
	for index, point := range points {
		identifier, decoder = next(uint32(8+index), [][]byte{point})
		if identifier != BrowseNextResponseEncodingID {
			t.Fatalf("single BrowseNext service = %d", identifier)
		}
		response, err := decoder.ReadBrowseNextResponse()
		if err != nil || len(response.Results) != 1 || response.Results[0].StatusCode != StatusGood || len(response.Results[0].References) != 12 {
			t.Fatalf("retry with an original point did not return its page: %v", err)
		}
	}
}

func TestWriteWithOversizedResultDoesNotReachDA(t *testing.T) {
	config := testListenerConfig()
	config.DataAccess.MaxNodesPerWrite = 200
	runtime := &stubRuntime{writeResults: []opcda.WriteResult{{HRESULT: opcda.SOK, HRESULTPresent: true}}}
	listener, err := NewListenerWithRuntime(config, runtime, 1000, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if err := listener.AddressSpace().PopulateBranch(nil, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: "Int32", ItemID: itemID("Test/Int32"),
		CanonicalType: varType(opcda.VTI4), AccessRights: &opcda.DAAccessRights{Raw: 3, Read: true, Write: true},
	}}); err != nil {
		t.Fatal(err)
	}
	client, channel := connectForResponseLimit(t, listener, 0)
	session := activateWithResponseLimit(t, client, channel, 2, 512)
	write := func(handle uint32, count int) (uint32, *Decoder) {
		t.Helper()
		return callForResponseLimit(t, client, channel, handle, func(encoder *Encoder) {
			encoder.WriteWriteRequest(WriteRequest{
				Header: requestHeaderFor(session, handle),
				NodesToWrite: slices.Repeat([]WriteValue{{
					NodeID: ItemNodeID("Test/Int32"), AttributeID: AttributeValue,
					Value: DataValue{Value: Variant{Type: BuiltInInt32, Value: int32(42)}},
				}}, count),
			})
		})
	}
	identifier, decoder := write(4, 150)
	requireResponseSizeFault(t, identifier, decoder, 4)
	if runtime.writeCalls != 0 {
		t.Fatalf("oversized Write reached DA %d times", runtime.writeCalls)
	}
	identifier, decoder = write(5, 1)
	if identifier != WriteResponseEncodingID {
		t.Fatalf("single Write service = %d", identifier)
	}
	response, err := decoder.ReadWriteResponse()
	if err != nil || len(response.Results) != 1 || response.Results[0] != StatusGood || runtime.writeCalls != 1 {
		t.Fatalf("single Write did not complete: DA calls = %d, error = %v", runtime.writeCalls, err)
	}
}

func TestPublishAndRepublishRespectSessionResponseLimit(t *testing.T) {
	runtime := &subscribingRuntime{}
	listener, err := NewListenerWithRuntime(testListenerConfig(), runtime, 1000, 2000)
	if err != nil {
		t.Fatal(err)
	}
	const item = "Test/String"
	if err := listener.AddressSpace().PopulateBranch(nil, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: "String", ItemID: itemID(item),
		CanonicalType: varType(opcda.VTBSTR), AccessRights: &opcda.DAAccessRights{Raw: 1, Read: true},
	}}); err != nil {
		t.Fatal(err)
	}
	client, channel := connectForResponseLimit(t, listener, 0)
	session := activateWithResponseLimit(t, client, channel, 2, 1_024)
	identifier, decoder := callForResponseLimit(t, client, channel, 4, func(encoder *Encoder) {
		encoder.WriteCreateSubscriptionRequest(CreateSubscriptionRequest{
			Header: requestHeaderFor(session, 4), RequestedPublishingInterval: 100,
			RequestedMaxKeepAliveCount: 1, PublishingEnabled: true,
		})
	})
	if identifier != CreateSubscriptionResponseEncodingID {
		t.Fatalf("CreateSubscription service = %d", identifier)
	}
	subscription, err := decoder.ReadCreateSubscriptionResponse()
	if err != nil {
		t.Fatal(err)
	}
	monitor := MonitoredItemCreateRequest{
		ItemToMonitor: readValue(ItemNodeID(item)), MonitoringMode: MonitoringModeReporting,
		RequestedParameters: MonitoringParameters{ClientHandle: 1, Filter: NullExtensionObject()},
	}
	createMonitors := func(handle uint32, count int) (uint32, *Decoder) {
		t.Helper()
		return callForResponseLimit(t, client, channel, handle, func(encoder *Encoder) {
			encoder.WriteCreateMonitoredItemsRequest(CreateMonitoredItemsRequest{
				Header: requestHeaderFor(session, handle), SubscriptionID: subscription.SubscriptionID,
				TimestampsToReturn: TimestampsBoth, ItemsToCreate: slices.Repeat([]MonitoredItemCreateRequest{monitor}, count),
			})
		})
	}
	identifier, decoder = createMonitors(5, 50)
	requireResponseSizeFault(t, identifier, decoder, 5)
	if count := len(runtime.subscribeRequests()); count != 0 {
		t.Fatalf("oversized CreateMonitoredItems made %d DA subscribe calls", count)
	}
	identifier, decoder = createMonitors(6, 1)
	if identifier != CreateMonitoredItemsResponseEncodingID {
		t.Fatalf("CreateMonitoredItems service = %d", identifier)
	}
	monitored, err := decoder.ReadCreateMonitoredItemsResponse()
	if err != nil || len(monitored.Results) != 1 || monitored.Results[0].StatusCode != StatusGood {
		t.Fatalf("monitor was not created: %v", err)
	}
	push := func(value string) {
		kind := opcda.VTBSTR
		runtime.latest().push(opcda.SubscriptionValue{
			ItemID: item, VarType: &kind, CanonicalType: &kind, HRESULT: opcda.SOK, HRESULTPresent: true,
			Value: &opcda.DAValue{ItemID: item, VarType: kind, Value: value, QualityRaw: QualityGood},
		})
	}
	publish := func(handle uint32) (uint32, *Decoder) {
		return callForResponseLimit(t, client, channel, handle, func(encoder *Encoder) {
			encoder.WritePublishRequest(PublishRequest{Header: requestHeaderFor(session, handle)})
		})
	}
	push(strings.Repeat("a", 2_048))
	identifier, decoder = publish(7)
	requireResponseSizeFault(t, identifier, decoder, 7)
	identifier, decoder = callForResponseLimit(t, client, channel, 8, func(encoder *Encoder) {
		encoder.WriteRepublishRequest(RepublishRequest{
			Header: requestHeaderFor(session, 8), SubscriptionID: subscription.SubscriptionID, RetransmitSequenceNumber: 1,
		})
	})
	requireResponseSizeFault(t, identifier, decoder, 8)

	push("next value")
	for handle := uint32(9); handle < 13; handle++ {
		identifier, decoder = publish(handle)
		if identifier != PublishResponseEncodingID {
			t.Fatalf("Publish after oversized response returned service %d", identifier)
		}
		response, err := decoder.ReadPublishResponse()
		if err != nil {
			t.Fatal(err)
		}
		if !response.NotificationMessage.HasData {
			continue
		}
		values := response.NotificationMessage.Notifications
		if len(values) != 1 || values[0].Value.Value.Value != "next value" {
			t.Fatal("normal Publish did not deliver the new DA value")
		}
		return
	}
	t.Fatal("Publish kept returning keep-alives without delivering the new value")
}
