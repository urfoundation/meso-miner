package main

import (
	"context"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/urnetwork/connect"
)

func shortControlHome(t *testing.T) string {
	t.Helper()
	base := os.TempDir()
	if runtime.GOOS != "windows" {
		base = "/tmp"
	}
	home, err := os.MkdirTemp(base, "ctrlq")
	if err != nil {
		t.Fatalf("short temp dir: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

// TestControlSocketStartAppliesQueueQueuedBeforeListen covers the window
// between the startup merge and the control socket listening. A set sent there
// finds no socket, so urnet-tools queues it and reports success; without the
// second read the provider would not apply it until the next restart.
func TestControlSocketStartAppliesQueueQueuedBeforeListen(t *testing.T) {
	home := shortControlHome(t)
	state := newControlState()
	path := writePendingOverrides(t, home, `[{"op":"set","key":"node_name","value":"nyc-7"}]`)

	// The socket's shutdown waiter runs until its context ends.
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cleanup, err := startControlSocket(ctx, state)
	if err != nil {
		t.Fatalf("startControlSocket: %v", err)
	}
	t.Cleanup(cleanup)

	applyQueueOnceControlSocketListens(state, time.Time{})

	if v, ok := state.get("node_name"); !ok || v != "nyc-7" {
		t.Fatalf("op queued before the socket listened was not applied: %q %v", v, ok)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("queue not consumed when the socket started listening: %v", err)
	}
}

// TestMergeToListenWindowMeasurement measures the provider's work between
// consuming the queue and listening: the window where a queued command used to
// wait for the next restart. It prints the number instead of asserting one, and
// every startup logs its own ("control socket listening <d> after the queue
// merge") so a slow host shows the real gap.
func TestMergeToListenWindowMeasurement(t *testing.T) {
	home := shortControlHome(t)
	state := newControlState()
	writePendingOverrides(t, home, `[{"op":"set","key":"node_name","value":"nyc-7"}]`)

	// The startup replay sets the process-wide TLS flag, so put it back.
	tlsBefore := connect.SetTlsClientHelloChrome(false)
	connect.SetTlsClientHelloChrome(tlsBefore)
	t.Cleanup(func() { connect.SetTlsClientHelloChrome(tlsBefore) })
	// So does the h3 replay.
	h3Before, rankingBefore := h3AppliedSetting.Load(), h3RankingValue.Load()
	h3GateBefore := connect.H3Enabled()
	t.Cleanup(func() {
		connect.SetH3Enabled(h3GateBefore)
		h3AppliedSetting.Store(h3Before)
		h3RankingValue.Store(rankingBefore)
	})

	// The startup sequence between the two points, in startup order. The clock
	// starts once the merge has consumed the queue.
	mergePendingOverridesAtStartup(state)
	start := time.Now()
	queueMergedAt := start
	applyPersistedRuntimeTuning(state)
	initPersistentErrors()
	initMetricsCountersPersistence(false)
	initAuditRing()
	recordProcessStart(false, false)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cleanup, err := startControlSocket(ctx, state)
	if err != nil {
		t.Fatalf("startControlSocket: %v", err)
	}
	elapsed := time.Since(start)
	applyQueueOnceControlSocketListens(state, queueMergedAt)
	cleanup()

	t.Logf("merge-to-listen window: %s", elapsed.Round(time.Microsecond))
}
