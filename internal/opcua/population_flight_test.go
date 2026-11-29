package opcua

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jiind/opcda-access-adapter/internal/opcda"
)

type failedPopulationRuntime struct {
	stubRuntime
	started chan struct{}
	release chan struct{}
	once    sync.Once
	failure error
	calls   atomic.Int64
}

func (r *failedPopulationRuntime) waitForResult(ctx context.Context) error {
	r.calls.Add(1)
	r.once.Do(func() { close(r.started) })
	select {
	case <-r.release:
		return r.failure
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *failedPopulationRuntime) Browse(ctx context.Context, _ opcda.BrowseRequest) (opcda.BrowseResult, error) {
	return opcda.BrowseResult{}, r.waitForResult(ctx)
}

func (r *failedPopulationRuntime) AvailableItemProperties(ctx context.Context, _ string) ([]opcda.AvailableProperty, error) {
	return nil, r.waitForResult(ctx)
}

type populationWaitContext struct {
	context.Context
	entered chan struct{}
	once    sync.Once
}

func (ctx *populationWaitContext) Done() <-chan struct{} {
	ctx.once.Do(func() { close(ctx.entered) })
	return ctx.Context.Done()
}

func TestConcurrentDiscoveryPreservesTheSharedSourceError(t *testing.T) {
	for _, query := range []struct {
		name string
		run  func(context.Context, *Populator) error
	}{
		{"branch", func(ctx context.Context, p *Populator) error { return p.EnsureBranch(ctx, nil, channelEpoch) }},
		{"properties", func(ctx context.Context, p *Populator) error {
			return p.EnsureItemProperties(ctx, "Item", channelEpoch)
		}},
	} {
		t.Run(query.name, func(t *testing.T) {
			failure := opcda.NewAdapterError(opcda.CodeRequestLimitExceeded, "fixture Browse limit reached")
			runtime := &failedPopulationRuntime{
				started: make(chan struct{}), release: make(chan struct{}), failure: failure,
			}
			populator, space := newTestPopulator(t, runtime, DefaultPopulationLimits())
			if err := space.PopulateBranch(nil, []opcda.BrowseEntry{{
				Kind: opcda.BrowseEntryItem, Name: "Item", ItemID: itemID("Item"),
			}}); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			original := make(chan error, 1)
			go func() { original <- query.run(ctx, populator) }()
			select {
			case <-runtime.started:
			case <-ctx.Done():
				t.Fatal("the original source call did not start")
			}
			follower := &populationWaitContext{Context: ctx, entered: make(chan struct{})}
			joined := make(chan error, 1)
			go func() { joined <- query.run(follower, populator) }()
			select {
			case <-follower.entered:
			case <-ctx.Done():
				t.Fatal("the concurrent request did not wait for discovery")
			}
			cancelled, cancelFollower := context.WithCancel(ctx)
			defer cancelFollower()
			leaving := &populationWaitContext{Context: cancelled, entered: make(chan struct{})}
			withdrawn := make(chan error, 1)
			go func() { withdrawn <- query.run(leaving, populator) }()
			select {
			case <-leaving.entered:
			case <-ctx.Done():
				t.Fatal("the canceling request did not wait for discovery")
			}
			cancelFollower()
			if err := <-withdrawn; err == nil || statusForPopulationError(err) != StatusBadTimeout {
				t.Fatalf("the canceled request returned %v, want Bad_Timeout", err)
			}
			close(runtime.release)
			for _, request := range []<-chan error{original, joined} {
				if err := <-request; err != failure || statusForPopulationError(err) != StatusBadTooManyOperations {
					t.Fatalf("discovery returned %v, want the shared source error", err)
				}
			}
			if got := runtime.calls.Load(); got != 1 {
				t.Fatalf("shared discovery called the source %d times, want 1", got)
			}
			runtime.failure = nil
			if err := query.run(ctx, populator); err != nil || runtime.calls.Load() != 2 {
				t.Fatalf("retry after a failed discovery returned %v after %d source calls", err, runtime.calls.Load())
			}
		})
	}
}

func TestInFlightPropertyDiscoveryCannotRestoreRetiredMetadata(t *testing.T) {
	const item opcda.DAItemID = "PropertyOwner"
	id := ItemNodeID(item)
	version := opcda.ItemRegistrationVersion{ConnectionGeneration: 1, Sequence: 1}
	runtime := &failedPopulationRuntime{
		stubRuntime: stubRuntime{connectionGeneration: 1},
		started:     make(chan struct{}),
		release:     make(chan struct{}),
	}
	populator, space := newTestPopulator(t, runtime, DefaultPopulationLimits())
	if err := space.PopulateBranch(nil, []opcda.BrowseEntry{{
		Kind: opcda.BrowseEntryItem, Name: string(item), ItemID: itemID(string(item)),
	}}); err != nil {
		t.Fatal(err)
	}
	space.LearnFromRead(id, opcda.ReadResult{ItemID: item, CanonicalType: varType(opcda.VTI4), RegistrationVersion: version}, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- populator.EnsureItemProperties(ctx, item, channelEpoch) }()
	select {
	case <-runtime.started:
	case <-ctx.Done():
		t.Fatal("the property inventory call did not start")
	}

	space.retireItemRegistration(id, version)
	close(runtime.release)
	if err := <-done; err == nil || statusForPopulationError(err) != StatusBadOutOfService {
		t.Errorf("the old property discovery returned %v, want Bad_OutOfService", err)
	}
	node, _ := space.Node(id)
	if node.hasCurrentProperties(1) {
		t.Error("the old property inventory was attached after retirement")
	}
	if err := populator.EnsureItemProperties(ctx, item, channelEpoch); err != nil {
		t.Fatalf("a fresh property discovery returned %v", err)
	}
	if got := runtime.calls.Load(); got != 2 {
		t.Errorf("property discovery called the source %d times, want 2", got)
	}
}
