//go:build windows

package opcda

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestDARequestsReturnWhenRuntimeStopsBeforeDispatch(t *testing.T) {
	const item = "Fixture.Item"
	cases := []struct {
		name string
		call func(context.Context, *windowsRuntime) error
	}{
		{"Browse", func(ctx context.Context, r *windowsRuntime) error {
			_, err := r.Browse(ctx, BrowseRequest{})
			return err
		}},
		{"Read", func(ctx context.Context, r *windowsRuntime) error {
			_, err := r.ReadBatch(ctx, ReadRequest{Items: []DAItemID{item}})
			return err
		}},
		{"Write", func(ctx context.Context, r *windowsRuntime) error {
			_, err := r.WriteBatch(ctx, []WriteItem{{ItemID: item, VarType: VTI4, Value: int32(1)}})
			return err
		}},
		{"QueryAvailableProperties", func(ctx context.Context, r *windowsRuntime) error {
			_, err := r.AvailableItemProperties(ctx, item)
			return err
		}},
		{"GetItemProperties", func(ctx context.Context, r *windowsRuntime) error {
			_, err := r.ItemProperties(ctx, ItemPropertiesRequest{ItemID: item, Properties: []PropertyID{PropertyDescription}})
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wake, err := createWakeEvent()
			if err != nil {
				t.Fatal(err)
			}
			defer wake.close()
			daRuntime := &windowsRuntime{
				config: Config{WriteEnabled: true, Limits: DefaultLimits()}.withDefaults(),
				wake:   wake, commands: make(chan daThreadCommand, 1),
				stop: make(chan struct{}), stopped: make(chan struct{}),
				status: RuntimeStatus{State: RuntimeStateConnected},
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			result := make(chan error, 1)
			go func() { result <- tc.call(ctx, daRuntime) }()

			select {
			case command := <-daRuntime.commands:
				if command.name != tc.name {
					t.Fatalf("accepted command = %s, want %s", command.name, tc.name)
				}
			case err := <-result:
				t.Fatalf("the request ended before the runtime accepted it: %v", err)
			case <-time.After(5 * time.Second):
				t.Fatal("the runtime did not accept the request")
			}

			// The DA owner can finish stopping without running a queued command.
			wait, stopWaiting := context.WithCancel(ctx)
			stopWaiting()
			if err := daRuntime.Shutdown(wait); !errors.Is(err, context.Canceled) {
				t.Fatalf("shutdown wait error = %v, want cancellation", err)
			}
			daRuntime.setState(RuntimeStateStopped)
			close(daRuntime.stopped)

			select {
			case err := <-result:
				if !hasCode(err, CodeRuntimeUnavailable) {
					t.Errorf("stopped runtime returned %v, want RUNTIME_UNAVAILABLE", err)
				}
			case <-time.After(time.Second):
				t.Fatal("the request still waited after the DA thread stopped")
			}
		})
	}
}

func TestDAResponseRetainsPublishedResultWhenRuntimeStops(t *testing.T) {
	stopped := make(chan struct{})
	close(stopped)
	cases := []struct {
		name    string
		want    []WriteResult
		failure error
	}{
		{"item result", []WriteResult{{ItemID: "Fixture.Item", HRESULT: SFalse, HRESULTPresent: true}}, nil},
		{"source failure", nil, &SourceError{Operation: "IOPCSyncIO::Write", HRESULT: rpcEDisconnected}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for range 20 {
				responses := make(chan daThreadResponse[[]WriteResult], 1)
				responses <- daThreadResponse[[]WriteResult]{value: tc.want, err: tc.failure}
				results, err := waitForDAThreadResponse(context.Background(), stopped, responses, "Write", "Write deadline exceeded")
				if err != tc.failure || !slices.Equal(results, tc.want) {
					t.Fatalf("runtime stop lost the published Write response, err = %v", err)
				}
			}
		})
	}
}

func TestDASubscribeKeepsPublishedSourceFailure(t *testing.T) {
	stopped := make(chan struct{})
	close(stopped)
	want := &SourceError{Operation: "IOPCServer.AddGroup", HRESULT: rpcEDisconnected}
	accepted := make(chan *daSubscription)
	failures := make(chan error, 1)

	for range 64 {
		failures <- want
		subscription, err := waitForDAThreadSubscription(context.Background(), stopped, accepted, failures)
		if subscription != nil || err != want {
			t.Fatalf("subscription = %v, error = %v, want the exact DA error %v", subscription, err, want)
		}
	}
}

func TestDASubscribeStopReportsUnavailableWithoutResponse(t *testing.T) {
	stopped := make(chan struct{})
	close(stopped)
	subscription, err := waitForDAThreadSubscription(
		context.Background(), stopped, make(chan *daSubscription), make(chan error, 1),
	)
	if subscription != nil || !hasCode(err, CodeRuntimeUnavailable) {
		t.Fatalf("subscription = %v, error = %v, want %s", subscription, err, CodeRuntimeUnavailable)
	}
}
