package main

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// wireControlRequest sends one request through handleControlConn, the path a
// real urnet-tools client takes, and returns the response. handleControlRequest
// alone is the in-process half: the request size and value caps live in the
// connection handler, so a test that calls the handler directly cannot see
// them. net.Pipe gives the handler a connection without a listener or a socket
// file, and the handler skips the Unix peer check for a non-Unix conn.
func wireControlRequest(t *testing.T, state *controlState, req controlRequest) controlResponse {
	t.Helper()
	server, client := net.Pipe()
	defer client.Close()
	go handleControlConn(server, state)
	if err := json.NewEncoder(client).Encode(req); err != nil {
		t.Fatalf("write request: %v", err)
	}
	var resp controlResponse
	if err := json.NewDecoder(client).Decode(&resp); err != nil {
		t.Fatalf("read response: %v", err)
	}
	return resp
}

// The queue applies the socket's value grammar, not a weaker one. A value the
// socket would refuse must be refused from pending_overrides.json too, or a
// provider started by a queued set runs a setting no socket command could have
// written. The refusal is archived so the operator can see what was dropped.
func TestQueuedInvalidValueIsRefusedLikeTheSocket(t *testing.T) {
	home := withTempHome(t)
	dir := makeStateDir(t, home)
	calls := stubLiveSideEffect(t)
	writePendingOverrides(t, home, `[{"op":"set","key":"proxy_url_max","value":"notanumber"}]`)

	state := newControlState()
	applyMergedOverrideEffects(state, mergePendingOverrides(state))

	if v, ok := state.get("proxy_url_max"); ok {
		t.Fatalf("the queue applied proxy_url_max=notanumber, which the socket refuses: %q", v)
	}
	if applied := calls(); len(applied) != 0 {
		t.Fatalf("the refused value reached the live path: %+v", applied)
	}
	// The socket's own refusal of the same key and value, for the comparison.
	if resp := wireControlRequest(t, state, controlRequest{Cmd: "set", Key: "proxy_url_max", Value: "notanumber"}); resp.OK {
		t.Fatalf("the socket accepted proxy_url_max=notanumber: %+v", resp)
	}
	archive := readRejectedArchive(t, dir)
	if len(archive) != 1 {
		t.Fatalf("archived refusals = %+v, want the one refused queued op", archive)
	}
	if !strings.Contains(archive[0].Reason, "must be a non-negative integer") {
		t.Fatalf("archived reason = %q, want the socket's own validation reason", archive[0].Reason)
	}
	if claims, err := listControlClaims(dir); err != nil || len(claims) != 0 {
		t.Fatalf("claims after the refusal = %+v (err %v), want none: the batch committed and its refusal is archived", claims, err)
	}
}

// The queue applies the socket's value cap too. A queued value larger than the
// socket accepts must be refused rather than stored, or the queue becomes a way
// around the bound.
func TestQueuedValueOverTheCapIsRefusedLikeTheSocket(t *testing.T) {
	home := withTempHome(t)
	dir := makeStateDir(t, home)
	stubLiveSideEffect(t)
	oversized := strings.Repeat("a", maxControlSetValue+1)
	body, err := json.Marshal([]pendingOp{{Op: "set", Key: "node_name", Value: oversized}})
	if err != nil {
		t.Fatal(err)
	}
	writePendingOverrides(t, home, string(body))

	state := newControlState()
	applyMergedOverrideEffects(state, mergePendingOverrides(state))

	if v, ok := state.get("node_name"); ok {
		t.Fatalf("the queue stored a node_name of %d bytes, over the socket's cap of %d", len(v), maxControlSetValue)
	}
	resp := wireControlRequest(t, state, controlRequest{Cmd: "set", Key: "node_name", Value: oversized})
	if resp.OK || !strings.Contains(resp.Error, "value too large") {
		t.Fatalf("the socket did not refuse an oversized value the way the queue does: %+v", resp)
	}
	archive := readRejectedArchive(t, dir)
	if len(archive) != 1 {
		t.Fatalf("archived refusals = %+v, want the one oversized queued op", archive)
	}
	if !strings.Contains(archive[0].Reason, "value too large") {
		t.Fatalf("archived reason = %q, want the socket's size refusal", archive[0].Reason)
	}
}

// readRejectedArchive reads pending_overrides.rejected.json from the state dir.
func readRejectedArchive(t *testing.T, dir string) []rejectedPendingOverride {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, pendingOverridesRejectedFile))
	if err != nil {
		t.Fatalf("read the refusal archive: %v", err)
	}
	var archive []rejectedPendingOverride
	if err := json.Unmarshal(data, &archive); err != nil {
		t.Fatalf("parse the refusal archive: %v", err)
	}
	return archive
}
