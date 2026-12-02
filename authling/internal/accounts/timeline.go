package accounts

import (
	"context"
	"slices"
	"time"

	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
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
)

// TimelineEntry is one durable fact in an account's history. It contains only
// the event time, its kind, and the acting administrator: the timeline never
// decrypts personal data.
type TimelineEntry struct {
	At   time.Time
	Kind TimelineKind
	// ActorAccountID is the administrator who acted, or empty when the
	// account's owner or Authling itself acted.
	ActorAccountID string
}

// Timeline returns at most limit entries of the account's history, newest
// first, and reports whether older entries were left out. It does not check
// the caller's administrator access. It returns ErrInvalidCredentials for an
// unknown or deleted account.
func (s *Service) Timeline(ctx context.Context, accountID string, limit int) ([]TimelineEntry, bool, error) {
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
	for _, event := range history {
		if entry, ok := timelineEntry(event); ok {
			entries = append(entries, entry)
		}
	}
	slices.Reverse(entries)
	if len(entries) > limit {
		return entries[:limit], true, nil
	}
	return entries, false, nil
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
	default:
		return TimelineEntry{}, false
	}
	return entry, true
}
