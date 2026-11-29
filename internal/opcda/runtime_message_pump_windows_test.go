//go:build windows

package opcda

import (
	"context"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestDACommandsYieldToWaitingSTAMessages(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initialized, err := coInitializeSTA()
	if err != nil {
		t.Fatal(err)
	}
	if initialized {
		defer coUninitialize()
	}
	pumpWindowMessages()

	const commandCount = 64
	const wmTimer = 0x0113
	completed := 0
	dispatchedAt := -1
	killTimer := user32.NewProc("KillTimer")
	callback := syscall.NewCallback(func(_, _, id, _ uintptr) uintptr {
		killTimer.Call(0, id)
		dispatchedAt = completed
		return 0
	})
	timer, _, err := user32.NewProc("SetTimer").Call(0, 0, 10, callback)
	if timer == 0 {
		t.Fatalf("create STA timer: %v", err)
	}
	defer func() {
		killTimer.Call(0, timer)
		pumpWindowMessages()
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		message, waiting := peekFixtureMessage(wmTimer, 0)
		if waiting && message.WParam == timer {
			break
		}
		if !time.Now().Before(deadline) {
			t.Fatal("the STA timer did not enqueue a message")
		}
		time.Sleep(time.Millisecond)
	}

	daRuntime := &windowsRuntime{
		config:   Config{}.withDefaults(),
		commands: make(chan daThreadCommand, commandCount),
	}
	session := &daThreadSession{}
	session.beginConnectionGeneration(1)
	session.subscriptions["sub-1-1"] = &daSubscription{pending: newPendingUpdates(0)}
	for range commandCount {
		daRuntime.commands <- daThreadCommand{
			context: context.Background(),
			name:    "fixture DA command",
			run:     func(*daThreadSession) { completed++ },
		}
	}
	if !daRuntime.processReadyCommands(session) || completed != commandCount {
		t.Fatalf("the DA thread completed %d of %d queued commands", completed, commandCount)
	}
	// The runtime pumps once more when the DA command queue is empty.
	pumpWindowMessages()
	if dispatchedAt < 0 || dispatchedAt >= commandCount {
		t.Fatalf("the STA timer dispatched after %d of %d commands, want dispatch while commands are still queued", dispatchedAt, commandCount)
	}
}

func TestSTAWindowMessagePumpUsesBoundedPasses(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pumpWindowMessages()

	const fixtureMessage = 0x8000 + 21 // WM_APP + 21
	const messageCount = 96
	defer func() {
		for {
			if _, waiting := peekFixtureMessage(fixtureMessage, pmRemove); !waiting {
				return
			}
		}
	}()
	thread, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
	post := user32.NewProc("PostThreadMessageW")
	for index := 1; index <= messageCount; index++ {
		if posted, _, err := post.Call(thread, fixtureMessage, uintptr(index), 0); posted == 0 {
			t.Fatalf("queue test message %d: %v", index, err)
		}
	}
	findNext := func() uintptr {
		message, waiting := peekFixtureMessage(fixtureMessage, 0)
		if !waiting {
			return messageCount + 1
		}
		return message.WParam
	}
	pumpWindowMessages()
	next := findNext()
	if next <= 1 || next > messageCount {
		t.Fatalf("the first pump advanced to message %d of %d, want some queued messages left", next, messageCount)
	}

	wake, err := createWakeEvent()
	if err != nil {
		t.Fatal(err)
	}
	defer wake.close()
	// The wait must dispatch previously seen input without a new wake signal.
	if err := waitForDAWork(wake, time.Second); err != nil {
		t.Fatal(err)
	}
	if afterWait := findNext(); afterWait <= next {
		t.Errorf("wait left the first queued message at %d, want dispatch to advance from %d", afterWait, next)
	}
}

func peekFixtureMessage(kind, flags uintptr) (windowMessage, bool) {
	var message windowMessage
	ready, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&message)), 0, kind, kind, flags)
	return message, ready != 0
}
