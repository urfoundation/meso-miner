package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/urnetwork/connect"
)

// clientIdentityTracker counts distinct NAT source IDs observed during NAT traffic.
// Digests and their latest observation persist; this grows with the
// number of distinct clients, and cannot recover history before tracking began.
const clientIdentityShardCount = 256

type clientIdentityShard struct {
	mu          sync.Mutex
	clients     map[string]time.Time
	keys        map[connect.Id]clientIdentityCacheEntry
	resetCutoff time.Time // observations at or before this are pre-reset
}
type clientIdentityTracker struct {
	mu                  sync.RWMutex // protects salt and since; never held over disk I/O
	flushMu             sync.Mutex
	path                string
	data                clientIdentityData // metadata only; clients live in shards
	shards              [clientIdentityShardCount]clientIdentityShard
	generation          atomic.Uint64
	persistedGeneration uint64 // protected by flushMu

	// Protected by flushMu: flush throttle state and hash of the last JSON
	// bytes loaded or written on disk.
	flushEvery   time.Duration
	lastFlush    time.Time
	lastDiskHash [32]byte
	hasDiskHash  bool
	hashBuf      [32 * 1024]byte
}

type clientIdentityCacheEntry struct {
	key     string
	last    time.Time // last timestamp folded into shard.clients
	pending time.Time // newest timestamp held back by the observation throttle
}

const (
	clientIdentityCacheLimit          = 16
	clientIdentityObservationInterval = time.Second
	clientIdentityFlushInterval       = 5 * time.Minute
	clientIdentitySyncInterval        = 10 * time.Second
)

type clientIdentityData struct {
	Version      int                  `json:"version"`
	Salt         string               `json:"salt"`
	Since        time.Time            `json:"since"`
	ResetVersion uint64               `json:"reset_version,omitempty"`
	Clients      map[string]time.Time `json:"clients"`
}

type clientIdentityCounts struct {
	Lifetime, Hour, Day int
	Since               time.Time
}

func freshClientIdentityData(now time.Time) (clientIdentityData, error) {
	var salt [32]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return clientIdentityData{}, err
	}
	return clientIdentityData{Version: 1, Salt: hex.EncodeToString(salt[:]), Since: now, Clients: make(map[string]time.Time)}, nil
}

func readClientIdentityData(path string) (clientIdentityData, error) {
	var data clientIdentityData
	b, err := os.ReadFile(path)
	if err != nil {
		return data, err
	}
	if err = json.Unmarshal(b, &data); err != nil {
		return data, fmt.Errorf("client identity store: %w", err)
	}
	salt, err := hex.DecodeString(data.Salt)
	if err != nil || len(salt) != 32 || data.Version != 1 || data.Clients == nil || data.Since.IsZero() {
		return data, fmt.Errorf("invalid client identity store")
	}
	for key := range data.Clients {
		decoded, err := hex.DecodeString(key)
		if err != nil || len(decoded) != sha256.Size {
			return data, fmt.Errorf("invalid client identity digest")
		}
	}
	return data, nil
}

func loadClientIdentityTracker(path string, now time.Time) (*clientIdentityTracker, error) {
	t := &clientIdentityTracker{
		path:       path,
		flushEvery: clientIdentityFlushInterval,
		lastFlush:  now,
	}
	if path == "" {
		var err error
		t.data, err = freshClientIdentityData(now)
		if err == nil {
			t.installInitial()
		}
		return t, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	unlock, err := acquirePendingOverridesLock(path)
	if err != nil {
		return nil, err
	}
	defer unlock()
	t.data, err = readClientIdentityData(path)
	if os.IsNotExist(err) {
		t.data, err = freshClientIdentityData(now)
		if err == nil {
			_, err = writeClientIdentityData(path, t.data)
		}
	}
	if err != nil {
		return nil, err
	}
	t.installInitial()
	return t, nil
}

func (t *clientIdentityTracker) installInitial() {
	// A reset recorded before this process started rejects anything at or
	// before its boundary. Legacy files carry no reset_version, so since is
	// left advisory for them.
	if t.data.ResetVersion > 0 {
		for i := range t.shards {
			t.shards[i].resetCutoff = t.data.Since
		}
	}
	for key, at := range t.data.Clients {
		shard := &t.shards[identityShard(key)]
		if shard.clients == nil {
			shard.clients = make(map[string]time.Time)
		}
		shard.clients[key] = at
	}
	t.data.Clients = nil
}

func identityShard(key string) byte {
	b, _ := hex.DecodeString(key[:2])
	return b[0]
}

func (t *clientIdentityTracker) Observe(id connect.Id, at time.Time) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	salt, _ := hex.DecodeString(t.data.Salt)
	h := sha256.New()
	h.Write(salt)
	h.Write(id[:])
	digest := h.Sum(nil)
	shard := &t.shards[digest[0]]
	shard.mu.Lock()
	defer shard.mu.Unlock()
	if !shard.resetCutoff.IsZero() && !at.After(shard.resetCutoff) {
		// Captured before the reset boundary: the reset already accounted for it.
		return
	}
	if shard.keys == nil {
		shard.keys = make(map[connect.Id]clientIdentityCacheEntry)
	}
	entry, ok := shard.keys[id]
	if ok && !at.Before(entry.last) && at.Sub(entry.last) < clientIdentityObservationInterval {
		// Throttled. Keep the newest timestamp so a client whose last packet
		// falls inside the interval still refreshes its rolling windows.
		if at.After(entry.pending) {
			entry.pending = at
			shard.keys[id] = entry
		}
		return
	}
	if !ok {
		if len(shard.keys) >= clientIdentityCacheLimit {
			t.promotePendingLocked(shard)
			clear(shard.keys)
		}
		entry.key = hex.EncodeToString(digest)
	}
	if at.After(entry.last) {
		entry.last = at
	}
	shard.keys[id] = entry
	if shard.clients == nil {
		shard.clients = make(map[string]time.Time)
	}
	if prev, ok := shard.clients[entry.key]; !ok || at.After(prev) {
		shard.clients[entry.key] = at
		t.generation.Add(1)
	}
}

// promotePendingLocked folds throttled timestamps into the shard client map.
// The caller holds shard.mu and is responsible for the generation bump.
func (t *clientIdentityTracker) promotePendingLocked(shard *clientIdentityShard) bool {
	changed := false
	for id, entry := range shard.keys {
		if !entry.pending.After(entry.last) {
			continue
		}
		if shard.clients == nil {
			shard.clients = make(map[string]time.Time)
		}
		if prev, ok := shard.clients[entry.key]; !ok || entry.pending.After(prev) {
			shard.clients[entry.key] = entry.pending
			changed = true
		}
		entry.last = entry.pending
		shard.keys[id] = entry
	}
	return changed
}

func (t *clientIdentityTracker) promotePending() {
	for i := range t.shards {
		shard := &t.shards[i]
		shard.mu.Lock()
		changed := t.promotePendingLocked(shard)
		shard.mu.Unlock()
		if changed {
			t.generation.Add(1)
		}
	}
}

func (t *clientIdentityTracker) Snapshot(now time.Time) clientIdentityCounts {
	t.promotePending()
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := clientIdentityCounts{Since: t.data.Since}
	for i := range t.shards {
		shard := &t.shards[i]
		shard.mu.Lock()
		out.Lifetime += len(shard.clients)
		for _, at := range shard.clients {
			if at.After(now) {
				continue
			}
			if at.After(now.Add(-24 * time.Hour)) {
				out.Day++
			}
			if at.After(now.Add(-time.Hour)) {
				out.Hour++
			}
		}
		shard.mu.Unlock()
	}
	return out
}

func (t *clientIdentityTracker) copyData() clientIdentityData {
	t.mu.RLock()
	defer t.mu.RUnlock()
	data := t.data
	data.Clients = make(map[string]time.Time)
	for i := range t.shards {
		shard := &t.shards[i]
		shard.mu.Lock()
		for key, at := range shard.clients {
			data.Clients[key] = at
		}
		shard.mu.Unlock()
	}
	return data
}

func cloneClientIdentityData(data clientIdentityData) clientIdentityData {
	copyData := data
	copyData.Clients = make(map[string]time.Time, len(data.Clients))
	for k, v := range data.Clients {
		copyData.Clients[k] = v
	}
	return copyData
}

func mergeClientIdentityData(dst *clientIdentityData, src clientIdentityData, resetAdvanced bool) {
	for key, at := range src.Clients {
		// Entries at or before an advanced reset boundary belong to the old
		// epoch, whatever the local clock said when they were observed.
		if resetAdvanced && !at.After(dst.Since) {
			continue
		}
		if prev, ok := dst.Clients[key]; !ok || at.After(prev) {
			dst.Clients[key] = at
		}
	}
}

func (t *clientIdentityTracker) Reset(now time.Time) error {
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	t.mu.RLock()
	data := t.data
	t.mu.RUnlock()
	localResetVersion := data.ResetVersion
	nextResetVersion := localResetVersion + 1
	var kept map[string]time.Time
	if t.path != "" {
		unlock, err := acquirePendingOverridesLock(t.path)
		if err != nil {
			return err
		}
		defer unlock()
		data, err = readClientIdentityData(t.path)
		if err != nil {
			return err
		}
		nextResetVersion = max(data.ResetVersion, localResetVersion) + 1
		data.Since = now
		data.ResetVersion = nextResetVersion
		// Apply the cutoff instead of dropping the whole map: a peer may have
		// recorded activity newer than the reset time.
		for key, at := range data.Clients {
			if !at.After(now) {
				delete(data.Clients, key)
			}
		}
		if _, err := writeClientIdentityData(t.path, data); err != nil {
			return err
		}
		kept = data.Clients
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.shards {
		shard := &t.shards[i]
		shard.mu.Lock()
		t.promotePendingLocked(shard)
		for key, at := range shard.clients {
			if !at.After(now) {
				delete(shard.clients, key)
			}
		}
		shard.resetCutoff = now
		shard.keys = nil
		shard.mu.Unlock()
	}
	for key, at := range kept {
		shard := &t.shards[identityShard(key)]
		shard.mu.Lock()
		if shard.clients == nil {
			shard.clients = make(map[string]time.Time)
		}
		if prev, ok := shard.clients[key]; !ok || at.After(prev) {
			shard.clients[key] = at
		}
		shard.mu.Unlock()
	}
	data.Since = now
	data.ResetVersion = nextResetVersion
	data.Clients = nil
	t.data = data
	t.generation.Add(1)
	return nil
}

func hashClientIdentityFile(path string, buf []byte) ([32]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return [32]byte{}, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.CopyBuffer(h, f, buf); err != nil {
		return [32]byte{}, err
	}
	var sum [32]byte
	h.Sum(sum[:0])
	return sum, nil
}

// MaybeFlush reconciles peer changes on disk immediately and persists local
// dirty observations only once flushEvery has elapsed. Returns true when this
// call rewrote the store file.
func (t *clientIdentityTracker) MaybeFlush(now time.Time) (bool, error) {
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	if t.path == "" {
		return false, nil
	}
	due := t.flushEvery <= 0 || t.lastFlush.IsZero() || now.Sub(t.lastFlush) >= t.flushEvery
	if !due {
		if t.hasDiskHash {
			diskHash, err := hashClientIdentityFile(t.path, t.hashBuf[:])
			if err != nil {
				return false, err
			}
			if diskHash == t.lastDiskHash {
				return false, nil
			}
		}
		return false, t.reconcileFromDiskLocked()
	}
	return t.flushLocked(now)
}

func (t *clientIdentityTracker) Flush() error {
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	if t.path == "" {
		return nil
	}
	_, err := t.flushLocked(time.Now())
	return err
}

// compareClientResetGeneration reports whether the on-disk store carries a
// reset newer than the local one. Legacy files written before reset_version
// existed order their resets by since; once either side has a version, the
// version alone decides, so a backwards clock step cannot reorder two resets.
func compareClientResetGeneration(localVer, diskVer uint64, localSince, diskSince time.Time) (advanced bool, err error) {
	if localVer == 0 && diskVer == 0 {
		if localSince.After(diskSince) {
			return false, fmt.Errorf("client identity store reset timestamp moved backwards")
		}
		return diskSince.After(localSince), nil
	}
	if diskVer < localVer {
		return false, fmt.Errorf("client identity store reset version moved backwards")
	}
	return diskVer > localVer, nil
}

// reconcileFromDiskLocked picks up peer changes without writing anything back.
// The caller holds flushMu.
func (t *clientIdentityTracker) reconcileFromDiskLocked() error {
	unlock, err := acquirePendingOverridesLock(t.path)
	if err != nil {
		return err
	}
	defer unlock()
	raw, err := os.ReadFile(t.path)
	if err != nil {
		return err
	}
	diskHash := sha256.Sum256(raw)
	if t.hasDiskHash && diskHash == t.lastDiskHash {
		return nil
	}
	disk, err := readClientIdentityData(t.path)
	if err != nil {
		return err
	}
	t.mu.RLock()
	localSalt := t.data.Salt
	localSince := t.data.Since
	localResetVersion := t.data.ResetVersion
	t.mu.RUnlock()
	if disk.Salt != localSalt {
		return fmt.Errorf("client identity store salt changed")
	}
	resetAdvanced, err := compareClientResetGeneration(localResetVersion, disk.ResetVersion, localSince, disk.Since)
	if err != nil {
		return err
	}
	t.lastDiskHash = diskHash
	t.hasDiskHash = true
	t.applyDiskLocked(disk, resetAdvanced)
	return nil
}

// flushLocked merges uncommitted local observations into the store and rewrites
// it. The caller holds flushMu.
func (t *clientIdentityTracker) flushLocked(now time.Time) (bool, error) {
	t.promotePending()
	generation := t.generation.Load()
	local := t.copyData()
	unlock, err := acquirePendingOverridesLock(t.path)
	if err != nil {
		return false, err
	}
	defer unlock()
	disk, err := readClientIdentityData(t.path)
	if err != nil {
		return false, err
	}
	if disk.Salt != local.Salt {
		return false, fmt.Errorf("client identity store salt changed")
	}
	resetAdvanced, err := compareClientResetGeneration(local.ResetVersion, disk.ResetVersion, local.Since, disk.Since)
	if err != nil {
		return false, err
	}
	mergeClientIdentityData(&disk, local, resetAdvanced)
	written := generation != t.persistedGeneration
	if written {
		diskHash, err := writeClientIdentityData(t.path, disk)
		if err != nil {
			return false, err
		}
		t.persistedGeneration = generation
		t.lastDiskHash = diskHash
		t.hasDiskHash = true
	}
	t.lastFlush = now
	t.applyDiskLocked(disk, resetAdvanced)
	return written, nil
}

// applyDiskLocked folds the on-disk view into the shards one at a time,
// preserving traffic received during disk I/O. The metadata lock prevents
// reset from changing the epoch mid-reconcile.
func (t *clientIdentityTracker) applyDiskLocked(disk clientIdentityData, resetAdvanced bool) {
	t.mu.Lock()
	t.data.Since = disk.Since
	t.data.ResetVersion = disk.ResetVersion
	t.mu.Unlock()
	for i := range t.shards {
		shard := &t.shards[i]
		shard.mu.Lock()
		if resetAdvanced {
			t.promotePendingLocked(shard)
			for key, at := range shard.clients {
				if !at.After(disk.Since) {
					delete(shard.clients, key)
				}
			}
			// The advanced reset is newer in reset order even if its wall
			// clock reads earlier, so its boundary is authoritative.
			shard.resetCutoff = disk.Since
			shard.keys = nil
		}
		shard.mu.Unlock()
	}
	for key, at := range disk.Clients {
		shard := &t.shards[identityShard(key)]
		shard.mu.Lock()
		if shard.clients == nil {
			shard.clients = make(map[string]time.Time)
		}
		if prev, ok := shard.clients[key]; !ok || at.After(prev) {
			shard.clients[key] = at
		}
		shard.mu.Unlock()
	}
}

func writeClientIdentityData(path string, data clientIdentityData) ([32]byte, error) {
	b, err := json.Marshal(data)
	if err != nil {
		return [32]byte{}, err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return [32]byte{}, err
	}
	f, err := os.CreateTemp(dir, ".client-identities-*")
	if err != nil {
		return [32]byte{}, err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(b); err != nil {
		f.Close()
		return [32]byte{}, err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return [32]byte{}, err
	}
	if err = f.Close(); err != nil {
		return [32]byte{}, err
	}
	if err = os.Rename(name, path); err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(b), nil
}
