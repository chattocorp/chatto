// Package lease provides a small JetStream KV-backed leader lease for singleton
// background work.
//
// This is deliberately a coordination primitive, not a consensus or fencing
// layer. Callers still need idempotent work and durable OCC-protected writes for
// correctness if leadership changes, a lease expires, or two processes race near
// a renewal boundary.
package lease

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

const (
	defaultLeaseTTL    = 45 * time.Second
	defaultRenewEvery  = 15 * time.Second
	defaultRetryEvery  = 5 * time.Second
	defaultReleaseWait = 5 * time.Second
)

var (
	// ErrHeld reports that the lease currently belongs to another owner.
	ErrHeld = errors.New("lease held by another owner")

	// ErrLost reports that this owner no longer owns the lease. The key may have
	// expired, been deleted, or been replaced by another owner.
	ErrLost = errors.New("lease lost")

	// ErrYield lets the leader voluntarily release the lease and retry later.
	// Long-running work can use this when another replica should get a chance to
	// make progress from a different network or process vantage point.
	ErrYield = errors.New("lease yielded")
)

type Logger interface {
	Debug(msg any, keyvals ...any)
	Info(msg any, keyvals ...any)
	Warn(msg any, keyvals ...any)
	Error(msg any, keyvals ...any)
}

type Options struct {
	Name string

	// OwnerID identifies one process/worker across renewals. A random owner is
	// generated when empty; tests may set it explicitly to make ownership stable.
	OwnerID string

	// TTL is the per-key expiry for the current lease record. RenewEvery must be
	// shorter than TTL so the owner has time to refresh before expiry.
	TTL        time.Duration
	RenewEvery time.Duration

	// RetryEvery controls how often non-leaders poll for ownership.
	RetryEvery time.Duration
	Logger     Logger
}

// Record is the JSON payload stored at lease.{name}. ExpiresAt is informational;
// NATS enforces expiry through the message TTL on the KV entry itself.
type Record struct {
	Name       string    `json:"name"`
	OwnerID    string    `json:"ownerId"`
	AcquiredAt time.Time `json:"acquiredAt"`
	RenewedAt  time.Time `json:"renewedAt"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

type Lease struct {
	kv         *jetstreamutil.KeyValue
	name       string
	key        string
	ownerID    string
	ttl        time.Duration
	renewEvery time.Duration
	retryEvery time.Duration
	logger     Logger
}

// A claim belongs to one run. Each acknowledged write supplies the only
// revision that run may renew, release or extend for cooldown.
type claim struct {
	revision   uint64
	acquiredAt time.Time
}

// New validates the lease configuration. It does not contact NATS; acquisition
// happens lazily when a worker runs. kv is the bucket that stores the lease
// record. Use an ephemeral bucket such as MEMORY_CACHE: a lease must not
// survive a full NATS restart or a backup and restore.
func New(kv *jetstreamutil.KeyValue, opts Options) (*Lease, error) {
	if kv == nil {
		return nil, fmt.Errorf("lease KV bucket is nil")
	}
	name := strings.TrimSpace(opts.Name)
	if name == "" {
		return nil, fmt.Errorf("lease name is required")
	}
	ownerID := strings.TrimSpace(opts.OwnerID)
	if ownerID == "" {
		var err error
		ownerID, err = NewOwnerID()
		if err != nil {
			return nil, err
		}
	}
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = defaultLeaseTTL
	}
	renewEvery := opts.RenewEvery
	if renewEvery <= 0 {
		renewEvery = defaultRenewEvery
	}
	retryEvery := opts.RetryEvery
	if retryEvery <= 0 {
		retryEvery = defaultRetryEvery
	}
	if renewEvery >= ttl {
		return nil, fmt.Errorf("lease renew interval must be shorter than lease TTL")
	}
	return &Lease{
		kv:         kv,
		name:       name,
		key:        "lease." + name,
		ownerID:    ownerID,
		ttl:        ttl,
		renewEvery: renewEvery,
		retryEvery: retryEvery,
		logger:     opts.Logger,
	}, nil
}

// NewOwnerID returns an opaque process identifier suitable for lease ownership.
func NewOwnerID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate lease owner id: %w", err)
	}
	return "owner-" + hex.EncodeToString(b[:]), nil
}

// Key returns the KV key used for this lease.
func (l *Lease) Key() string {
	return l.key
}

// OwnerID returns this process' owner identifier.
func (l *Lease) OwnerID() string {
	return l.ownerID
}

// Read first so a follower needs only one request while the lease is held.
// Create and renewal still use the server's revision check to decide races.
func (l *Lease) tryAcquire(ctx context.Context, renewOwned bool) (*claim, error) {
	entry, err := l.kv.Get(ctx, l.key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return l.tryCreate(ctx)
	}
	if err != nil {
		return nil, fmt.Errorf("read lease %s: %w", l.name, err)
	}
	if !renewOwned {
		return nil, nil
	}
	record, err := DecodeRecord(entry.Value())
	if err != nil || record.OwnerID != l.ownerID {
		return nil, nil
	}
	held := &claim{revision: entry.Revision(), acquiredAt: record.AcquiredAt}
	if err := l.renew(ctx, held); err != nil {
		if errors.Is(err, ErrLost) {
			return nil, nil
		}
		return nil, err
	}
	l.logDebug("lease reacquired by existing owner")
	return held, nil
}

// CheckOwnership verifies that the visible lease record still belongs to this
// owner without renewing it. It is a best-effort pre-publication check, not a
// fencing token; durable writes must remain safe if ownership changes
// immediately afterward.
func (l *Lease) CheckOwnership(ctx context.Context) error {
	entry, err := l.kv.Get(ctx, l.key)
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return ErrLost
		}
		return fmt.Errorf("read lease %s: %w", l.name, err)
	}
	record, err := DecodeRecord(entry.Value())
	if err != nil {
		return fmt.Errorf("decode lease %s: %w", l.name, err)
	}
	if record.OwnerID != l.ownerID {
		return ErrLost
	}
	return nil
}

func (l *Lease) release(ctx context.Context, held *claim) error {
	if err := l.kv.Delete(ctx, l.key, jetstream.LastRevision(held.revision)); err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) || jetstreamutil.IsSequenceConflict(err) {
			return nil
		}
		return fmt.Errorf("release lease %s: %w", l.name, err)
	}
	l.logDebug("lease released")
	return nil
}

// Run acquires the lease, runs work as the leader, and renews until the work
// returns, the parent context ends, or the lease is lost. Returning ErrYield
// from work releases leadership and keeps the acquisition loop alive.
func (l *Lease) Run(ctx context.Context, work func(context.Context) error) error {
	for {
		ran, err := l.TryRun(ctx, work)
		switch {
		case !ran:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				l.logWarn("lease acquisition failed", "error", err)
			}
		case errors.Is(err, ErrLost):
			l.logWarn("lease lost")
			continue
		case errors.Is(err, ErrYield):
			l.logWarn("lease yielded")
		default:
			return err
		}
		if err := sleepContext(ctx, l.retryEvery); err != nil {
			return err
		}
	}
}

// TryRun attempts to acquire the lease once. When another owner holds the
// lease, it returns false without running work or waiting for ownership. When
// acquired, it renews and releases the lease with the same semantics as Run.
// This is useful for periodic work where every replica may wake for the same
// scheduled pass, but only one should perform it at a time.
func (l *Lease) TryRun(ctx context.Context, work func(context.Context) error) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	held, err := l.tryAcquire(ctx, true)
	if err != nil || held == nil {
		return false, err
	}
	return true, l.runAsLeader(ctx, held, work, 0)
}

// TryRunWithCooldown atomically claims work only when no live record exists.
// A successful run retains the record until TTL so other owners, including the
// same process, skip the cooldown period. Failed work releases the record so a
// later attempt can retry. Work is not renewed, so TTL must exceed its maximum
// runtime.
func (l *Lease) TryRunWithCooldown(ctx context.Context, work func(context.Context) error) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	held, err := l.tryCreate(ctx)
	if err != nil || held == nil {
		return false, err
	}
	if err := work(ctx); err != nil {
		l.releaseBestEffort(held)
		return true, err
	}
	return true, nil
}

// TryRunPeriodic renews the short lease only during work. On success it
// leaves an expiring record for cooldown, which starts at completion. Even
// this owner skips a live record. Failed work can retry on the next poll.
func (l *Lease) TryRunPeriodic(ctx context.Context, cooldown time.Duration, work func(context.Context) error) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if cooldown <= 0 {
		return false, fmt.Errorf("lease cooldown must be positive")
	}
	held, err := l.tryAcquire(ctx, false)
	if err != nil || held == nil {
		return false, err
	}
	return true, l.runAsLeader(ctx, held, work, cooldown)
}

func (l *Lease) runAsLeader(ctx context.Context, held *claim, work func(context.Context) error, cooldown time.Duration) error {
	leaderCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		err := work(leaderCtx)
		if err == nil && cooldown > 0 {
			// Decide completion here. Later shutdown cannot undo a successful pass.
			err = leaderCtx.Err()
		}
		errCh <- err
	}()

	ticker := time.NewTicker(l.renewEvery)
	defer ticker.Stop()

	for {
		var err error
		select {
		case err = <-errCh:
		case <-ticker.C:
			if err := l.renew(ctx, held); err != nil {
				cancel()
				<-errCh
				return ErrLost
			}
			continue
		case <-ctx.Done():
			cancel()
			err = <-errCh
			if cooldown == 0 || err != nil {
				err = ctx.Err()
			}
		}
		if err != nil || cooldown == 0 {
			l.releaseBestEffort(held)
			return err
		}
		return l.startCooldown(held, cooldown)
	}
}

// Renewals have stopped. Extend the owned revision even during shutdown.
// Never release on an ambiguous acknowledgement. The value receiver keeps
// the longer TTL local to this write.
func (l Lease) startCooldown(held *claim, cooldown time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), defaultReleaseWait)
	defer cancel()
	l.ttl = cooldown
	return l.renew(ctx, held)
}

func (l *Lease) renew(ctx context.Context, held *claim) error {
	now := time.Now().UTC()
	data, err := l.marshalRecord(held.acquiredAt, now)
	if err != nil {
		return err
	}
	// Renewal must refresh the TTL and stay conditional on the current
	// revision; lease safety depends on both. UpdateWithTTL does both.
	next, err := l.kv.UpdateWithTTL(ctx, l.key, data, held.revision, l.ttl)
	if err != nil {
		if jetstreamutil.IsSequenceConflict(err) || errors.Is(err, jetstream.ErrKeyNotFound) {
			return ErrLost
		}
		return fmt.Errorf("renew lease %s: %w", l.name, err)
	}
	held.revision = next
	return nil
}

func (l *Lease) tryCreate(ctx context.Context) (*claim, error) {
	now := time.Now().UTC()
	data, err := l.marshalRecord(now, now)
	if err != nil {
		return nil, err
	}
	if revision, err := l.kv.Create(ctx, l.key, data, jetstream.KeyTTL(l.ttl)); err == nil {
		l.logDebug("lease acquired")
		return &claim{revision: revision, acquiredAt: now}, nil
	} else if jetstreamutil.IsSequenceConflict(err) {
		return nil, nil
	} else {
		return nil, fmt.Errorf("create lease %s: %w", l.name, err)
	}
}

func (l *Lease) marshalRecord(acquiredAt, renewedAt time.Time) ([]byte, error) {
	record := Record{
		Name:       l.name,
		OwnerID:    l.ownerID,
		AcquiredAt: acquiredAt,
		RenewedAt:  renewedAt,
		ExpiresAt:  renewedAt.Add(l.ttl),
	}
	data, err := json.Marshal(record)
	if err != nil {
		return nil, fmt.Errorf("marshal lease %s: %w", l.name, err)
	}
	return data, nil
}

func DecodeRecord(data []byte) (Record, error) {
	var record Record
	if err := json.Unmarshal(data, &record); err != nil {
		return Record{}, err
	}
	return record, nil
}

func (l *Lease) releaseBestEffort(held *claim) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultReleaseWait)
	defer cancel()
	if err := l.release(ctx, held); err != nil {
		l.logWarn("lease release failed", "error", err)
	}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *Lease) logDebug(msg any, keyvals ...any) {
	if l.logger != nil {
		l.logger.Debug(msg, append([]any{"lease", l.name, "owner_id", l.ownerID}, keyvals...)...)
	}
}

func (l *Lease) logWarn(msg any, keyvals ...any) {
	if l.logger != nil {
		l.logger.Warn(msg, append([]any{"lease", l.name, "owner_id", l.ownerID}, keyvals...)...)
	}
}
