package core

import (
	"errors"
	"fmt"
	"time"

	"github.com/chattocorp/chatto/cli/internal/config"
)

// Sentinel errors for common error conditions in ChattoCore.
var (
	// ErrReportedVersionChanged means the displayed version is no longer current.
	ErrReportedVersionChanged = errors.New("reported message version changed")

	// ErrMessageIdempotencyConflict means a caller reused a live send key with
	// a different room or request. The new request has not been applied.
	ErrMessageIdempotencyConflict = errors.New("message send key was reused with different arguments")
	// ErrNotFound is returned when a requested resource does not exist.
	ErrNotFound = errors.New("not found")

	// ErrNotAuthenticated is returned when an operation requires authentication
	// but no valid user context is available.
	ErrNotAuthenticated = errors.New("authentication required")

	// ErrPermissionDenied is returned when a user lacks the required permission
	// to perform an operation.
	ErrPermissionDenied = errors.New("permission denied")

	// ErrInvalidArgument is returned when a caller provides invalid request
	// input. Wrap this with an InvalidArgumentError when the caller should see a
	// specific validation message.
	ErrInvalidArgument = errors.New("invalid argument")

	// ErrPasswordAlreadySet is returned when trying to add an initial password
	// to an account that already has a password credential.
	ErrPasswordAlreadySet = errors.New("password is already set")

	// ErrCurrentPasswordRequired is returned when changing an existing password
	// without proving knowledge of the current password.
	ErrCurrentPasswordRequired = errors.New("current password is required")

	// ErrCurrentPasswordInvalid is returned when the supplied current password
	// does not match the authenticated user's password.
	ErrCurrentPasswordInvalid = errors.New("current password is invalid")

	// ErrAdminCannotSetOwnPassword is returned when a user attempts to use the
	// admin password-reset path for their own account.
	ErrAdminCannotSetOwnPassword = errors.New("cannot set your own password through admin user management")

	// ErrNotRoomMember is returned when a user attempts to access a room
	// they are not a member of.
	ErrNotRoomMember = errors.New("not a member of this room")

	// ErrCallParticipantLimit means a new admission would exceed the server quota.
	ErrCallParticipantLimit = errors.New("This server has reached its call participant limit. Try again later.")

	// ErrCallParticipationRequired is returned when an operation requires the
	// user to be a participant in the active call generation.
	ErrCallParticipationRequired = errors.New("active call participation required")

	// ErrRoleNotFound is returned when attempting to access a role that doesn't exist.
	ErrRoleNotFound = errors.New("role not found")

	// ErrImplicitRole is returned when attempting to assign or revoke an implicit role
	// (like member or verified) which cannot be explicitly managed.
	ErrImplicitRole = errors.New("implicit role cannot be explicitly assigned or revoked")

	// ErrCannotDeleteSystemRole is returned when attempting to delete a system role
	// (owner, moderator, everyone, etc.) which are protected.
	ErrCannotDeleteSystemRole = errors.New("cannot delete system role")

	// ErrInvalidRoleName is returned when a role name doesn't match the required format
	// (lowercase letters, numbers, and dashes; must start with a letter; 1-32 chars).
	ErrInvalidRoleName = errors.New("invalid role name: must be lowercase letters, numbers, and dashes, starting with a letter, 1-32 chars")

	// ErrRoleAlreadyExists is returned when attempting to create a role that already exists.
	ErrRoleAlreadyExists = errors.New("role already exists")

	// ErrInvalidPermission is returned when an unrecognized permission value is used.
	ErrInvalidPermission = errors.New("invalid permission")

	// ErrNotMessageAuthor is returned when a user attempts to edit/delete a message
	// they did not author.
	ErrNotMessageAuthor = errors.New("not the message author")

	// ErrMessageNotFound is returned when a message body doesn't exist (already deleted).
	ErrMessageNotFound = errors.New("message not found")

	// ErrMessageBodyCorrupt is returned when a persisted message body envelope is
	// malformed or cannot be authenticated. Callers may render the affected
	// message as unavailable, but should not treat dependency or request errors
	// as this sentinel.
	ErrMessageBodyCorrupt = errors.New("message body corrupt")

	// ErrMessageAttachmentNotFound is returned when a message does not contain
	// the requested attachment.
	ErrMessageAttachmentNotFound = errors.New("message attachment not found")

	// ErrAssetNotAttachable is returned when a message references an asset that
	// is unavailable, belongs to another uploader, or is already attached to a
	// message.
	ErrAssetNotAttachable = errors.New("asset is not available to attach")

	// ErrMessageLinkPreviewNotFound is returned when a message does not contain
	// the requested link preview.
	ErrMessageLinkPreviewNotFound = errors.New("message link preview not found")

	// ErrEditWindowExpired is returned when attempting to edit a message
	// after the edit window has closed.
	ErrEditWindowExpired = errors.New("edit window has expired")

	// ErrMessageTooLong is returned when a message body exceeds the maximum length.
	ErrMessageTooLong = errors.New("message body exceeds maximum length")

	// ErrInvalidCredentials is returned when a password login fails because
	// of the submitted login name, email address, or password. Other errors
	// of a password check are storage or availability failures.
	ErrInvalidCredentials = errors.New("invalid credentials")

	// ErrRateLimited is returned when a rate limit denies a request. A
	// *RateLimitedError carries the retry time.
	ErrRateLimited = errors.New("rate limited")

	// ErrSlowModeActive is returned when a user attempts to post before the
	// room's per-user posting interval has elapsed.
	ErrSlowModeActive = errors.New("slow mode is active")

	// ErrRoomThreadingPolicy is returned when thread creation or message
	// placement conflicts with the channel's current threading mode.
	ErrRoomThreadingPolicy = errors.New("message conflicts with the room threading policy")

	// ErrDisplayNameTooLong is returned when a display name exceeds the maximum length.
	ErrDisplayNameTooLong = errors.New("display name exceeds maximum length")

	// ErrDisplayNameInvalidCharacter is returned when a display name contains
	// controls, line breaks, unsupported format characters, or no visible content.
	ErrDisplayNameInvalidCharacter = errors.New("display name contains invalid characters")

	// ErrDescriptionTooLong is returned when a description exceeds the maximum length.
	ErrDescriptionTooLong = errors.New("description exceeds maximum length")

	// ErrCannotLeaveDMConversation is returned when a user tries to leave a DM room.
	// DM conversations are permanent and cannot be left.
	ErrCannotLeaveDMConversation = errors.New("cannot leave DM conversations")

	// ErrCannotLeaveUniversalRoom is returned when a user tries to leave a
	// universal channel room. Universal rooms grant effective membership through
	// server policy; users can mute them instead.
	ErrCannotLeaveUniversalRoom = errors.New("cannot leave universal rooms")

	// ErrCannotRemoveDMRoomMember is returned when a moderator tries to remove
	// someone from a DM room. DM membership is the privacy boundary and
	// cannot be moderated like a channel room.
	ErrCannotRemoveDMRoomMember = errors.New("cannot remove users from DM conversations")

	// ErrLoginTooShort is returned when a login is shorter than MinLoginLength.
	ErrLoginTooShort = errors.New("username must be at least 2 characters")

	// ErrLoginTooLong is returned when a login exceeds the configured maximum.
	ErrLoginTooLong = errors.New("username is too long")

	// ErrLoginInvalidCharacter is returned when a login contains characters
	// outside the allowed set (letters, digits, periods, underscores, hyphens).
	ErrLoginInvalidCharacter = errors.New("username can only contain letters, numbers, periods, underscores, and hyphens")

	// ErrLoginInvalidFormat reports a misplaced period, underscore, or hyphen.
	ErrLoginInvalidFormat = errors.New("username must start and end with a letter or number, with single periods, underscores, or hyphens in between")

	// ErrHumanAccountRequired is returned when a human-only operation targets a bot.
	ErrHumanAccountRequired = errors.New("operation requires a human account")
	// ErrPrivilegedModeUnavailable means the current user has no
	// protected role to activate.
	ErrPrivilegedModeUnavailable = errors.New("privileged mode is not available")

	// ErrBotOwnerPermissionCeiling is returned when a requested bot grant would
	// exceed its owner's current effective permission.
	ErrBotOwnerPermissionCeiling = errors.New("bot permission exceeds its owner's current permission")

	// ErrLoginChangeCooldown is returned when a user tries to change their login
	// before the cooldown period has elapsed.
	ErrLoginChangeCooldown = errors.New("you can only change your username once every 30 days")

	// ErrInvalidEvent is returned when an event publish helper receives an invalid
	// event payload (e.g. nil pointer or missing protobuf oneof payload).
	ErrInvalidEvent = errors.New("invalid event")

	// ErrLimitExceeded is returned when an operation would exceed an instance-wide
	// resource limit configured via [limits] (e.g. max_users).
	ErrLimitExceeded = errors.New("instance limit reached")

	// ErrReactionLimitExceeded is returned when a user already has the maximum
	// number of distinct emoji reactions on one canonical message.
	ErrReactionLimitExceeded = errors.New("reaction limit reached")

	// ErrServerNotBootstrapped is returned by API-layer helpers that need
	// server state before the server bootstrap has run.
	ErrServerNotBootstrapped = errors.New("instance not bootstrapped")

	// ErrUploadRouteMismatch is returned when a client sends chunks to a direct
	// upload or requests part URLs for a chunked upload.
	ErrUploadRouteMismatch = errors.New("upload uses a different route")

	// ErrRoomArchived is returned when an operation is rejected because the
	// room is archived. Archived rooms are read-only: no posting, editing,
	// reactions, or joining.
	ErrRoomArchived = errors.New("room is archived")

	// ErrPasswordTooShort is returned when a password is shorter than MinPasswordLength.
	ErrPasswordTooShort = fmt.Errorf("password must be at least %d bytes long", MinPasswordLength)

	// ErrPasswordTooLong is returned when a password exceeds MaxPasswordLength.
	ErrPasswordTooLong = fmt.Errorf("password cannot exceed %d bytes", MaxPasswordLength)
)

// SlowModeActiveError reports the authoritative time at which a rejected
// message post may be retried.
type SlowModeActiveError struct {
	NextPostAt time.Time
}

func (e *SlowModeActiveError) Error() string {
	return fmt.Sprintf("slow mode is active until %s", e.NextPostAt.UTC().Format(time.RFC3339Nano))
}

func (e *SlowModeActiveError) Unwrap() error { return ErrSlowModeActive }

// RateLimitedError reports a denial by a rate limit (ADR-131) and the time
// after which a retry can succeed. It matches ErrRateLimited.
type RateLimitedError struct {
	RetryAfter time.Duration
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("rate limited, retry after %s", e.RetryAfter)
}

func (e *RateLimitedError) Unwrap() error { return ErrRateLimited }

// InvalidArgumentError carries a caller-safe validation message while still
// matching ErrInvalidArgument through errors.Is.
type InvalidArgumentError struct {
	Message string
}

func (e *InvalidArgumentError) Error() string {
	return e.Message
}

func (e *InvalidArgumentError) Is(target error) bool {
	return target == ErrInvalidArgument
}

func invalidArgument(message string) error {
	return &InvalidArgumentError{Message: message}
}

// Input validation limits.
// Note: These limits are enforced using len() which counts bytes, not Unicode characters.
// This is intentional for consistent storage cost control - a 10KB message costs the same
// regardless of whether it contains ASCII or multi-byte UTF-8 characters.
const (
	// MessageEditWindow is the duration after posting during which an author can
	// edit their own message without message.manage. Effective message.manage
	// permits edits at any time.
	MessageEditWindow = 3 * time.Hour

	// MaxMessageBodyLength is the maximum length of a message body in bytes.
	MaxMessageBodyLength = 10000

	// MaxReactionsPerUserPerMessage is the maximum number of distinct emoji
	// reactions one user may add to one canonical message.
	MaxReactionsPerUserPerMessage = 20

	// MaxDisplayNameLength is the maximum length of a user's display name in characters.
	MaxDisplayNameLength = 32

	// MaxDescriptionLength is the maximum length of room descriptions in bytes.
	MaxDescriptionLength = 2000

	// MaxLoginLength is the maximum length of a user login in characters.
	MaxLoginLength = config.LoginLengthCeiling

	// MinLoginLength is the minimum length of a user login in characters.
	MinLoginLength = 2

	// LoginChangeCooldown is the minimum duration between login changes.
	LoginChangeCooldown = 30 * 24 * time.Hour

	// MinPasswordLength is the minimum length of a password in bytes.
	MinPasswordLength = 8

	// MaxPasswordLength is the maximum length of a password in bytes.
	// Go bcrypt rejects passwords longer than 72 bytes. Never truncate passwords.
	MaxPasswordLength = 72

	// MaxServerNameLength is the maximum length of a runtime-editable server name in bytes.
	MaxServerNameLength = 80

	// MaxServerDescriptionLength is the maximum length of a server description in bytes.
	MaxServerDescriptionLength = 500

	// MaxServerMOTDLength is the maximum length of a server message of the day in bytes.
	MaxServerMOTDLength = 1000

	// MaxServerWelcomeMessageLength is the maximum length of a server welcome message in bytes.
	MaxServerWelcomeMessageLength = 10000

	// MaxServerBlockedUsernamesLength is the maximum length of the blocked-username list in bytes.
	MaxServerBlockedUsernamesLength = 10000

	// MaxRoleDisplayNameLength is the maximum length of a role display name in bytes.
	MaxRoleDisplayNameLength = 80

	// MaxRoleDescriptionLength is the maximum length of a role description in bytes.
	MaxRoleDescriptionLength = 500

	// MaxRoomGroupNameLength is the maximum length of a room group display name in bytes.
	MaxRoomGroupNameLength = 80

	// MaxRoomGroupDescriptionLength is the maximum length of a room group description in bytes.
	MaxRoomGroupDescriptionLength = 500

	// MaxSidebarLinkLabelLength is the maximum length of a sidebar link label in bytes.
	MaxSidebarLinkLabelLength = 80

	// MaxSidebarLinkURLLength is the maximum length of a sidebar link URL in bytes.
	MaxSidebarLinkURLLength = 2048

	// MaxPushEndpointLength is the maximum length of a Push API endpoint URL in bytes.
	MaxPushEndpointLength = 4096
	// MaxPushClientHostLength bounds the URL host stored with a browser subscription.
	MaxPushClientHostLength = 255

	// MaxPushKeyLength is the maximum length of a Push API p256dh public key in bytes.
	MaxPushKeyLength = 256

	// MaxPushAuthLength is the maximum length of a Push API auth secret in bytes.
	MaxPushAuthLength = 128
	// MaxPushCleanupTokenLength bounds the random capability attached to one save.
	MaxPushCleanupTokenLength = 128
	// MinPushCleanupTokenLength preserves at least 128 bits for hexadecimal tokens.
	MinPushCleanupTokenLength = 32

	// MaxPushUserAgentLength is the maximum length of a stored push user-agent string in bytes.
	MaxPushUserAgentLength = 512

	// MaxLinkPreviewURLLength is the maximum length of a client-provided link preview URL in bytes.
	MaxLinkPreviewURLLength = 2048

	// MaxLinkPreviewTitleLength is the maximum length of a client-provided link preview title in bytes.
	MaxLinkPreviewTitleLength = 300

	// MaxLinkPreviewDescriptionLength is the maximum length of a client-provided link preview description in bytes.
	MaxLinkPreviewDescriptionLength = 1000

	// MaxLinkPreviewSiteNameLength is the maximum length of a client-provided link preview site name in bytes.
	MaxLinkPreviewSiteNameLength = 200

	// MaxLinkPreviewEmbedTypeLength is the maximum length of a client-provided link preview embed type in bytes.
	MaxLinkPreviewEmbedTypeLength = 64

	// MaxLinkPreviewEmbedIDLength is the maximum length of a client-provided link preview embed ID in bytes.
	MaxLinkPreviewEmbedIDLength = 256

	// MaxLinkPreviewImageAssetIDLength is the maximum length of a client-provided link preview image asset ID in bytes.
	MaxLinkPreviewImageAssetIDLength = 15

	// MaxMessageAttachmentAssetIDs is the maximum number of attachment asset IDs accepted for one message.
	MaxMessageAttachmentAssetIDs = 10

	// MaxMessageAttachmentAssetIDLength is the maximum length of a message attachment asset ID in bytes.
	MaxMessageAttachmentAssetIDLength = 15

	// MaxAttachmentDescriptionLength is the maximum number of Unicode
	// characters in one attachment description.
	MaxAttachmentDescriptionLength = 1000
)
