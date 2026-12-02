package accounts

import (
	"context"
	"fmt"
	"slices"
	"time"

	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"github.com/chattocorp/chatto/pkg/datacrypto"
)

// TimelineKind names one kind of entry in an account's timeline.
type TimelineKind string

const (
	TimelineAccountCreated         TimelineKind = "account-created"
	TimelineProfileUpdated         TimelineKind = "profile-updated"
	TimelinePictureSet             TimelineKind = "picture-set"
	TimelinePictureRemoved         TimelineKind = "picture-removed"
	TimelineEmailChangeRequested   TimelineKind = "email-change-requested"
	TimelineEmailChanged           TimelineKind = "email-changed"
	TimelinePasswordResetRequested TimelineKind = "password-reset-requested"
	TimelinePasswordReset          TimelineKind = "password-reset"
	TimelinePasswordChanged        TimelineKind = "password-changed"
	TimelineAppAuthorized          TimelineKind = "app-authorized"
	TimelineAppRevoked             TimelineKind = "app-revoked"
	TimelineAdministratorGranted   TimelineKind = "administrator-granted"
	TimelineAdministratorRemoved   TimelineKind = "administrator-removed"
	TimelineDeletionRequested      TimelineKind = "deletion-requested"
	TimelineSignedIn               TimelineKind = "signed-in"
	TimelineSignedInAfterReset     TimelineKind = "signed-in-after-reset"
	TimelineSignedOut              TimelineKind = "signed-out"
)

// TimelineEntry is one durable fact in an account's history.
type TimelineEntry struct {
	At   time.Time
	Kind TimelineKind
	// ActorAccountID is the administrator who acted, or empty when the
	// account's owner or Authling itself acted.
	ActorAccountID string
	// Detail is decrypted personal data that the entry is about: the email
	// address for account creation and email changes, and the app name for
	// app authorizations and revocations. It is empty for other entries. It
	// must not be logged.
	Detail string
}

// AppNamer decrypts the app name of one app authorization event. The
// authorizations service owns that encryption.
type AppNamer func(ctx context.Context, eventID string, grant *corev1.OIDCGrantAuthorizedEvent) (string, error)

// Timeline returns at most limit entries of the account's history, newest
// first, and reports whether older entries were left out. It decrypts email
// addresses, and app names through appName; a nil appName leaves app names
// empty. It does not check the caller's administrator access. It returns
// ErrInvalidCredentials for an unknown or deleted account.
func (s *Service) Timeline(ctx context.Context, accountID string, limit int, appName AppNamer) ([]TimelineEntry, bool, error) {
	if _, ok := s.Get(accountID); !ok {
		return nil, false, ErrInvalidCredentials
	}
	if err := s.RequireActive(ctx, accountID); err != nil {
		return nil, false, err
	}
	history, err := s.publisher.AccountEvents(ctx, accountID)
	if err != nil {
		return nil, false, err
	}
	entries := make([]TimelineEntry, 0, len(history))
	// A revocation names its grant; the grant's authorization event, earlier
	// in the same history, holds the app name.
	appNames := map[string]string{}
	for _, event := range history {
		entry, ok := timelineEntry(event)
		if !ok {
			continue
		}
		detail, err := s.timelineDetail(ctx, event, appName, appNames)
		if err != nil {
			return nil, false, err
		}
		entry.Detail = detail
		entries = append(entries, entry)
	}
	slices.Reverse(entries)
	if len(entries) > limit {
		return entries[:limit], true, nil
	}
	return entries, false, nil
}

// timelineDetail decrypts the personal data that one entry is about.
func (s *Service) timelineDetail(ctx context.Context, event *corev1.Event, appName AppNamer, appNames map[string]string) (string, error) {
	switch payload := event.GetEvent().(type) {
	case *corev1.Event_AccountCreated:
		created := payload.AccountCreated
		if len(created.GetEmailCiphertext()) == 0 {
			return "", nil
		}
		return s.openEventEmail(ctx, created.GetUserKeyRef(), created.GetCredentialKeyRef(), created.GetEmailCiphertext(), created.GetEmailNonce(),
			credentialAAD(event.GetId(), created.GetAccountId(), created.GetUserKeyRef(), created.GetCredentialKeyRef(), "email"))
	case *corev1.Event_EmailChanged:
		changed := payload.EmailChanged
		return s.openEventEmail(ctx, changed.GetUserKeyRef(), changed.GetCredentialKeyRef(), changed.GetEmailCiphertext(), changed.GetEmailNonce(),
			emailChangedAAD(event.GetId(), changed.GetAccountId(), changed.GetUserKeyRef(), changed.GetCredentialKeyRef(), changed.GetEmailChangeRequestEventId(), changed.GetPriorCredentialEventId()))
	case *corev1.Event_OidcGrantAuthorized:
		if appName == nil {
			return "", nil
		}
		name, err := appName(ctx, event.GetId(), payload.OidcGrantAuthorized)
		if err != nil {
			return "", err
		}
		appNames[payload.OidcGrantAuthorized.GetGrantId()] = name
		return name, nil
	case *corev1.Event_OidcGrantRevoked:
		return appNames[payload.OidcGrantRevoked.GetGrantId()], nil
	}
	return "", nil
}

// openEventEmail decrypts an email address stored in one account event.
func (s *Service) openEventEmail(ctx context.Context, userRef, dataRef string, ciphertext, nonce, aad []byte) (string, error) {
	dataKey, err := s.vault.ResolveDataKey(ctx, dataRef, userRef)
	if err != nil {
		return "", fmt.Errorf("resolve email key: %w", err)
	}
	defer clear(dataKey)
	plaintext, err := datacrypto.Open(dataKey, ciphertext, nonce, aad)
	if err != nil {
		return "", fmt.Errorf("decrypt event email: %w", err)
	}
	return string(plaintext), nil
}

// timelineEntry maps one account event to its timeline entry. Events that are
// not meaningful to an administrator, such as the completed key purge, have
// no entry.
func timelineEntry(event *corev1.Event) (TimelineEntry, bool) {
	entry := TimelineEntry{At: event.GetCreatedAt().AsTime()}
	switch payload := event.GetEvent().(type) {
	case *corev1.Event_AccountCreated:
		entry.Kind = TimelineAccountCreated
	case *corev1.Event_ProfileUpdated:
		entry.Kind = TimelineProfileUpdated
	case *corev1.Event_ProfilePictureSet:
		entry.Kind = TimelinePictureSet
	case *corev1.Event_ProfilePictureRemoved:
		entry.Kind = TimelinePictureRemoved
		entry.ActorAccountID = payload.ProfilePictureRemoved.GetAdministratorAccountId()
	case *corev1.Event_EmailChangeRequested:
		entry.Kind = TimelineEmailChangeRequested
	case *corev1.Event_EmailChanged:
		entry.Kind = TimelineEmailChanged
	case *corev1.Event_PasswordResetRequested:
		entry.Kind = TimelinePasswordResetRequested
	case *corev1.Event_PasswordChanged:
		entry.Kind = TimelinePasswordChanged
		if payload.PasswordChanged.GetKind() == corev1.PasswordChangeKind_PASSWORD_CHANGE_KIND_RECOVERY {
			entry.Kind = TimelinePasswordReset
		}
	case *corev1.Event_OidcGrantAuthorized:
		entry.Kind = TimelineAppAuthorized
	case *corev1.Event_OidcGrantRevoked:
		entry.Kind = TimelineAppRevoked
	case *corev1.Event_AdministratorChanged:
		entry.Kind = TimelineAdministratorRemoved
		if payload.AdministratorChanged.GetIsAdministrator() {
			entry.Kind = TimelineAdministratorGranted
		}
	case *corev1.Event_AccountErasureRequested:
		entry.Kind = TimelineDeletionRequested
	case *corev1.Event_SignedIn:
		entry.Kind = TimelineSignedIn
		if payload.SignedIn.GetMethod() == corev1.SignInMethod_SIGN_IN_METHOD_PASSWORD_RESET {
			entry.Kind = TimelineSignedInAfterReset
		}
	case *corev1.Event_SignedOut:
		entry.Kind = TimelineSignedOut
	default:
		return TimelineEntry{}, false
	}
	return entry, true
}
