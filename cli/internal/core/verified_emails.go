package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// ============================================================================
// Email Verification Constants and Errors
// ============================================================================

var (
	// ErrTokenNotFound is returned when the verification code doesn't exist or has expired.
	ErrTokenNotFound = errors.New("verification code not found or expired")

	// ErrTokenExpired is returned when the verification code has expired.
	ErrTokenExpired = errors.New("verification code has expired")

	// ErrEmailVerificationCodeInvalid is returned when a submitted email verification code is wrong.
	ErrEmailVerificationCodeInvalid = errors.New("invalid email verification code")

	// ErrEmailVerificationCodeExhausted is returned when too many invalid attempts were made.
	ErrEmailVerificationCodeExhausted = errors.New("email verification code exhausted")

	// ErrEmailVerificationCodeLimitExceeded is returned when too many codes are active for an email verification challenge.
	ErrEmailVerificationCodeLimitExceeded = errors.New("too many active email verification codes")

	// ErrEmailAlreadyVerified is returned when trying to verify an email that's already verified by another user.
	ErrEmailAlreadyVerified = errors.New("email address is already verified by another account")

	errVerifiedEmailNoop = errors.New("verified email mutation is a no-op")
)

// ============================================================================
// Email Verification Types
// ============================================================================

// EmailVerificationCode represents a pending code used to verify an email address.
// Stored as JSON (short-lived, auto-expires via KV TTL — not worth proto).
type EmailVerificationCode struct {
	UserID    string    `json:"user_id"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

// VerifiedEmail is the read-time plaintext shape returned by
// GetVerifiedEmails. UserProjection retains only its encrypted value and
// materialises this shape while hydrating a request.
type VerifiedEmail struct {
	Email      string    `json:"email"`
	VerifiedAt time.Time `json:"verified_at"`
	Primary    bool      `json:"primary"`
}

// ============================================================================
// KV Key Functions
// ============================================================================

const (
	emailVerificationOTPScope = "email_verification"
)

func (c *ChattoCore) emailVerificationCodeTTL() time.Duration {
	return c.config.EmailOTP.TTLOrDefault()
}

// emailVerificationCodeKey returns the HMAC-derived KV key for one email verification code.
func (c *ChattoCore) emailVerificationCodeKey(userID, email, code string) string {
	return c.emailOTPCodeKey(emailVerificationOTPScope, emailVerificationOTPSubject(userID, email), code)
}

func emailVerificationOTPSubject(userID, email string) string {
	return strings.TrimSpace(userID) + "\x00" + strings.ToLower(strings.TrimSpace(email))
}

// emailHash returns the stable lookup hash for an email address. The user
// projection keys verified emails and its email index with it, and auth audit
// events record it, so all of them agree.
func emailHash(email string) string {
	return userPIILookupHash(email)
}

// ============================================================================
// Email Verification Code Operations
// ============================================================================

// CreateEmailVerificationCode creates a short-lived verification code for an email.
// The returned raw code is intended to be sent by email and is never stored.
func (c *ChattoCore) CreateEmailVerificationCode(ctx context.Context, userID, email string) (string, error) {
	if err := c.requireHumanUser(ctx, userID); err != nil {
		return "", err
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if userID == "" {
		return "", fmt.Errorf("userID is required")
	}
	if email == "" {
		return "", fmt.Errorf("email is required")
	}
	subject := emailVerificationOTPSubject(userID, email)
	ttl := c.emailVerificationCodeTTL()
	code, err := c.createEmailOTP(ctx, emailVerificationOTPScope, subject, ttl, func(createdAt time.Time) ([]byte, error) {
		return json.Marshal(EmailVerificationCode{
			UserID:    userID,
			Email:     email,
			CreatedAt: createdAt,
		})
	}, func(createdAt time.Time) error {
		return c.recordEmailVerificationCodeIssued(ctx, userID, email, createdAt)
	})
	if errors.Is(err, errEmailOTPExhausted) {
		return "", ErrEmailVerificationCodeExhausted
	}
	if errors.Is(err, errEmailOTPTooManyCodes) {
		return "", ErrEmailVerificationCodeLimitExceeded
	}
	return code, err
}

// CancelEmailVerificationCode removes an email-verification OTP that was
// created but not delivered, so failed email sends do not consume throttle slots.
func (c *ChattoCore) CancelEmailVerificationCode(ctx context.Context, userID, email, code string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if userID == "" || email == "" {
		return nil
	}
	return c.cancelEmailOTP(ctx, emailVerificationOTPScope, emailVerificationOTPSubject(userID, email), code, c.emailVerificationCodeTTL())
}

// VerifyEmailCode verifies an email using a submitted code.
func (c *ChattoCore) VerifyEmailCode(ctx context.Context, userID, email, code string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	code = strings.TrimSpace(code)
	if userID == "" || email == "" || !verificationCodePattern.MatchString(code) {
		return "", ErrEmailVerificationCodeInvalid
	}

	subject := emailVerificationOTPSubject(userID, email)
	ttl := c.emailVerificationCodeTTL()
	entry, err := c.getEmailOTPCode(ctx, emailVerificationOTPScope, subject, code, ttl)
	if err != nil {
		switch {
		case errors.Is(err, errEmailOTPNotFound):
			return "", ErrTokenNotFound
		case errors.Is(err, errEmailOTPExpired):
			return "", ErrTokenExpired
		case errors.Is(err, errEmailOTPInvalid):
			return "", ErrEmailVerificationCodeInvalid
		case errors.Is(err, errEmailOTPExhausted):
			return "", ErrEmailVerificationCodeExhausted
		default:
			return "", err
		}
	}

	var codeData EmailVerificationCode
	if err := json.Unmarshal(entry.value, &codeData); err != nil {
		return "", fmt.Errorf("failed to unmarshal email verification code: %w", err)
	}

	if time.Since(codeData.CreatedAt) > ttl {
		_ = c.storage.runtimeStateKV.Delete(ctx, entry.key, jetstream.LastRevision(entry.revision))
		return "", ErrTokenExpired
	}
	if codeData.UserID != userID || codeData.Email != email {
		return "", ErrEmailVerificationCodeInvalid
	}
	if err := c.consumeEmailOTPCode(ctx, emailVerificationOTPScope, subject, entry); err != nil {
		if errors.Is(err, errEmailOTPNotFound) {
			return "", ErrTokenNotFound
		}
		return "", err
	}
	if err := c.addVerifiedEmailAs(ctx, userID, userID, email); err != nil {
		return "", err
	}
	return userID, nil
}

// requireVerifiedAccountCapacity enforces the user cap at points where an
// account gains its first verified sign-in factor.
func (c *ChattoCore) requireVerifiedAccountCapacity(ctx context.Context, userID string) error {
	if max := c.config.Accounts.MaxUsersOrDefault(); max >= 0 {
		if userID != "" && c.userModel.hasVerifiedFactor(userID) {
			return nil
		}
		count, err := c.CountUserLimitAccounts(ctx)
		if err != nil {
			return fmt.Errorf("failed to count verified accounts: %w", err)
		}
		if count >= max {
			return ErrLimitExceeded
		}
	}
	return nil
}

// addVerifiedEmail appends a durable verified-email event for the user.
// Idempotent: rewriting the same (user, email) pair just overwrites the
// existing entry with identical content.
func (c *ChattoCore) addVerifiedEmailAs(ctx context.Context, actorID, userID, email string) error {
	if err := c.requireHumanUser(ctx, userID); err != nil {
		return err
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return ErrInvalidArgument
	}
	if _, err := c.GetUser(ctx, userID); err != nil {
		return fmt.Errorf("user not found: %w", err)
	}

	event := newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_UserVerifiedEmailAdded{
		UserVerifiedEmailAdded: &evtv1.UserVerifiedEmailAddedEvent{
			UserId: userID,
		},
	}})
	encryptedEmail, err := c.encryptUserPIIString(ctx, event.GetId(), userID, evtstream.EventUserVerifiedEmailAdded, "email", email)
	if err != nil {
		return fmt.Errorf("encrypt verified email: %w", err)
	}
	event.GetUserVerifiedEmailAdded().EncryptedEmail = encryptedEmail
	sequence, err := c.appendUserEvent(ctx, userID, event, evtstream.UserSubjectFilter(), func() error {
		if _, err := c.GetUser(ctx, userID); err != nil {
			return fmt.Errorf("user not found: %w", err)
		}
		if ownerID, ok := c.userModel.emailOwnerID(email); ok {
			if ownerID == userID {
				return errVerifiedEmailNoop
			}
			return ErrEmailAlreadyVerified
		}
		if err := c.requireVerifiedAccountCapacity(ctx, userID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, errVerifiedEmailNoop) {
			// Already verified for this user. Keep going so a retry can wait
			// for an owner assignment that was still pending previously.
		} else if errors.Is(err, ErrEmailAlreadyVerified) {
			return ErrEmailAlreadyVerified
		} else {
			return fmt.Errorf("failed to store verified email: %w", err)
		}
	}

	// The durable effects lane materializes owners.emails into RBAC and retries
	// transient assignment failures. Wait through this source fact so a
	// successful verification cannot return while live authorization and
	// current notification visibility disagree about owner status.
	if c.config.Owners.IsServerOwnerEmail(email) {
		return c.waitConfiguredOwner(ctx, userID, sequence)
	}

	return nil
}

// GetVerifiedEmails returns all verified emails for a user from the user projection.
func (c *ChattoCore) GetVerifiedEmails(ctx context.Context, userID string) ([]VerifiedEmail, error) {
	return c.userModel.verifiedEmails(ctx, userID)
}

// SetPrimaryVerifiedEmail selects one verified address for account-directed
// email. The command is idempotent when the address is already primary.
func (c *ChattoCore) SetPrimaryVerifiedEmail(ctx context.Context, userID, email string) error {
	if strings.TrimSpace(userID) == "" {
		return ErrInvalidArgument
	}
	if err := c.userModel.waitForUsersCurrent(ctx, "primary verified email", evtstream.UserAggregate(userID).AllEventsFilter()); err != nil {
		return fmt.Errorf("wait for verified email state: %w", err)
	}
	if err := c.requireHumanUser(ctx, userID); err != nil {
		return err
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return ErrInvalidArgument
	}
	eventID, ok := c.userModel.users.Projection().verifiedEmailEventID(userID, email)
	if !ok {
		return fmt.Errorf("%w: verified email", ErrNotFound)
	}
	if c.userModel.users.Projection().primaryVerifiedEmailEventID(userID) == eventID {
		return nil
	}
	event := newEvent(userID, &evtv1.Event{Event: &evtv1.Event_UserPrimaryEmailChanged{
		UserPrimaryEmailChanged: &evtv1.UserPrimaryEmailChangedEvent{
			UserId:               userID,
			VerifiedEmailEventId: eventID,
		},
	}})
	_, err := c.appendUserEvent(ctx, userID, event, "", func() error {
		currentEventID, found := c.userModel.users.Projection().verifiedEmailEventID(userID, email)
		if !found || currentEventID != eventID {
			return fmt.Errorf("%w: verified email", ErrNotFound)
		}
		if c.userModel.users.Projection().primaryVerifiedEmailEventID(userID) == eventID {
			return errVerifiedEmailNoop
		}
		return nil
	})
	if errors.Is(err, errVerifiedEmailNoop) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("set primary verified email: %w", err)
	}
	return nil
}

// PrimaryVerifiedEmail returns the address selected for account-directed email.
func (c *ChattoCore) PrimaryVerifiedEmail(ctx context.Context, userID string) (VerifiedEmail, bool, error) {
	emails, err := c.GetVerifiedEmails(ctx, userID)
	if err != nil {
		return VerifiedEmail{}, false, err
	}
	for _, email := range emails {
		if email.Primary {
			return email, true, nil
		}
	}
	return VerifiedEmail{}, false, nil
}

// HasVerifiedEmail checks if a user has at least one verified email.
func (c *ChattoCore) HasVerifiedEmail(ctx context.Context, userID string) (bool, error) {
	return c.userModel.hasVerifiedEmail(userID), nil
}

// IsEmailClaimed checks if an email address is already verified by any user.
// Used to prevent registration with an email that's already in use.
func (c *ChattoCore) IsEmailClaimed(ctx context.Context, email string) (bool, error) {
	return c.userModel.emailClaimed(email), nil
}

// GetUserByVerifiedEmail looks up a user by their verified email address.
// Returns the user if found, or an error if not found.
func (c *ChattoCore) GetUserByVerifiedEmail(ctx context.Context, email string) (*readmodel.User, error) {
	user, ok, err := c.userModel.userByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	if ok {
		return user, nil
	}
	return nil, fmt.Errorf("%w: verified email", ErrNotFound)
}

// CountVerifiedAccounts returns the number of distinct users with at least one
// verified sign-in factor: a verified email or linked external identity.
func (c *ChattoCore) CountVerifiedAccounts(ctx context.Context) (int, error) {
	return len(c.userModel.verifiedAccountIDs()), nil
}

// CountUserLimitAccounts returns every account consuming the instance user
// limit: humans with a verified sign-in factor plus all active bot accounts.
// Deactivated accounts count. The exporter mirrors this rule from EVT for
// chatto_accounts{status="active"}, which Chatto Cloud bills from, but
// leaves out deactivated accounts. Change both together.
func (c *ChattoCore) CountUserLimitAccounts(ctx context.Context) (int, error) {
	ids := make(map[string]struct{})
	for _, userID := range c.userModel.verifiedAccountIDs() {
		ids[userID] = struct{}{}
	}
	for _, userID := range c.userModel.botIDs() {
		ids[userID] = struct{}{}
	}
	return len(ids), nil
}

// ListUsersWithVerifiedEmail returns all user IDs that have at least one verified email.
func (c *ChattoCore) ListUsersWithVerifiedEmail(ctx context.Context) ([]string, error) {
	return c.userModel.verifiedUserIDs(), nil
}

// applyConfigOwners materializes configured emails and DIDs as durable owner-role
// assignments for users with matching verified emails or AT Protocol identities. It is
// intentionally additive: config cannot distinguish owner roles it granted
// from owner roles assigned manually, so removed config emails are not revoked
// here.
func (c *ChattoCore) applyConfigOwners(ctx context.Context) error {
	if !c.config.Owners.Configured() {
		return nil
	}
	for _, userID := range c.userModel.verifiedAccountIDs() {
		configured, err := c.isConfiguredOwner(ctx, userID)
		if err != nil {
			return err
		}
		if configured && !c.rbacModel.hasRole(userID, RoleOwner) {
			if err := c.AssignConfiguredOwnerRole(ctx, userID); err != nil {
				return err
			}
		}
	}

	return nil
}

// AddVerifiedEmailDirect adds an email as verified without requiring token verification.
// Used for OAuth flows where the email is already verified by the provider.
func (c *ChattoCore) AddVerifiedEmailDirect(ctx context.Context, userID, email string) error {
	return c.AddVerifiedEmailDirectAs(ctx, userID, userID, email)
}

// AddVerifiedEmailDirectAs adds an email as verified with explicit actor
// attribution. Operator/admin flows should pass SystemActorID.
func (c *ChattoCore) AddVerifiedEmailDirectAs(ctx context.Context, actorID, userID, email string) error {
	return c.addVerifiedEmailAs(ctx, actorID, userID, email)
}

// waitConfiguredOwner waits for durable effects and then this replica's RBAC view.
func (c *ChattoCore) waitConfiguredOwner(ctx context.Context, userID string, sequence uint64) error {
	if c.notificationMaterializer == nil {
		return errors.New("notification materializer is not configured")
	}
	var waitErr error
	if sequence == 0 {
		// An idempotent verification may be retrying after the original
		// request timed out while durable owner assignment was pending.
		waitErr = c.notificationMaterializer.WaitCurrent(ctx)
	} else {
		waitErr = c.notificationMaterializer.WaitThrough(ctx, sequence)
	}
	if waitErr != nil {
		return fmt.Errorf("wait for configured-owner role materialization: %w", waitErr)
	}
	// The shared delivery may have run on another replica. Its ACK proves
	// the RBAC fact committed, not that this replica's RBAC projection has
	// observed that later fact yet.
	rbacPosition, err := c.EventPublisher.LastSubjectPosition(ctx, evtstream.RBACSubjectFilter())
	if err != nil {
		return fmt.Errorf("capture configured-owner RBAC boundary: %w", err)
	}
	if err := c.rbacModel.waitFor(ctx, rbacPosition); err != nil {
		return fmt.Errorf("wait for configured-owner RBAC boundary: %w", err)
	}
	if !c.rbacModel.hasRole(userID, RoleOwner) {
		return errors.New("configured-owner role was not materialized")
	}
	return nil
}
