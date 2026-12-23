package http_server

import (
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/config"
	admin "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Replay each public import with its original operation key. Compare committed IDs and replay every write.
func TestAdminParityImportReceipts(t *testing.T) {
	ctx := t.Context()
	secret, hash := config.GenerateSystemKey()
	s, ts := setupConnectTestServerWithConfig(t, config.ChattoConfig{SystemAPIKeys: []config.SystemAPIKey{{Name: "migration", KeyHash: hash, AllowedCIDRs: []string{"127.0.0.1/32"}}}})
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
		var ids []string
		var added bool
		u, err := imports.ImportUser(ctx, systemRequest(secret, &admin.ImportUserRequest{OperationKey: userKey, Login: "imported"}))
		require.NoError(t, err)
		uid := u.Msg.Member.User.Id
		_, err = imports.ImportUserAvatar(ctx, systemRequest(secret, &admin.ImportUserAvatarRequest{UserId: uid, OperationKey: avatarKey, Image: image}))
		require.NoError(t, err)
		r, err := imports.ImportRoom(ctx, systemRequest(secret, &admin.ImportRoomRequest{OperationKey: roomKey, Name: "imported"}))
		require.NoError(t, err)
		rid := r.Msg.Room.Id
		j, err := imports.ImportRoomEvent(ctx, systemRequest(secret, &admin.ImportRoomEventRequest{RoomId: rid, OperationKey: eventKey, Change: &admin.ImportRoomEventRequest_JoinedUserId{JoinedUserId: uid}}))
		require.NoError(t, err)
		p, err := imports.ImportMessage(ctx, systemRequest(secret, &admin.ImportMessageRequest{RoomId: rid, Retry: &admin.ImportMessageRequest_OperationKey{OperationKey: postKey}, Message: &admin.HistoricalMessage{AuthorId: uid, CreatedAt: at, Body: "original", EditedAt: edited, SourceActorId: uid, Preview: &admin.HistoricalLinkPreview{Url: "https://example.org", Title: "Archive"}}}))
		require.NoError(t, err)
		pid := p.Msg.MessageId
		b, err := imports.ImportMessages(ctx, systemRequest(secret, &admin.ImportMessagesRequest{RoomId: rid, Operations: []*admin.HistoricalMessageOperation{{OperationKey: batchKey, Message: &admin.HistoricalMessage{AuthorId: uid, CreatedAt: at, Body: "reply"}, Reply: &admin.HistoricalMessageOperation_InReplyTo{InReplyTo: pid}},
			{OperationKey: localKey, Message: &admin.HistoricalMessage{AuthorId: uid, CreatedAt: edited, Body: "thread reply"},
				Thread:    &admin.HistoricalMessageOperation_ThreadRootOperationKey{ThreadRootOperationKey: batchKey},
				Reactions: []*admin.HistoricalMessageReaction{{OperationKey: embeddedKey, OccurredAt: edited, ActorId: uid, Change: &admin.HistoricalReactionChange{UserId: uid, Emoji: "heart", Present: true}}}},
		}}))
		require.NoError(t, err)
		_, err = imports.ImportMessageChange(ctx, systemRequest(secret, &admin.ImportMessageChangeRequest{OperationKey: editKey, RoomId: rid, MessageId: pid, Change: &admin.ImportMessageChangeRequest_Edit{Edit: &admin.HistoricalMessageEdit{Body: "edited"}}}))
		require.NoError(t, err)
		react, err := imports.ImportReaction(ctx, systemRequest(secret, &admin.ImportReactionRequest{RoomId: rid, MessageEventId: pid, UserId: uid, Emoji: "thumbsup"}))
		require.NoError(t, err)
		added = react.Msg.Added
		_, err = imports.ImportReactionChanges(ctx, systemRequest(secret, &admin.ImportReactionChangesRequest{RoomId: rid, Operations: []*admin.HistoricalReactionOperation{{OperationKey: reactionKey, MessageId: pid, Change: &admin.HistoricalReactionChange{UserId: uid, Emoji: "heart", Present: true}}}}))
		require.NoError(t, err)
		ids = []string{uid, rid, j.Msg.EventId, pid, b.Msg.MessageIds[0], b.Msg.MessageIds[1]}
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
	// Slack recovery can replay a message write through the public endpoint
	// inside the short idempotency window, without a permanent receipt.
	retry := uuid.NewString()

	original, err := imports.ImportMessage(ctx, systemRequest(secret, &admin.ImportMessageRequest{RoomId: expected[1], Message: &admin.HistoricalMessage{AuthorId: expected[0], CreatedAt: at, Body: "recover"}, Retry: &admin.ImportMessageRequest_IdempotencyKey{IdempotencyKey: retry}}))
	require.NoError(t, err)
	recovered, err := imports.ImportMessage(ctx, systemRequest(secret, &admin.ImportMessageRequest{RoomId: expected[1], Message: &admin.HistoricalMessage{AuthorId: expected[0], CreatedAt: at, Body: "recover"}, Retry: &admin.ImportMessageRequest_IdempotencyKey{IdempotencyKey: retry}}))
	require.NoError(t, err)
	require.Equal(t, original.Msg.MessageId, recovered.Msg.MessageId)
	_, err = imports.ImportUser(ctx, systemRequest(secret, &admin.ImportUserRequest{OperationKey: userKey, Login: "changed"}))
	require.Error(t, err)
}
