//go:build windows

package opcda

import (
	"context"
	"testing"
)

func TestConnectionAttemptsKeepTerminalRuntimeState(t *testing.T) {
	for _, state := range []RuntimeState{RuntimeStateStopping, RuntimeStateStopped} {
		t.Run(string(state), func(t *testing.T) {
			daRuntime := &windowsRuntime{
				// The empty source keeps this regression independent of COM activation.
				config: Config{Limits: DefaultLimits()}.withDefaults(),
				status: RuntimeStatus{State: state, ConnectionGeneration: 3, ReconnectCount: 2},
			}
			for _, reconnect := range []bool{false, true} {
				daRuntime.status.State = state
				daRuntime.status.ReconnectCount = 2
				daRuntime.status.LastSourceErrorSet = false
				session := &daThreadSession{}
				daRuntime.tryConnect(session, reconnect)
				status := daRuntime.Status(context.Background())
				if status.State != state || status.ConnectionGeneration != 3 || status.ReconnectCount != 2 || status.LastSourceErrorSet {
					t.Errorf("connect attempt in %s with reconnect=%t changed status to %+v", state, reconnect, status)
				}
				if !session.reconnectAt.IsZero() {
					t.Errorf("connect attempt in %s scheduled a retry", state)
				}
			}

			daRuntime.status.State = state
			session := &daThreadSession{}
			daRuntime.scheduleReconnect(session)
			if !session.reconnectAt.IsZero() {
				t.Errorf("scheduling in %s installed a retry", state)
			}
		})
	}
}

func TestStoppedRuntimeKeepsItsStateOnShutdownAndWatchdog(t *testing.T) {
	wake, err := createWakeEvent()
	if err != nil {
		t.Fatal(err)
	}
	defer wake.close()
	daRuntime := &windowsRuntime{
		wake: wake,
		stop: make(chan struct{}), stopped: make(chan struct{}),
		status: RuntimeStatus{State: RuntimeStateStopped},
	}
	close(daRuntime.stopped)
	if err := daRuntime.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if state := daRuntime.Status(context.Background()).State; state != RuntimeStateStopped {
		t.Errorf("shutdown changed the stopped runtime to %s", state)
	}

	daRuntime.status.State = RuntimeStateStopped
	daRuntime.markDegraded("fixture late watchdog")
	if state := daRuntime.Status(context.Background()).State; state != RuntimeStateStopped {
		t.Errorf("late watchdog changed the stopped runtime to %s", state)
	}
}

func TestCompletedConnectionKeepsTerminalRuntimeState(t *testing.T) {
	for _, state := range []RuntimeState{RuntimeStateStopping, RuntimeStateStopped, RuntimeStateDegraded} {
		t.Run(string(state), func(t *testing.T) {
			daRuntime := &windowsRuntime{
				status: RuntimeStatus{
					State: state, ConnectionGeneration: 3,
					LastSourceError:    SourceDiagnostic{Operation: "fixture failure", HRESULT: rpcEDisconnected, HRESULTPresent: true},
					LastSourceErrorSet: true,
				},
			}
			if state == RuntimeStateDegraded {
				daRuntime.markDegraded("fixture watchdog expired")
			}
			session := &daThreadSession{lastGeneration: 3, browseCapability: "supported", subscribeCapability: "supported"}
			session.beginConnectionGeneration(1)
			daRuntime.publishConnected(session)
			status := daRuntime.Status(context.Background())
			if status.State != state || status.ConnectionGeneration != 3 || status.Capabilities.Read || status.Capabilities.Subscribe ||
				!status.LastSourceErrorSet || status.LastSourceError.HRESULT != rpcEDisconnected {
				t.Errorf("completed connection changed terminal status to %+v", status)
			}
		})
	}
}
