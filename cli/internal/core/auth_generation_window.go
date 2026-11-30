package core

import (
	"sync"
	"sync/atomic"
	"time"
)

// authGenerationCheckWindow is the auth generation check window of ADR-127.
// After a strict auth generation check accepts a user, the read-only first
// pass of request validation for that user on this replica can use the fast
// check for this time. It is a security property, not a setting: it is the
// longest time for which this replica can accept a revoked credential.
const authGenerationCheckWindow = 60 * time.Second

// authGenerationWindowCapacity limits the number of users that one replica
// tracks. When the table is full after pruning, the replica does not record
// more users. Their validations then stay strict, which is always correct.
const authGenerationWindowCapacity = 100_000

// authGenerationWindowFullPruneInterval limits how often a full table is
// scanned. Between scans, a full table records no new users.
const authGenerationWindowFullPruneInterval = time.Second

// strictAuthGenerationReason tells why an auth generation check was strict.
// The values are metric labels. They contain no user data.
type strictAuthGenerationReason int

const (
	// strictReasonPath: the caller requires the strict check (ADR-127 section 3
	// and 5): issuance, credential changes, revocation, the authoritative
	// second pass, and the realtime timer.
	strictReasonPath strictAuthGenerationReason = iota
	// strictReasonWindow: no strict check accepted the user in the current
	// window on this replica.
	strictReasonWindow
	// strictReasonGate: a gate of ADR-127 section 4 is closed.
	strictReasonGate
	// strictReasonMismatch: the local projection did not accept the
	// credential, so only a strict check can decide (ADR-127 section 2).
	strictReasonMismatch
	strictReasonCount
)

// String returns the metric label of the reason.
func (r strictAuthGenerationReason) String() string {
	switch r {
	case strictReasonPath:
		return "path"
	case strictReasonWindow:
		return "window"
	case strictReasonGate:
		return "gate"
	case strictReasonMismatch:
		return "mismatch"
	}
	return "unknown"
}

// authGenerationWindowEntry is the state of one user.
type authGenerationWindowEntry struct {
	// acceptedFrom is the start time of the newest strict check that accepted
	// the user, or zero. The start, not the end, bounds the window: the strict
	// check read the stream leader after it started, so a revocation that it
	// did not see was written after acceptedFrom.
	acceptedFrom time.Time
	// reconnects is the NATS reconnect count when that strict check started.
	// A different count means that the connection was interrupted after the
	// check, so the record has no value.
	reconnects uint64
	// clearedAt is the time when a strict check last did not accept the user,
	// or zero. A strict check that started at or before clearedAt cannot
	// record an acceptance. Thus a slow strict check that started before a
	// revocation cannot make the record valid again after a rejection.
	clearedAt time.Time
}

// authGenerationWindow is the process-local record of strict auth generation
// checks that accepted a user (ADR-127 section 7). It is acceleration state
// only: it is never persisted or shared, a replica starts without records,
// and a record that is older than authGenerationCheckWindow has no value.
//
// The type only stores records. ChattoCore.requireAuthenticationAllowed
// decides between the fast and the strict check.
//
// Time comparisons use the monotonic clock reading that time.Now adds, so a
// wall clock step does not move a window. An elapsed time below zero counts
// as outside the window.
type authGenerationWindow struct {
	// now is the clock. Tests replace it before the first check.
	now func() time.Time

	mu      sync.Mutex
	entries map[string]authGenerationWindowEntry
	// notBefore is the time when a gate was last seen closed. Every record
	// from a strict check that started at or before it has no value.
	notBefore time.Time
	lastPrune time.Time
	// provedFrom is the start time of the newest replica proof, or zero. A
	// replica proof shows that the projections of this replica were current
	// for all users when it started (ChattoCore.proveUserAuthCurrent). Inside
	// the window it permits the fast check for every user, as an accepting
	// strict check does for one user.
	provedFrom time.Time
	// provedReconnects is the NATS reconnect count when that proof started.
	provedReconnects uint64
	// proofNotBefore is the time of the last clear of a user that the table
	// could not store. A proof that started at or before it has no value: the
	// table cannot tell which user that proof must not serve.
	proofNotBefore time.Time
	// proofRetryAt is the time before which the replica starts no new proof,
	// or zero. A failed proof sets it, so that a replica that cannot prove its
	// currency does not add a failed proof to each request.
	proofRetryAt time.Time

	fastChecks   atomic.Uint64
	strictChecks [strictReasonCount]atomic.Uint64
	// replicaProofs counts replica proofs that read the stream leader.
	replicaProofs atomic.Uint64
	capacity      int
	window        time.Duration
}

func newAuthGenerationWindow() *authGenerationWindow {
	return &authGenerationWindow{
		now:      time.Now,
		entries:  make(map[string]authGenerationWindowEntry),
		capacity: authGenerationWindowCapacity,
		window:   authGenerationCheckWindow,
	}
}

// inWindow reports whether from is less than the window before now. The
// window boundary itself is outside.
func (w *authGenerationWindow) inWindow(from, now time.Time) bool {
	if from.IsZero() {
		return false
	}
	elapsed := now.Sub(from)
	return elapsed >= 0 && elapsed < w.window
}

// allows reports whether a strict check that started less than the window
// ago accepted the user, and nothing cleared that record since then.
// reconnects is the current NATS reconnect count.
func (w *authGenerationWindow) allows(userID string, reconnects uint64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	entry, ok := w.entries[userID]
	if !ok {
		return false
	}
	return entry.reconnects == reconnects &&
		entry.acceptedFrom.After(entry.clearedAt) &&
		entry.acceptedFrom.After(w.notBefore) &&
		w.inWindow(entry.acceptedFrom, w.now())
}

// accepted records that a strict check that started at startedAt, with the
// NATS reconnect count reconnects, accepted the user. It ignores a check that
// started outside the window, at or before a clear of the user or a closed
// gate, or before the check that the record already holds.
func (w *authGenerationWindow) accepted(userID string, startedAt time.Time, reconnects uint64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	if !w.inWindow(startedAt, now) || !startedAt.After(w.notBefore) {
		return
	}
	entry, ok := w.entries[userID]
	if !startedAt.After(entry.clearedAt) || (ok && !startedAt.After(entry.acceptedFrom)) {
		return
	}
	if !ok && !w.makeRoom(now) {
		return
	}
	entry.acceptedFrom = startedAt
	entry.reconnects = reconnects
	w.entries[userID] = entry
}

// proofAllows reports whether a replica proof permits the fast check for the
// user: the proof started less than the window ago, on the current NATS
// connection, and after the last clear of the user. reconnects is the current
// NATS reconnect count.
//
// A strict check that did not accept the user clears the user (clear). That
// check is newer evidence than a proof that started before it: for example,
// it can fail because this replica is behind for this user. Such a proof thus
// does not apply to the user, and the next validation of the user is strict.
// An empty userID asks only whether a valid proof exists.
func (w *authGenerationWindow) proofAllows(userID string, reconnects uint64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.provedReconnects != reconnects ||
		!w.provedFrom.After(w.notBefore) ||
		!w.inWindow(w.provedFrom, w.now()) {
		return false
	}
	return w.provedFrom.After(w.entries[userID].clearedAt)
}

// proved records a replica proof that started at startedAt with the NATS
// reconnect count reconnects. It ignores a proof that started outside the
// window, at or before a closed gate, or before the proof that it holds.
func (w *authGenerationWindow) proved(startedAt time.Time, reconnects uint64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.inWindow(startedAt, w.now()) || !startedAt.After(w.notBefore) ||
		!startedAt.After(w.proofNotBefore) || !startedAt.After(w.provedFrom) {
		return
	}
	w.provedFrom = startedAt
	w.provedReconnects = reconnects
}

// proofFailed records that a replica proof failed. For replicaProofRetryDelay
// the replica then starts no new proof, and validations that find no record
// run the strict check for their user at once.
func (w *authGenerationWindow) proofFailed() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.proofRetryAt = w.now().Add(replicaProofRetryDelay)
}

// proofDue reports whether the replica can start a new proof.
func (w *authGenerationWindow) proofDue() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return !w.now().Before(w.proofRetryAt)
}

// clear removes the acceptance of the user. Call it when a strict check did
// not accept the user, for any reason. When the table is full and has no
// entry for the user, the clear cannot be stored. The user then has no
// acceptance of its own, and a strict check that ends later can record only
// its own, true acceptance. But a replica proof would still serve the user,
// because proofAllows finds no clear. Thus a clear that is not stored ends the
// replica proof for all users, also a proof that is in progress.
func (w *authGenerationWindow) clear(userID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	if _, ok := w.entries[userID]; !ok && !w.makeRoom(now) {
		w.proofNotBefore = now
		w.provedFrom = time.Time{}
		return
	}
	w.entries[userID] = authGenerationWindowEntry{clearedAt: now}
}

// closeAll ends the window of every user. Call it when a gate is closed.
func (w *authGenerationWindow) closeAll() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.notBefore = w.now()
	w.provedFrom = time.Time{}
	clear(w.entries)
}

// makeRoom prunes entries when one window passed since the last prune, or
// when the table is full and authGenerationWindowFullPruneInterval passed
// since the last prune. It reports whether a new entry fits. The rate limit
// keeps a full table from a scan on each request, because the scan holds mu.
// The caller holds mu.
func (w *authGenerationWindow) makeRoom(now time.Time) bool {
	sinceLastPrune := now.Sub(w.lastPrune)
	full := len(w.entries) >= w.capacity
	if !w.inWindow(w.lastPrune, now) || (full && sinceLastPrune >= authGenerationWindowFullPruneInterval) {
		w.prune(now)
	}
	return len(w.entries) < w.capacity
}

// prune removes entries that have no value: an acceptance outside the window
// cannot allow the fast check, and a clear outside the window cannot block an
// acceptance, because accepted ignores checks that started outside the
// window. The caller holds mu.
func (w *authGenerationWindow) prune(now time.Time) {
	w.lastPrune = now
	for userID, entry := range w.entries {
		if !w.inWindow(entry.acceptedFrom, now) && !w.inWindow(entry.clearedAt, now) {
			delete(w.entries, userID)
		}
	}
}

// AuthGenerationCheckMetrics counts auth generation checks in this process.
// The counters contain no user data.
type AuthGenerationCheckMetrics struct {
	// Fast is the number of checks that the fast check accepted.
	Fast uint64
	// Strict is the number of strict checks, by reason label: "path",
	// "window", "gate", and "mismatch".
	Strict map[string]uint64
	// ReplicaProofs is the number of replica proofs that read the stream
	// leader. One proof serves all users of the replica for one window.
	ReplicaProofs uint64
}

func (w *authGenerationWindow) metrics() AuthGenerationCheckMetrics {
	m := AuthGenerationCheckMetrics{
		Fast:          w.fastChecks.Load(),
		Strict:        make(map[string]uint64, strictReasonCount),
		ReplicaProofs: w.replicaProofs.Load(),
	}
	for reason := range strictReasonCount {
		m.Strict[reason.String()] = w.strictChecks[reason].Load()
	}
	return m
}
