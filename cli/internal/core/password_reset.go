package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

// ============================================================================
// Password Reset Constants and Errors
// ============================================================================

const (
	// PasswordResetTokenTTL is the duration a password reset token is valid.
	PasswordResetTokenTTL = 1 * time.Hour

	// PasswordResetRequestThrottleTTL is the minimum interval between delivered
	// password-reset links for one account.
	PasswordResetRequestThrottleTTL = 5 * time.Minute
)

var (
	// ErrPasswordResetTokenNotFound is returned when the reset token doesn't exist.
	ErrPasswordResetTokenNotFound = errors.New("password reset token not found")

	// ErrPasswordResetTokenExpired is returned when the reset token has expired.
	ErrPasswordResetTokenExpired = errors.New("password reset token has expired")

	// ErrPasswordResetRequestThrottled is returned when an account already had
	// a password-reset link prepared within the throttle window.
	ErrPasswordResetRequestThrottled = errors.New("password reset request throttled")
)

// ============================================================================
// Password Reset Types
// ============================================================================

// PasswordResetToken represents a token used to reset a user's password.
type PasswordResetToken struct {
	// Bind new links to one verification, even if the address returns later.
	VerifiedEmailEventID string    `json:"verified_email_event_id,omitempty"`
	UserID               string    `json:"user_id"`
	Email                string    `json:"email"`
	CreatedAt            time.Time `json:"created_at"`
}

// ============================================================================
// KV Key Functions
// ============================================================================

const (
	passwordResetTokenKeyPrefix   = "password_reset."
	passwordResetRequestKeyPrefix = "password_reset_request."
)

// passwordResetTokenKey returns the HMAC-derived KV key for a password reset token.
func (c *ChattoCore) passwordResetTokenKey(token string) string {
	return c.runtimeTokenKey(passwordResetTokenKeyPrefix, token)
}

func (c *ChattoCore) passwordResetRequestKey(userID string) string {
	return passwordResetRequestKeyPrefix + c.runtimeTokenHash("password_reset_request", userID)
}

// ============================================================================
// Password Reset Token Operations
// ============================================================================

// CreatePasswordResetToken creates a new password reset token for a verified email.
// If the email is not found or not verified, returns ("", nil) to prevent email enumeration.
// Only verified emails can trigger password reset.
func (c *ChattoCore) CreatePasswordResetToken(ctx context.Context, email string) (string, error) {
	// Normalize email
	normalizedEmail := strings.ToLower(strings.TrimSpace(email))
	if normalizedEmail == "" {
		return "", fmt.Errorf("email is required")
	}

	// Look up user by verified email
	user, err := c.GetUserByVerifiedEmail(ctx, normalizedEmail)
	if err != nil {
		// User not found or email not verified - return empty string, no error
		// This prevents email enumeration attacks
		return "", nil
	}

	verification, ok := c.userModel.users.Projection().verifiedEmailEventID(user.Id, normalizedEmail)
	if !ok {
		return "", nil
	}

	// Generate token
	token := NewPasswordResetToken()
	createdAt := time.Now()
	tokenKey := c.passwordResetTokenKey(token)
	requestKey := c.passwordResetRequestKey(user.Id)
	requestRevision, err := c.storage.runtimeStateKV.Create(ctx, requestKey, []byte(tokenKey), jetstream.KeyTTL(PasswordResetRequestThrottleTTL))
	if jetstreamutil.IsSequenceConflict(err) {
		return "", ErrPasswordResetRequestThrottled
	}
	if err != nil {
		return "", fmt.Errorf("failed to reserve password reset request: %w", err)
	}
	rollbackRequest := func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = c.storage.runtimeStateKV.Delete(cleanupCtx, requestKey, jetstream.LastRevision(requestRevision))
	}

	tokenData := PasswordResetToken{
		VerifiedEmailEventID: verification,
		UserID:               user.Id,
		Email:                normalizedEmail,
		CreatedAt:            createdAt,
	}

	data, err := json.Marshal(tokenData)
	if err != nil {
		rollbackRequest()
		return "", fmt.Errorf("failed to marshal token: %w", err)
	}

	_, err = c.storage.runtimeStateKV.Create(ctx, tokenKey, data, jetstream.KeyTTL(PasswordResetTokenTTL))
	if err != nil {
		rollbackRequest()
		return "", fmt.Errorf("failed to store password reset token: %w", err)
	}

	if err := c.recordPasswordResetLinkIssued(ctx, user.Id, normalizedEmail, createdAt); err != nil {
		_ = c.deletePasswordResetToken(ctx, token)
		rollbackRequest()
		return "", err
	}

	return token, nil
}

// CancelPasswordResetToken removes an undelivered reset token and releases its
// request throttle reservation. A newer request reservation is never removed.
func (c *ChattoCore) CancelPasswordResetToken(ctx context.Context, token string) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	tokenData, revision, err := c.getPasswordResetToken(cleanupCtx, token)
	if err != nil {
		if errors.Is(err, ErrPasswordResetTokenNotFound) || errors.Is(err, ErrPasswordResetTokenExpired) {
			return nil
		}
		return err
	}
	tokenKey := c.passwordResetTokenKey(token)
	requestKey := c.passwordResetRequestKey(tokenData.UserID)
	entry, err := c.storage.runtimeStateKV.Get(cleanupCtx, requestKey)
	if err != nil {
		if !errors.Is(err, jetstream.ErrKeyNotFound) {
			return fmt.Errorf("failed to get password reset request reservation: %w", err)
		}
	} else if string(entry.Value()) == tokenKey {
		if err := c.storage.runtimeStateKV.Delete(cleanupCtx, requestKey, jetstream.LastRevision(entry.Revision())); err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) && !jetstreamutil.IsSequenceConflict(err) {
			return fmt.Errorf("failed to release password reset request reservation: %w", err)
		}
	}

	// Delete the token after its reservation so a transient reservation failure
	// leaves cancellation retryable instead of orphaning the throttle record.
	if err := c.storage.runtimeStateKV.Delete(cleanupCtx, tokenKey, jetstream.LastRevision(revision)); err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) && !jetstreamutil.IsSequenceConflict(err) {
		return fmt.Errorf("failed to cancel password reset token: %w", err)
	}
	return nil
}

// getPasswordResetToken retrieves and validates a password reset token.
// Returns the token data including userID and email.
func (c *ChattoCore) getPasswordResetToken(ctx context.Context, token string) (*PasswordResetToken, uint64, error) {
	key := c.passwordResetTokenKey(token)
	entry, err := c.storage.runtimeStateKV.Get(ctx, key)
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return nil, 0, ErrPasswordResetTokenNotFound
		}
		return nil, 0, fmt.Errorf("failed to get password reset token: %w", err)
	}

	var tokenData PasswordResetToken
	if err := json.Unmarshal(entry.Value(), &tokenData); err != nil {
		return nil, 0, fmt.Errorf("failed to unmarshal token: %w", err)
	}

	// Check if token has expired
	if time.Since(tokenData.CreatedAt) > PasswordResetTokenTTL {
		// Clean up expired token
		_ = c.storage.runtimeStateKV.Delete(ctx, key)
		return nil, 0, ErrPasswordResetTokenExpired
	}

	return &tokenData, entry.Revision(), nil
}

// deletePasswordResetToken removes a password reset token.
func (c *ChattoCore) deletePasswordResetToken(ctx context.Context, token string) error {
	key := c.passwordResetTokenKey(token)
	err := c.storage.runtimeStateKV.Delete(ctx, key)
	if err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
		return fmt.Errorf("failed to delete password reset token: %w", err)
	}
	return nil
}

// ValidatePasswordResetToken validates a token and returns the associated userID.
// This is useful for checking if a token is valid before showing the reset form.
func (c *ChattoCore) ValidatePasswordResetToken(ctx context.Context, token string) (string, error) {
	tokenData, _, err := c.getPasswordResetToken(ctx, token)
	if err != nil {
		return "", err
	}
	if err := c.userModel.waitForUsersCurrent(ctx, "password reset", evtstream.UserAggregate(tokenData.UserID).AllEventsFilter()); err != nil {
		return "", err
	}
	if err := c.userModel.users.Projection().checkResetVerification(tokenData); err != nil {
		return "", err
	}
	return tokenData.UserID, nil
}

// ResetPassword validates the token, updates the user's password, and deletes the token.
// The newPasswordHash should already be bcrypt-hashed by the caller.
// This is atomic: the token is deleted regardless of password update outcome.
func (c *ChattoCore) ResetPassword(ctx context.Context, token string, newPasswordHash string) error {
	// Validate token first
	tokenData, revision, err := c.getPasswordResetToken(ctx, token)
	if err != nil {
		return err
	}

	// Atomically claim the token before changing durable user state. A concurrent
	// reset that read the same revision loses this delete and cannot proceed.
	key := c.passwordResetTokenKey(token)
	if err := c.storage.runtimeStateKV.Delete(ctx, key, jetstream.LastRevision(revision)); err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) || jetstreamutil.IsSequenceConflict(err) {
			return ErrPasswordResetTokenNotFound
		}
		return fmt.Errorf("failed to consume password reset token: %w", err)
	}

	passwordChanged := newEvent(tokenData.UserID, &evtv1.Event{Event: &evtv1.Event_UserPasswordHashChanged{
		UserPasswordHashChanged: &evtv1.UserPasswordHashChangedEvent{
			UserId:       tokenData.UserID,
			PasswordHash: []byte(newPasswordHash),
		},
	}})
	agg := evtstream.UserAggregate(tokenData.UserID)
	entries := []evtstream.BatchEntry{
		{
			Subject: agg.SubjectFor(passwordChanged),
			Event:   passwordChanged,
		},
		{
			Subject: agg.Subject(evtstream.EventPasswordResetCompleted),
			Event:   passwordResetCompletedEvent(ctx, tokenData.UserID),
		},
	}
	if _, err := c.appendUserBatch(ctx, tokenData.UserID, entries, "", func() error {
		if _, err := c.GetUser(ctx, tokenData.UserID); err != nil {
			return fmt.Errorf("user not found: %w", err)
		}
		return c.userModel.users.Projection().checkResetVerification(tokenData)
	}); err != nil {
		return fmt.Errorf("failed to update password: %w", err)
	}
	if err := c.PublishSessionTerminated(ctx, tokenData.UserID, "password_reset"); err != nil {
		c.logger.Warn("Failed to publish SessionTerminatedEvent", "user_id", tokenData.UserID, "reason", "password_reset", "error", err)
	}

	return nil
}
