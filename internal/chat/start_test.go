package chat

import (
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/store"
)

func TestAsyncStartCanBeStoppedBeforeTheWorkerRuns(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := New("demo", dir, testLor(dir), st, func(string, any) {})
	h.upMu.Lock()
	h.ConnectAsync()
	if state := h.Status().State; state != StateStarting {
		h.upMu.Unlock()
		h.Disconnect()
		t.Fatalf("returned before registering the start: %s", state)
	}
	stopped := make(chan struct{})
	go func() { h.Disconnect(); close(stopped) }()
	<-h.ctx.Done()
	h.upMu.Unlock()
	<-stopped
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
	h.upMu.Lock()
	finished := make(chan error, 1)
	go func() { finished <- h.Connect() }()
	<-starting
	stopped := make(chan struct{})
	go func() { h.Disconnect(); close(stopped) }()
	<-h.ctx.Done()
	select {
	case <-stopped:
		t.Error("Disconnect returned while Connect was still starting")
	case <-time.After(50 * time.Millisecond):
	}
	h.upMu.Unlock()
	if err := <-finished; err == nil {
		t.Error("a cancelled start succeeded")
	}
	<-stopped
}
