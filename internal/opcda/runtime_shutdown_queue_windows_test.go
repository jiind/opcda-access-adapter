//go:build windows

package opcda

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestDAThreadDoesNotDispatchQueuedWriteDuringShutdown(t *testing.T) {
	daRuntime := &windowsRuntime{
		config:   Config{}.withDefaults(),
		commands: make(chan daThreadCommand, 1),
		stop:     make(chan struct{}),
		status:   RuntimeStatus{State: RuntimeStateStopping},
	}
	// Shutdown sets the state before invalidating subscription handles
	// and closing stop. The DA thread must already skip queued operations.
	ran := false
	daRuntime.commands <- daThreadCommand{
		context: context.Background(),
		name:    "Write",
		run:     func(*daThreadSession) { ran = true },
	}
	daRuntime.processReadyCommands(&daThreadSession{})
	if ran {
		t.Fatal("the DA thread dispatched a queued Write after shutdown started")
	}
}

func TestDAThreadDiscardsQueuedCommandsOnStop(t *testing.T) {
	wake, err := createWakeEvent()
	if err != nil {
		t.Fatal(err)
	}
	daRuntime := &windowsRuntime{
		config:   Config{}.withDefaults(),
		commands: make(chan daThreadCommand, 4),
		wake:     wake,
		stop:     make(chan struct{}),
		stopped:  make(chan struct{}),
		status:   RuntimeStatus{State: RuntimeStateStarting},
	}
	started := make(chan error, 1)
	go daRuntime.runDAThread(started)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	// Use the real STA loop and wake event with Go-only fixture commands.
	daRuntime.setState(RuntimeStateConnected)
	entered := make(chan struct{})
	finish := make(chan struct{})
	published := make(chan struct{}, 1)
	unblock := sync.OnceFunc(func() { close(finish) })
	t.Cleanup(func() {
		unblock()
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := daRuntime.Shutdown(cleanup); err != nil {
			t.Error(err)
		}
	})
	if err := daRuntime.enqueue(ctx, daThreadCommand{
		context: ctx,
		name:    "fixture in-flight operation",
		run: func(*daThreadSession) {
			close(entered)
			<-finish
			published <- struct{}{}
		},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("DA thread did not start the fixture command")
	}
	ran := 0
	for range cap(daRuntime.commands) {
		if err := daRuntime.enqueue(ctx, daThreadCommand{
			context: ctx,
			name:    "Write",
			run:     func(*daThreadSession) { ran++ },
		}); err != nil {
			t.Fatal(err)
		}
	}

	shutdownWait, cancelWait := context.WithCancel(ctx)
	cancelWait()
	if err := daRuntime.Shutdown(shutdownWait); !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown wait error = %v, want cancellation while a call is in progress", err)
	}
	unblock()
	if err := daRuntime.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-published:
	default:
		t.Error("the in-flight command did not publish its result")
	}
	if ran != 0 {
		t.Errorf("the DA thread dispatched %d queued Writes during shutdown", ran)
	}
	if depth := daRuntime.Status(ctx).QueueDepth; depth != 0 {
		t.Errorf("the stopped DA thread retained %d queued commands", depth)
	}
}
