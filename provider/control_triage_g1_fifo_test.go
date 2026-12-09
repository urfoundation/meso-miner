//go:build linux || darwin || freebsd || openbsd

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// L42: a claim-named entry that is a FIFO must never be opened for a blocking
// read while the queue lock is held.
func TestTriageG1FifoClaimDoesNotBlockThePlan(t *testing.T) {
	dir := t.TempDir()
	fifo := controlClaimPath(dir, 1, triageG1ID)
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	t.Cleanup(func() {
		// Unblock a reader stuck in open, so a failing run does not leak it.
		if f, err := os.OpenFile(fifo, os.O_RDWR, 0); err == nil {
			f.Close()
		}
	})
	done := make(chan controlOverlayPlan, 1)
	go func() { done <- planControlOverlay(dir, nil) }()
	select {
	case plan := <-done:
		if plan.StopErr == nil {
			t.Fatal("a FIFO under a claim name must stop the plan, not be read")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("planControlOverlay blocked opening a FIFO under a claim name")
	}
}

func TestTriageG1BeginQueueDrainRefusesFifoBeforeSuperseding(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".urnetwork")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	queue := filepath.Join(dir, controlQueueFile)
	if err := syscall.Mkfifo(queue, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := newControlState().beginQueueDrain(map[string]bool{"node_name": true})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("beginQueueDrain accepted a FIFO queue")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("beginQueueDrain blocked opening a FIFO queue")
	}
	info, err := os.Lstat(queue)
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("queue changed after rejected drain (info %v, err %v)", info, err)
	}
}
