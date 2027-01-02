package core

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/log"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/lease"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

const (
	pushSubscriptionCleanupRetryDelay = 30 * time.Second

	// Two RUNTIME_STATE snapshots read all endpoint owners and subscriptions
	// (four requests). With subscriptions, one more request checks the latest
	// account deletion. Only suspected deletions and mismatches need more
	// requests, so 1,000 healthy pairs cost five requests plus 2,000 records.
	// Only a successful pass starts the shared cooldown. A failed pass can
	// retry on the next poll.
	pushSubscriptionReconcileEvery     = time.Hour
	pushSubscriptionReconcilePoll      = time.Minute
	pushSubscriptionReconcileLeaseTTL  = time.Minute
	pushSubscriptionReconcileLeaseName = "push-subscription-deletion-reconcile"
)

// pushSubscriptionCleanupModel turns the existing UserAccountDeleted domain
// fact into recoverable physical removal of Web Push credentials. The durable
// consumer handles the normal path. An hourly reconciliation uses the
// permanent deletion fact to repair late writes and orphaned endpoint claims.
// The cooldown survives replica handoff while MEMORY_CACHE is available.
type pushSubscriptionCleanupModel struct {
	core           *ChattoCore
	worker         *jobqueue.Effect
	reconcileLease *lease.Lease
	logger         *log.Logger
	deleteAllFn    func(context.Context, string) (int, error)
}

func newPushSubscriptionCleanupModel(
	ctx context.Context,
	core *ChattoCore,
	reconcileLease *lease.Lease,
	logger *log.Logger,
) (*pushSubscriptionCleanupModel, error) {
	model := &pushSubscriptionCleanupModel{
		core:           core,
		reconcileLease: reconcileLease,
		logger:         logger,
		deleteAllFn:    core.DeleteAllUserPushSubscriptions,
	}
	var err error
	model.worker, err = core.newEVTEffectJob(jobTypePushSubscriptionCleanup, []string{evtstream.UserEventTypeFilter(evtstream.EventUserAccountDeleted)}, model.processDelivery, jobqueue.EffectOptions{MaxAttempts: jobqueue.UnlimitedAttempts, RetryDelay: pushSubscriptionCleanupRetryDelay})
	if err != nil {
		return nil, fmt.Errorf("configure user push-subscription cleanup worker: %w", err)
	}
	return model, nil
}

func (m *pushSubscriptionCleanupModel) Run(ctx context.Context) error {
	for {
		_, err := m.reconcileLease.TryRunPeriodic(ctx, pushSubscriptionReconcileEvery, m.reconcileDeletedAccountPushState)
		if err != nil && ctx.Err() == nil {
			m.logger.Warn("Failed to reconcile push subscriptions for deleted accounts", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pushSubscriptionReconcilePoll):
		}
	}
}

func (m *pushSubscriptionCleanupModel) processDelivery(ctx context.Context, delivery events.DurableDelivery) error {
	event, err := decodeDurableCoreDelivery(delivery)
	if err != nil {
		return err
	}
	deleted := event.GetUserAccountDeleted()
	userID, ok := evtstream.ParseUserSubject(delivery.Subject)
	if !ok || deleted == nil || deleted.GetUserId() == "" || userID != deleted.GetUserId() {
		return events.TerminateDelivery(
			"invalid user push-subscription cleanup fact",
			errors.New("account-deletion subject and payload do not match"),
		)
	}
	if _, err := m.deleteAllFn(ctx, userID); err != nil {
		return fmt.Errorf("delete push subscriptions for deleted account: %w", err)
	}
	return nil
}

func (m *pushSubscriptionCleanupModel) reconcileDeletedAccountPushState(ctx context.Context) (resultErr error) {
	startedAt := time.Now()
	var subscriptionsScanned, ownersScanned, subscriptionsDeleted, ownersDeleted, ownerConflicts int
	defer func() {
		m.logger.Debug("Push subscription reconciliation completed",
			"success", resultErr == nil,
			"subscriptions_scanned", subscriptionsScanned,
			"owners_scanned", ownersScanned,
			"subscriptions_deleted", subscriptionsDeleted,
			// Subscription deletion also releases ownership. This counter covers
			// only the separate scan for invalid owner records.
			"owner_scan_deletions", ownersDeleted,
			"owner_conflicts", ownerConflicts,
			"duration", time.Since(startedAt),
		)
	}()
	deletedAccounts := make(map[string]bool)
	ownerReconciledAccounts := make(map[string]bool)
	var cleanupErrors []error

	// Registrations write the subscription before the claim. Read claims
	// first so a new claim cannot refer to a subscription we already scanned.
	// Retain only the hashed keys and owner metadata, never push credentials.
	kv := m.core.storage.runtimeStateKV
	unmatched := make(map[string]pushEndpointOwner)
	err := visitRuntimeStateSnapshot(ctx, kv, []string{pushEndpointOwnerKeyPrefix + ">"}, func(entry jetstream.KeyValueEntry) error {
		ownersScanned++
		var owner pushEndpointOwner
		if err := json.Unmarshal(entry.Value(), &owner); err != nil {
			owner = pushEndpointOwner{} // Keep malformed claims for repair.
		}
		unmatched[entry.Key()] = owner
		return nil
	})
	if err != nil {
		return fmt.Errorf("list push endpoint owners during account reconciliation: %w", err)
	}

	users := make(map[string]struct{})
	err = visitRuntimeStateSnapshot(ctx, kv, []string{"push_subscription.>"}, func(entry jetstream.KeyValueEntry) error {
		subscriptionsScanned++
		userID := extractUserIDFromPushKey(entry.Key())
		if userID == "" {
			cleanupErrors = append(cleanupErrors, errors.New("invalid push subscription key during account reconciliation"))
			return nil
		}
		// Even an undecodable record can contain credentials to erase.
		users[userID] = struct{}{}
		var sub runtimestatev1.PushSubscription
		if err := proto.Unmarshal(entry.Value(), &sub); err != nil || entry.Key() != pushSubscriptionKey(userID, sub.GetEndpoint()) {
			return nil
		}
		key := pushEndpointOwnerKey(sub.GetEndpoint())
		if owner := unmatched[key]; owner.UserID == userID && owner.SubscriptionRevision == entry.Revision() {
			delete(unmatched, key)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("list push subscriptions during account reconciliation: %w", err)
	}

	// Catch up after the inventory to cover deletions before a late write.
	// Erasure also covers key shredding, so confirm the permanent deletion
	// fact before removing credentials. DeleteAll releases matching claims.
	if len(users) > 0 {
		if err := m.core.userModel.waitForUsersCurrent(ctx, "push reconciliation", evtstream.UserEventTypeFilter(evtstream.EventUserAccountDeleted)); err != nil {
			return err
		}
	}
	for userID := range users {
		if !m.core.userModel.users.Projection().erased(userID) {
			continue
		}
		deleted, err := m.accountDeleted(ctx, userID, deletedAccounts)
		if err != nil {
			cleanupErrors = append(cleanupErrors, err)
			continue
		}
		if !deleted {
			continue
		}
		deletedCount, err := m.deleteAllFn(ctx, userID)
		subscriptionsDeleted += deletedCount
		if err != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("reconcile deleted account push subscriptions: %w", err))
		}
	}

	// The snapshots are not atomic. Recheck each suspect claim and its
	// subscription through the leader, then delete only the checked revision.
	for key := range unmatched {
		userID, ownerRevision, remove, err := m.inspectPushEndpointOwner(ctx, key, deletedAccounts)
		if err != nil {
			cleanupErrors = append(cleanupErrors, err)
			continue
		}
		if !remove {
			continue
		}
		if err := m.core.storage.runtimeStateKV.Delete(ctx, key, jetstream.LastRevision(ownerRevision)); err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
			if jetstreamutil.IsSequenceConflict(err) {
				ownerConflicts++
				continue
			}
			cleanupErrors = append(cleanupErrors, fmt.Errorf("delete push endpoint owner during account reconciliation: %w", err))
			continue
		} else if err == nil {
			ownersDeleted++
		}
		if userID == "" || ownerReconciledAccounts[userID] {
			continue
		}
		deleted, err := m.accountDeleted(ctx, userID, deletedAccounts)
		if err != nil {
			cleanupErrors = append(cleanupErrors, err)
			continue
		}
		if !deleted {
			continue
		}
		ownerReconciledAccounts[userID] = true
		deletedCount, err := m.deleteAllFn(ctx, userID)
		subscriptionsDeleted += deletedCount
		if err != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("reconcile deleted account after owner removal: %w", err))
			continue
		}
	}

	return errors.Join(cleanupErrors...)
}

// inspectPushEndpointOwner reports whether an owner record should be removed.
// It treats malformed, orphaned, stale-revision, and deleted-account owners as
// invalid. The owner key contains only a hash, so its corresponding subscription
// key is reconstructed from the stored user ID and the short hash prefix.
func (m *pushSubscriptionCleanupModel) inspectPushEndpointOwner(
	ctx context.Context,
	key string,
	deletedAccounts map[string]bool,
) (userID string, revision uint64, remove bool, err error) {
	entry, err := m.core.storage.runtimeStateKV.Get(ctx, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return "", 0, false, nil
	}
	if err != nil {
		return "", 0, false, fmt.Errorf("get push endpoint owner during account reconciliation: %w", err)
	}
	var owner pushEndpointOwner
	if err := json.Unmarshal(entry.Value(), &owner); err != nil || owner.UserID == "" || owner.SubscriptionRevision == 0 {
		return "", entry.Revision(), true, nil
	}

	fullHash := strings.TrimPrefix(key, pushEndpointOwnerKeyPrefix)
	if fullHash == key || len(fullHash) != sha256HexLength {
		return owner.UserID, entry.Revision(), true, nil
	}
	if _, err := hex.DecodeString(fullHash); err != nil {
		return owner.UserID, entry.Revision(), true, nil
	}
	subscriptionKey := "push_subscription." + owner.UserID + "." + fullHash[:shortPushEndpointHashLength]
	subscriptionEntry, err := m.core.storage.runtimeStateKV.Get(ctx, subscriptionKey)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return owner.UserID, entry.Revision(), true, nil
	}
	if err != nil {
		return owner.UserID, entry.Revision(), false, fmt.Errorf("get push subscription for endpoint owner reconciliation: %w", err)
	}
	var subscription runtimestatev1.PushSubscription
	if err := proto.Unmarshal(subscriptionEntry.Value(), &subscription); err != nil {
		return owner.UserID, entry.Revision(), true, nil
	}
	if subscriptionEntry.Revision() != owner.SubscriptionRevision || pushEndpointOwnerKey(subscription.GetEndpoint()) != key {
		return owner.UserID, entry.Revision(), true, nil
	}
	deleted, err := m.accountDeleted(ctx, owner.UserID, deletedAccounts)
	if err != nil {
		return owner.UserID, entry.Revision(), false, err
	}
	return owner.UserID, entry.Revision(), deleted, nil
}

func (m *pushSubscriptionCleanupModel) accountDeleted(
	ctx context.Context,
	userID string,
	cache map[string]bool,
) (bool, error) {
	if deleted, ok := cache[userID]; ok {
		return deleted, nil
	}
	subject := evtstream.UserAggregate(userID).Subject(evtstream.EventUserAccountDeleted)
	sequence, err := m.core.EventPublisher.LastSubjectSeq(ctx, subject)
	if err != nil {
		return false, fmt.Errorf("check account-deletion fact during push reconciliation: %w", err)
	}
	deleted := sequence > 0
	cache[userID] = deleted
	return deleted, nil
}

const (
	sha256HexLength             = 64
	shortPushEndpointHashLength = 16
)
