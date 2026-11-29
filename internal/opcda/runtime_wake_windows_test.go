//go:build windows

package opcda

import (
	"context"
	"testing"
	"time"
)

func TestStoppedDAThreadRetiresWakeEvent(t *testing.T) {
	fixture, err := New(Config{Limits: DefaultLimits()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := fixture.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	daRuntime := fixture.(*windowsRuntime)
	if daRuntime.wake != 0 {
		t.Fatal("the stopped DA thread retains a closed wake event handle")
	}
	if err := daRuntime.signalWork("fixture delayed wake"); err != nil {
		t.Errorf("delayed wake returned %v after the DA thread stopped", err)
	}
}
