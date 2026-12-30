package ui

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestDesktopConcurrentLaunchAndReconnect(t *testing.T) {
	var d desktop
	var launches atomic.Int32
	var live atomic.Bool
	launch := func() error { launches.Add(1); return nil }
	show := func(route string) {
		if err := d.show(route, live.Load, launch, func(string) bool { return false }); err != nil {
			t.Error(err)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 25; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); show("") }()
	}
	wg.Wait()
	show("setup_ai")
	pending, disconnect := d.connected("Pissel [test]")
	if pending != "setup_ai" || launches.Load() != 1 {
		t.Fatal(pending, launches.Load())
	}
	live.Store(true)
	disconnect()
	show("study_pending")
	pending, disconnect = d.connected("Pissel [test]")
	if pending != "study_pending" || launches.Load() != 1 {
		t.Fatal(pending, launches.Load())
	}
	disconnect()
	live.Store(false)
	show("")
	if launches.Load() != 2 {
		t.Fatal("closed window did not reopen")
	}
}

func TestDesktopConnectedAndLaunchFailure(t *testing.T) {
	var d desktop
	launch := func() error { return errors.New("failed") }
	focus := func() bool { return false }
	var got string
	notify := func(kind string) bool { got = kind; return true }
	if d.show("", focus, launch, notify) == nil {
		t.Fatal("expected failure")
	}
	if d.show("", focus, launch, notify) == nil {
		t.Fatal("retry was suppressed")
	}
	_, disconnect := d.connected("Pissel [test]")
	defer disconnect()
	if err := d.show("study_pending", focus, launch, notify); err != nil || got != "study_pending" {
		t.Fatal(err, got)
	}
}
