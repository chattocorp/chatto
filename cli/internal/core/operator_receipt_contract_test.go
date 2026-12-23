package core

import (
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
