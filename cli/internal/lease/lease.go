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

// New validates the lease configuration. It does not contact NATS; acquisition
// happens lazily in TryAcquire/Run. kv is the bucket that stores the lease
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

// TryAcquire attempts to create the lease record atomically. If this owner
// already owns the visible record, it refreshes that record and treats the lease
// as reacquired; this supports retry loops after transient renewal errors.
func (l *Lease) TryAcquire(ctx context.Context) (bool, error) {
	return l.tryAcquire(ctx, true)
}

// Read first so a follower needs only one request while the lease is held.
// Create and renewal still use the server's revision check to decide races.
func (l *Lease) tryAcquire(ctx context.Context, renewOwned bool) (bool, error) {
	entry, err := l.kv.Get(ctx, l.key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return l.tryCreate(ctx)
	}
	if err != nil {
		return false, fmt.Errorf("read lease %s: %w", l.name, err)
	}
	if !renewOwned {
		return false, nil
	}
	record, err := DecodeRecord(entry.Value())
	if err != nil || record.OwnerID != l.ownerID {
		return false, nil
	}
	if err := l.renewAtRevision(ctx, entry.Revision(), record.AcquiredAt); err != nil {
		if errors.Is(err, ErrLost) {
			return false, nil
		}
		return false, err
	}
	l.logDebug("lease reacquired by existing owner")
	return true, nil
}

// Renew refreshes the lease TTL only if the current KV entry is still owned by
// this process. It returns ErrLost when the lease was deleted, expired, or taken
// over by another owner.
func (l *Lease) Renew(ctx context.Context) error {
	entry, record, err := l.currentOwnedEntry(ctx)
	if err != nil {
		return err
	}
	return l.renewAtRevision(ctx, entry.Revision(), record.AcquiredAt)
}

// CheckOwnership verifies that the visible lease record still belongs to this
// owner without renewing it. It is a best-effort pre-publication check, not a
// fencing token; durable writes must remain safe if ownership changes
// immediately afterward.
func (l *Lease) CheckOwnership(ctx context.Context) error {
	_, _, err := l.currentOwnedEntry(ctx)
	return err
}

// Release deletes the lease only when this owner still owns the current KV
// revision. Releasing an already-lost lease is a successful no-op.
func (l *Lease) Release(ctx context.Context) error {
	entry, _, err := l.currentOwnedEntry(ctx)
	if err != nil {
		if errors.Is(err, ErrLost) {
			return nil
		}
		return err
	}
	if err := l.kv.Delete(ctx, l.key, jetstream.LastRevision(entry.Revision())); err != nil {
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
		if err := ctx.Err(); err != nil {
			return err
		}
		acquired, err := l.TryAcquire(ctx)
		if err != nil {
			l.logWarn("lease acquisition failed", "error", err)
			if err := sleepContext(ctx, l.retryEvery); err != nil {
				return err
			}
			continue
		}
		if !acquired {
			if err := sleepContext(ctx, l.retryEvery); err != nil {
				return err
			}
			continue
		}
		if err := l.runAsLeader(ctx, work, 0); err != nil {
			if errors.Is(err, ErrLost) {
				l.logWarn("lease lost")
				continue
			}
			if errors.Is(err, ErrYield) {
				l.logWarn("lease yielded")
				if err := sleepContext(ctx, l.retryEvery); err != nil {
					return err
				}
				continue
			}
			return err
		}
		return nil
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
	acquired, err := l.TryAcquire(ctx)
	if err != nil {
		return false, err
	}
	if !acquired {
		return false, nil
	}
	return true, l.runAsLeader(ctx, work, 0)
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
	acquired, err := l.tryCreate(ctx)
	if err != nil || !acquired {
		return acquired, err
	}
	if err := work(ctx); err != nil {
		l.releaseBestEffort()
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
	acquired, err := l.tryAcquire(ctx, false)
	if err != nil || !acquired {
		return false, err
	}
	return true, l.runAsLeader(ctx, work, cooldown)
}

func (l *Lease) runAsLeader(ctx context.Context, work func(context.Context) error, cooldown time.Duration) error {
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
			if err := l.Renew(ctx); err != nil {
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
			l.releaseBestEffort()
			return err
		}
		// No more renewals can race this revision-checked extension.
		// Do not release on an ambiguous acknowledgement.
		finish, stop := context.WithTimeout(context.Background(), defaultReleaseWait)
		defer stop()
		claim := *l
		claim.ttl = cooldown
		return claim.Renew(finish)
	}
}

func (l *Lease) renewAtRevision(ctx context.Context, revision uint64, acquiredAt time.Time) error {
	now := time.Now().UTC()
	data, err := l.marshalRecord(acquiredAt, now)
	if err != nil {
		return err
	}
	// Renewal must refresh the TTL and stay conditional on the current
	// revision; lease safety depends on both. UpdateWithTTL does both.
	_, err = l.kv.UpdateWithTTL(ctx, l.key, data, revision, l.ttl)
	if err != nil {
		if jetstreamutil.IsSequenceConflict(err) || errors.Is(err, jetstream.ErrKeyNotFound) {
			return ErrLost
		}
		return fmt.Errorf("renew lease %s: %w", l.name, err)
	}
	return nil
}

func (l *Lease) currentOwnedEntry(ctx context.Context) (jetstream.KeyValueEntry, Record, error) {
	entry, err := l.kv.Get(ctx, l.key)
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return nil, Record{}, ErrLost
		}
		return nil, Record{}, fmt.Errorf("read lease %s: %w", l.name, err)
	}
	record, err := DecodeRecord(entry.Value())
	if err != nil {
		return nil, Record{}, fmt.Errorf("decode lease %s: %w", l.name, err)
	}
	if record.OwnerID != l.ownerID {
		return nil, Record{}, ErrLost
	}
	return entry, record, nil
}

func (l *Lease) tryCreate(ctx context.Context) (bool, error) {
	now := time.Now().UTC()
	data, err := l.marshalRecord(now, now)
	if err != nil {
		return false, err
	}
	if _, err := l.kv.Create(ctx, l.key, data, jetstream.KeyTTL(l.ttl)); err == nil {
		l.logDebug("lease acquired")
		return true, nil
	} else if jetstreamutil.IsSequenceConflict(err) {
		return false, nil
	} else {
		return false, fmt.Errorf("create lease %s: %w", l.name, err)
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

func (l *Lease) releaseBestEffort() {
	ctx, cancel := context.WithTimeout(context.Background(), defaultReleaseWait)
	defer cancel()
	if err := l.Release(ctx); err != nil {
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
