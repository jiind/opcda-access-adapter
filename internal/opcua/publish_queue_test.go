package opcua

import (
	"testing"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

func TestSessionPublishQueueSkipsCanceledRequests(t *testing.T) {
	var queue sessionPublishQueue
	first, completeFirst := queue.enqueue("first session")
	canceled, completeCanceled := queue.enqueue("first session")
	last, completeLast := queue.enqueue("first session")
	other, completeOther := queue.enqueue("another session")

	isReady := func(turn <-chan struct{}) bool {
		select {
		case <-turn:
			return true
		default:
			return false
		}
	}
	if !isReady(first) || !isReady(other) || isReady(canceled) || isReady(last) {
		t.Fatal("each session's first request must be ready")
	}
	completeCanceled()
	if isReady(last) {
		t.Fatal("the first request still has its turn")
	}
	completeFirst()
	if !isReady(last) || isReady(canceled) {
		t.Fatal("the next live request did not receive its turn")
	}
	completeLast()
	completeOther()
	if len(queue.waiting) != 0 {
		t.Fatal("completed sessions remained queued")
	}
}

func TestPipelinedPublishAnswersOldestFirst(t *testing.T) {
	config := testListenerConfig()
	runtime := &subscribingRuntime{}
	listener, address := startTestListenerWithRuntime(t, config, runtime)
	rights := &opcda.DAAccessRights{Raw: 1, Read: true}
	if err := listener.AddressSpace().PopulateBranch(nil, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: "Int32", ItemID: itemID("Test/Int32"),
		CanonicalType: varType(opcda.VTI4), AccessRights: rights,
	}}); err != nil {
		t.Fatal(err)
	}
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

	sendPublish := func(handle uint32) {
		t.Helper()
		encoder, err := NewEncoder(client.limits)
		if err != nil {
			t.Fatal(err)
		}
		encoder.WritePublishRequest(PublishRequest{Header: requestHeaderFor(auth, handle)})
		body, err := encoder.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		client.sendService(token, handle, body)
	}
	sendPublish(4)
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
	sendPublish(5)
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
