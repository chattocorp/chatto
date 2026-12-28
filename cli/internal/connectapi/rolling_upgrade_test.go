package connectapi

import (
	"os"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"

	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
)

func releasedMessage(t *testing.T, fixture string, current proto.Message) *dynamicpb.Message {
	t.Helper()
	data, err := os.ReadFile(fixture)
	require.NoError(t, err)
	var set descriptorpb.FileDescriptorSet
	require.NoError(t, proto.Unmarshal(data, &set))
	files, err := protodesc.NewFiles(&set)
	require.NoError(t, err)
	desc, err := files.FindDescriptorByName(current.ProtoReflect().Descriptor().FullName())
	require.NoError(t, err)
	return dynamicpb.NewMessage(desc.(protoreflect.MessageDescriptor))
}

// The fixture contains the stored NotificationSignal descriptor from v0.6.0.
// Generate it from proto/ with:
//
//	buf build '../.git#tag=v0.6.0,subdir=proto' --exclude-source-info --as-file-descriptor-set \
//	  --type chatto.core.notification.v1.NotificationSignal \
//	  -o ../cli/internal/connectapi/testdata/v0.6.0-call-notifications.binpb
func TestIncomingCallSignalDuringRollingUpgrade(t *testing.T) {
	signal := &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_IncomingCall{IncomingCall: &notificationv1.IncomingCall{RoomId: "room", CallId: "call"}}}
	data, err := proto.Marshal(signal)
	require.NoError(t, err)
	old := releasedMessage(t, "testdata/v0.6.0-call-notifications.binpb", signal)
	require.NoError(t, proto.Unmarshal(data, old))
	require.Nil(t, old.WhichOneof(old.Descriptor().Oneofs().ByName("kind")))
	// This is how the old generated reader exposes the new oneof member to
	// the list handler. The old reader preserves its bytes on a round trip.
	oldView := &notificationv1.NotificationSignal{}
	oldView.ProtoReflect().SetUnknown(old.GetUnknown())
	require.Equal(t, connect.CodeUnimplemented, errorCode(requireSupportedNotificationSignals(&notificationv1.NotificationOccurrence{Signal: oldView})))
	encoded, err := proto.Marshal(old)
	require.NoError(t, err)
	upgraded := &notificationv1.NotificationSignal{}
	require.NoError(t, proto.Unmarshal(encoded, upgraded))
	require.True(t, proto.Equal(signal, upgraded))
	require.NoError(t, requireSupportedNotificationSignals(&notificationv1.NotificationOccurrence{Signal: upgraded}))
}

// Generate the released timeline descriptor from proto/ with:
//
//	buf build '../.git#tag=v0.6.1,subdir=proto' --exclude-source-info --as-file-descriptor-set \
//	  --type chatto.api.v1.RoomTimelineEvent \
//	  -o ../cli/internal/connectapi/testdata/v0.6.1-room-timeline.binpb
func TestRoomTimelineMembershipWireCompatibility(t *testing.T) {
	for _, tc := range []struct {
		field protoreflect.Name
		event *apiv1.RoomTimelineEvent
	}{
		{"user_joined_room", &apiv1.RoomTimelineEvent{
			ActorId: "member",
			Event: &apiv1.RoomTimelineEvent_UserJoinedRoom{
				UserJoinedRoom: &apiv1.RoomTimelineUserJoinedEvent{RoomId: "room", AddedByUserId: new("peer")},
			},
		}},
		{"user_left_room", &apiv1.RoomTimelineEvent{
			ActorId: "member",
			Event: &apiv1.RoomTimelineEvent_UserLeftRoom{
				UserLeftRoom: &apiv1.RoomTimelineUserLeftEvent{RoomId: "room", RemovedByUserId: new("peer")},
			},
		}},
	} {
		t.Run(string(tc.field), func(t *testing.T) {
			data, err := proto.Marshal(tc.event)
			require.NoError(t, err)
			old := releasedMessage(t, "testdata/v0.6.1-room-timeline.binpb", tc.event)
			// Discard attribution so the reverse direction uses only fields a
			// v0.6.1 server could write.
			require.NoError(t, proto.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(data, old))
			field := old.WhichOneof(old.Descriptor().Oneofs().ByName("event"))
			require.NotNil(t, field)
			require.Equal(t, tc.field, field.Name())
			payload := old.Get(field).Message()
			require.Equal(t, "room", payload.Get(payload.Descriptor().Fields().ByName("room_id")).String())
			require.Equal(t, "member", old.Get(old.Descriptor().Fields().ByName("actor_id")).String())

			data, err = proto.Marshal(old)
			require.NoError(t, err)
			var current apiv1.RoomTimelineEvent
			require.NoError(t, proto.Unmarshal(data, &current))
			require.Equal(t, "member", current.GetActorId())
			if tc.field == "user_joined_room" {
				require.Equal(t, "room", current.GetUserJoinedRoom().GetRoomId())
				require.Nil(t, current.GetUserJoinedRoom().AddedByUserId)
			} else {
				require.Equal(t, "room", current.GetUserLeftRoom().GetRoomId())
				require.Nil(t, current.GetUserLeftRoom().RemovedByUserId)
			}
		})
	}
}
