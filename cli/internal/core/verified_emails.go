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
	_, err = c.appendUserEvent(ctx, userID, event, evtstream.UserSubjectFilter(), func() error {
		if err := c.checkIdentityMutation(ctx, actorID, userID); err != nil {
			return err
		}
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
			// Already verified for this user. Keep going so a retry can assign
			// an owner role that an earlier attempt did not assign.
		} else if errors.Is(err, ErrEmailAlreadyVerified) {
			return ErrEmailAlreadyVerified
		} else {
			return fmt.Errorf("failed to store verified email: %w", err)
		}
	}

	// A successful verification includes the owner role. ensureConfiguredOwner
	// gives the recovery if this assignment fails.
	if c.config.Owners.IsServerOwnerEmail(email) {
		return c.AssignConfiguredOwnerRole(ctx, userID)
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

// ErrPrimaryEmailRemoval also protects the only verified address.
var ErrPrimaryEmailRemoval = errors.New("select another primary email before removing this address")

// RemoveVerifiedEmail releases a secondary claim. The primary remains usable
// for login and recovery. Password and linked provider identities do not change.
func (c *ChattoCore) RemoveVerifiedEmail(ctx context.Context, userID, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if userID == "" || email == "" {
		return ErrInvalidArgument
	}
	if err := c.userModel.waitForUsersCurrent(ctx, "remove verified email", evtstream.UserAggregate(userID).AllEventsFilter()); err != nil {
		return err
	}
	if err := c.requireHumanUser(ctx, userID); err != nil {
		return err
	}
	users := c.userModel.users.Projection()
	id, ok := users.verifiedEmailEventID(userID, email)
	if !ok {
		return ErrNotFound
	}
	event := newEvent(userID, &evtv1.Event{Event: &evtv1.Event_UserVerifiedEmailRemoved{
		UserVerifiedEmailRemoved: &evtv1.UserVerifiedEmailRemovedEvent{
			UserId: userID, VerifiedEmailEventId: id, EmailHash: emailHash(email), Request: auditRequestMetadata(ctx),
		},
	}})
	_, err := c.appendUserEvent(ctx, userID, event, "", func() error {
		if current, found := users.verifiedEmailEventID(userID, email); !found || current != id {
			return ErrNotFound
		}
		if primary := users.primaryVerifiedEmailEventID(userID); primary == "" || primary == id {
			return ErrPrimaryEmailRemoval
		}
		return nil
	})
	return err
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
		if err := c.ensureConfiguredOwner(ctx, userID); err != nil {
			return err
		}
	}

	return nil
}

// ensureConfiguredOwner assigns the owner role to a configured owner that does
// not have it. The account change and the role are separate facts, so an
// interrupted request can store only the first. A repeated request, the next
// sign-in, or the next boot then assigns the role.
func (c *ChattoCore) ensureConfiguredOwner(ctx context.Context, userID string) error {
	if !c.config.Owners.Configured() || c.rbacModel.hasRole(userID, RoleOwner) {
		return nil
	}
	configured, err := c.isConfiguredOwner(ctx, userID)
	if err != nil || !configured {
		return err
	}
	return c.AssignConfiguredOwnerRole(ctx, userID)
}

// RepairConfiguredOwnerAtSignIn assigns the owner role that an interrupted
// request did not assign. A failure is only logged: it must not prevent the
// sign-in, and the next sign-in tries again.
func (c *ChattoCore) RepairConfiguredOwnerAtSignIn(ctx context.Context, userID string) {
	if err := c.ensureConfiguredOwner(ctx, userID); err != nil {
		c.logger.Warn("Failed to assign the configured owner role at sign-in", "user_id", userID, "error", err)
	}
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
