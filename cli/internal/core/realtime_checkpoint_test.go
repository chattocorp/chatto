// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"testing"
	"time"

	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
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

func TestRealtimeCheckpointSources(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	viewer, err := c.CreateUser(ctx, SystemActorID, "checkpoint-member", "Checkpoint Member", "password123")
	require.NoError(t, err)
	id := viewer.Id
	plan, err := c.PlanRealtimeReplay(ctx, id, "", nil)
	require.NoError(t, err)
	now := time.Now().Truncate(time.Second)
	token, _ := c.realtimeCheckpointAt(ctx, id, "scope", plan.BoundarySequence, "", now)
	require.NotEmpty(t, token)
	for _, age := range []time.Duration{-time.Second, 0, RealtimeCheckpointLifetime - time.Second, RealtimeCheckpointLifetime} {
		_, current := c.realtimeCheckpointAt(ctx, id, "scope", plan.BoundarySequence, token, now.Add(age))
		require.Equal(t, age >= 0 && age < RealtimeCheckpointLifetime, current)
	}

	// Each change must independently invalidate an otherwise reusable baseline.
	changes := func(name string, mutate func(t *testing.T)) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			before, err := c.PlanRealtimeReplay(ctx, id, "", nil)
			require.NoError(t, err)
			token, _ := c.RealtimeCheckpoint(ctx, id, "scope", before.BoundarySequence, "")
			require.NotEmpty(t, token)
			mutate(t)
			after, err := c.PlanRealtimeReplay(ctx, id, "", nil)
			require.NoError(t, err)
			_, current := c.RealtimeCheckpoint(ctx, id, "scope", after.BoundarySequence, token)
			require.False(t, current)
		})
	}
	changes("email", func(t *testing.T) { require.NoError(t, c.AddVerifiedEmailDirect(ctx, id, "checkpoint@example.test")) })
	changes("password", func(t *testing.T) { require.NoError(t, c.SetPasswordHash(ctx, id, "password456")) })
	changes("role", func(t *testing.T) { require.NoError(t, c.AssignAdminRole(ctx, id)) })
	changes("presence preference", func(t *testing.T) {
		_, err := c.SetPresencePreference(ctx, id, apiv1.PresenceStatus_PRESENCE_STATUS_AWAY, "")
		require.NoError(t, err)
	})
	for _, key := range []string{roomReadEventKey(id, "room"), threadLastOpenedKey(id, "room", "root")} {
		changes("read marker", func(t *testing.T) {
			rev, err := c.storage.runtimeStateKV.Put(ctx, key, []byte("event"))
			require.NoError(t, err)
			require.NoError(t, c.readStateModel.index.waitForRevision(ctx, key, rev))
			entry, err := c.storage.runtimeStateKV.Latest(ctx, key)
			require.NoError(t, err)
			lagging := NewReadStateIndex(c.storage.runtimeStateKV, nil)
			require.False(t, lagging.checkpointCurrent(entry))
			lagging.apply(entry)
			require.True(t, lagging.checkpointCurrent(entry))
		})
	}
	createOccurrence := func(t *testing.T, source string) string {
		t.Helper()
		row, _, err := c.NotificationOccurrences().Create(ctx, CreateNotificationOccurrenceInput{
			RecipientID: id, SourceEventID: source, SourceCreated: now, ActorID: "other",
			Signal:         testNotificationSignal(notificationTestSignalDirectMention, "room", source),
			Mode:           evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION,
			AttentionLevel: notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT, SkipReadLookup: true,
		})
		require.NoError(t, err)
		return row.GetId()
	}
	changes("notification", func(t *testing.T) { createOccurrence(t, "source") })
	occurrenceID := createOccurrence(t, "read-source")
	changes("notification read", func(t *testing.T) {
		_, err := c.NotificationOccurrences().MarkRead(ctx, id, occurrenceID)
		require.NoError(t, err)
	})
}
