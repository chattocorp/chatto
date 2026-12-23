package core

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Pin the exact pre-migration receipt input independently of both adapters.
// Changing even an empty slice to [] changes the stored identity.
func TestAdminParityReceiptContract(t *testing.T) {
	c, _ := setupTestCore(t)
	const key = "73d1897f-ec12-4aa9-8076-04bd126b631a"
	input := HistoricalMessageInput{RoomID: "R1", AuthorID: "U1", CreatedAt: time.Date(2020, 3, 14, 12, 0, 0, 0, time.UTC), Body: "example", OperationKey: key}
	receipt, err := c.operatorOperation(testContext(t), key, "ImportMessage", input)
	require.NoError(t, err)
	const legacy = `{"RoomID":"R1","AuthorID":"U1","CreatedAt":"2020-03-14T12:00:00Z","EditedAt":null,"InReplyTo":"","AttachmentAssetIDs":null,"Body":"example","LinkPreview":null,"ThreadRootEventID":"","CreateThread":false,"IdempotencyKey":"","Deleted":false,"OperationKey":"73d1897f-ec12-4aa9-8076-04bd126b631a","DeletedAt":null,"SourceActorID":""}`
	require.Equal(t, c.runtimeTokenHash("operator_operation_v1", "ImportMessage\x00"+legacy), receipt.fingerprint)
}

// These are the argument encodings from the last socket implementation.
// A batch stores one receipt per message and per embedded reaction.
func TestLegacyImportEncodings(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	const key = "73d1897f-ec12-4aa9-8076-04bd126b631a"
	at := time.Date(2020, 3, 14, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		method string
		input  any
		legacy string
	}{
		{"CreateUser", []string{"alice", "Alice", ""}, `["alice","Alice",""]`},
		{"ImportUser", HistoricalUserInput{Login: "alice", Deactivated: true}, `{"Login":"alice","DisplayName":"","Email":"","BotOwnerID":"","Deactivated":true}`},
		{"ImportUser", HistoricalUserInput{Login: "bot", BotOwnerID: "U1"}, `{"Login":"bot","DisplayName":"","Email":"","BotOwnerID":"U1","Deactivated":false}`},
		{"ImportUserAvatar", []string{"U1", "digest"}, `["U1","digest"]`},
		{"CreateRoom", []string{"G1", "room", ""}, `["G1","room",""]`},
		{"ImportRoomEvent", HistoricalRoomChange{RoomID: "R1", OperationKey: key, Kind: "joined", Value: "U1", OccurredAt: &at}, `{"RoomID":"R1","OperationKey":"73d1897f-ec12-4aa9-8076-04bd126b631a","ActorID":"","Kind":"joined","Value":"U1","OccurredAt":"2020-03-14T12:00:00Z","Hidden":false}`},
		{"ImportMessageChange", HistoricalMessageChange{RoomID: "R1", MessageID: "M1", OperationKey: key, Kind: "edit", OccurredAt: &at, Body: "text", AssetIDs: []string{}}, `{"RoomID":"R1","MessageID":"M1","OperationKey":"73d1897f-ec12-4aa9-8076-04bd126b631a","ActorID":"","Kind":"edit","Body":"text","UserID":"","Emoji":"","OccurredAt":"2020-03-14T12:00:00Z","AssetIDs":[],"Present":false}`},
		{"ImportMessageChange", HistoricalMessageChange{RoomID: "R1", MessageID: "M1", OperationKey: key, Kind: "deleted", OccurredAt: &at}, `{"RoomID":"R1","MessageID":"M1","OperationKey":"73d1897f-ec12-4aa9-8076-04bd126b631a","ActorID":"","Kind":"deleted","Body":"","UserID":"","Emoji":"","OccurredAt":"2020-03-14T12:00:00Z","AssetIDs":null,"Present":false}`},
		{"ImportMessageChange", HistoricalMessageChange{RoomID: "R1", MessageID: "M1", OperationKey: key, Kind: "thread", OccurredAt: &at}, `{"RoomID":"R1","MessageID":"M1","OperationKey":"73d1897f-ec12-4aa9-8076-04bd126b631a","ActorID":"","Kind":"thread","Body":"","UserID":"","Emoji":"","OccurredAt":"2020-03-14T12:00:00Z","AssetIDs":null,"Present":false}`},
		{"ImportMessageChange", HistoricalMessageChange{RoomID: "R1", MessageID: "M1", OperationKey: key, Kind: "reaction", OccurredAt: &at, UserID: "U1", Emoji: "👍", Present: true}, `{"RoomID":"R1","MessageID":"M1","OperationKey":"73d1897f-ec12-4aa9-8076-04bd126b631a","ActorID":"","Kind":"reaction","Body":"","UserID":"U1","Emoji":"👍","OccurredAt":"2020-03-14T12:00:00Z","AssetIDs":null,"Present":true}`},
	} {
		receipt, err := c.operatorOperation(ctx, key, tc.method, tc.input)
		require.NoError(t, err)
		require.Equal(t, c.runtimeTokenHash("operator_operation_v1", tc.method+"\x00"+tc.legacy), receipt.fingerprint, tc.method)
	}
	const intent = `{"RoomID":"R1","AuthorID":"U1","InReplyTo":"","Body":"text","ThreadRootID":"","CreatedAt":"2020-03-14T12:00:00Z","CreateThread":false}`
	claim, err := c.claimHistoricalMessage(ctx, HistoricalMessageInput{RoomID: "R1", AuthorID: "U1", Body: "text", CreatedAt: at, IdempotencyKey: key}, func(context.Context) error { return nil })
	require.NoError(t, err)
	entry, err := c.storage.runtimeStateKV.Get(ctx, "message_import.system."+key)
	require.NoError(t, err)
	fingerprint, err := hex.DecodeString(c.runtimeTokenHash("message_import_request_v1", intent))
	require.NoError(t, err)
	stored, err := decodeMessagePostClaim(entry, fingerprint)
	require.NoError(t, err)
	require.Equal(t, claim.messageID, stored.messageID)
}

func TestLegacyImportUploadSession(t *testing.T) {
	for _, suffix := range []string{"}", `,"asset_id":"A1","chunk_keys":["chunk"]}`} {
		raw := `{"upload_id":"up","actor_id":"U1","operator":true,"historical":true,"room_id":"R1","filename":"x","content_type":"text/plain","size":1,"sha256":"digest","status":"open","committed_offset":1,"max_chunk_size":1,"expires_at":"2020-03-14T12:00:00Z"` + suffix
		var session AssetUploadSession
		require.NoError(t, json.Unmarshal([]byte(raw), &session))
		require.True(t, session.Operator && session.Historical)
		require.Equal(t, "U1", session.ActorID)
		encoded, err := json.Marshal(session)
		require.NoError(t, err)
		require.JSONEq(t, raw, string(encoded))
	}
}
