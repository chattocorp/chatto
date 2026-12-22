package core

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

type notificationTestSignalKind string

const (
	notificationTestSignalDirectMessage  notificationTestSignalKind = "direct_message_received"
	notificationTestSignalDirectMention  notificationTestSignalKind = "direct_mention_received"
	notificationTestSignalReply          notificationTestSignalKind = "reply_received"
	notificationTestSignalRoleMention    notificationTestSignalKind = "role_mention_received"
	notificationTestSignalHere           notificationTestSignalKind = "here_mention_received"
	notificationTestSignalAll            notificationTestSignalKind = "all_mention_received"
	notificationTestSignalFollowedThread notificationTestSignalKind = "followed_thread_activity"
	notificationTestSignalFollowedRoom   notificationTestSignalKind = "followed_room_activity"
	notificationTestSignalReaction       notificationTestSignalKind = "reaction_received"
	notificationTestSignalRoomMessage    notificationTestSignalKind = "room_message_received"
)

func testNotificationOccurrences(t *testing.T, chattoCore *ChattoCore, userID string) []*notificationv1.NotificationOccurrence {
	t.Helper()
	waitForNotificationMaterializer(t, chattoCore)
	items, err := chattoCore.NotificationOccurrences().List(testContext(t), userID)
	if err != nil {
		t.Fatalf("List notification occurrences: %v", err)
	}
	return items
}

// visibleTestNotificationOccurrences returns what the user can see now, outside
// privileged mode.
func visibleTestNotificationOccurrences(t *testing.T, chattoCore *ChattoCore, userID string) []*notificationv1.NotificationOccurrence {
	t.Helper()
	ctx := withPrivilegedModeEvaluation(testContext(t), userID, false)
	visible, err := chattoCore.NotificationOccurrences().VisibleOccurrences(ctx, userID, testNotificationOccurrences(t, chattoCore, userID))
	require.NoError(t, err)
	return visible
}

// WaitCurrent waits until the worker has handled all facts stored before the
// call, and until this replica has applied the resulting notifications.
func (m *NotificationMaterializer) WaitCurrent(ctx context.Context) error {
	if err := testutil.WaitForNotificationWorker(ctx, m.core.nc); err != nil {
		return err
	}
	return m.core.notificationOccurrences.WaitCurrent(ctx)
}

func waitForNotificationMaterializer(t *testing.T, chattoCore *ChattoCore) {
	t.Helper()
	if err := chattoCore.notificationMaterializer.WaitCurrent(testContext(t)); err != nil {
		t.Fatalf("wait for notification materializer: %v", err)
	}
}

func testOccurrenceHasKind(occurrence *notificationv1.NotificationOccurrence, kind notificationTestSignalKind) bool {
	return notificationSignalIdentity(occurrence.GetSignal()) == string(kind)
}

func testOccurrencesHaveKinds(occurrences []*notificationv1.NotificationOccurrence, kinds ...notificationTestSignalKind) bool {
	seen := make(map[notificationTestSignalKind]int)
	for _, occurrence := range occurrences {
		seen[notificationTestSignalKind(notificationSignalIdentity(occurrence.GetSignal()))]++
	}
	for _, kind := range kinds {
		if seen[kind] == 0 {
			return false
		}
		seen[kind]--
	}
	return true
}

func testNotificationSignal(kind notificationTestSignalKind, roomID, eventID string) *notificationv1.NotificationSignal {
	message := newNotificationMessageReference(roomID, eventID)
	switch kind {
	case notificationTestSignalDirectMessage:
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_DirectMessageReceived{DirectMessageReceived: &notificationv1.DirectMessageReceived{Message: message}}}
	case notificationTestSignalDirectMention:
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_DirectMentionReceived{DirectMentionReceived: &notificationv1.DirectMentionReceived{Message: message}}}
	case notificationTestSignalReply:
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_ReplyReceived{ReplyReceived: &notificationv1.ReplyReceived{Message: message}}}
	case notificationTestSignalRoleMention:
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_RoleMentionReceived{RoleMentionReceived: &notificationv1.RoleMentionReceived{Message: message}}}
	case notificationTestSignalHere:
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_HereMentionReceived{HereMentionReceived: &notificationv1.HereMentionReceived{Message: message}}}
	case notificationTestSignalAll:
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_AllMentionReceived{AllMentionReceived: &notificationv1.AllMentionReceived{Message: message}}}
	case notificationTestSignalFollowedThread:
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_FollowedThreadActivity{FollowedThreadActivity: &notificationv1.FollowedThreadActivity{Message: message}}}
	case notificationTestSignalFollowedRoom:
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_FollowedRoomActivity{FollowedRoomActivity: &notificationv1.FollowedRoomActivity{Message: message}}}
	case notificationTestSignalReaction:
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_ReactionReceived{ReactionReceived: &notificationv1.ReactionReceived{Message: message}}}
	case notificationTestSignalRoomMessage:
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_RoomMessageReceived{RoomMessageReceived: &notificationv1.RoomMessageReceived{Message: message}}}
	default:
		return nil
	}
}

func testNotificationPolicyPatch(kind notificationTestSignalKind, mode evtv1.NotificationDeliveryMode) (*evtv1.NotificationDeliveryModes, *fieldmaskpb.FieldMask) {
	modes := &evtv1.NotificationDeliveryModes{}
	var path string
	var target **evtv1.NotificationDeliveryMode
	switch kind {
	case notificationTestSignalDirectMessage:
		path, target = "direct_messages", &modes.DirectMessages
	case notificationTestSignalDirectMention:
		path, target = "direct_mentions", &modes.DirectMentions
	case notificationTestSignalReply:
		path, target = "replies", &modes.Replies
	case notificationTestSignalRoleMention:
		path, target = "role_mentions", &modes.RoleMentions
	case notificationTestSignalHere:
		path, target = "here_mentions", &modes.HereMentions
	case notificationTestSignalAll:
		path, target = "all_mentions", &modes.AllMentions
	case notificationTestSignalFollowedThread:
		path, target = "followed_threads", &modes.FollowedThreads
	case notificationTestSignalFollowedRoom:
		path, target = "followed_rooms", &modes.FollowedRooms
	case notificationTestSignalReaction:
		path, target = "reactions", &modes.Reactions
	case notificationTestSignalRoomMessage:
		path, target = "room_messages", &modes.RoomMessages
	default:
		return modes, &fieldmaskpb.FieldMask{Paths: []string{string(kind)}}
	}
	if mode != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED {
		*target = mode.Enum()
	}
	return modes, &fieldmaskpb.FieldMask{Paths: []string{path}}
}

func (s *NotificationPolicyModel) SetServerNotificationMode(ctx context.Context, actorID string, kind notificationTestSignalKind, mode evtv1.NotificationDeliveryMode) (*NotificationPolicy, error) {
	patch, mask := testNotificationPolicyPatch(kind, mode)
	return s.UpdateNotificationPolicy(ctx, actorID, "", patch, mask)
}

func (s *NotificationPolicyModel) SetRoomNotificationMode(ctx context.Context, actorID, roomID string, kind notificationTestSignalKind, mode evtv1.NotificationDeliveryMode) (*NotificationPolicy, error) {
	patch, mask := testNotificationPolicyPatch(kind, mode)
	return s.UpdateNotificationPolicy(ctx, actorID, roomID, patch, mask)
}

func testUnsupportedNotificationSignal() *notificationv1.NotificationSignal {
	signal := &notificationv1.NotificationSignal{}
	signal.ProtoReflect().SetUnknown([]byte{0x80, 0x06, 0x01})
	return signal
}

func testDeleteAllNotificationOccurrences(t *testing.T, chattoCore *ChattoCore, userID string) {
	t.Helper()
	for _, occurrence := range testNotificationOccurrences(t, chattoCore, userID) {
		if _, err := chattoCore.NotificationOccurrences().Delete(testContext(t), userID, occurrence.GetId()); err != nil {
			t.Fatalf("delete notification occurrence: %v", err)
		}
	}
}
