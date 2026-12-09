package main

import (
	"os"
	"testing"
)

// A hot-swap hands the state directory to a successor that loads
// provider_state.json fresh and adopts it with replaceAllWithMeta. The receipts
// have to survive that reload and every persist on the way, or the successor
// sees a claimed file with no proof it landed and either replays it over a newer
// acknowledged value or leaves it in place forever.
func TestHotSwapReloadKeepsClaimReceipts(t *testing.T) {
	home := withTempHome(t)
	dir := stateDirFor(home)
	writePendingOverrides(t, home, `[{"op":"set","key":"proxy_url_max","value":"7"}]`)

	// A failed delete leaves the receipted claimed file behind, which is the
	// state a handoff can catch: the successor's merge has to remove it
	// without applying it again.
	controlClaimStageHook = func(stage string, claim *controlClaimFile) error {
		if stage == controlClaimBeforeDelete {
			return os.ErrPermission
		}
		return nil
	}
	t.Cleanup(func() { controlClaimStageHook = nil })
	parent := newControlState()
	mergePendingOverrides(parent)
	claimPath := onlyClaimPath(t, dir)
	if parent.appliedClaims == nil || len(parent.appliedClaims.Receipts) != 1 {
		t.Fatalf("parent receipts = %+v, want one", parent.appliedClaims)
	}

	// The successor loads the state the parent persisted and adopts it the way
	// the promoted candidate does on takeover: values, meta and the receipts
	// together. This is the hot-swap reload: the receipts are part of the
	// envelope, not of the process.
	controlClaimStageHook = nil
	reloaded, err := loadControlState()
	if err != nil {
		t.Fatalf("loadControlState: %v", err)
	}
	if reloaded.appliedClaims == nil || reloaded.appliedClaims.HighWater != 1 ||
		len(reloaded.appliedClaims.Receipts) != 1 {
		t.Fatalf("reloaded receipts after the reload = %+v, want the parent's", reloaded.appliedClaims)
	}
	successor := newControlState()
	successor.replaceAllWithMeta(reloaded.values, reloaded.meta, reloaded.appliedClaims)
	if successor.appliedClaims == nil || len(successor.appliedClaims.Receipts) != 1 {
		t.Fatalf("adopted receipts = %+v, want the reloaded claim receipt", successor.appliedClaims)
	}
	if v, ok := successor.get("proxy_url_max"); !ok || v != "7" {
		t.Fatalf("successor value = %q (%v), want 7", v, ok)
	}

	// A socket mutation after the reload persists the successor's whole
	// envelope, receipts included.
	if resp := handleControlRequest(successor, controlRequest{Cmd: "set", Key: "node_name", Value: "nyc-1"}); !resp.OK {
		t.Fatalf("set after the reload was refused: %+v", resp)
	}
	afterPersist, err := loadControlState()
	if err != nil {
		t.Fatalf("loadControlState: %v", err)
	}
	if afterPersist.appliedClaims == nil || len(afterPersist.appliedClaims.Receipts) != 1 {
		t.Fatalf("receipts after a socket persist = %+v, want the claim receipt", afterPersist.appliedClaims)
	}

	// The next merge removes the receipted file instead of replaying it, and
	// the value stays the one the batch committed.
	if applied := mergePendingOverrides(afterPersist); len(applied) != 0 {
		t.Fatalf("the successor replayed the receipted batch: %+v", applied)
	}
	if _, err := os.Stat(claimPath); !os.IsNotExist(err) {
		t.Fatalf("receipted claimed file survived the successor's merge: %v", err)
	}
	if v, ok := afterPersist.get("proxy_url_max"); !ok || v != "7" {
		t.Fatalf("value after the successor's merge = %q (%v), want 7", v, ok)
	}
	if v, ok := afterPersist.get("node_name"); !ok || v != "nyc-1" {
		t.Fatalf("node_name after the successor's merge = %q (%v), want nyc-1", v, ok)
	}

	// And a second restart still agrees: no claims, no queue, same values.
	second, err := loadControlState()
	if err != nil {
		t.Fatalf("loadControlState: %v", err)
	}
	if applied := mergePendingOverrides(second); len(applied) != 0 {
		t.Fatalf("second restart replayed %+v", applied)
	}
	if v, ok := second.get("proxy_url_max"); !ok || v != "7" {
		t.Fatalf("second restart proxy_url_max = %q (%v), want 7", v, ok)
	}
}
