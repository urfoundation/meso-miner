package main

import (
	"path/filepath"
	"testing"
)

func TestLifetimeConcurrentWritersMergeDeltas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lifetime.json")
	a, b := loadLifetimeMetrics(path), loadLifetimeMetrics(path)
	a.Add(1, 0, 0, 0, 0, 0, 10)
	b.Add(2, 0, 0, 0, 0, 0, 20)
	a.Flush()
	b.Flush()
	a.Add(4, 0, 0, 0, 0, 0, 40)
	a.Flush()
	got := loadLifetimeMetrics(path)
	pqe, _, _, _, _, _, billed := got.Snapshot()
	if pqe != 7 || billed != 70 {
		t.Fatalf("merged pqe=%d billed=%d", pqe, billed)
	}
}

func TestLifetimeResetAddsUncommittedStaleTraffic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lifetime.json")
	a, b := loadLifetimeMetrics(path), loadLifetimeMetrics(path)
	a.Add(1, 0, 0, 0, 0, 0, 10)
	a.AddMoved(30)
	b.Add(2, 0, 0, 0, 0, 0, 20)
	b.AddMoved(60)
	a.Flush()
	if err := a.ResetTraffic(); err != nil {
		t.Fatal(err)
	}
	// Successor records post-reset traffic before stale parent flushes.
	a.Add(0, 0, 0, 0, 0, 0, 7)
	a.AddMoved(19)
	a.Flush()

	// Stale parent flushes pre-reset deltas: join the new epoch without clobbering post-reset bytes.
	b.Flush()
	got := loadLifetimeMetrics(path)
	pqe, _, _, _, _, _, billed := got.Snapshot()
	gotBill, gotMoved := got.TrafficTotals()
	if pqe != 3 || billed != 27 || gotBill != 27 || gotMoved != 79 {
		t.Fatalf("after reset pqe=%d billed=%d/%d moved=%d, want 3/27/79", pqe, billed, gotBill, gotMoved)
	}
}

// Committed traffic belongs to the old epoch and must not be restored by a stale writer.
func TestLifetimeResetDoesNotRestoreCommittedTraffic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lifetime.json")
	a := loadLifetimeMetrics(path)
	a.Add(0, 0, 0, 0, 0, 0, 100)
	a.AddMoved(200)
	a.Flush()
	b := loadLifetimeMetrics(path)
	if err := a.ResetTraffic(); err != nil {
		t.Fatal(err)
	}
	a.Add(0, 0, 0, 0, 0, 0, 7)
	a.AddMoved(19)
	a.Flush()
	b.Add(1, 0, 0, 0, 0, 0, 0)
	b.Flush()
	bill, moved := loadLifetimeMetrics(path).TrafficTotals()
	if bill != 7 || moved != 19 {
		t.Fatalf("traffic = %d/%d, want 7/19", bill, moved)
	}
}
