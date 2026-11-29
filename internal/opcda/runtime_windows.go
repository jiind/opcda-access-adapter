//go:build windows

package opcda

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

type daThreadCommand struct {
	context context.Context
	name    string
	// enqueued is when the caller handed this command over, so the wait in the
	// queue can be separated from the vendor's call. It is zero unless the
	// runtime was configured to collect timings.
	enqueued time.Time
	run      func(*daThreadSession)
	// skipped answers the caller when the DA thread drops the command because
	// its context expired before the command could run.
	skipped func()
}

type daThreadResponse[T any] struct {
	value T
	err   error
}

func waitForDAThreadResponse[T any](ctx context.Context, stopped <-chan struct{}, responses <-chan daThreadResponse[T], operation, deadlineMessage string) (T, error) {
	var empty T
	select {
	case response := <-responses:
		return response.value, response.err
	case <-ctx.Done():
		return empty, &AdapterError{Code: CodeRuntimeDeadline, Message: deadlineMessage, Cause: ctx.Err()}
	case <-stopped:
		// The DA thread publishes a completed response before it stops.
		select {
		case response := <-responses:
			return response.value, response.err
		default:
			return empty, NewAdapterError(CodeRuntimeUnavailable, "OPC DA runtime stopped before "+operation+" completed")
		}
	}
}

type daThreadSession struct {
	server               *iopcServer
	serverGroupHandle    uint32
	hasServerGroup       bool
	itemMgt              *iopcItemMgt
	syncIO               *iopcSyncIO
	browse               *iopcBrowseServerAddressSpace
	browseCapability     string
	properties           *iopcItemProperties
	propertiesCapability string
	subscribeCapability  string
	generation           uint64
	registrations        *registrationCache
	nextClientHandle     uint32

	subscriptions            map[SubscriptionID]*daSubscription
	nextGroupClientHandle    uint32
	nextSubscriptionSequence uint64
	nextRegistrationSequence uint64
	lastGeneration           uint64
	reconnectAttempt         uint32
	reconnectAt              time.Time
	jitterState              uint64
}

type daSubscriptionRelease struct {
	// Non-nil once cleanup is requested. The time is only used for timings.
	requestedAt atomic.Pointer[time.Time]
	finished    chan struct{}
	pending     *pendingUpdates
}

type windowsRuntime struct {
	config   Config
	commands chan daThreadCommand
	stop     chan struct{}
	stopped  chan struct{}
	stopOnce sync.Once
	degraded atomic.Bool

	// The DA thread waits on and closes wake. Other goroutines hold wakeMu
	// when signaling so the handle stays valid through SetEvent.
	wakeMu sync.Mutex
	wake   windowsHandle

	// One release slot per live group keeps teardown independent of command
	// queue capacity. Callers see only the Go-owned release state.
	subscriptionReleases sync.Map // SubscriptionID -> *daSubscriptionRelease
	releasesPending      atomic.Bool

	statusMu sync.RWMutex
	status   RuntimeStatus

	// timings is nil unless Config.CollectTimings asked for it, which is what
	// makes a production build retain no operation history.
	timings *timingCollector
}

// TimingSnapshot separates this adapter's share of a DA operation from the
// vendor's. It is empty unless the runtime was configured to collect timings.
// It is a method on the concrete runtime rather than on the Runtime interface:
// every fake runtime in this repository would otherwise have to carry a
// measurement it does not make.
func (r *windowsRuntime) TimingSnapshot() TimingSnapshot {
	return r.timings.snapshot()
}

func New(config Config) (Runtime, error) {
	config = config.withDefaults()
	if err := config.validate(); err != nil {
		return nil, err
	}
	if config.Source.ProgID != "" && config.Source.CLSID != "" {
		return nil, fmt.Errorf("configure exactly one source ProgID or CLSID")
	}

	wake, err := createWakeEvent()
	if err != nil {
		return nil, err
	}
	daRuntime := &windowsRuntime{
		config:   config,
		timings:  newTimingCollector(config.CollectTimings),
		commands: make(chan daThreadCommand, config.Limits.CommandQueue),
		wake:     wake,
		stop:     make(chan struct{}),
		stopped:  make(chan struct{}),
		status: RuntimeStatus{
			State:        RuntimeStateStarting,
			Source:       config.Source,
			WriteEnabled: config.WriteEnabled,
			Capabilities: Capabilities{Browse: "unavailable", Properties: "unavailable"},
		},
	}

	started := make(chan error, 1)
	go daRuntime.runDAThread(started)
	if err := <-started; err != nil {
		return nil, err
	}
	return daRuntime, nil
}

func (r *windowsRuntime) runDAThread(started chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(r.stopped)
	defer r.closeWakeEvent()

	initialized, err := coInitializeSTA()
	if err != nil {
		r.setState(RuntimeStateDegraded)
		started <- err
		return
	}
	if initialized {
		defer coUninitialize()
	}
	// Ensure the STA has a message queue before any COM server can require it.
	pumpWindowMessages()

	session := &daThreadSession{}
	defer func() {
		finishWatchdog := r.beginCOMWatchdog("OPC DA shutdown cleanup")
		r.disconnect(session)
		finishWatchdog()
		r.updateStatus(func(status *RuntimeStatus) {
			status.State = RuntimeStateStopped
			status.Capabilities = Capabilities{Browse: "unavailable", Properties: "unavailable"}
			r.commands = nil
			status.SubscriptionCount = 0
		})
	}()

	if r.config.Source.ProgID == "" && r.config.Source.CLSID == "" {
		r.setState(RuntimeStateNotConfigured)
		started <- nil
	} else {
		r.setState(RuntimeStateConnecting)
		started <- nil
		r.tryConnect(session, false)
	}

	for {
		if !r.processReadyCommands(session) {
			return
		}
		// Connection point callbacks are marshalled into this STA as window
		// messages, so they must be dispatched while subscriptions exist.
		if len(session.subscriptions) > 0 {
			pumpWindowMessages()
		}
		if !r.degraded.Load() && !session.reconnectAt.IsZero() && !time.Now().Before(session.reconnectAt) {
			r.tryConnect(session, true)
			continue
		}
		if err := waitForDAWork(r.wake, session.waitDuration(time.Now(), r.degraded.Load())); err != nil {
			r.markDegraded("DA thread wait failed; process restart is required")
			return
		}
	}
}

func (r *windowsRuntime) connect(session *daThreadSession) error {
	clsid, err := resolveSourceCLSID(r.config.Source)
	if err != nil {
		return err
	}
	r.updateStatus(func(status *RuntimeStatus) {
		status.Source.CLSID = clsid.String()
	})

	server, err := coCreateOPCServer(&clsid)
	if err != nil {
		return err
	}
	session.server = server
	serverGroupHandle, itemMgt, err := addDAGroup(server)
	if err != nil {
		r.disconnect(session)
		return err
	}
	session.serverGroupHandle = serverGroupHandle
	session.hasServerGroup = true
	session.itemMgt = itemMgt
	syncIO, err := querySyncIO(itemMgt)
	if err != nil {
		r.disconnect(session)
		return err
	}
	session.syncIO = syncIO
	subscribeSupported, subscribeErr := probeDataCallbackSupport(itemMgt)
	switch {
	case isConnectionLoss(subscribeErr):
		r.disconnect(session)
		return subscribeErr
	case subscribeErr != nil:
		session.subscribeCapability = "unavailable"
	case !subscribeSupported:
		session.subscribeCapability = "unsupported"
	default:
		session.subscribeCapability = "supported"
	}
	browse, supported, browseErr := queryBrowseInterface(server)
	switch {
	case isConnectionLoss(browseErr):
		r.disconnect(session)
		return browseErr
	case browseErr != nil:
		session.browseCapability = "unavailable"
	case !supported:
		session.browseCapability = "unsupported"
	default:
		session.browse = browse
		session.browseCapability = "supported"
	}
	// IOPCItemProperties is optional in exactly the way browsing is: a source
	// that does not implement it is working correctly and simply has no
	// properties to offer.
	properties, propertiesSupported, propertiesErr := queryPropertiesInterface(server)
	switch {
	case isConnectionLoss(propertiesErr):
		r.disconnect(session)
		return propertiesErr
	case propertiesErr != nil:
		session.propertiesCapability = "unavailable"
	case !propertiesSupported:
		session.propertiesCapability = "unsupported"
	default:
		session.properties = properties
		session.propertiesCapability = "supported"
	}
	session.beginConnectionGeneration(r.config.Limits.MaxRegisteredItems)
	session.reconnectAttempt = 0
	session.reconnectAt = time.Time{}
	return nil
}

func (session *daThreadSession) beginConnectionGeneration(maxRegisteredItems int) {
	session.lastGeneration++
	session.generation = session.lastGeneration
	session.registrations = newRegistrationCache(maxRegisteredItems, session.generation)
	session.subscriptions = make(map[SubscriptionID]*daSubscription)
	session.nextSubscriptionSequence = 0
	// Group client handle 1 belongs to the shared SyncIO group, so subscription
	// groups start at 2 and no OnDataChange can be attributed ambiguously.
	session.nextGroupClientHandle = 1
}

func (r *windowsRuntime) tryConnect(session *daThreadSession, reconnect bool) {
	state := RuntimeStateConnecting
	if reconnect {
		state = RuntimeStateReconnecting
	}
	if !r.setState(state) {
		session.reconnectAt = time.Time{}
		return
	}
	finishWatchdog := r.beginCOMWatchdog("OPC DA connect")
	err := r.connect(session)
	finishWatchdog()
	if r.degraded.Load() {
		return
	}
	if err != nil {
		r.recordSourceFailure("OPC DA connect", err)
		r.disconnect(session)
		r.scheduleReconnect(session)
		return
	}
	r.publishConnected(session)
}

func (r *windowsRuntime) publishConnected(session *daThreadSession) {
	r.updateStatus(func(status *RuntimeStatus) {
		if !r.allowsConnection(status.State) {
			return
		}
		status.State = RuntimeStateConnected
		status.ConnectionGeneration = session.generation
		status.Capabilities = Capabilities{
			Browse:     session.browseCapability,
			Read:       true,
			Write:      true,
			Subscribe:  session.subscribeCapability == "supported",
			Properties: session.propertiesCapability,
		}
		status.DegradedReason = ""
		status.LastSourceError = SourceDiagnostic{}
		status.LastSourceErrorSet = false
	})
}

func (r *windowsRuntime) scheduleReconnect(session *daThreadSession) {
	if !r.setState(RuntimeStateDisconnected) {
		return
	}
	delay := reconnectDelay(session.reconnectAttempt, r.config.ReconnectInitial, r.config.ReconnectMax, session.nextJitter())
	if session.reconnectAttempt < 63 {
		session.reconnectAttempt++
	}
	session.reconnectAt = time.Now().Add(delay)
}

func (session *daThreadSession) nextJitter() uint64 {
	if session.jitterState == 0 {
		session.jitterState = uint64(time.Now().UnixNano()) | 1
	}
	value := session.jitterState
	value ^= value << 13
	value ^= value >> 7
	value ^= value << 17
	session.jitterState = value
	return value
}

func (session *daThreadSession) waitDuration(now time.Time, degraded bool) time.Duration {
	if degraded || session.reconnectAt.IsZero() {
		return -1
	}
	if !now.Before(session.reconnectAt) {
		return 0
	}
	return session.reconnectAt.Sub(now)
}

func (r *windowsRuntime) disconnect(session *daThreadSession) {
	failure := NewAdapterError(
		CodeSubscriptionInvalidated,
		"OPC DA subscription was invalidated by source disconnect; explicit resubscribe is required",
	)
	// All groups stop delivering samples before any COM release can block.
	for _, subscription := range session.subscriptions {
		subscription.invalidate(failure)
	}
	for _, subscription := range session.subscriptions {
		r.releaseSubscription(session, subscription, failure)
	}
	if session.browse != nil {
		session.browse.release()
		session.browse = nil
	}
	if session.properties != nil {
		session.properties.release()
		session.properties = nil
	}
	session.browseCapability = "unavailable"
	session.propertiesCapability = "unavailable"
	session.subscribeCapability = "unavailable"
	if session.syncIO != nil {
		session.syncIO.release()
		session.syncIO = nil
	}
	if session.itemMgt != nil {
		session.itemMgt.release()
		session.itemMgt = nil
	}
	if session.hasServerGroup {
		_ = removeDAGroup(session.server, session.serverGroupHandle)
	}
	session.serverGroupHandle = 0
	session.hasServerGroup = false
	if session.server != nil {
		session.server.release()
		session.server = nil
	}
	if session.registrations != nil {
		session.registrations.reset(0)
		session.registrations = nil
	}
	session.generation = 0
}

// releaseSubscription runs on the DA thread and completes any caller's wait
// after the group's COM resources and its subscription slot are released.
func (r *windowsRuntime) releaseSubscription(session *daThreadSession, subscription *daSubscription, err error) {
	subscription.invalidate(err)
	delete(session.subscriptions, subscription.id)
	r.subscriptionReleases.Delete(subscription.id)
	subscription.releaseCOM(session.server)
	r.updateSubscriptionCount(len(session.subscriptions))
	close(subscription.release.finished)
}

func (r *windowsRuntime) processReadyCommands(session *daThreadSession) bool {
	const commandsPerMessagePass = 16
	commandsSinceMessagePass := 0
	for {
		if r.degraded.Load() {
			select {
			case <-r.stop:
				r.setState(RuntimeStateStopping)
				return false
			default:
				return true
			}
		}
		if r.releasesPending.Load() {
			r.releasesPending.Store(false)
			r.processSubscriptionReleases(session)
			continue
		}
		select {
		case <-r.stop:
			r.setState(RuntimeStateStopping)
			return false
		case command := <-r.commands:
			// Shutdown changes status before it closes stop. Check the
			// state again at dispatch, even if the queue won the select.
			r.statusMu.RLock()
			state := r.status.State
			r.statusMu.RUnlock()
			switch state {
			case RuntimeStateStopping, RuntimeStateStopped:
				return false
			case RuntimeStateDegraded:
				continue
			}
			if command.context.Err() == nil {
				r.runCommand(session, command)
			} else if command.skipped != nil {
				command.skipped()
			}
			commandsSinceMessagePass++
			if commandsSinceMessagePass == commandsPerMessagePass {
				// A steady DA backlog must still let the STA dispatch messages.
				pumpWindowMessages()
				commandsSinceMessagePass = 0
			}
		default:
			return true
		}
	}
}

func (r *windowsRuntime) processSubscriptionReleases(session *daThreadSession) {
	for _, subscription := range session.subscriptions {
		requestedAt := subscription.release.requestedAt.Load()
		if requestedAt == nil {
			continue
		}
		r.runCommand(session, daThreadCommand{
			name:     "Unsubscribe",
			enqueued: *requestedAt,
			run: func(session *daThreadSession) {
				r.releaseSubscription(session, subscription, NewAdapterError(
					CodeSubscriptionInvalidated, "OPC DA subscription was removed by an explicit unsubscribe",
				))
			},
		})
		if r.degraded.Load() {
			return
		}
	}
}

func (r *windowsRuntime) runCommand(session *daThreadSession, command daThreadCommand) {
	dequeued := time.Now()
	finishWatchdog := r.beginCOMWatchdog(command.name)
	startedCall := time.Now()
	command.run(session)
	finishedCall := time.Now()
	finishWatchdog()
	if r.timings != nil {
		// Dispatch measures this thread's overhead outside the vendor's call.
		r.timings.record(
			dequeued.Sub(command.enqueued),
			finishedCall.Sub(startedCall),
			time.Since(finishedCall)+startedCall.Sub(dequeued),
		)
	}
}

func (r *windowsRuntime) Status(context.Context) RuntimeStatus {
	r.statusMu.RLock()
	defer r.statusMu.RUnlock()
	status := r.status
	status.QueueDepth = len(r.commands)
	return status
}

func (r *windowsRuntime) Browse(ctx context.Context, request BrowseRequest) (BrowseResult, error) {
	if request.Filter == "" {
		request.Filter = BrowseFilterAll
	}
	if request.Filter != BrowseFilterAll && request.Filter != BrowseFilterBranch && request.Filter != BrowseFilterItem {
		return BrowseResult{}, NewAdapterError(CodeInvalidRequest, "browse filter must be all, branch, or item")
	}
	if len(request.Path) > r.config.Limits.MaxBrowseDepth {
		return BrowseResult{}, NewAdapterError(CodeRequestLimitExceeded, "Browse path depth limit exceeded")
	}
	for _, segment := range request.Path {
		if segment == "" {
			return BrowseResult{}, NewAdapterError(CodeInvalidRequest, "browse path segments must not be empty")
		}
		if len([]byte(segment)) > r.config.Limits.MaxItemIDBytes {
			return BrowseResult{}, NewAdapterError(CodeItemIDTooLong, "browse path segment exceeds configured limit")
		}
		for _, character := range segment {
			if character == 0 {
				return BrowseResult{}, NewAdapterError(CodeInvalidRequest, "browse path must not contain NUL")
			}
		}
	}

	responses := make(chan daThreadResponse[BrowseResult], 1)
	command := daThreadCommand{
		context: ctx,
		name:    "Browse",
		run: func(session *daThreadSession) {
			result, err := session.browseAddressSpace(request, r.config.Limits)
			r.handleOperationFailure(session, err)
			responses <- daThreadResponse[BrowseResult]{value: result, err: err}
		},
	}
	if err := r.enqueue(ctx, command); err != nil {
		return BrowseResult{}, err
	}
	return waitForDAThreadResponse(ctx, r.stopped, responses, command.name, "Browse deadline exceeded")
}

func (r *windowsRuntime) ReadBatch(ctx context.Context, request ReadRequest) ([]ReadResult, error) {
	if request.Source == "" {
		request.Source = DADataSourceDevice
	}
	if request.Source != DADataSourceDevice {
		return nil, NewAdapterError(CodeInvalidRequest, "v0 Read source must be device")
	}
	if len(request.Items) == 0 {
		return nil, NewAdapterError(CodeInvalidRequest, "Read requires at least one item")
	}
	if len(request.Items) > r.config.Limits.MaxReadItems {
		return nil, NewAdapterError(CodeRequestLimitExceeded, "Read item limit exceeded")
	}
	for _, itemID := range request.Items {
		if itemID == "" {
			return nil, NewAdapterError(CodeInvalidRequest, "itemId must not be empty")
		}
		for _, character := range itemID {
			if character == 0 {
				return nil, NewAdapterError(CodeInvalidRequest, "itemId must not contain NUL")
			}
		}
		if len([]byte(itemID)) > r.config.Limits.MaxItemIDBytes {
			return nil, NewAdapterError(CodeItemIDTooLong, "itemId exceeds configured limit")
		}
	}

	responses := make(chan daThreadResponse[[]ReadResult], 1)
	command := daThreadCommand{
		context: ctx,
		name:    "Read",
		run: func(session *daThreadSession) {
			if session.syncIO == nil || session.registrations == nil {
				responses <- daThreadResponse[[]ReadResult]{err: NewAdapterError(CodeRuntimeUnavailable, "OPC DA runtime is not connected")}
				return
			}
			results, err := session.readDevice(ctx, request.Items, r.config.Limits.ArrayLimits())
			r.handleOperationFailure(session, err)
			responses <- daThreadResponse[[]ReadResult]{value: results, err: err}
		},
	}
	if err := r.enqueue(ctx, command); err != nil {
		return nil, err
	}
	return waitForDAThreadResponse(ctx, r.stopped, responses, command.name, "Read deadline exceeded")
}

func (r *windowsRuntime) WriteBatch(ctx context.Context, items []WriteItem) ([]WriteResult, error) {
	if !r.config.WriteEnabled {
		return nil, NewAdapterError(CodeWriteDisabled, "write is disabled")
	}
	if len(items) == 0 {
		return nil, NewAdapterError(CodeInvalidRequest, "Write requires at least one item")
	}
	if len(items) > r.config.Limits.MaxWriteItems {
		return nil, NewAdapterError(CodeRequestLimitExceeded, "Write item limit exceeded")
	}
	for _, item := range items {
		if item.ItemID == "" {
			return nil, NewAdapterError(CodeInvalidRequest, "itemId must not be empty")
		}
		for _, character := range item.ItemID {
			if character == 0 {
				return nil, NewAdapterError(CodeInvalidRequest, "itemId must not contain NUL")
			}
		}
		if len([]byte(item.ItemID)) > r.config.Limits.MaxItemIDBytes {
			return nil, NewAdapterError(CodeItemIDTooLong, "itemId exceeds configured limit")
		}
		if err := validateWriteValue(item.VarType, item.Value, r.config.Limits.ArrayLimits()); err != nil {
			return nil, err
		}
	}

	responses := make(chan daThreadResponse[[]WriteResult], 1)
	command := daThreadCommand{
		context: ctx,
		name:    "Write",
		run: func(session *daThreadSession) {
			if session.syncIO == nil || session.registrations == nil {
				responses <- daThreadResponse[[]WriteResult]{err: NewAdapterError(CodeRuntimeUnavailable, "OPC DA runtime is not connected")}
				return
			}
			results, err := session.writeValues(ctx, items, r.config.Limits.ArrayLimits())
			r.handleOperationFailure(session, err)
			responses <- daThreadResponse[[]WriteResult]{value: results, err: err}
		},
	}
	if err := r.enqueue(ctx, command); err != nil {
		return nil, err
	}
	// An in-flight COM Write can outlast the caller. Its buffered response
	// lets the owning DA thread complete the operation safely.
	return waitForDAThreadResponse(ctx, r.stopped, responses, command.name, "Write deadline exceeded; source outcome may be unknown")
}

func (r *windowsRuntime) Subscribe(ctx context.Context, request SubscribeRequest) (Subscription, error) {
	if err := request.validate(r.config.Limits); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	accepted := make(chan *daSubscription)
	failures := make(chan error, 1)
	command := daThreadCommand{
		context: ctx,
		name:    "Subscribe",
		skipped: func() { failures <- subscribeDeadline(ctx) },
		run: func(session *daThreadSession) {
			if session.server == nil || session.subscriptions == nil {
				failures <- NewAdapterError(CodeRuntimeUnavailable, "OPC DA runtime is not connected")
				return
			}
			if required := request.RequiredConnectionGeneration; required != 0 && required != session.generation {
				failures <- NewAdapterError(CodeSubscriptionInvalidated, "OPC DA connection generation changed before Subscribe")
				return
			}
			if session.subscribeCapability != "supported" {
				if session.subscribeCapability == "unsupported" {
					failures <- NewAdapterError(CodeSubscribeUnsupported, "OPC DA server does not support callback subscriptions")
					return
				}
				failures <- NewAdapterError(CodeRuntimeUnavailable, "OPC DA Subscribe is unavailable")
				return
			}
			if len(session.subscriptions) >= r.config.Limits.MaxSubscriptions {
				failures <- NewAdapterError(CodeSubscriptionLimit, "subscription limit exceeded")
				return
			}
			session.nextSubscriptionSequence++
			id := subscriptionIDFor(session.generation, session.nextSubscriptionSequence)
			subscription, err := session.createSubscription(id, request, r.config.Limits.ArrayLimits())
			if err != nil {
				r.handleOperationFailure(session, err)
				failures <- err
				return
			}
			if err := r.handoffSubscription(ctx, session, subscription, accepted); err != nil {
				failures <- err
			}
		},
	}
	if err := r.enqueue(ctx, command); err != nil {
		return nil, err
	}
	return waitForDAThreadSubscription(ctx, r.stopped, accepted, failures)
}

func subscribeDeadline(ctx context.Context) error {
	return &AdapterError{
		Code:    CodeRuntimeDeadline,
		Message: "Subscribe deadline exceeded",
		Cause:   ctx.Err(),
	}
}

func waitForDAThreadSubscription(ctx context.Context, stopped <-chan struct{}, accepted <-chan *daSubscription, failures <-chan error) (Subscription, error) {
	select {
	case subscription := <-accepted:
		return subscription, nil
	case err := <-failures:
		return nil, err
	case <-stopped:
		select {
		case err := <-failures:
			return nil, err
		default:
			return nil, NewAdapterError(CodeRuntimeUnavailable, "OPC DA runtime stopped before Subscribe completed")
		}
	case <-ctx.Done():
		select {
		case err := <-failures:
			return nil, err
		default:
			return nil, subscribeDeadline(ctx)
		}
	}
}

// handoffSubscription runs on the DA thread. The unbuffered send transfers
// ownership to a receiving caller, and cancellation releases an unclaimed group.
func (r *windowsRuntime) handoffSubscription(ctx context.Context, session *daThreadSession, subscription *daSubscription, accepted chan<- *daSubscription) error {
	if ctx.Err() != nil {
		subscription.teardown(session.server, abandonedSubscriptionError())
		return nil
	}
	subscription.release.finished = make(chan struct{})
	subscription.release.pending = subscription.pending
	r.subscriptionReleases.Store(subscription.id, &subscription.release)
	session.subscriptions[subscription.id] = subscription
	r.updateSubscriptionCount(len(session.subscriptions))

	// Publish the release slot before checking state. A terminal transition
	// either sees this slot or makes the check fail.
	if err := r.requireConnected(); err != nil {
		failure := NewAdapterError(CodeSubscriptionInvalidated, "OPC DA runtime became unavailable during subscription setup")
		r.releaseSubscription(session, subscription, failure)
		return failure
	}
	select {
	case accepted <- subscription:
		return nil
	case <-ctx.Done():
		r.releaseSubscription(session, subscription, abandonedSubscriptionError())
		return nil
	case <-subscription.Done():
		failure := subscription.Err()
		r.releaseSubscription(session, subscription, failure)
		return failure
	}
}

func abandonedSubscriptionError() error {
	return NewAdapterError(CodeSubscriptionInvalidated,
		"OPC DA subscription was removed because Subscribe ended before delivery")
}

func (r *windowsRuntime) Unsubscribe(ctx context.Context, id SubscriptionID) error {
	if id == "" {
		return NewAdapterError(CodeInvalidRequest, "subscriptionId must not be empty")
	}
	if err := r.requireConnected(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return &AdapterError{Code: CodeRuntimeDeadline, Message: "Unsubscribe deadline exceeded", Cause: err}
	}
	slot, ok := r.subscriptionReleases.Load(id)
	if !ok {
		return NewAdapterError(CodeSubscriptionNotFound, "subscription is not known to this connection generation")
	}
	release := slot.(*daSubscriptionRelease)
	var requestedAt time.Time
	if r.timings != nil {
		requestedAt = time.Now()
	}
	if release.requestedAt.CompareAndSwap(nil, &requestedAt) {
		r.releasesPending.Store(true)
		if err := r.signalWork("Unsubscribe"); err != nil {
			return err
		}
	}

	// Caller cancellation ends the wait. The DA thread still owns teardown.
	select {
	case <-release.finished:
		return nil
	case <-ctx.Done():
		select {
		case <-release.finished:
			return nil
		default:
			return &AdapterError{Code: CodeRuntimeDeadline, Message: "Unsubscribe deadline exceeded", Cause: ctx.Err()}
		}
	}
}

func (r *windowsRuntime) updateSubscriptionCount(count int) {
	r.updateStatus(func(status *RuntimeStatus) {
		if status.State == RuntimeStateConnected {
			status.SubscriptionCount = count
		}
	})
}

// invalidateLiveSubscriptions signals Go-owned handles from outside the DA
// thread. The DA thread retains ownership of all COM resources and cleanup.
func (r *windowsRuntime) invalidateLiveSubscriptions(err error) {
	r.subscriptionReleases.Range(func(_, value any) bool {
		if pending := value.(*daSubscriptionRelease).pending; pending != nil {
			pending.invalidate(err)
		}
		return true
	})
}

func (r *windowsRuntime) Shutdown(ctx context.Context) error {
	r.stopOnce.Do(func() {
		r.setState(RuntimeStateStopping)
		r.invalidateLiveSubscriptions(NewAdapterError(CodeSubscriptionInvalidated, "OPC DA runtime is shutting down"))
		close(r.stop)
		_ = r.signalWakeEvent()
	})
	select {
	case <-r.stopped:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *windowsRuntime) requireConnected() error {
	r.statusMu.RLock()
	defer r.statusMu.RUnlock()
	return r.requireConnectedLocked()
}

func (r *windowsRuntime) requireConnectedLocked() error {
	if r.degraded.Load() {
		return NewAdapterError(CodeRuntimeUnavailable, "OPC DA runtime is degraded; process restart is required")
	}
	if r.status.State != RuntimeStateConnected {
		return NewAdapterError(CodeRuntimeUnavailable, "OPC DA runtime is not connected")
	}
	return nil
}

func (r *windowsRuntime) enqueue(ctx context.Context, command daThreadCommand) error {
	if err := r.admitCommand(ctx.Err(), command); err != nil {
		return err
	}
	return r.signalWork(command.name)
}

func (r *windowsRuntime) admitCommand(contextErr error, command daThreadCommand) error {
	// Admission and terminal state changes share the status lock. After
	// stopping starts, callers cannot retain new work in the queue.
	r.statusMu.RLock()
	defer r.statusMu.RUnlock()
	if err := r.requireConnectedLocked(); err != nil {
		return err
	}
	if contextErr != nil {
		return &AdapterError{Code: CodeRuntimeDeadline, Message: "request deadline exceeded before enqueue", Cause: contextErr}
	}
	if r.timings != nil {
		command.enqueued = time.Now()
	}
	select {
	case r.commands <- command:
		return nil
	default:
		return NewAdapterError(CodeQueueFull, "DA command queue is full")
	}
}

func (r *windowsRuntime) signalWork(operation string) error {
	if err := r.signalWakeEvent(); err != nil {
		r.markDegraded("failed to wake the DA thread; process restart is required")
		return &AdapterError{
			Code:    CodeRuntimeUnavailable,
			Message: operation + " queue wake failed; source outcome may be unknown and process restart is required",
			Cause:   err,
		}
	}
	return nil
}

func (r *windowsRuntime) signalWakeEvent() error {
	r.wakeMu.Lock()
	defer r.wakeMu.Unlock()
	if r.wake == 0 {
		// The DA thread has finished its work. Pending calls observe stopped.
		return nil
	}
	return r.wake.signal()
}

func (r *windowsRuntime) closeWakeEvent() {
	r.wakeMu.Lock()
	defer r.wakeMu.Unlock()
	r.wake.close()
	r.wake = 0
}

func (r *windowsRuntime) handleOperationFailure(session *daThreadSession, err error) {
	if !isConnectionLoss(err) || r.degraded.Load() {
		return
	}
	r.recordSourceFailure("OPC DA operation", err)
	r.setState(RuntimeStateDisconnected)
	r.disconnect(session)
	r.scheduleReconnect(session)
}

func (r *windowsRuntime) recordSourceFailure(fallbackOperation string, err error) {
	diagnostic := SourceDiagnostic{Operation: fallbackOperation}
	var sourceError *SourceError
	var callError *comCallError
	switch {
	case errors.As(err, &sourceError):
		diagnostic.Operation = sourceError.Operation
		diagnostic.HRESULT = sourceError.HRESULT
		diagnostic.HRESULTPresent = true
	case errors.As(err, &callError):
		diagnostic.Operation = callError.Operation
		diagnostic.HRESULT = callError.HRESULT
		diagnostic.HRESULTPresent = true
	}
	r.updateStatus(func(status *RuntimeStatus) {
		status.LastSourceError = diagnostic
		status.LastSourceErrorSet = true
	})
}

func (r *windowsRuntime) beginCOMWatchdog(operation string) func() {
	done := make(chan struct{})
	var once sync.Once
	timer := time.NewTimer(r.config.COMCallWatchdog)
	go func() {
		select {
		case <-timer.C:
			r.markDegraded(operation + " exceeded the COM call watchdog; process restart is required")
		case <-done:
		}
	}()
	return func() {
		once.Do(func() {
			if timer.Stop() {
				close(done)
			}
		})
	}
}

func (r *windowsRuntime) markDegraded(reason string) {
	r.updateStatus(func(status *RuntimeStatus) {
		if status.State == RuntimeStateStopped {
			return
		}
		r.degraded.Store(true)
		status.State = RuntimeStateDegraded
		status.Capabilities = Capabilities{Browse: "unavailable", Properties: "unavailable"}
		status.SubscriptionCount = 0
		status.DegradedReason = reason
	})
	r.invalidateLiveSubscriptions(NewAdapterError(CodeSubscriptionInvalidated, "OPC DA runtime is degraded; process restart is required"))
}

func (r *windowsRuntime) allowsConnection(state RuntimeState) bool {
	return !r.degraded.Load() && state != RuntimeStateDegraded &&
		state != RuntimeStateStopping && state != RuntimeStateStopped
}

func (r *windowsRuntime) setState(state RuntimeState) bool {
	r.statusMu.Lock()
	defer r.statusMu.Unlock()
	if r.status.State == RuntimeStateStopped {
		return false
	}
	switch state {
	case RuntimeStateConnecting, RuntimeStateReconnecting, RuntimeStateDisconnected:
		if !r.allowsConnection(r.status.State) {
			return false
		}
	}
	r.status.State = state
	if state == RuntimeStateReconnecting {
		r.status.ReconnectCount++
	}
	if state != RuntimeStateConnected {
		r.status.Capabilities = Capabilities{Browse: "unavailable", Properties: "unavailable"}
		r.status.SubscriptionCount = 0
	}
	return true
}

func (r *windowsRuntime) updateStatus(update func(*RuntimeStatus)) {
	r.statusMu.Lock()
	defer r.statusMu.Unlock()
	update(&r.status)
}

// AvailableItemProperties reports which properties the source offers for one
// item, in the source's own order.
func (r *windowsRuntime) AvailableItemProperties(ctx context.Context, itemID string) ([]AvailableProperty, error) {
	if err := r.validatePropertyItemID(itemID); err != nil {
		return nil, err
	}

	responses := make(chan daThreadResponse[[]AvailableProperty], 1)
	command := daThreadCommand{
		context: ctx,
		name:    "QueryAvailableProperties",
		run: func(session *daThreadSession) {
			available, err := session.queryAvailableProperties(itemID, r.config.Limits)
			r.handleOperationFailure(session, err)
			responses <- daThreadResponse[[]AvailableProperty]{value: available, err: err}
		},
	}
	if err := r.enqueue(ctx, command); err != nil {
		return nil, err
	}
	return waitForDAThreadResponse(ctx, r.stopped, responses, command.name, "QueryAvailableProperties deadline exceeded")
}

// ItemProperties reads property values for one item. Results match the
// requested identifiers in size and order.
func (r *windowsRuntime) ItemProperties(ctx context.Context, request ItemPropertiesRequest) ([]ItemPropertyValue, error) {
	if err := r.validatePropertyItemID(request.ItemID); err != nil {
		return nil, err
	}
	if len(request.Properties) == 0 {
		return nil, NewAdapterError(CodeInvalidRequest, "ItemProperties requires at least one property")
	}
	if len(request.Properties) > r.config.Limits.MaxItemProperties {
		return nil, NewAdapterError(CodeRequestLimitExceeded, "item property limit exceeded")
	}
	// The value and quality of an item belong to Read and Subscribe, which
	// carry the timestamp and the raw quality with them. Answering the same
	// question here would produce a second, poorer answer to it.
	for _, property := range request.Properties {
		if property == PropertyValue || property == PropertyQuality || property == PropertyTimestamp {
			return nil, NewAdapterError(CodeInvalidRequest,
				"item value, quality and timestamp are read through Read or Subscribe, not as properties")
		}
	}

	responses := make(chan daThreadResponse[[]ItemPropertyValue], 1)
	command := daThreadCommand{
		context: ctx,
		name:    "GetItemProperties",
		run: func(session *daThreadSession) {
			values, err := session.getItemProperties(request, r.config.Limits)
			r.handleOperationFailure(session, err)
			responses <- daThreadResponse[[]ItemPropertyValue]{value: values, err: err}
		},
	}
	if err := r.enqueue(ctx, command); err != nil {
		return nil, err
	}
	return waitForDAThreadResponse(ctx, r.stopped, responses, command.name, "GetItemProperties deadline exceeded")
}

func (r *windowsRuntime) validatePropertyItemID(itemID string) error {
	if itemID == "" {
		return NewAdapterError(CodeInvalidRequest, "itemId must not be empty")
	}
	for _, character := range itemID {
		if character == 0 {
			return NewAdapterError(CodeInvalidRequest, "itemId must not contain NUL")
		}
	}
	if len([]byte(itemID)) > r.config.Limits.MaxItemIDBytes {
		return NewAdapterError(CodeItemIDTooLong, "itemId exceeds configured limit")
	}
	return nil
}
