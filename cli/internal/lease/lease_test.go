package lease

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

type captureLeaseLogger struct {
	mu       sync.Mutex
	messages []string
}

func (l *captureLeaseLogger) record(msg any) {
	message, ok := msg.(string)
	if !ok {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.messages = append(l.messages, message)
}

func (l *captureLeaseLogger) Debug(msg any, _ ...any) { l.record(msg) }
func (l *captureLeaseLogger) Info(msg any, _ ...any)  { l.record(msg) }
func (l *captureLeaseLogger) Warn(msg any, _ ...any)  { l.record(msg) }
func (l *captureLeaseLogger) Error(msg any, _ ...any) { l.record(msg) }

func (l *captureLeaseLogger) contains(want string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.messages, want)
}

func setupLeaseTest(t *testing.T) (context.Context, *jetstreamutil.KeyValue) {
	t.Helper()
	ctx, kv, _ := setupLeaseConnection(t)
	return ctx, kv
}

func setupLeaseConnection(t *testing.T) (context.Context, *jetstreamutil.KeyValue, *nats.Conn) {
	t.Helper()
	_, nc := testutil.StartNATS(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	js, err := jetstream.New(nc)
	require.NoError(t, err)
	kv, err := js.CreateOrUpdateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket:         "MEMORY_CACHE",
		Storage:        jetstream.MemoryStorage,
		History:        1,
		LimitMarkerTTL: 2 * time.Second,
	})
	require.NoError(t, err)
	bound, err := jetstreamutil.NewKeyValue(js, kv)
	require.NoError(t, err)
	return ctx, bound, nc
}

func newTestLease(t *testing.T, kv *jetstreamutil.KeyValue, name, owner string) *Lease {
	t.Helper()
	l, err := New(kv, Options{
		Name:       name,
		OwnerID:    owner,
		TTL:        2 * time.Second,
		RenewEvery: 200 * time.Millisecond,
		RetryEvery: 20 * time.Millisecond,
	})
	require.NoError(t, err)
	return l
}

func TestLeaseTryAcquireExcludesOtherOwnersAndReleaseHandsOff(t *testing.T) {
	ctx, kv, nc := setupLeaseConnection(t)
	first := newTestLease(t, kv, "job", "owner-a")
	second := newTestLease(t, kv, "job", "owner-b")

	held, err := first.tryAcquire(ctx, true)
	require.NoError(t, err)
	require.NotNil(t, held)

	before := nc.Stats().OutMsgs
	successor, err := second.tryAcquire(ctx, true)
	require.NoError(t, err)
	require.Nil(t, successor)
	require.Equal(t, uint64(1), nc.Stats().OutMsgs-before, "followers need only one read")

	entry, err := kv.Get(ctx, first.Key())
	require.NoError(t, err)
	record, err := DecodeRecord(entry.Value())
	require.NoError(t, err)
	require.Equal(t, first.OwnerID(), record.OwnerID)

	require.NoError(t, first.release(ctx, held))
	successor, err = second.tryAcquire(ctx, true)
	require.NoError(t, err)
	require.NotNil(t, successor)
}

func TestLeaseTryRunSkipsHeldLeaseWithoutRunningWork(t *testing.T) {
	ctx, kv := setupLeaseTest(t)
	first := newTestLease(t, kv, "job", "owner-a")
	second := newTestLease(t, kv, "job", "owner-b")

	held, err := first.tryAcquire(ctx, true)
	require.NoError(t, err)
	require.NotNil(t, held)

	var ran atomic.Bool
	run, err := second.TryRun(ctx, func(context.Context) error {
		ran.Store(true)
		return nil
	})
	require.NoError(t, err)
	require.False(t, run)
	require.False(t, ran.Load())
	require.NoError(t, first.release(ctx, held))
}

func TestLeaseTryRunReleasesAfterWork(t *testing.T) {
	ctx, kv := setupLeaseTest(t)
	first := newTestLease(t, kv, "job", "owner-a")
	second := newTestLease(t, kv, "job", "owner-b")

	run, err := first.TryRun(ctx, func(runCtx context.Context) error {
		return first.CheckOwnership(runCtx)
	})
	require.NoError(t, err)
	require.True(t, run)

	successor, err := second.tryAcquire(ctx, true)
	require.NoError(t, err)
	require.NotNil(t, successor)
}

func TestLeaseTryRunWithCooldownRetainsSuccessfulClaim(t *testing.T) {
	ctx, kv := setupLeaseTest(t)
	first := newTestLease(t, kv, "daily-job", "owner-a")
	second := newTestLease(t, kv, "daily-job", "owner-b")

	var runs atomic.Int32
	run, err := first.TryRunWithCooldown(ctx, func(context.Context) error {
		runs.Add(1)
		return nil
	})
	require.NoError(t, err)
	require.True(t, run)

	run, err = first.TryRunWithCooldown(ctx, func(context.Context) error {
		runs.Add(1)
		return nil
	})
	require.NoError(t, err)
	require.False(t, run)
	run, err = second.TryRunWithCooldown(ctx, func(context.Context) error {
		runs.Add(1)
		return nil
	})
	require.NoError(t, err)
	require.False(t, run)
	require.Equal(t, int32(1), runs.Load())
}

func TestLeaseTryRunWithCooldownReleasesFailedClaim(t *testing.T) {
	ctx, kv := setupLeaseTest(t)
	first := newTestLease(t, kv, "daily-job", "owner-a")
	second := newTestLease(t, kv, "daily-job", "owner-b")
	wantErr := errors.New("work failed")

	run, err := first.TryRunWithCooldown(ctx, func(context.Context) error { return wantErr })
	require.True(t, run)
	require.ErrorIs(t, err, wantErr)

	run, err = second.TryRunWithCooldown(ctx, func(context.Context) error { return nil })
	require.NoError(t, err)
	require.True(t, run)
}

func TestLeaseTryRunWithCooldownAllowsWorkAfterTTL(t *testing.T) {
	ctx, kv := setupLeaseTest(t)
	newCooldown := func(owner string) *Lease {
		result, err := New(kv, Options{
			Name: "short-cooldown", OwnerID: owner,
			TTL: time.Second, RenewEvery: 100 * time.Millisecond,
		})
		require.NoError(t, err)
		return result
	}
	first := newCooldown("owner-a")
	second := newCooldown("owner-b")
	run, err := first.TryRunWithCooldown(ctx, func(context.Context) error { return nil })
	require.NoError(t, err)
	require.True(t, run)

	require.Eventually(t, func() bool {
		run, err = second.TryRunWithCooldown(ctx, func(context.Context) error { return nil })
		return err == nil && run
	}, 3*time.Second, 50*time.Millisecond)
}

func TestLeaseClaimRenewsWithoutReadingAndRecoversAfterLostReply(t *testing.T) {
	ctx, kv, nc := setupLeaseConnection(t)
	l := newTestLease(t, kv, "job", "owner")
	held, err := l.tryAcquire(ctx, true)
	require.NoError(t, err)
	require.NotNil(t, held)
	before := nc.Stats().OutMsgs
	for range 2 {
		prev := held.revision
		require.NoError(t, l.renew(ctx, held))
		require.Greater(t, held.revision, prev)
	}
	require.Equal(t, uint64(2), nc.Stats().OutMsgs-before)

	// Simulate a renewal that committed but whose reply never reached
	// this run. It must abandon its old revision, even for the same owner.
	committed := *held
	require.NoError(t, l.renew(ctx, &committed))
	require.ErrorIs(t, l.renew(ctx, held), ErrLost)
	require.NoError(t, l.release(ctx, held))
	next, err := l.tryAcquire(ctx, true)
	require.NoError(t, err)
	require.NotNil(t, next)
	require.True(t, next.acquiredAt.Equal(held.acquiredAt))
	require.Greater(t, next.revision, committed.revision)
}

func TestLeaseLostRenewalStopsWorkAndPreservesSuccessor(t *testing.T) {
	ctx, kv := setupLeaseTest(t)
	first := newTestLease(t, kv, "job", "first")
	second := newTestLease(t, kv, "job", "second")
	ran, err := first.TryRun(ctx, func(workCtx context.Context) error {
		if err := kv.Delete(ctx, first.Key()); err != nil {
			return err
		}
		successor, err := second.tryAcquire(ctx, true)
		if err != nil || successor == nil {
			return errors.New("handoff failed")
		}
		<-workCtx.Done()
		return workCtx.Err()
	})
	require.True(t, ran)
	require.ErrorIs(t, err, ErrLost)
	require.NoError(t, second.CheckOwnership(ctx))
}

func TestLeaseRenewRefreshesOwnedRecord(t *testing.T) {
	ctx, kv := setupLeaseTest(t)
	l := newTestLease(t, kv, "job", "owner-a")

	held, err := l.tryAcquire(ctx, true)
	require.NoError(t, err)
	require.NotNil(t, held)
	beforeEntry, err := kv.Get(ctx, l.Key())
	require.NoError(t, err)
	before, err := DecodeRecord(beforeEntry.Value())
	require.NoError(t, err)

	time.Sleep(20 * time.Millisecond)
	require.NoError(t, l.renew(ctx, held))

	afterEntry, err := kv.Get(ctx, l.Key())
	require.NoError(t, err)
	after, err := DecodeRecord(afterEntry.Value())
	require.NoError(t, err)
	require.Equal(t, before.AcquiredAt, after.AcquiredAt)
	require.True(t, after.RenewedAt.After(before.RenewedAt))
	require.True(t, after.ExpiresAt.After(before.ExpiresAt))
}

func TestLeaseRenewDoesNotLogRoutineSuccess(t *testing.T) {
	ctx, kv := setupLeaseTest(t)
	logger := &captureLeaseLogger{}
	l, err := New(kv, Options{
		Name: "quiet-renewal", OwnerID: "owner-a",
		TTL: 2 * time.Second, RenewEvery: 200 * time.Millisecond, RetryEvery: 20 * time.Millisecond,
		Logger: logger,
	})
	require.NoError(t, err)

	held, err := l.tryAcquire(ctx, true)
	require.NoError(t, err)
	require.NotNil(t, held)
	require.NoError(t, l.renew(ctx, held))
	require.False(t, logger.contains("lease renewed"))
	require.True(t, logger.contains("lease acquired"))
	require.NoError(t, l.release(ctx, held))
}

func TestLeaseRenewFailsAfterAnotherOwnerTakesOver(t *testing.T) {
	ctx, kv := setupLeaseTest(t)
	first := newTestLease(t, kv, "job", "owner-a")
	second := newTestLease(t, kv, "job", "owner-b")

	held, err := first.tryAcquire(ctx, true)
	require.NoError(t, err)
	require.NotNil(t, held)
	require.NoError(t, first.release(ctx, held))
	successor, err := second.tryAcquire(ctx, true)
	require.NoError(t, err)
	require.NotNil(t, successor)

	require.ErrorIs(t, first.renew(ctx, held), ErrLost)
	require.ErrorIs(t, first.CheckOwnership(ctx), ErrLost)
	require.NoError(t, second.CheckOwnership(ctx))
}

func TestLeaseRunAllowsOneLeaderAndThenHandsOff(t *testing.T) {
	_, kv := setupLeaseTest(t)
	first := newTestLease(t, kv, "job", "owner-a")
	second := newTestLease(t, kv, "job", "owner-b")
	firstCtx, cancelFirst := context.WithCancel(context.Background())
	secondCtx, cancelSecond := context.WithCancel(context.Background())
	t.Cleanup(cancelSecond)

	firstStarted := make(chan struct{})
	secondStarted := make(chan struct{})
	firstDone := make(chan error, 1)
	secondDone := make(chan error, 1)

	go func() {
		firstDone <- first.Run(firstCtx, func(ctx context.Context) error {
			close(firstStarted)
			<-ctx.Done()
			return ctx.Err()
		})
	}()
	require.Eventually(t, func() bool {
		select {
		case <-firstStarted:
			return true
		default:
			return false
		}
	}, time.Second, 10*time.Millisecond)

	go func() {
		secondDone <- second.Run(secondCtx, func(ctx context.Context) error {
			close(secondStarted)
			<-ctx.Done()
			return ctx.Err()
		})
	}()

	select {
	case <-secondStarted:
		t.Fatal("second lease owner started while first owner held the lease")
	case <-time.After(75 * time.Millisecond):
	}

	cancelFirst()
	require.Eventually(t, func() bool {
		select {
		case <-secondStarted:
			return true
		default:
			return false
		}
	}, time.Second, 10*time.Millisecond)

	require.ErrorIs(t, <-firstDone, context.Canceled)
	cancelSecond()
	require.ErrorIs(t, <-secondDone, context.Canceled)
}

func TestLeaseRunRetriesLossAndReturnsWorkError(t *testing.T) {
	ctx, kv := setupLeaseTest(t)
	l := newTestLease(t, kv, "job", "owner-a")
	failure := errors.New("stop work")
	attempts := 0
	err := l.Run(ctx, func(context.Context) error {
		attempts++
		if attempts == 1 {
			return ErrLost
		}
		return failure
	})
	require.ErrorIs(t, err, failure)
	require.Equal(t, 2, attempts)
	require.ErrorIs(t, l.CheckOwnership(ctx), ErrLost)
}

func TestLeaseRunContinuesAfterYield(t *testing.T) {
	_, kv := setupLeaseTest(t)
	l := newTestLease(t, kv, "job", "owner-a")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	var attempts atomic.Int32
	attemptCh := make(chan int32, 2)
	done := make(chan error, 1)

	go func() {
		done <- l.Run(ctx, func(ctx context.Context) error {
			attempt := attempts.Add(1)
			attemptCh <- attempt
			if attempt == 1 {
				return ErrYield
			}
			cancel()
			return context.Canceled
		})
	}()

	require.Equal(t, int32(1), <-attemptCh)
	require.Eventually(t, func() bool {
		return attempts.Load() >= 2
	}, time.Second, 10*time.Millisecond)
	require.Equal(t, int32(2), <-attemptCh)
	require.ErrorIs(t, <-done, context.Canceled)
}

func TestLeasePeriodicRenewsThenCoolsDown(t *testing.T) {
	ctx, kv := setupLeaseTest(t)
	first := newTestLease(t, kv, "periodic", "first")
	second := newTestLease(t, kv, "periodic", "second")
	const cooldown = time.Hour
	run, err := first.TryRunPeriodic(ctx, cooldown, func(ctx context.Context) error {
		// Exercise several renewals and outlive the original claim.
		select {
		case <-time.After(first.ttl + first.renewEvery):
		case <-ctx.Done():
			return ctx.Err()
		}
		return first.CheckOwnership(ctx)
	})
	require.NoError(t, err)
	require.True(t, run)
	entry, err := kv.Get(ctx, first.Key())
	require.NoError(t, err)
	record, err := DecodeRecord(entry.Value())
	require.NoError(t, err)
	require.Equal(t, cooldown, record.ExpiresAt.Sub(record.RenewedAt))
	for _, l := range []*Lease{first, second} {
		ran, err := l.TryRunPeriodic(ctx, cooldown, func(context.Context) error { return errors.New("unexpected pass") })
		require.NoError(t, err)
		require.False(t, ran)
	}
	after, err := kv.Get(ctx, first.Key())
	require.NoError(t, err)
	require.Equal(t, entry.Revision(), after.Revision())
}

func TestLeasePeriodicFailureAndLoss(t *testing.T) {
	ctx, kv := setupLeaseTest(t)
	first := newTestLease(t, kv, "periodic", "first")
	second := newTestLease(t, kv, "periodic", "second")
	failure := errors.New("failed")
	ran, err := first.TryRunPeriodic(ctx, time.Hour, func(context.Context) error { return failure })
	require.True(t, ran)
	require.ErrorIs(t, err, failure)
	cancelled, cancel := context.WithCancel(ctx)
	defer cancel()
	ran, err = first.TryRunPeriodic(cancelled, time.Hour, func(ctx context.Context) error {
		cancel()
		<-ctx.Done()
		return nil // Cancellation must not start a cooldown, even on a clean exit.
	})
	require.True(t, ran)
	require.ErrorIs(t, err, context.Canceled)
	ran, err = first.TryRunPeriodic(ctx, time.Hour, func(ctx context.Context) error {
		if err := kv.Delete(ctx, first.Key()); err != nil {
			return err
		}
		successor, err := second.tryAcquire(ctx, true)
		if successor == nil || err != nil {
			return errors.New("handoff failed")
		}
		return nil
	})
	require.True(t, ran)
	require.ErrorIs(t, err, ErrLost)
	require.NoError(t, second.CheckOwnership(ctx))
}
