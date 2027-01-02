package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/lease"
	"github.com/chattocorp/chatto/cli/internal/logbridge"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

func TestPushSubscriptionCleanupDeliveryRetriesPartialFailure(t *testing.T) {
	chatto, _ := newTestCore(t)
	model := chatto.pushSubscriptionCleanup
	userID := "push-cleanup-retry-user"
	delivery := pushSubscriptionCleanupDelivery(t, userID, userID)

	calls := 0
	model.deleteAllFn = func(context.Context, string) (int, error) {
		calls++
		if calls == 1 {
			return 0, errors.New("injected partial cleanup failure")
		}
		return 1, nil
	}
	if err := model.processDelivery(context.Background(), delivery); err == nil {
		t.Fatal("first cleanup delivery unexpectedly succeeded")
	}
	if err := model.processDelivery(context.Background(), delivery); err != nil {
		t.Fatalf("redelivered cleanup: %v", err)
	}
	if calls != 2 {
		t.Fatalf("cleanup calls = %d, want 2", calls)
	}
}

func TestPushSubscriptionCleanupDeliveryRetriesRevisionConflict(t *testing.T) {
	for _, replace := range []bool{false, true} {
		name := "competing deletion"
		if replace {
			name = "late replacement"
		}
		t.Run(name, func(t *testing.T) {
			chatto, _ := newTestCore(t)
			ctx := testContext(t)
			userID := "push-cleanup-conflict-user"
			endpoint := "https://push.example.com/conflict"
			if _, err := chatto.SavePushSubscription(ctx, userID, endpoint, "key", "auth", "browser"); err != nil {
				t.Fatalf("save subscription: %v", err)
			}
			key := pushSubscriptionKey(userID, endpoint)
			kv := chatto.storage.runtimeStateKV
			entry, err := kv.Get(ctx, key)
			if err != nil {
				t.Fatalf("read subscription: %v", err)
			}
			// Force another writer between cleanup's read and revision-checked
			// delete. Both a tombstone and a replacement must permit a retry.
			gate := &pushCleanupDeleteGate{KeyValue: kv, key: key}
			gate.beforeDelete = func() {
				var err error
				if replace {
					_, err = kv.Put(ctx, key, entry.Value())
				} else {
					err = kv.Delete(ctx, key)
				}
				if err != nil {
					t.Fatalf("intervening write: %v", err)
				}
			}
			chatto.storage.runtimeStateKV = bindTestKeyValue(t, chatto.js, gate)
			delivery := pushSubscriptionCleanupDelivery(t, userID, userID)
			if err := chatto.pushSubscriptionCleanup.processDelivery(ctx, delivery); !jetstreamutil.IsSequenceConflict(err) {
				t.Fatalf("first delivery error = %v, want revision conflict", err)
			}
			if gate.beforeDelete != nil {
				t.Fatal("cleanup did not reach the delete gate")
			}
			if replace {
				if _, err := kv.Get(ctx, key); err != nil {
					t.Fatalf("replacement missing before retry: %v", err)
				}
			}
			if err := chatto.pushSubscriptionCleanup.processDelivery(ctx, delivery); err != nil {
				t.Fatalf("redeliver after conflict: %v", err)
			}
			for _, key := range []string{key, pushEndpointOwnerKey(endpoint)} {
				if _, err := kv.Get(ctx, key); !errors.Is(err, jetstream.ErrKeyNotFound) {
					t.Fatalf("push state remains after retry: %v", err)
				}
			}
		})
	}
}

// pushCleanupDeleteGate inserts one competing write at the delete boundary.
// Tests call it synchronously, without background workers.
type pushCleanupDeleteGate struct {
	jetstream.KeyValue
	key          string
	beforeDelete func()
}

func (kv *pushCleanupDeleteGate) Delete(ctx context.Context, key string, opts ...jetstream.KVDeleteOpt) error {
	if key == kv.key && kv.beforeDelete != nil {
		beforeDelete := kv.beforeDelete
		kv.beforeDelete = nil
		beforeDelete()
	}
	return kv.KeyValue.Delete(ctx, key, opts...)
}

func TestPushSubscriptionCleanupDeliveryRejectsMismatchedSubject(t *testing.T) {
	chatto, _ := setupTestCore(t)
	delivery := pushSubscriptionCleanupDelivery(t, "push-cleanup-subject-user", "push-cleanup-payload-user")
	if err := chatto.pushSubscriptionCleanup.processDelivery(context.Background(), delivery); err == nil {
		t.Fatal("mismatched cleanup delivery unexpectedly succeeded")
	}
}

func TestPushSubscriptionCleanupDurableWorkerHandsOffInterruptedDelivery(t *testing.T) {
	chatto, _ := newTestCore(t)
	ctx := testContext(t)
	model := chatto.pushSubscriptionCleanup
	consumer, err := chatto.storage.serverEvtStream.Consumer(ctx, effectHandoffConsumerName)
	if err != nil {
		t.Fatalf("load push cleanup consumer: %v", err)
	}

	started := make(chan struct{})
	model.deleteAllFn = func(ctx context.Context, _ string) (int, error) {
		close(started)
		<-ctx.Done()
		return 0, ctx.Err()
	}
	firstWorker, err := events.NewDurableWorker(consumer, model.processDelivery, events.DurableWorkerOptions{
		MaxConcurrent:     1,
		FetchMaxWait:      20 * time.Millisecond,
		RetryDelay:        10 * time.Millisecond,
		AckTimeout:        time.Second,
		HeartbeatInterval: time.Second,
		Logger:            logbridge.Slog(model.logger),
	})
	if err != nil {
		t.Fatalf("configure first push cleanup worker: %v", err)
	}
	firstCtx, cancelFirst := context.WithCancel(ctx)
	firstRun := make(chan error, 1)
	go func() { firstRun <- firstWorker.Run(firstCtx) }()

	userID := "push-cleanup-worker-handoff-user"
	appendPushAccountDeletionFact(t, chatto, userID)
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatalf("wait for first cleanup attempt: %v", ctx.Err())
	}
	cancelFirst()
	if err := <-firstRun; err != nil {
		t.Fatalf("stop first push cleanup worker: %v", err)
	}

	model.deleteAllFn = func(context.Context, string) (int, error) { return 1, nil }
	completed := make(chan uint64, 1)
	secondWorker, err := events.NewDurableWorker(consumer, func(ctx context.Context, delivery events.DurableDelivery) error {
		err := model.processDelivery(ctx, delivery)
		if err == nil {
			completed <- delivery.NumDelivered
		}
		return err
	}, events.DurableWorkerOptions{
		MaxConcurrent:     1,
		FetchMaxWait:      20 * time.Millisecond,
		RetryDelay:        10 * time.Millisecond,
		AckTimeout:        time.Second,
		HeartbeatInterval: time.Second,
		Logger:            logbridge.Slog(model.logger),
	})
	if err != nil {
		t.Fatalf("configure second push cleanup worker: %v", err)
	}
	secondCtx, cancelSecond := context.WithCancel(ctx)
	secondRun := make(chan error, 1)
	go func() { secondRun <- secondWorker.Run(secondCtx) }()
	select {
	case deliveries := <-completed:
		if deliveries < 2 {
			t.Fatalf("delivery attempt = %d, want a redelivery", deliveries)
		}
	case <-ctx.Done():
		t.Fatalf("wait for handed-off cleanup: %v", ctx.Err())
	}
	cancelSecond()
	if err := <-secondRun; err != nil {
		t.Fatalf("stop second push cleanup worker: %v", err)
	}
}

// The complete path of the running server: the source consumer hands the
// account deletion to the job queue, and the push-subscription cleanup job
// removes the subscription.
func TestPushSubscriptionCleanupRunsAsAJobOfTheRunningCore(t *testing.T) {
	chatto, _ := newTestCore(t)
	ctx := testContext(t)
	startCoreServices(t, chatto)
	user, err := chatto.CreateUser(ctx, SystemActorID, "push-job-user", "Push Job", "password123")
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	endpoint := "https://push.example.com/job"
	if _, err = chatto.SavePushSubscription(ctx, user.GetId(), endpoint, "key", "auth", "browser"); err != nil {
		t.Fatalf("save subscription: %v", err)
	}
	// Append only the deletion fact. The account-deletion request also removes
	// subscriptions directly; this test must prove the job.
	appendPushAccountDeletionFact(t, chatto, user.GetId())
	waitForRecoveryTest(t, 10*time.Second, func() bool {
		owned, err := chatto.PushSubscriptionOwnedByUser(ctx, user.GetId(), endpoint)
		return err == nil && !owned
	}, "push-subscription cleanup job to remove the subscription")
	waitForRecoveryTest(t, 10*time.Second, func() bool {
		jobs := jobsOfType(t, ctx, chatto, jobTypePushSubscriptionCleanup)
		return len(jobs) == 1 && jobs[0].Status == jobqueue.Succeeded
	}, "push-subscription cleanup job to succeed")
}

func TestPushSubscriptionCleanupReconcilesLateWriteAfterCompletedDeletionDelivery(t *testing.T) {
	// Drive both cleanup passes here. A running worker could consume the same
	// deletion fact and remove the late write before the reconciliation pass.
	chatto, _ := newTestCore(t)
	projector := chatto.contentView.projector
	testutil.StartService(t, "content view", projector.Run, projector.WaitForStartup)
	ctx := testContext(t)
	userID := "push-cleanup-late-write-user"
	endpoint := "https://push.example.com/late-write"
	appendPushAccountDeletionFact(t, chatto, userID)
	if err := chatto.pushSubscriptionCleanup.processDelivery(ctx, pushSubscriptionCleanupDelivery(t, userID, userID)); err != nil {
		t.Fatalf("complete initial deletion delivery: %v", err)
	}
	// Model an already-authorised registration completing after the deletion
	// worker has acknowledged its otherwise successful pass.
	subscription := &runtimestatev1.PushSubscription{
		Endpoint:  endpoint,
		P256Dh:    "key",
		Auth:      "auth",
		CreatedAt: timestamppb.New(time.Now()),
		UserAgent: "browser",
	}
	data, err := proto.Marshal(subscription)
	if err != nil {
		t.Fatalf("marshal late subscription: %v", err)
	}
	if _, err := chatto.storage.runtimeStateKV.Put(ctx, pushSubscriptionKey(userID, endpoint), data); err != nil {
		t.Fatalf("store late subscription: %v", err)
	}
	if err := chatto.claimPushEndpointOwnership(ctx, userID, endpoint); err != nil {
		t.Fatalf("claim late endpoint ownership: %v", err)
	}
	if _, err := chatto.storage.runtimeStateKV.Get(ctx, pushSubscriptionKey(userID, endpoint)); err != nil {
		t.Fatalf("late subscription missing before reconciliation: %v", err)
	}
	if owned, err := chatto.PushSubscriptionOwnedByUser(ctx, userID, endpoint); err != nil || !owned {
		t.Fatalf("late endpoint ownership before reconciliation = %v, err = %v", owned, err)
	}

	if err := chatto.pushSubscriptionCleanup.reconcileDeletedAccountPushState(ctx); err != nil {
		t.Fatalf("reconcile deleted-account push state: %v", err)
	}
	if _, err := chatto.storage.runtimeStateKV.Get(ctx, pushSubscriptionKey(userID, endpoint)); !errors.Is(err, jetstream.ErrKeyNotFound) {
		t.Fatalf("late subscription remains after reconciliation: %v", err)
	}
	if owned, err := chatto.PushSubscriptionOwnedByUser(ctx, userID, endpoint); err != nil || owned {
		t.Fatalf("late endpoint ownership after reconciliation = %v, err = %v", owned, err)
	}
}

func TestSavePushSubscriptionRejectsCommittedAccountDeletion(t *testing.T) {
	chatto, _ := setupTestCore(t)
	ctx := context.Background()
	userID := "push-cleanup-deleted-user"
	appendPushAccountDeletionFact(t, chatto, userID)
	if _, err := chatto.SavePushSubscription(ctx, userID, "https://push.example.com/deleted", "key", "auth", "browser"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SavePushSubscription error = %v, want ErrNotFound", err)
	}
}

func TestPushLookupReadsOnlyOwnersAfterSnapshot(t *testing.T) {
	c, nc := newTestCore(t)
	ctx := testContext(t)
	const user = "subscriber"
	for i := range 8 {
		_, err := c.SavePushSubscription(ctx, user, fmt.Sprintf("https://push.example.com/%d", i), "key", "auth", "browser")
		require.NoError(t, err)
	}
	_, err := c.SavePushSubscription(ctx, "other", "https://push.example.com/0", "key", "auth", "browser")
	require.NoError(t, err)
	before := nc.Stats().OutMsgs
	rows, err := c.GetUserPushSubscriptions(ctx, user)
	require.NoError(t, err)
	require.Len(t, rows, 7)
	require.Equal(t, uint64(2+8), nc.Stats().OutMsgs-before)
}

func TestPushLookupRechecksStaleSnapshot(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	const user, endpoint = "subscriber", "https://push.example.com/renewed"
	kv := c.storage.runtimeStateKV
	now := time.Now()
	setNow := setPushClock(c, now)
	_, err := c.SavePushSubscription(ctx, user, endpoint, "old", "auth", "browser")
	require.NoError(t, err)
	key := pushSubscriptionKey(user, endpoint)
	old, err := kv.Get(ctx, key)
	require.NoError(t, err)
	setNow(now.Add(time.Hour))
	_, err = c.SavePushSubscription(ctx, user, endpoint, "new", "auth", "browser")
	require.NoError(t, err)
	current, err := kv.Get(ctx, key)
	require.NoError(t, err)
	listing := &partialKeyListingKV{KeyValue: kv, filter: pushSubscriptionKeyFilter(user), entries: []jetstream.KeyValueEntry{old}}
	c.storage.runtimeStateKV = bindTestKeyValue(t, c.js, listing)
	_, err = c.GetUserPushSubscriptions(ctx, user)
	require.ErrorContains(t, err, "ended before completion")
	listing.entries = append(listing.entries, nil)
	for _, at := range []time.Time{now.Add(time.Hour), now.Add(PushSubscriptionLifetime)} {
		setNow(at)
		rows, err := c.GetUserPushSubscriptions(ctx, user)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.Equal(t, current.Revision(), rows[0].revision)
		require.Equal(t, "new", rows[0].GetP256Dh())
	}
}

func TestPushReconciliationHealthyRequestCost(t *testing.T) {
	// No services run on this connection. The pass reads two snapshots and,
	// only when there are subscriptions, the latest account deletion.
	c, nc := newTestCore(t)
	ctx := testContext(t)
	check := func(want uint64) {
		t.Helper()
		before := nc.Stats().OutMsgs
		require.NoError(t, c.pushSubscriptionCleanup.reconcileDeletedAccountPushState(ctx))
		require.Equal(t, want, nc.Stats().OutMsgs-before)
	}
	check(4)
	for i := range 50 {
		user := fmt.Sprintf("subscriber%d", i)
		_, err := c.SavePushSubscription(ctx, user, "https://push.example.com/"+user, "key", "auth", "browser")
		require.NoError(t, err)
		if i == 0 {
			check(5)
		}
	}
	check(5)
}

func TestPushReconciliationRequiresDeletionFact(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	const user, endpoint = "shredded", "https://push.example.com/shredded"
	_, err := c.SavePushSubscription(ctx, user, endpoint, "key", "auth", "browser")
	require.NoError(t, err)
	event := newEvent(user, accountRemovalEvents()["key shredded"](user))
	_, err = c.EventPublisher.AppendEventually(ctx, evtstream.UserAggregate(user).SubjectFor(event), event)
	require.NoError(t, err)
	projector := c.contentView.projector
	testutil.StartService(t, "content view", projector.Run, projector.WaitForStartup)
	require.True(t, c.userModel.users.Projection().erased(user))
	require.NoError(t, c.pushSubscriptionCleanup.reconcileDeletedAccountPushState(ctx))
	owned, err := c.PushSubscriptionOwnedByUser(ctx, user, endpoint)
	require.NoError(t, err)
	require.True(t, owned)

	// A deletion committed while the projection lags must be included in
	// this pass, even when the owner and subscription match exactly.
	const other, otherEndpoint = "deleted", "https://push.example.com/deleted"
	_, err = c.SavePushSubscription(ctx, other, otherEndpoint, "key", "auth", "browser")
	require.NoError(t, err)
	err = checkWhileHeld(t, projector, func() {
		appendPushAccountDeletionFact(t, c, other)
	}, func() error {
		return c.pushSubscriptionCleanup.reconcileDeletedAccountPushState(ctx)
	})
	require.NoError(t, err)
	for _, key := range []string{pushSubscriptionKey(other, otherEndpoint), pushEndpointOwnerKey(otherEndpoint)} {
		_, err = c.storage.runtimeStateKV.Get(ctx, key)
		require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
	}

	// A damaged late write still contains credentials. Erase it, report the
	// decode error, and let the next pass confirm that cleanup is complete.
	key := pushSubscriptionKey(other, otherEndpoint)
	_, err = c.storage.runtimeStateKV.Put(ctx, key, []byte{0xff})
	require.NoError(t, err)
	require.ErrorContains(t, c.pushSubscriptionCleanup.reconcileDeletedAccountPushState(ctx), "decode push subscription")
	_, err = c.storage.runtimeStateKV.Get(ctx, key)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
	require.NoError(t, c.pushSubscriptionCleanup.reconcileDeletedAccountPushState(ctx))
}

func TestPushReconciliationRequiresCompleteSnapshots(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	kv := c.storage.runtimeStateKV
	key := pushEndpointOwnerKey("https://push.example.com/orphan")
	_, err := kv.Put(ctx, key, []byte("malformed"))
	require.NoError(t, err)
	entry, err := kv.Get(ctx, key)
	require.NoError(t, err)
	for _, filter := range []string{pushEndpointOwnerKeyPrefix + ">", "push_subscription.>"} {
		partial := &partialKeyListingKV{KeyValue: kv, filter: filter}
		if filter == pushEndpointOwnerKeyPrefix+">" {
			partial.entries = []jetstream.KeyValueEntry{entry}
		}
		c.storage.runtimeStateKV = bindTestKeyValue(t, c.js, partial)
		require.ErrorContains(t, c.pushSubscriptionCleanup.reconcileDeletedAccountPushState(ctx), "ended before completion")
		_, err = kv.Get(ctx, key)
		require.NoError(t, err)
	}
	c.storage.runtimeStateKV = kv
	require.NoError(t, c.pushSubscriptionCleanup.reconcileDeletedAccountPushState(ctx))
	_, err = kv.Get(ctx, key)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
}

func TestPushReconciliationPreservesReplacementClaim(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	kv := c.storage.runtimeStateKV
	const endpoint = "https://push.example.com/replaced"
	_, err := c.SavePushSubscription(ctx, "first", endpoint, "key", "auth", "browser")
	require.NoError(t, err)
	// A newer subscription revision makes the old claim stale even though
	// the account and endpoint still match.
	key := pushSubscriptionKey("first", endpoint)
	entry, err := kv.Get(ctx, key)
	require.NoError(t, err)
	_, err = kv.Put(ctx, key, entry.Value())
	require.NoError(t, err)
	gate := &pushCleanupDeleteGate{KeyValue: kv, key: pushEndpointOwnerKey(endpoint)}
	gate.beforeDelete = func() {
		_, err := c.SavePushSubscription(ctx, "second", endpoint, "key", "auth", "browser")
		require.NoError(t, err)
	}
	c.storage.runtimeStateKV = bindTestKeyValue(t, c.js, gate)
	require.NoError(t, c.pushSubscriptionCleanup.reconcileDeletedAccountPushState(ctx))
	require.Nil(t, gate.beforeDelete, "stale claim was not detected")
	owned, err := c.PushSubscriptionOwnedByUser(ctx, "second", endpoint)
	require.NoError(t, err)
	require.True(t, owned)
}

func TestPushSubscriptionCleanupPreservesHostAwareEndpointOwner(t *testing.T) {
	chatto, _ := newTestCore(t)
	ctx := context.Background()
	userID := "push-cleanup-host-aware-user"
	endpoint := "https://push.example.com/host-aware"
	if _, err := chatto.SavePushSubscriptionForClient(
		ctx,
		userID,
		endpoint,
		"key",
		"auth",
		"browser",
		"app.example.com",
	); err != nil {
		t.Fatalf("save host-aware subscription: %v", err)
	}

	if err := chatto.pushSubscriptionCleanup.reconcileDeletedAccountPushState(ctx); err != nil {
		t.Fatalf("reconcile active host-aware push state: %v", err)
	}
	if owned, err := chatto.PushSubscriptionOwnedByUser(ctx, userID, endpoint); err != nil || !owned {
		t.Fatalf("host-aware endpoint ownership after reconciliation = %v, err = %v", owned, err)
	}
	if _, err := chatto.storage.runtimeStateKV.Get(ctx, pushSubscriptionKey(userID, endpoint)); err != nil {
		t.Fatalf("host-aware subscription after reconciliation: %v", err)
	}

	// Simulate a subscription record disappearing after its owner claim was
	// written. The leased reconciler must repair the orphaned owner.
	if err := chatto.storage.runtimeStateKV.Delete(ctx, pushSubscriptionKey(userID, endpoint)); err != nil {
		t.Fatalf("delete subscription fixture: %v", err)
	}
	if err := chatto.pushSubscriptionCleanup.reconcileDeletedAccountPushState(ctx); err != nil {
		t.Fatalf("reconcile orphaned host-aware owner: %v", err)
	}
	if owned, err := chatto.PushSubscriptionOwnedByUser(ctx, userID, endpoint); err != nil || owned {
		t.Fatalf("orphaned host-aware endpoint ownership after reconciliation = %v, err = %v", owned, err)
	}
}

func TestPushSubscriptionCleanupRepairsOwnerOnlyCrashState(t *testing.T) {
	chatto, _ := newTestCore(t)
	ctx := context.Background()
	userID := "push-cleanup-owner-only-user"
	endpoint := "https://push.example.com/owner-only"
	appendPushAccountDeletionFact(t, chatto, userID)

	value, err := json.Marshal(pushEndpointOwner{UserID: userID, SubscriptionRevision: 42})
	if err != nil {
		t.Fatalf("marshal owner-only fixture: %v", err)
	}
	ownerKey := pushEndpointOwnerKey(endpoint)
	if _, err := chatto.storage.runtimeStateKV.Put(ctx, ownerKey, value); err != nil {
		t.Fatalf("store owner-only fixture: %v", err)
	}

	if err := chatto.pushSubscriptionCleanup.reconcileDeletedAccountPushState(ctx); err != nil {
		t.Fatalf("reconcile owner-only crash state: %v", err)
	}
	if _, err := chatto.storage.runtimeStateKV.Get(ctx, ownerKey); !errors.Is(err, jetstream.ErrKeyNotFound) {
		t.Fatalf("owner-only record remains after reconciliation: %v", err)
	}
}

func TestDeleteAllUserPushSubscriptionsRejectsPartialKeyListing(t *testing.T) {
	chatto, _ := newTestCore(t)
	ctx := context.Background()
	userID := "push-cleanup-partial-list-user"
	endpoints := []string{
		"https://push.example.com/partial-list-a",
		"https://push.example.com/partial-list-b",
	}
	for _, endpoint := range endpoints {
		if _, err := chatto.SavePushSubscription(ctx, userID, endpoint, "key", "auth", "browser"); err != nil {
			t.Fatalf("save push subscription: %v", err)
		}
	}

	realKV := chatto.storage.runtimeStateKV
	firstEntry, err := realKV.Get(ctx, pushSubscriptionKey(userID, endpoints[0]))
	if err != nil {
		t.Fatalf("get partial-list fixture: %v", err)
	}
	chatto.storage.runtimeStateKV = bindTestKeyValue(t, chatto.js, &partialKeyListingKV{
		KeyValue: realKV,
		filter:   pushSubscriptionKeyFilter(userID),
		entries:  []jetstream.KeyValueEntry{firstEntry},
	})
	if deleted, err := chatto.DeleteAllUserPushSubscriptions(ctx, userID); err == nil || deleted != 0 {
		t.Fatalf("partial listing cleanup = (%d, %v), want (0, error)", deleted, err)
	}
	chatto.storage.runtimeStateKV = realKV
	for _, endpoint := range endpoints {
		if _, err := realKV.Get(ctx, pushSubscriptionKey(userID, endpoint)); err != nil {
			t.Fatalf("subscription %q was deleted from a partial listing: %v", endpoint, err)
		}
	}
}

func TestDeleteUserImmediatelyRemovesPushCredentials(t *testing.T) {
	chatto, _ := setupTestCore(t)
	ctx := context.Background()
	user, err := chatto.CreateUser(ctx, SystemActorID, "push-cleanup-delete-user", "Push Cleanup Delete User", "password123")
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	endpoint := "https://push.example.com/account-deletion"
	if _, err := chatto.SavePushSubscription(ctx, user.GetId(), endpoint, "key", "auth", "browser"); err != nil {
		t.Fatalf("save push subscription: %v", err)
	}

	if err := chatto.DeleteUser(ctx, SystemActorID, user.GetId()); err != nil {
		t.Fatalf("delete user: %v", err)
	}
	if _, err := chatto.storage.runtimeStateKV.Get(ctx, pushSubscriptionKey(user.GetId(), endpoint)); !errors.Is(err, jetstream.ErrKeyNotFound) {
		t.Fatalf("push subscription remains after account deletion: %v", err)
	}
	if owned, err := chatto.PushSubscriptionOwnedByUser(ctx, user.GetId(), endpoint); err != nil || owned {
		t.Fatalf("push endpoint ownership after account deletion = %v, err = %v", owned, err)
	}
}

func pushSubscriptionCleanupDelivery(t *testing.T, subjectUserID, payloadUserID string) events.DurableDelivery {
	t.Helper()
	event := newEvent(payloadUserID, &evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{
		UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: payloadUserID},
	}})
	data, err := proto.Marshal(event)
	if err != nil {
		t.Fatalf("marshal cleanup delivery: %v", err)
	}
	return events.DurableDelivery{
		Subject:        evtstream.UserAggregate(subjectUserID).SubjectFor(event),
		Data:           data,
		StreamSequence: 1,
	}
}

func appendPushAccountDeletionFact(t *testing.T, chatto *ChattoCore, userID string) {
	t.Helper()
	event := newEvent(userID, &evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{
		UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: userID},
	}})
	if _, err := chatto.EventPublisher.AppendEventually(context.Background(), evtstream.UserAggregate(userID).SubjectFor(event), event); err != nil {
		t.Fatalf("append account deletion: %v", err)
	}
}

type partialKeyListingKV struct {
	jetstream.KeyValue
	filter  string
	entries []jetstream.KeyValueEntry
}

func (kv *partialKeyListingKV) WatchFiltered(
	_ context.Context,
	filters []string,
	opts ...jetstream.WatchOpt,
) (jetstream.KeyWatcher, error) {
	if len(filters) != 1 || filters[0] != kv.filter {
		return kv.KeyValue.WatchFiltered(context.Background(), filters, opts...)
	}
	updates := make(chan jetstream.KeyValueEntry, len(kv.entries))
	for _, entry := range kv.entries {
		updates <- entry
	}
	close(updates)
	return &staticKeyWatcher{updates: updates}, nil
}

type staticKeyWatcher struct {
	updates <-chan jetstream.KeyValueEntry
}

func (w *staticKeyWatcher) Updates() <-chan jetstream.KeyValueEntry { return w.updates }
func (w *staticKeyWatcher) Stop() error                             { return nil }

func TestPushSubscriptionReconcileCooldownSurvivesShutdown(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	m := c.pushSubscriptionCleanup
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- m.Run(runCtx) }()
	waitForRecoveryTest(t, 5*time.Second, func() bool {
		entry, err := c.storage.memoryCacheKV.Get(ctx, m.reconcileLease.Key())
		if err != nil {
			return false
		}
		record, err := lease.DecodeRecord(entry.Value())
		return err == nil && record.ExpiresAt.Sub(record.RenewedAt) == time.Hour
	}, "push reconciliation did not enter cooldown")
	stop()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("stop reconciliation: %v", err)
	}
	ran, err := m.reconcileLease.TryRunPeriodic(ctx, pushSubscriptionReconcileEvery, m.reconcileDeletedAccountPushState)
	if err != nil || ran {
		t.Fatalf("reconcile during cooldown ran = %v, error %v", ran, err)
	}
}
