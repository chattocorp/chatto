package core

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

// ============================================================================
// Account Deletion Token Operations
// ============================================================================

const accountDeletionTokenKeyPrefix = "account_deletion_token."

// accountDeletionTokenKey returns the HMAC-derived KV key for an account deletion token.
func (c *ChattoCore) accountDeletionTokenKey(token string) string {
	return c.runtimeTokenKey(accountDeletionTokenKeyPrefix, token)
}

// AccountDeletionTokenTTL is how long an account deletion token is valid.
const AccountDeletionTokenTTL = 15 * time.Minute

// AccountDeletionToken represents a token used to confirm account deletion.
type AccountDeletionToken struct {
	UserID    string    `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateAccountDeletionToken generates a confirmation token for account deletion.
// The token is stored in RUNTIME_STATE and must be provided to DeleteUser within the TTL.
// Issuance enforces the human-account check and the caller's user.delete-self
// permission, so revoking that permission disables self-service deletion: no
// valid confirmation token can be issued or redeemed without it.
func (c *ChattoCore) CreateAccountDeletionToken(ctx context.Context, userID string) (string, error) {
	if err := c.requireHumanUser(ctx, userID); err != nil {
		return "", err
	}
	canDeleteSelf, err := c.CanDeleteUser(ctx, userID, userID)
	if err != nil {
		return "", err
	}
	if !canDeleteSelf {
		return "", ErrPermissionDenied
	}
	token := NewAccountDeletionToken()
	createdAt := time.Now()

	tokenData := AccountDeletionToken{
		UserID:    userID,
		CreatedAt: createdAt,
	}

	data, err := json.Marshal(tokenData)
	if err != nil {
		return "", fmt.Errorf("failed to marshal token: %w", err)
	}

	_, err = c.storage.runtimeStateKV.Create(ctx, c.accountDeletionTokenKey(token), data, jetstream.KeyTTL(AccountDeletionTokenTTL))
	if err != nil {
		return "", fmt.Errorf("failed to store account deletion token: %w", err)
	}

	if err := c.recordAccountDeletionConfirmationIssued(ctx, userID, createdAt); err != nil {
		_ = c.storage.runtimeStateKV.Delete(ctx, c.accountDeletionTokenKey(token))
		return "", err
	}

	c.logger.Debug("Created account deletion token", "user_id", userID)
	return token, nil
}

// ValidateAccountDeletionToken validates a token and ensures it belongs to the user.
// If valid, the token is consumed (deleted) to prevent reuse.
// Returns an error if the token is invalid, expired, or doesn't belong to the user.
func (c *ChattoCore) ValidateAccountDeletionToken(ctx context.Context, token, userID string) error {
	key := c.accountDeletionTokenKey(token)

	entry, err := c.storage.runtimeStateKV.Get(ctx, key)
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return ErrTokenNotFound
		}
		return fmt.Errorf("failed to get account deletion token: %w", err)
	}

	var tokenData AccountDeletionToken
	if err := json.Unmarshal(entry.Value(), &tokenData); err != nil {
		return fmt.Errorf("failed to unmarshal token: %w", err)
	}

	// Check if token has expired
	if time.Since(tokenData.CreatedAt) > AccountDeletionTokenTTL {
		_ = c.storage.runtimeStateKV.Delete(ctx, key) // Clean up expired token
		return ErrTokenExpired
	}

	// Check if token belongs to the user
	if tokenData.UserID != userID {
		return ErrPermissionDenied
	}

	// Consume the token (delete it)
	if err := c.storage.runtimeStateKV.Delete(ctx, key); err != nil {
		c.logger.Warn("Failed to delete consumed account deletion token", "error", err)
		// Continue anyway - the token was valid
	}

	return nil
}

// DeleteUser records an irreversible request and attempts immediate cleanup.
// Success means that deletion is durable. Cleanup can still be pending.
// Authorization: Caller must verify CanDeleteUser(actorID, userID) before calling.
func (c *ChattoCore) DeleteUser(ctx context.Context, actorID, userID string) error {
	user, err := c.GetUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("user not found: %w", err)
	}
	if !user.GetIsBot() {
		if err := c.deleteOwnedBots(ctx, actorID, userID); err != nil {
			return err
		}
	}

	// The request is irreversible. The same cleanup runs from EVT even if
	// this process stops before it can read back the committed request.
	shredErr := c.DeleteUserEncryptionKeyAs(ctx, actorID, userID)
	request, seq, found, err := c.keyShredding.requestFact(ctx, userID)
	if err != nil || !found || request.GetUserKeyShreddingRequested().GetUserId() != userID {
		return errors.Join(errors.New("record durable user-key shredding request"), shredErr, err)
	}
	if shredErr != nil {
		c.logger.Warn("Physical user-key shredding remains pending", "deletion_event", seq)
	}
	if err := c.finishAccountDeletion(ctx, request, seq); err != nil {
		c.logger.Warn("Account deletion cleanup remains pending", "error", err)
	}
	return nil
}

func (c *ChattoCore) configureAccountDeletionCleanup() error {
	_, err := c.newEVTEffectJob(jobTypeAccountDeletionCleanup, []string{evtstream.UserEventTypeFilter(evtstream.EventUserKeyShreddingRequested)}, c.processAccountDeletion, jobqueue.EffectOptions{MaxAttempts: jobqueue.UnlimitedAttempts, RetryDelay: 30 * time.Second})
	return err
}

func (c *ChattoCore) processAccountDeletion(ctx context.Context, d events.DurableDelivery) error {
	event, err := decodeDurableCoreDelivery(d)
	if err != nil {
		return err
	}
	userID := event.GetUserKeyShreddingRequested().GetUserId()
	if userID == "" || d.Subject != evtstream.UserAggregate(userID).Subject(evtstream.EventUserKeyShreddingRequested) {
		return events.TerminateDelivery("invalid account deletion", errors.New("request subject and payload do not match"))
	}
	return c.finishAccountDeletion(ctx, event, d.StreamSequence)
}

// The job and request can race. Only the account fact is a prerequisite
// for the other steps. Report fixed categories, never a storage error.
func (c *ChattoCore) finishAccountDeletion(ctx context.Context, event *evtv1.Event, seq uint64) error {
	request := event.GetUserKeyShreddingRequested()
	userID := request.GetUserId()
	actorID := cmp.Or(event.GetActorId(), userID)
	failure := func(step string, cause error) error {
		return fmt.Errorf("deletion event %d: %w (%s)", seq, &jobqueue.Failure{Category: step}, cleanupFailureReason(cause))
	}
	subject := evtstream.UserAggregate(userID).Subject(evtstream.EventUserKeyShreddingRequested)
	if err := c.keyShredding.waitForPrivacyBoundary(ctx, events.SubjectPosition(subject, seq)); err != nil {
		return failure("privacy_boundary", err)
	}
	if err := c.ensureAccountDeleted(ctx, actorID, userID); err != nil {
		return failure("account_deletion", err)
	}
	var failures []error
	check := func(step string, err error) {
		if err != nil {
			failures = append(failures, failure(step, err))
		}
	}
	// Push and runtime credential cleanup also have their own durable jobs.
	_, err := c.DeleteAllUserPushSubscriptions(ctx, userID)
	check("push_subscriptions", err)
	check("presence", c.presenceModel.forgetUser(ctx, userID))
	// Shredding removes the bot flag. ForgetAll tolerates absent usage.
	check("credential_usage", c.credentialUsage.ForgetAll(ctx, userID))
	if err := c.roomModel.waitForDirectoryCurrent(ctx, c.EventPublisher); err != nil {
		check("room_directory", err)
	} else {
		check("channel_memberships", c.deleteUserRoomMembershipsOfKind(ctx, userID, KindChannel))
		check("dm_calls", c.deleteUserRoomMembershipsOfKind(ctx, userID, KindDM))
	}
	check("roles", c.RevokeAllUserRoles(ctx, actorID, userID))
	check("session_termination", c.PublishSessionTerminated(ctx, userID, "account_deleted"))
	check("message_assets", c.assetModel.deleteMessageOwnedAssetsForUser(ctx, actorID, userID, request.EraseAt))
	check("avatar", c.cleanupAccountAvatars(ctx, actorID, userID, seq))
	return errors.Join(failures...)
}

// Storage errors can contain credentials or request URLs. The effect adapter
// logs this diagnostic with the job ID. Jobs stores only the step category.
func cleanupFailureReason(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, errS3ClientNotConfigured):
		return "S3 client not configured"
	case isNoSuchBucketError(err):
		return "S3 bucket missing"
	case hasS3ErrorCode(err, "AccessDenied"), hasS3ErrorCode(err, "InvalidAccessKeyId"), hasS3ErrorCode(err, "SignatureDoesNotMatch"):
		return "S3 access denied"
	case errors.Is(err, events.ErrConflict):
		return "concurrent update"
	}
	if api, ok := errors.AsType[*jetstream.APIError](err); ok {
		return fmt.Sprintf("JetStream error %d", api.ErrorCode)
	}
	if _, invalid := events.TerminationReason(err); invalid {
		return "invalid source data"
	}
	return "operation failed"
}

var errAccountAlreadyDeleted = errors.New("account already deleted")

func (c *ChattoCore) ensureAccountDeleted(ctx context.Context, actorID, userID string) error {
	deletedEvent := newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{
		UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: userID},
	}})
	for {
		// Owned-bot checks depend on all user aggregates, but not on unrelated
		// EVT facts. The user-family OCC filter serializes this deletion against
		// bot-owner reassignment.
		_, err := c.appendUserEvent(ctx, userID, deletedEvent, evtstream.UserSubjectFilter(), func() error {
			if snapshot := c.userModel.users.Projection().contentSnapshot(userID); snapshot != nil && snapshot.deleted {
				return errAccountAlreadyDeleted
			}
			if len(c.userModel.botIDsOwnedBy(userID)) > 0 {
				return errOwnedBotsRemain
			}
			return nil
		})
		if errors.Is(err, errAccountAlreadyDeleted) {
			return nil
		}
		if !errors.Is(err, errOwnedBotsRemain) {
			return err
		}
		if err := c.deleteOwnedBots(ctx, actorID, userID); err != nil {
			return err
		}
	}
}

var errOwnedBotsRemain = errors.New("owned bots remain")

func (c *ChattoCore) deleteOwnedBots(ctx context.Context, actorID, ownerUserID string) error {
	for _, botID := range c.userModel.botIDsOwnedBy(ownerUserID) {
		if err := c.DeleteUser(ctx, actorID, botID); err != nil && !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("delete owned bot: %w", err)
		}
	}
	return nil
}
