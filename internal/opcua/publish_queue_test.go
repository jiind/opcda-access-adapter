package opcua

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestSessionPublishQueueSkipsCanceledRequests(t *testing.T) {
	var queue sessionPublishQueue
	transport := &connectionState{}
	otherTransport := &connectionState{}
	first, _ := queue.enqueue("first session", transport, func(error) {}, 4)
	canceled, _ := queue.enqueue("first session", transport, func(error) {}, 4)
	last, _ := queue.enqueue("first session", transport, func(error) {}, 4)
	other, _ := queue.enqueue("another session", otherTransport, func(error) {}, 4)

	isReady := func(turn <-chan struct{}) bool {
		select {
		case <-turn:
			return true
		default:
			return false
		}
	}
	if !isReady(first.turn) || !isReady(other.turn) || isReady(canceled.turn) || isReady(last.turn) {
		t.Fatal("each session's first request must be ready")
	}
	queue.complete("first session", transport, canceled)
	if isReady(last.turn) {
		t.Fatal("the first request still has its turn")
	}
	queue.complete("first session", transport, first)
	if !isReady(last.turn) || isReady(canceled.turn) {
		t.Fatal("the next live request did not receive its turn")
	}
	queue.complete("first session", transport, last)
	queue.complete("another session", otherTransport, other)
	if len(queue.sessions) != 0 || len(queue.transports) != 0 {
		t.Fatal("completed sessions remained queued")
	}
}

func TestSessionPublishQueueKeepsAnAnsweringRequestAtCapacity(t *testing.T) {
	var queue sessionPublishQueue
	transport := &connectionState{}
	const session = "session"
	first, _ := queue.enqueue(session, transport, func(error) {}, 2)
	if err := first.beginResponse(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	waiting, _ := queue.enqueue(session, transport, cancel, 2)
	newest, released := queue.enqueue(session, transport, func(error) {}, 2)
	if newest != nil || released != waiting.done || !errors.Is(context.Cause(ctx), errPublishQueueFull) {
		t.Fatal("the oldest waiting request did not receive the replacement fault")
	}
	if err := waiting.beginResponse(); !errors.Is(err, errPublishQueueFull) {
		t.Fatalf("replaced request could take a response: %v", err)
	}
	if got := transport.publishing.Load(); got != 2 {
		t.Fatalf("held requests = %d, want the capacity preserved until the fault is sent", got)
	}
	queue.complete(session, transport, waiting)
	newest, _ = queue.enqueue(session, transport, func(error) {}, 2)
	if newest == nil {
		t.Fatal("the replacement slot was not released")
	}
	queue.complete(session, transport, first)
	queue.complete(session, transport, newest)
}

func startPublishQueueTest(t *testing.T, runtime opcda.Runtime) (*Listener, *testClient, ChannelSecurityToken, NodeID) {
	t.Helper()
	listener, address := startTestListenerWithRuntime(t, testListenerConfig(), runtime)
	client := dialTestClient(t, address)
	client.hello()
	opened, err := client.openChannel(0, TokenRequestIssue, 1)
	if err != nil {
		t.Fatal(err)
	}
	token := opened.SecurityToken
	created, err := client.createSession(token, 2, testClientNonce())
	if err != nil {
		t.Fatal(err)
	}
	auth := created.AuthenticationToken
	if _, err := client.activateSession(token, 3, auth, NullExtensionObject()); err != nil {
		t.Fatal(err)
	}
	return listener, client, token, auth
}

func sendPublishForQueueTest(client *testClient, token ChannelSecurityToken, auth NodeID, handle uint32) {
	client.t.Helper()
	encoder, err := NewEncoder(client.limits)
	if err != nil {
		client.t.Fatal(err)
	}
	encoder.WritePublishRequest(PublishRequest{Header: requestHeaderFor(auth, handle)})
	body, err := encoder.Bytes()
	if err != nil {
		client.t.Fatal(err)
	}
	client.sendService(token, handle, body)
}

func TestPipelinedPublishAnswersOldestFirst(t *testing.T) {
	runtime := &subscribingRuntime{}
	listener, client, token, auth := startPublishQueueTest(t, runtime)
	rights := &opcda.DAAccessRights{Raw: 1, Read: true}
	if err := listener.AddressSpace().PopulateBranch(nil, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: "Int32", ItemID: itemID("Test/Int32"),
		CanonicalType: varType(opcda.VTI4), AccessRights: rights,
	}}); err != nil {
		t.Fatal(err)
	}
	session := string(auth.Opaque)
	now := time.Now().UTC()
	service := listener.subs
	sub, err := service.CreateSubscription(session, CreateSubscriptionRequest{
		RequestedPublishingInterval: 1000, RequestedMaxKeepAliveCount: 20, PublishingEnabled: true,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	monitored, err := service.CreateMonitoredItems(t.Context(), session, CreateMonitoredItemsRequest{
		SubscriptionID:     sub.SubscriptionID,
		TimestampsToReturn: TimestampsBoth,
		ItemsToCreate: []MonitoredItemCreateRequest{{
			ItemToMonitor:       ReadValueID{NodeID: ItemNodeID("Test/Int32"), AttributeID: AttributeValue},
			MonitoringMode:      MonitoringModeReporting,
			RequestedParameters: MonitoringParameters{ClientHandle: 7, Filter: NullExtensionObject()},
		}},
	}, now)
	if err != nil || len(monitored.Results) != 1 || monitored.Results[0].StatusCode != StatusGood {
		t.Fatalf("create monitor failed: %v", err)
	}
	if _, ready, err := service.tryPublish(t.Context(), session, PublishRequest{}, nil, now); err != nil || !ready {
		t.Fatalf("initial Publish readiness = %t, error %v", ready, err)
	}

	sendPublishForQueueTest(client, token, auth, 4)
	for deadline := time.Now().Add(2 * time.Second); ; {
		service.mu.Lock()
		scheduled := service.subscriptions[sub.SubscriptionID].lastKeptAlive.After(now)
		service.mu.Unlock()
		if scheduled {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("older Publish did not start waiting")
		}
		time.Sleep(time.Millisecond)
	}

	runtime.latest().push(daNotification("Test/Int32", 4242, QualityGood))
	sendPublishForQueueTest(client, token, auth, 5)
	serviceID, decoder, err := client.readServiceResponse()
	if err != nil || serviceID != PublishResponseEncodingID {
		t.Fatalf("Publish responded with service %d, error %v", serviceID, err)
	}
	response, err := decoder.ReadPublishResponse()
	if err != nil {
		t.Fatal(err)
	}
	if response.Header.RequestHandle != 4 || !response.NotificationMessage.HasData {
		t.Fatalf("next notification answered request %d, want oldest request 4", response.Header.RequestHandle)
	}
}

func TestFullPublishQueueFaultsOldestWaitingRequest(t *testing.T) {
	listener, client, token, auth := startPublishQueueTest(t, &subscribingRuntime{})
	session := string(auth.Opaque)
	now := time.Now().UTC()
	if _, err := listener.subs.CreateSubscription(session, CreateSubscriptionRequest{
		RequestedPublishingInterval: 250,
		RequestedMaxKeepAliveCount:  100,
		PublishingEnabled:           true,
	}, now); err != nil {
		t.Fatal(err)
	}
	if _, ready, err := listener.subs.tryPublish(t.Context(), session, PublishRequest{}, nil, now); err != nil || !ready {
		t.Fatalf("initial Publish readiness = %t, error %v", ready, err)
	}
	const oldestHandle = 4
	for offset := range maxOutstandingPublishesPerConnection + 1 {
		sendPublishForQueueTest(client, token, auth, oldestHandle+uint32(offset))
	}
	identifier, decoder, err := client.readServiceResponse()
	if err != nil || identifier != ServiceFaultEncodingID {
		t.Fatalf("full queue returned service %d, error %v", identifier, err)
	}
	fault, err := decoder.ReadResponseHeader()
	if err != nil || fault.ServiceResult != StatusBadTooManyPublishRequests || fault.RequestHandle != oldestHandle {
		t.Fatalf("full queue fault returned status %s for handle %d, error %v",
			fault.ServiceResult.Hex(), fault.RequestHandle, err)
	}
}
