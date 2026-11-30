package core

import (
	"github.com/chattocorp/chatto/cli/internal/dekstore"
	"github.com/chattocorp/chatto/cli/internal/kms"
)

// Test constructors for projections. Production wiring uses the unexported
// constructors with the process's shared event ID table and DEK resolver.

// NewMentionablesProjection creates the global mentionable-handle read model.
// It keeps encrypted DEK event references for replay, while raw key bytes are
// resolved through the shared unwrapped-DEK resolver.
func NewMentionablesProjection(keyWrapper kms.KeyWrapper, dekStore dekstore.Reader) *MentionablesProjection {
	return newMentionablesProjectionWithDEKResolver(newUnwrappedDEKResolver(keyWrapper, dekStore))
}

// NewNotificationDecisionProjection returns an empty projection with a private
// event ID table.
func NewNotificationDecisionProjection() *NotificationDecisionProjection {
	return newNotificationDecisionProjection(nil)
}

// NewReactionProjection returns an empty projection with a private message ID
// table.
func NewReactionProjection() *ReactionProjection {
	return newReactionProjection(nil)
}

// NewRoomTimelineProjection returns an empty projection with a private event
// ID table.
func NewRoomTimelineProjection() *RoomTimelineProjection {
	return newRoomTimelineProjection(nil)
}

// NewThreadProjection returns an empty projection with a private event ID
// table.
func NewThreadProjection() *ThreadProjection {
	return newThreadProjection(nil)
}

// NewUserProjection creates the user/account read model. It owns user-facing
// projected state, while unwrapped DEK bytes are delegated to a resolver so
// user PII and message-body reads share one cache and shred path.
func NewUserProjection(keyWrapper kms.KeyWrapper, dekStore dekstore.Reader) *UserProjection {
	return newUserProjectionWithDEKResolver(newUnwrappedDEKResolver(keyWrapper, dekStore))
}
