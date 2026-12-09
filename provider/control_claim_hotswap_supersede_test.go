package main

import (
	"os"
	"testing"
)

// A hot-swap candidate loads provider_state.json at spawn time, so the parent
// can accept a socket set after that snapshot. The takeover reloads the file and
// adopts its values, meta, receipts and supersession records in place; without
// the records the candidate's next persist writes back the spawn-time empty
// lists, and an unapplied claim the parent's write superseded replays over the
// acknowledged value at the next start.
func TestHotSwapAdoptKeepsSupersessionRecords(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("needs non-root for EACCES")
	}
	home := withTempHome(t)
	dir := makeStateDir(t, home)
	stubLiveSideEffect(t)
	claim := controlClaimPath(dir, 1, "00112233445566778899aabbccddeeff")
	if err := os.WriteFile(claim, []byte(`[{"op":"set","key":"node_name","value":"old"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Unreadable, so the parent's drain cannot prove the claim unusable and
	// records the write against its sequence.
	if err := os.Chmod(claim, 0); err != nil {
		t.Fatal(err)
	}
	candidate := newControlState() // spawn-time snapshot, before the parent's write
	parent := newControlState()
	if resp := handleControlRequest(parent, controlRequest{Cmd: "set", Key: "node_name", Value: "new"}); !resp.OK {
		t.Fatalf("parent set refused: %+v", resp)
	}
	if len(parent.supersededKeys) == 0 {
		t.Fatalf("the parent's write recorded no supersession for the unapplied claim: %+v", parent.supersededKeys)
	}

	reloaded, err := loadControlState()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("reloaded records: keys=%+v ops=%+v", reloaded.supersededKeys, reloaded.superseded)
	if len(reloaded.supersededKeys) == 0 {
		t.Fatalf("the parent's supersession record did not survive its persist: %+v", reloaded.supersededKeys)
	}
	candidate.replaceAllWithMeta(reloaded.values, reloaded.meta, reloaded.appliedClaims, reloaded.superseded, reloaded.supersededKeys)
	if len(candidate.supersededKeys) == 0 {
		t.Fatalf("the takeover dropped the supersession records the reload carried: %+v", candidate.supersededKeys)
	}
	if err := candidate.persist(); err != nil {
		t.Fatal(err)
	}

	// The claim is readable again, so a start without the record would apply
	// its older node_name over the acknowledged one.
	if err := os.Chmod(claim, 0o600); err != nil {
		t.Fatal(err)
	}
	restarted, err := loadControlState()
	if err != nil {
		t.Fatal(err)
	}
	if len(restarted.supersededKeys) == 0 {
		t.Fatalf("the takeover's persist wrote back the spawn-time records: %+v", restarted.supersededKeys)
	}
	mergePendingOverrides(restarted)
	if v, _ := restarted.get("node_name"); v != "new" {
		t.Errorf("after the takeover's persist the older claimed node_name=%q replayed over the parent's acknowledged new", v)
	}
}
