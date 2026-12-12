package chat

import (
	"sync"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/store"
)

func holdStartup(t *testing.T, h *Hub) func() {
	t.Helper()
	h.upMu.Lock()
	release := sync.OnceFunc(h.upMu.Unlock)
	t.Cleanup(release)
	return release
}

func awaitStartupSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the connection worker")
	}
}

func TestDisconnectCancelsBeforeAnnouncingStopped(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var h *Hub
	announced := false
	h = New("demo", dir, testLor(dir), st, func(event string, value any) {
		if event == EvAgent && value.(AgentStatus).State == StateStopped {
			announced = true
			if h.ctx.Err() == nil {
				t.Error("the old worker can still publish state during the stop notification")
			}
		}
	})
	release := holdStartup(t, h)
	h.ConnectAsync()
	// Let the worker finish once the old connection has been cancelled.
	go func() {
		select {
		case <-h.ctx.Done():
		case <-time.After(5 * time.Second):
		}
		release()
	}()
	h.Disconnect()
	if !announced {
		t.Fatal("no stop notification")
	}
}

func TestAsyncStartCanBeStoppedBeforeTheWorkerRuns(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := New("demo", dir, testLor(dir), st, func(string, any) {})
	release := holdStartup(t, h)
	h.ConnectAsync()
	if state := h.Status().State; state != StateStarting {
		release()
		h.Disconnect()
		t.Fatalf("returned before registering the start: %s", state)
	}
	stopped := make(chan struct{})
	go func() { h.Disconnect(); close(stopped) }()
	awaitStartupSignal(t, h.ctx.Done())
	release()
	awaitStartupSignal(t, stopped)
	if state := h.Status().State; state != StateStopped {
		t.Fatalf("state after stopping a new connection: %s", state)
	}
}

func TestDisconnectWaitsForAStartInProgress(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	starting := make(chan struct{})
	h := New("demo", dir, testLor(dir), st, func(event string, value any) {
		if event == EvAgent && value.(AgentStatus).State == StateStarting {
			close(starting)
		}
	})
	// A start blocked on the previous one must finish before its caller can
	// remove the project folder or restore the test's environment.
	release := holdStartup(t, h)
	finished := make(chan error, 1)
	go func() { finished <- h.Connect() }()
	awaitStartupSignal(t, starting)
	stopped := make(chan struct{})
	go func() { h.Disconnect(); close(stopped) }()
	awaitStartupSignal(t, h.ctx.Done())
	select {
	case <-stopped:
		t.Error("Disconnect returned while Connect was still starting")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	select {
	case err := <-finished:
		if err == nil {
			t.Error("a cancelled start succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the cancelled start did not return")
	}
	awaitStartupSignal(t, stopped)
}
