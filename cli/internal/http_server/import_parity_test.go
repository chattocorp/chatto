package http_server

import (
	"github.com/chattocorp/chatto/cli/internal/core"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/config"
	admin "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	op "github.com/chattocorp/chatto/cli/internal/pb/chatto/operator/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/operator/v1/operatorv1connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Both transports must produce the same core inputs, including nil asset
// slices and UTC source times. Compare committed IDs and replay every write.
func TestAdminParityImportReceipts(t *testing.T) {
	for _, first := range []string{"socket", "public"} {
		t.Run(first, func(t *testing.T) {
			ctx := t.Context()
			s, ts := setupConnectTestServer(t, config.AuthConfig{})
			owner, err := s.core.CreateUser(ctx, core.SystemActorID, "importowner", "Importer", "password")
			require.NoError(t, err)
			require.NoError(t, s.core.AssignServerRole(ctx, core.SystemActorID, owner.Id, core.RoleOwner))
			secret, err := s.core.CreateAuthTokenWithSource(ctx, owner.Id, "password_login")
			require.NoError(t, err)
			_, err = s.core.SetBearerPrivilegedMode(ctx, secret, core.ActivateSelectedPrivilegedRoles, core.RoleOwner)
			require.NoError(t, err)
			ot := newOperatorAPITestServer(t, s)
			legacy := ot.URL + connectAPIPrefix
			users := operatorv1connect.NewOperatorUserServiceClient(ot.Client(), legacy)
			rooms := operatorv1connect.NewOperatorRoomServiceClient(ot.Client(), legacy)
			posts := operatorv1connect.NewOperatorMessageServiceClient(ot.Client(), legacy)
			imports := adminv1connect.NewAdminImportServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
			userKey, roomKey, avatarKey := uuid.NewString(), uuid.NewString(), uuid.NewString()
			eventKey, postKey, batchKey, editKey, reactionKey := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			image := createAssetTestPNG(t, 20, 20)
			at := timestamppb.New(time.Date(2020, 3, 14, 12, 0, 0, 0, time.UTC))
			edited := timestamppb.New(at.AsTime().Add(time.Minute))
			localKey, embeddedKey := uuid.NewString(), uuid.NewString()
			var expected []string
			var before uint64
			for attempt := range 2 {
				public := (first == "public") == (attempt == 0)
				var ids []string
				var added bool
				if public {
					u, err := imports.ImportUser(ctx, importRequest(secret, &admin.ImportUserRequest{OperationKey: userKey, Login: "imported"}))
					require.NoError(t, err)
					uid := u.Msg.Member.User.Id
					_, err = imports.ImportUserAvatar(ctx, importRequest(secret, &admin.ImportUserAvatarRequest{UserId: uid, OperationKey: avatarKey, Image: image}))
					require.NoError(t, err)
					r, err := imports.ImportRoom(ctx, importRequest(secret, &admin.ImportRoomRequest{OperationKey: roomKey, Name: "imported"}))
					require.NoError(t, err)
					rid := r.Msg.Room.Id
					j, err := imports.ImportRoomEvent(ctx, importRequest(secret, &admin.ImportRoomEventRequest{RoomId: rid, OperationKey: eventKey, Change: &admin.ImportRoomEventRequest_JoinedUserId{JoinedUserId: uid}}))
					require.NoError(t, err)
					p, err := imports.ImportMessage(ctx, importRequest(secret, &admin.ImportMessageRequest{RoomId: rid, Retry: &admin.ImportMessageRequest_OperationKey{OperationKey: postKey}, Message: &admin.HistoricalMessage{AuthorId: uid, CreatedAt: at, SourceActorId: uid, State: &admin.HistoricalMessage_Content{Content: &admin.HistoricalMessageContent{Body: "original", EditedAt: edited, Preview: &admin.HistoricalLinkPreview{Url: "https://example.org", Title: "Archive"}}}}}))
					require.NoError(t, err)
					pid := p.Msg.MessageId
					b, err := imports.ImportMessages(ctx, importRequest(secret, &admin.ImportMessagesRequest{RoomId: rid, Operations: []*admin.HistoricalMessageOperation{{OperationKey: batchKey, Message: &admin.HistoricalMessage{AuthorId: uid, CreatedAt: at, State: &admin.HistoricalMessage_Content{Content: &admin.HistoricalMessageContent{Body: "reply"}}}, Reply: &admin.HistoricalMessageOperation_InReplyTo{InReplyTo: pid}},
						{OperationKey: localKey, Message: &admin.HistoricalMessage{AuthorId: uid, CreatedAt: edited, State: &admin.HistoricalMessage_Content{Content: &admin.HistoricalMessageContent{Body: "thread reply"}}},
							Thread:    &admin.HistoricalMessageOperation_ThreadRootOperationKey{ThreadRootOperationKey: batchKey},
							Reactions: []*admin.HistoricalMessageReaction{{OperationKey: embeddedKey, OccurredAt: edited, ActorId: uid, Change: &admin.HistoricalReactionChange{UserId: uid, Emoji: "heart", Present: true}}}},
					}}))
					require.NoError(t, err)
					_, err = imports.ImportMessageChange(ctx, importRequest(secret, &admin.ImportMessageChangeRequest{OperationKey: editKey, RoomId: rid, MessageId: pid, Change: &admin.ImportMessageChangeRequest_Edit{Edit: &admin.HistoricalMessageEdit{Body: "edited"}}}))
					require.NoError(t, err)
					react, err := imports.ImportReaction(ctx, importRequest(secret, &admin.ImportReactionRequest{RoomId: rid, MessageEventId: pid, UserId: uid, Emoji: "thumbsup"}))
					require.NoError(t, err)
					added = react.Msg.Added
					_, err = imports.ImportReactionChanges(ctx, importRequest(secret, &admin.ImportReactionChangesRequest{RoomId: rid, Operations: []*admin.HistoricalReactionOperation{{OperationKey: reactionKey, MessageId: pid, Change: &admin.HistoricalReactionChange{UserId: uid, Emoji: "heart", Present: true}}}}))
					require.NoError(t, err)
					ids = []string{uid, rid, j.Msg.EventId, pid, b.Msg.MessageIds[0], b.Msg.MessageIds[1]}
				} else {
					u, err := users.ImportUser(ctx, connect.NewRequest(&op.ImportUserRequest{OperationKey: userKey, Login: "imported"}))
					require.NoError(t, err)
					uid := u.Msg.Member.User.Id
					_, err = users.ImportUserAvatar(ctx, connect.NewRequest(&op.ImportUserAvatarRequest{UserId: uid, OperationKey: avatarKey, Image: image}))
					require.NoError(t, err)
					r, err := rooms.CreateRoom(ctx, connect.NewRequest(&op.CreateRoomRequest{OperationKey: roomKey, Name: "imported"}))
					require.NoError(t, err)
					rid := r.Msg.Room.Id
					j, err := rooms.ImportRoomEvent(ctx, connect.NewRequest(&op.ImportRoomEventRequest{RoomId: rid, OperationKey: eventKey, Change: &op.ImportRoomEventRequest_JoinedUserId{JoinedUserId: uid}}))
					require.NoError(t, err)
					p, err := posts.ImportMessage(ctx, connect.NewRequest(&op.ImportMessageRequest{RoomId: rid, OperationKey: postKey, AuthorId: uid, CreatedAt: at, Body: "original", EditedAt: edited, SourceActorId: uid, PreviewUrl: "https://example.org", PreviewTitle: "Archive"}))
					require.NoError(t, err)
					pid := p.Msg.MessageId
					b, err := posts.ImportMessages(ctx, connect.NewRequest(&op.ImportMessagesRequest{Operations: []*op.HistoricalMessageOperation{{Message: &op.ImportMessageRequest{RoomId: rid, OperationKey: batchKey, AuthorId: uid, CreatedAt: at, Body: "reply", InReplyTo: pid}},
						{Message: &op.ImportMessageRequest{RoomId: rid, OperationKey: localKey, AuthorId: uid, CreatedAt: edited, Body: "thread reply"},
							ThreadRootOperationKey: batchKey,
							Reactions:              []*op.HistoricalMessageReaction{{OperationKey: embeddedKey, OccurredAt: edited, ActorId: uid, Change: &op.HistoricalReactionChange{UserId: uid, Emoji: "heart", Present: true}}}},
					}}))
					require.NoError(t, err)
					_, err = posts.ImportMessageChange(ctx, connect.NewRequest(&op.ImportMessageChangeRequest{OperationKey: editKey, RoomId: rid, MessageId: pid, Change: &op.ImportMessageChangeRequest_Edit{Edit: &op.HistoricalMessageEdit{Body: "edited"}}}))
					require.NoError(t, err)
					react, err := posts.ImportReaction(ctx, connect.NewRequest(&op.ImportReactionRequest{RoomId: rid, MessageEventId: pid, UserId: uid, Emoji: "thumbsup"}))
					require.NoError(t, err)
					added = react.Msg.Added
					_, err = posts.ImportReactionChanges(ctx, connect.NewRequest(&op.ImportReactionChangesRequest{RoomId: rid, Operations: []*op.HistoricalReactionOperation{{OperationKey: reactionKey, MessageId: pid, Change: &op.HistoricalReactionChange{UserId: uid, Emoji: "heart", Present: true}}}}))
					require.NoError(t, err)
					ids = []string{uid, rid, j.Msg.EventId, pid, b.Msg.Messages[0].MessageId, b.Msg.Messages[1].MessageId}
				}
				require.Equal(t, attempt == 0, added)
				seq, err := s.core.EventPublisher.LastStreamSeq(ctx)
				require.NoError(t, err)
				if attempt == 0 {
					expected = ids
					before = seq
				} else {
					require.Equal(t, expected, ids)
					require.Equal(t, before, seq, "replay appended facts")
				}
			}
			// Slack recovery can replay a socket write through the public endpoint
			// inside the short idempotency window, without a permanent receipt.
			retry := uuid.NewString()
			original, err := posts.ImportMessage(ctx, connect.NewRequest(&op.ImportMessageRequest{RoomId: expected[1], AuthorId: expected[0], CreatedAt: at, Body: "recover", IdempotencyKey: retry}))
			require.NoError(t, err)
			recovered, err := imports.ImportMessage(ctx, importRequest(secret, &admin.ImportMessageRequest{RoomId: expected[1], Message: &admin.HistoricalMessage{AuthorId: expected[0], CreatedAt: at, State: &admin.HistoricalMessage_Content{Content: &admin.HistoricalMessageContent{Body: "recover"}}}, Retry: &admin.ImportMessageRequest_IdempotencyKey{IdempotencyKey: retry}}))
			require.NoError(t, err)
			require.Equal(t, original.Msg.MessageId, recovered.Msg.MessageId)
			_, err = imports.ImportUser(ctx, importRequest(secret, &admin.ImportUserRequest{OperationKey: userKey, Login: "changed"}))
			require.Error(t, err)
		})
	}
}

func importRequest[T any](token string, msg *T) *connect.Request[T] {
	r := connect.NewRequest(msg)
	r.Header().Set("Authorization", "Bearer "+token)
	return r
}
