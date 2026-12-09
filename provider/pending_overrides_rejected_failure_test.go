package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func readPendingQueue(t *testing.T, path string) []pendingOp {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read queue: %v", err)
	}
	var ops []pendingOp
	if err := json.Unmarshal(data, &ops); err != nil {
		t.Fatalf("parse queue: %v", err)
	}
	return ops
}

// A rejected op is only safe to lose once the archive holds it. When the
// archive cannot be written the batch must not be committed at all: its
// claimed file stays on disk holding the whole batch, and the retry archives
// the refusal before the receipt lands. Nothing of the batch may be durable,
// or a later persist would write its value without the receipt.
func TestMergePendingOverrides_KeepsRejectedOpsWhenArchiveWriteFails(t *testing.T) {
	home := withTempHome(t)
	writePendingOverrides(t, home,
		`[{"op":"set","key":"proxy_url_max","value":"7"},{"op":"set","key":"not-a-real-key","value":"x"}]`)
	dir := stateDirFor(home)
	// A directory where the archive's temp file goes makes the write fail
	// deterministically (os.WriteFile onto a directory), without depending on
	// file permissions the test user may bypass.
	if err := os.Mkdir(filepath.Join(dir, pendingOverridesRejectedFile+".tmp"), 0o700); err != nil {
		t.Fatalf("plant temp directory: %v", err)
	}

	state := newControlState()
	mergePendingOverrides(state)

	if v, found := state.get("proxy_url_max"); !found || v != "7" {
		t.Fatalf("valid op not applied: %q %v", v, found)
	}
	claimPath := onlyClaimPath(t, dir)
	ops := readPendingQueue(t, claimPath)
	if len(ops) != 2 {
		t.Fatalf("claimed batch after the failed archive = %+v, want both ops kept", ops)
	}
	reloaded, err := loadControlState()
	if err != nil {
		t.Fatalf("loadControlState: %v", err)
	}
	if v, found := reloaded.get("proxy_url_max"); found {
		t.Fatalf("an uncommitted batch was persisted as %q", v)
	}
	if reloaded.appliedClaims != nil && len(reloaded.appliedClaims.Receipts) != 0 {
		t.Fatalf("receipts persisted without the archive: %+v", reloaded.appliedClaims.Receipts)
	}

	// Clear the obstruction: the retry records the refusal and consumes the
	// claimed batch, and the already-applied op is not applied a second time.
	if err := os.Remove(filepath.Join(dir, pendingOverridesRejectedFile+".tmp")); err != nil {
		t.Fatalf("remove temp directory: %v", err)
	}
	mergePendingOverrides(state)
	if _, err := os.Stat(claimPath); !os.IsNotExist(err) {
		t.Fatalf("claimed file still present after the retry: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, pendingOverridesRejectedFile))
	if err != nil {
		t.Fatalf("rejected archive missing after the retry: %v", err)
	}
	var recorded []rejectedPendingOverride
	if err := json.Unmarshal(data, &recorded); err != nil {
		t.Fatalf("parse rejected archive: %v", err)
	}
	if len(recorded) != 1 || recorded[0].Key != "not-a-real-key" {
		t.Fatalf("rejected archive = %+v, want the single refusal", recorded)
	}
}

// An archive that cannot be read is not empty history. Treating the read error
// as "no earlier entries" overwrote the operator's earlier rejections with the
// new batch. The batch is not committed and keeps its claimed file.
func TestMergePendingOverrides_KeepsArchiveAndQueueWhenArchiveUnreadable(t *testing.T) {
	home := withTempHome(t)
	writePendingOverrides(t, home,
		`[{"op":"set","key":"proxy_url_max","value":"9"},{"op":"set","key":"not-a-real-key","value":"x"}]`)
	dir := stateDirFor(home)
	archive := filepath.Join(dir, pendingOverridesRejectedFile)
	if err := os.Mkdir(archive, 0o700); err != nil {
		t.Fatalf("plant unreadable archive: %v", err)
	}

	state := newControlState()
	mergePendingOverrides(state)

	if v, found := state.get("proxy_url_max"); !found || v != "9" {
		t.Fatalf("valid op not applied: %q %v", v, found)
	}
	claimPath := onlyClaimPath(t, dir)
	ops := readPendingQueue(t, claimPath)
	if len(ops) != 2 {
		t.Fatalf("claimed batch after an unreadable archive = %+v, want both ops kept", ops)
	}
	if info, err := os.Stat(archive); err != nil || !info.IsDir() {
		t.Fatalf("the existing archive was replaced: %v", err)
	}

	// Once the archive is readable again the refusal is recorded and the
	// claimed batch committed.
	if err := os.Remove(archive); err != nil {
		t.Fatalf("remove archive directory: %v", err)
	}
	mergePendingOverrides(state)
	if _, err := os.Stat(claimPath); !os.IsNotExist(err) {
		t.Fatalf("claimed file still present after the retry: %v", err)
	}
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatalf("rejected archive missing after the retry: %v", err)
	}
	var recorded []rejectedPendingOverride
	if err := json.Unmarshal(data, &recorded); err != nil {
		t.Fatalf("parse rejected archive: %v", err)
	}
	if len(recorded) != 1 || recorded[0].Key != "not-a-real-key" {
		t.Fatalf("rejected archive = %+v, want the single refusal", recorded)
	}
}
