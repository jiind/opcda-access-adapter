//go:build windows

package opcda

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestWindowsRuntimeRepeatedStartStopWithoutSource(t *testing.T) {
	for iteration := 0; iteration < 20; iteration++ {
		runtime, err := New(Config{Limits: DefaultLimits()})
		if err != nil {
			t.Fatalf("iteration %d: New() error = %v", iteration, err)
		}
		if state := runtime.Status(context.Background()).State; state != RuntimeStateNotConfigured {
			t.Fatalf("iteration %d: state = %q, want %q", iteration, state, RuntimeStateNotConfigured)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = runtime.Shutdown(ctx)
		cancel()
		if err != nil {
			t.Fatalf("iteration %d: Shutdown() error = %v", iteration, err)
		}
		if state := runtime.Status(context.Background()).State; state != RuntimeStateStopped {
			t.Fatalf("iteration %d: final state = %q, want %q", iteration, state, RuntimeStateStopped)
		}
	}
}

func TestWindowsRuntimeRejectsInvalidFoundationConfig(t *testing.T) {
	tests := []Config{
		{Limits: Limits{}},
		{
			Source: SourceConfig{ProgID: "Vendor.Server", CLSID: "{00000000-0000-0000-0000-000000000000}"},
			Limits: DefaultLimits(),
		},
	}
	for _, config := range tests {
		if _, err := New(config); err == nil {
			t.Fatalf("New(%+v) unexpectedly succeeded", config)
		}
	}
}

func TestIOPCServerIIDMatchesOfficialIDL(t *testing.T) {
	if got, want := iidIOPCServer.String(), "{39C13A4D-011E-11D0-9675-0020AFD8ADB3}"; got != want {
		t.Fatalf("IOPCServer IID = %s, want %s", got, want)
	}
}

func TestConnectionGenerationMonotonicallyInvalidatesHandles(t *testing.T) {
	runtime := &windowsRuntime{}
	session := &daThreadSession{}
	session.beginConnectionGeneration(2)
	firstGeneration := session.generation
	if !session.registrations.put(itemRegistration{ItemID: "A", ServerHandle: 10, Generation: firstGeneration}) {
		t.Fatal("failed to register first-generation handle")
	}
	runtime.disconnect(session)
	if session.registrations != nil {
		t.Fatal("registration cache survived disconnect")
	}
	session.beginConnectionGeneration(2)
	if session.generation != firstGeneration+1 {
		t.Fatalf("generation = %d, want %d", session.generation, firstGeneration+1)
	}
	if _, ok := session.registrations.get("A"); ok {
		t.Fatal("first-generation handle survived reconnect")
	}
}

type subscribeHandoffTestContext struct {
	context.Context
	checked chan struct{}
	once    sync.Once
}

func (ctx *subscribeHandoffTestContext) Err() error {
	err := ctx.Context.Err()
	ctx.once.Do(func() { close(ctx.checked) })
	return err
}

func TestSubscribeHandoffReleasesGroupWhenCallerLeaves(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	checked := &subscribeHandoffTestContext{Context: ctx, checked: make(chan struct{})}
	runtime := &windowsRuntime{status: RuntimeStatus{State: RuntimeStateConnected}}
	session := &daThreadSession{subscriptions: make(map[SubscriptionID]*daSubscription)}
	subscription := &daSubscription{id: "sub-1-1", pending: newPendingUpdates(0)}
	accepted := make(chan *daSubscription)
	finished := make(chan struct{})

	// Stop the DA thread at the status update after its initial context
	// check. The caller leaves before the group can be handed over.
	runtime.statusMu.Lock()
	go func() {
		runtime.handoffSubscription(checked, session, subscription, accepted)
		close(finished)
	}()
	select {
	case <-checked.checked:
	case <-time.After(5 * time.Second):
		runtime.statusMu.Unlock()
		t.Fatal("the subscription handoff did not start")
	}
	cancel()
	runtime.statusMu.Unlock()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("the abandoned group blocked the DA thread")
	}
	if len(session.subscriptions) != 0 || runtime.Status(context.Background()).SubscriptionCount != 0 {
		t.Fatal("the abandoned group was left active")
	}
	select {
	case <-subscription.Done():
		if err, ok := AsAdapterError(subscription.Err()); !ok || err.Code != CodeSubscriptionInvalidated {
			t.Fatalf("invalidation error = %v", subscription.Err())
		}
	default:
		t.Fatal("the abandoned group was not invalidated")
	}
}

func TestSubscribeHandoffKeepsGroupAcceptedByCaller(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runtime := &windowsRuntime{status: RuntimeStatus{State: RuntimeStateConnected}}
	session := &daThreadSession{subscriptions: make(map[SubscriptionID]*daSubscription)}
	subscription := &daSubscription{id: "sub-1-1", pending: newPendingUpdates(0)}
	accepted := make(chan *daSubscription)
	finished := make(chan struct{})
	go func() {
		runtime.handoffSubscription(ctx, session, subscription, accepted)
		close(finished)
	}()
	select {
	case actual := <-accepted:
		if actual != subscription {
			t.Fatal("the caller accepted a different subscription")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the subscription was not delivered")
	}
	cancel()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("the DA thread did not finish the subscription handoff")
	}
	if session.subscriptions[subscription.id] != subscription || runtime.Status(context.Background()).SubscriptionCount != 1 {
		t.Fatal("the accepted group was removed when the request ended")
	}
	select {
	case <-subscription.Done():
		t.Fatal("the accepted group was invalidated")
	default:
	}
}

func TestWindowsRuntimeQueueBackpressureAndDegradedFailFast(t *testing.T) {
	wake, err := createWakeEvent()
	if err != nil {
		t.Fatal(err)
	}
	defer wake.close()
	runtime := &windowsRuntime{
		config:   Config{Limits: DefaultLimits()},
		commands: make(chan daThreadCommand, 1),
		wake:     wake,
		status:   RuntimeStatus{State: RuntimeStateConnected},
	}
	command := daThreadCommand{context: context.Background(), name: "test", run: func(*daThreadSession) {}}
	if err := runtime.enqueue(context.Background(), command); err != nil {
		t.Fatal(err)
	}
	err = runtime.enqueue(context.Background(), command)
	adapterErr, ok := AsAdapterError(err)
	if !ok || adapterErr.Code != CodeQueueFull {
		t.Fatalf("second enqueue error = %v, want %s", err, CodeQueueFull)
	}
	runtime.markDegraded("test degradation")
	err = runtime.enqueue(context.Background(), command)
	adapterErr, ok = AsAdapterError(err)
	if !ok || adapterErr.Code != CodeRuntimeUnavailable {
		t.Fatalf("degraded enqueue error = %v, want %s", err, CodeRuntimeUnavailable)
	}
}

type waitingTestContext struct {
	context.Context
	waiting chan struct{}
	once    sync.Once
}

func (ctx *waitingTestContext) Done() <-chan struct{} {
	ctx.once.Do(func() { close(ctx.waiting) })
	return ctx.Context.Done()
}

func TestUnsubscribeReleasesGroupAfterCallerStopsWaitingWithFullCommandQueue(t *testing.T) {
	wake, err := createWakeEvent()
	if err != nil {
		t.Fatal(err)
	}
	defer wake.close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	runtime := &windowsRuntime{
		config:   Config{}.withDefaults(),
		commands: make(chan daThreadCommand, 1),
		wake:     wake,
		status:   RuntimeStatus{State: RuntimeStateConnected},
	}
	session := &daThreadSession{}
	session.beginConnectionGeneration(1)
	subscription := &daSubscription{id: "sub-1-1", pending: newPendingUpdates(0)}
	runtime.handoffSubscription(ctx, session, subscription, make(chan *daSubscription, 1))

	var ordinaryCommandRan bool
	err = runtime.enqueue(ctx, daThreadCommand{
		context: ctx,
		name:    "test read",
		run: func(*daThreadSession) {
			ordinaryCommandRan = true
			if session.subscriptions[subscription.id] != nil {
				t.Error("ordinary command ran before release of the abandoned group")
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	releaseCtx, stopWaiting := context.WithCancel(ctx)
	defer stopWaiting()
	waiting := &waitingTestContext{Context: releaseCtx, waiting: make(chan struct{})}
	response := make(chan error, 1)
	go func() { response <- runtime.Unsubscribe(waiting, subscription.id) }()
	select {
	case <-waiting.waiting:
	case <-ctx.Done():
		t.Fatal("Unsubscribe never waited for the DA thread")
	}
	stopWaiting()
	select {
	case err := <-response:
		if !hasCode(err, CodeRuntimeDeadline) || !errors.Is(err, context.Canceled) {
			t.Errorf("Unsubscribe wait error = %v, want cancellation", err)
		}
	case <-ctx.Done():
		t.Fatal("Unsubscribe did not return after cancellation")
	}

	if !runtime.processReadyCommands(session) || !ordinaryCommandRan {
		t.Fatal("the DA thread did not continue processing work")
	}
	if len(session.subscriptions) != 0 || runtime.Status(ctx).SubscriptionCount != 0 {
		t.Fatal("the abandoned group still uses a subscription slot")
	}
	select {
	case <-subscription.Done():
		if !hasCode(subscription.Err(), CodeSubscriptionInvalidated) {
			t.Errorf("subscription error = %v, want invalidation", subscription.Err())
		}
	default:
		t.Fatal("the released group remained live")
	}
	if err := runtime.Unsubscribe(ctx, subscription.id); !hasCode(err, CodeSubscriptionNotFound) {
		t.Errorf("second Unsubscribe error = %v, want already removed", err)
	}
}

func TestCOMCallWatchdogMarksRuntimeDegraded(t *testing.T) {
	runtime := &windowsRuntime{
		config: Config{COMCallWatchdog: 10 * time.Millisecond},
		status: RuntimeStatus{
			State:        RuntimeStateConnected,
			Capabilities: Capabilities{Browse: "supported", Read: true, Write: true},
		},
	}
	finish := runtime.beginCOMWatchdog("test call")
	defer finish()
	deadline := time.Now().Add(time.Second)
	for !runtime.degraded.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	status := runtime.Status(context.Background())
	if status.State != RuntimeStateDegraded || status.Capabilities.Read || status.DegradedReason == "" {
		t.Fatalf("watchdog status = %+v", status)
	}
}

func TestScheduleReconnectExposesDisconnectedBackoffState(t *testing.T) {
	runtime := &windowsRuntime{
		config: Config{ReconnectInitial: time.Second, ReconnectMax: 30 * time.Second},
		status: RuntimeStatus{State: RuntimeStateConnected},
	}
	session := &daThreadSession{jitterState: 1}
	runtime.scheduleReconnect(session)
	status := runtime.Status(context.Background())
	if status.State != RuntimeStateDisconnected || session.reconnectAt.IsZero() || session.reconnectAttempt != 1 {
		t.Fatalf("scheduled reconnect = status %+v, session %+v", status, session)
	}
}

func TestSourceFailureDiagnosticPreservesOperationAndHRESULT(t *testing.T) {
	runtime := &windowsRuntime{status: RuntimeStatus{State: RuntimeStateConnecting}}
	runtime.recordSourceFailure("fallback", &comCallError{
		Operation: "CoCreateInstance(IOPCServer)",
		HRESULT:   HRESULT(-2147024891), // 0x80070005 E_ACCESSDENIED
	})

	status := runtime.Status(context.Background())
	if !status.LastSourceErrorSet {
		t.Fatal("source diagnostic was not recorded")
	}
	if got, want := status.LastSourceError.Operation, "CoCreateInstance(IOPCServer)"; got != want {
		t.Fatalf("operation = %q, want %q", got, want)
	}
	if !status.LastSourceError.HRESULTPresent || status.LastSourceError.HRESULT.Hex() != "0x80070005" {
		t.Fatalf("HRESULT diagnostic = %+v", status.LastSourceError)
	}

	runtime.updateStatus(func(status *RuntimeStatus) {
		status.LastSourceError = SourceDiagnostic{}
		status.LastSourceErrorSet = false
	})
	if runtime.Status(context.Background()).LastSourceErrorSet {
		t.Fatal("source diagnostic survived successful-connection reset")
	}
}

func TestConnectionLossInvalidatesAllSubscriptionsBeforeCOMCleanup(t *testing.T) {
	for _, testCase := range []struct {
		name             string
		degradeInCleanup bool
	}{
		{name: "normal cleanup"},
		{name: "watchdog during cleanup", degradeInCleanup: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			ctx := context.Background()
			daRuntime := &windowsRuntime{
				config: Config{}.withDefaults(),
				status: RuntimeStatus{
					State:        RuntimeStateConnected,
					Capabilities: Capabilities{Read: true, Subscribe: true},
				},
			}
			session := &daThreadSession{}
			session.beginConnectionGeneration(2)
			groups := make([]*daSubscription, 0, 2)
			for handle := uint32(1); handle <= 2; handle++ {
				group := &daSubscription{
					id:                subscriptionIDFor(session.generation, uint64(handle)),
					pending:           newPendingUpdates(1),
					serverGroupHandle: handle,
					hasServerGroup:    true,
				}
				group.pending.merge([]uint32{handle}, []SubscriptionValue{{ItemID: "Fixture.Item"}})
				daRuntime.handoffSubscription(ctx, session, group, make(chan *daSubscription, 1))
				groups = append(groups, group)
			}
			if daRuntime.Status(ctx).SubscriptionCount != len(groups) {
				t.Fatal("fixture groups were not active")
			}

			removed := 0
			server := &iopcServer{VTable: &iopcServerVTable{
				iUnknownVTable: iUnknownVTable{Release: syscall.NewCallback(func(_ uintptr) uintptr { return 0 })},
				RemoveGroup: syscall.NewCallback(func(_, _, _ uintptr) uintptr {
					removed++
					if removed == 1 {
						status := daRuntime.Status(ctx)
						if status.State != RuntimeStateDisconnected || status.SubscriptionCount != 0 || status.Capabilities.Read {
							t.Errorf("status at first COM release = %+v, want disconnected", status)
						}
						for _, group := range groups {
							select {
							case <-group.Done():
								if !hasCode(group.Err(), CodeSubscriptionInvalidated) || len(group.Drain()) != 0 {
									t.Errorf("invalidated group %s retained values or reported the wrong error", group.id)
								}
							default:
								t.Errorf("group %s was live when COM cleanup began", group.id)
							}
						}
						if testCase.degradeInCleanup {
							daRuntime.markDegraded("fixture cleanup exceeded the watchdog")
						}
					} else if count := daRuntime.Status(ctx).SubscriptionCount; count != 0 {
						t.Errorf("status republished %d live groups during cleanup", count)
					}
					return sOK
				}),
			}}
			var pin runtime.Pinner
			pin.Pin(server)
			pin.Pin(server.VTable)
			defer pin.Unpin()
			session.server = server
			daRuntime.handleOperationFailure(session, &SourceError{Operation: "IOPCSyncIO::Read", HRESULT: rpcEDisconnected})

			if removed != len(groups) || len(session.subscriptions) != 0 || session.server != nil {
				t.Fatalf("released %d groups with %d remaining", removed, len(session.subscriptions))
			}
			for _, group := range groups {
				select {
				case <-group.release.finished:
				default:
					t.Errorf("group %s never completed COM release", group.id)
				}
			}
			status := daRuntime.Status(ctx)
			if testCase.degradeInCleanup {
				if status.State != RuntimeStateDegraded || !session.reconnectAt.IsZero() {
					t.Errorf("degraded cleanup left state %s and scheduled reconnect %t", status.State, !session.reconnectAt.IsZero())
				}
			} else if status.State != RuntimeStateDisconnected || session.reconnectAt.IsZero() {
				t.Errorf("ordinary cleanup left state %s and scheduled reconnect %t", status.State, !session.reconnectAt.IsZero())
			}
		})
	}
}

func TestTerminatingRuntimeInvalidatesSubscriptionsBeforeDAThreadCleanup(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		state RuntimeState
	}{
		{"watchdog degradation", RuntimeStateDegraded},
		{"shutdown while the DA thread still owns the groups", RuntimeStateStopping},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			wake, err := createWakeEvent()
			if err != nil {
				t.Fatal(err)
			}
			defer wake.close()
			ctx := context.Background()
			daRuntime := &windowsRuntime{
				wake: wake, stop: make(chan struct{}), stopped: make(chan struct{}),
				status: RuntimeStatus{State: RuntimeStateConnected},
			}
			session := &daThreadSession{}
			session.beginConnectionGeneration(2)
			groups := make([]*daSubscription, 0, 2)
			for index := 0; index < 2; index++ {
				group := &daSubscription{
					id:      subscriptionIDFor(session.generation, uint64(index+1)),
					pending: newPendingUpdates(1),
				}
				group.pending.merge([]uint32{1}, []SubscriptionValue{{ItemID: "Fixture.Item"}})
				daRuntime.handoffSubscription(ctx, session, group, make(chan *daSubscription, 1))
				groups = append(groups, group)
			}
			if daRuntime.Status(ctx).SubscriptionCount != len(groups) {
				t.Fatal("fixture groups were not active")
			}

			if testCase.state == RuntimeStateDegraded {
				daRuntime.markDegraded("fixture watchdog expired")
			} else {
				wait, cancel := context.WithCancel(ctx)
				cancel()
				if err := daRuntime.Shutdown(wait); !errors.Is(err, context.Canceled) {
					t.Fatalf("shutdown wait error = %v, want cancellation", err)
				}
			}
			status := daRuntime.Status(ctx)
			if status.State != testCase.state || status.SubscriptionCount != 0 {
				t.Errorf("terminal runtime status = %+v", status)
			}
			for _, group := range groups {
				select {
				case <-group.Done():
					if !hasCode(group.Err(), CodeSubscriptionInvalidated) || len(group.Drain()) != 0 {
						t.Errorf("group %s retained samples or reported the wrong invalidation", group.id)
					}
				default:
					t.Errorf("group %s remained live in state %s", group.id, testCase.state)
				}
				select {
				case <-group.release.finished:
					t.Errorf("group %s signalled release before the DA owner performed it", group.id)
				default:
				}
			}

			daRuntime.disconnect(session)
			if len(session.subscriptions) != 0 {
				t.Fatal("the DA thread did not remove the groups")
			}
			for _, group := range groups {
				select {
				case <-group.release.finished:
				default:
					t.Errorf("group %s never finished release", group.id)
				}
			}
		})
	}
}

func TestSubscribeHandoffRejectsGroupAfterRuntimeDegrades(t *testing.T) {
	daRuntime := &windowsRuntime{status: RuntimeStatus{State: RuntimeStateConnected}}
	session := &daThreadSession{}
	session.beginConnectionGeneration(1)
	daRuntime.markDegraded("fixture watchdog expired before handoff")
	group := &daSubscription{id: "sub-1-1", pending: newPendingUpdates(0)}
	accepted := make(chan *daSubscription, 1)
	err := daRuntime.handoffSubscription(context.Background(), session, group, accepted)
	if !hasCode(err, CodeSubscriptionInvalidated) {
		t.Errorf("handoff error = %v, want SUBSCRIPTION_INVALIDATED", err)
	}
	if len(accepted) != 0 || len(session.subscriptions) != 0 || daRuntime.Status(context.Background()).SubscriptionCount != 0 {
		t.Fatal("handoff published a group after degradation")
	}
	select {
	case <-group.Done():
	default:
		t.Error("the additional group remained live")
	}
	if _, exists := daRuntime.subscriptionReleases.Load(group.id); exists {
		t.Error("the additional group still has a release slot")
	}
}

func TestSubscribeHandoffReleasesAnUnacceptedGroupWhenRuntimeDegrades(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	waiting := &waitingTestContext{Context: ctx, waiting: make(chan struct{})}
	daRuntime := &windowsRuntime{status: RuntimeStatus{State: RuntimeStateConnected}}
	session := &daThreadSession{}
	session.beginConnectionGeneration(1)
	group := &daSubscription{id: "sub-1-1", pending: newPendingUpdates(0)}
	result := make(chan error, 1)
	go func() {
		result <- daRuntime.handoffSubscription(waiting, session, group, make(chan *daSubscription))
	}()
	select {
	case <-waiting.waiting:
	case <-ctx.Done():
		t.Fatal("handoff did not start waiting for the subscriber")
	}
	daRuntime.markDegraded("fixture watchdog expired during handoff")
	select {
	case err := <-result:
		if !hasCode(err, CodeSubscriptionInvalidated) {
			t.Errorf("handoff error = %v, want SUBSCRIPTION_INVALIDATED", err)
		}
	case <-ctx.Done():
		t.Fatal("handoff kept the DA thread waiting after invalidation")
	}
	if len(session.subscriptions) != 0 {
		t.Error("the unaccepted group remained active")
	}
	select {
	case <-group.release.finished:
	default:
		t.Error("the unaccepted group did not finish release")
	}
}
