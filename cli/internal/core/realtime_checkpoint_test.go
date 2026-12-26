// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRealtimeCheckpointRejectsLostHintsAndForeignScope(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	const user = "checkpoint-viewer"
	plan, err := c.PlanRealtimeReplay(ctx, user, "", nil)
	require.NoError(t, err)
	token, current := c.RealtimeCheckpoint(ctx, user, "first", plan.BoundarySequence, "")
	require.NotEmpty(t, token)
	require.False(t, current)
	validate := func(scope, id string) bool {
		_, current := c.RealtimeCheckpoint(ctx, id, scope, plan.BoundarySequence, token)
		return current
	}
	require.True(t, validate("first", user))
	require.False(t, validate("other", user))
	require.False(t, validate("first", "someone-else"))
	kv := c.storage.runtimeStateKV
	// Another device changes its boundary without publishing a live hint.
	key := notificationReadBoundaryKey(user, "room", "")
	for n, seq := range []uint64{1, 2, 1} {
		rev, err := kv.Put(ctx, key, encodeNotificationReadBoundary(notificationReadBoundary{targetSequence: seq}))
		require.NoError(t, err)
		require.NoError(t, c.notificationBoundaries.waitForRevision(ctx, key, rev))
		require.False(t, validate("first", user))
		if n != 1 {
			token, current = c.RealtimeCheckpoint(ctx, user, "first", plan.BoundarySequence, "")
			require.NotEmpty(t, token)
			require.False(t, current)
		}
	}
	require.True(t, validate("first", user))
	// A timed ban can suppress every row that would disclose its deadline.
	bans := c.roomModel.directory.Projection().Bans
	end := time.Now().Add(time.Minute)
	bans.Lock()
	bans.rows.Put(RoomBan{UserID: user, RoomID: "room", ExpiresAt: &end})
	bans.Unlock()
	require.False(t, validate("first", user))
	require.False(t, c.hasTimedRoomBan(user, end))
}
