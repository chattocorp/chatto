// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// syncUserDirectoryToEnd reads pages until the sync has no more. It returns
// the user IDs in order, the reset value of each page, and the last cursor.
func syncUserDirectoryToEnd(t *testing.T, ctx context.Context, core *ChattoCore, callerID, cursor string, limit int) ([]string, []bool, string) {
	t.Helper()
	var ids []string
	var resets []bool
	for range 100 {
		page, err := core.SyncUserDirectory(ctx, callerID, cursor, limit)
		require.NoError(t, err)
		for _, change := range page.Changes {
			ids = append(ids, change.UserID)
		}
		resets = append(resets, page.Reset)
		cursor = page.NextCursor
		if !page.HasMore {
			return ids, resets, cursor
		}
	}
	t.Fatal("sync did not end")
	return nil, nil, ""
}

// userDirectorySyncTestCursor seals a cursor at the current frontier of the
// change projection, changed by edit.
func userDirectorySyncTestCursor(t *testing.T, core *ChattoCore, callerID string, edit func(*userDirectorySyncCursor)) string {
	t.Helper()
	streamIdentity, err := evtstream.Identity(core.storage.serverEvtStream)
	require.NoError(t, err)
	frontier := core.userDirectoryChanges.Projection().changes(userDirectoryChangeQuery{Limit: 1}).Frontier
	cursor := userDirectorySyncCursor{
		Position:       userDirectoryChangePosition{Seq: frontier},
		StreamIdentity: realtimeStreamIdentity(streamIdentity),
		IssuedAt:       time.Now().Unix(),
	}
	edit(&cursor)
	token, err := core.sealUserDirectorySyncCursor(callerID, cursor)
	require.NoError(t, err)
	return token
}

func TestSyncUserDirectoryCursorRoundTrip(t *testing.T) {
	core, _ := setupTestCore(t)
	identity := realtimeStreamIdentity("some stream")
	now := time.Now()
	want := userDirectorySyncCursor{
		Position:       userDirectoryChangePosition{Seq: 42, UserID: "U123"},
		Listing:        true,
		Reset:          true,
		TombstoneFloor: 40,
		StreamIdentity: identity,
		IssuedAt:       now.Unix(),
	}
	token, err := core.sealUserDirectorySyncCursor("Ucaller", want)
	require.NoError(t, err)
	// The token is sealed: it shows no coordinate of the stream.
	require.NotContains(t, token, "U123")

	got, err := core.openUserDirectorySyncCursor("Ucaller", token, identity, now)
	require.NoError(t, err)
	require.Equal(t, want, got)

	tests := []struct {
		name     string
		callerID string
		token    string
		identity [16]byte
		now      time.Time
	}{
		{name: "another account", callerID: "Uother", token: token, identity: identity, now: now},
		{name: "another EVT incarnation", callerID: "Ucaller", token: token, identity: realtimeStreamIdentity("other stream"), now: now},
		{name: "at the end of the lifetime", callerID: "Ucaller", token: token, identity: identity, now: now.Add(userDirectorySyncCursorLifetime)},
		{name: "issued in the future", callerID: "Ucaller", token: token, identity: identity, now: now.Add(-userDirectorySyncCursorFutureSkew - time.Minute)},
		{name: "changed token", callerID: "Ucaller", token: token[:len(token)-2] + "AA", identity: identity, now: now},
		{name: "not a token", callerID: "Ucaller", token: "not-a-cursor", identity: identity, now: now},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := core.openUserDirectorySyncCursor(tt.callerID, tt.token, tt.identity, tt.now)
			require.ErrorIs(t, err, errUserDirectorySyncCursorUnusable)
		})
	}

	// One second before the end of the lifetime, the cursor is usable.
	_, err = core.openUserDirectorySyncCursor("Ucaller", token, identity, now.Add(userDirectorySyncCursorLifetime-time.Second))
	require.NoError(t, err)
}

func TestSyncUserDirectoryUnusableCursorsGiveResetListing(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	caller := mustCreateUser(t, ctx, core, SystemActorID, "sync-caller", "Caller", "password123")
	other := mustCreateUser(t, ctx, core, SystemActorID, "sync-other", "Other", "password123")
	third := mustCreateUser(t, ctx, core, SystemActorID, "sync-third", "Third", "password123")
	require.NoError(t, core.WaitForProjectionsCurrent(ctx))
	all := []string{caller.Id, other.Id, third.Id}

	tests := []struct {
		name   string
		cursor string
	}{
		{name: "expired", cursor: userDirectorySyncTestCursor(t, core, caller.Id, func(c *userDirectorySyncCursor) {
			c.IssuedAt = time.Now().Add(-userDirectorySyncCursorLifetime - time.Minute).Unix()
		})},
		{name: "another EVT incarnation", cursor: userDirectorySyncTestCursor(t, core, caller.Id, func(c *userDirectorySyncCursor) {
			c.StreamIdentity = realtimeStreamIdentity("a restored stream")
		})},
		{name: "another account", cursor: userDirectorySyncTestCursor(t, core, other.Id, func(*userDirectorySyncCursor) {})},
		{name: "malformed", cursor: "AAAA"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ids, resets, next := syncUserDirectoryToEnd(t, ctx, core, caller.Id, tt.cursor, 1)
			require.Equal(t, all, ids)
			require.Equal(t, []bool{true, true, true}, resets, "each page of a reset listing has reset")

			ids, resets, _ = syncUserDirectoryToEnd(t, ctx, core, caller.Id, next, 1)
			require.Empty(t, ids)
			require.Equal(t, []bool{false}, resets, "the sync after a reset listing is not a reset")
		})
	}

	t.Run("a usable cursor is not a reset", func(t *testing.T) {
		cursor := userDirectorySyncTestCursor(t, core, caller.Id, func(*userDirectorySyncCursor) {})
		ids, resets, _ := syncUserDirectoryToEnd(t, ctx, core, caller.Id, cursor, 1)
		require.Empty(t, ids)
		require.Equal(t, []bool{false}, resets)
	})

	t.Run("a complete listing without a cursor is not a reset", func(t *testing.T) {
		ids, resets, _ := syncUserDirectoryToEnd(t, ctx, core, caller.Id, "", 2)
		require.Equal(t, all, ids)
		require.Equal(t, []bool{false, false}, resets)
	})

	t.Run("an unauthenticated caller is rejected", func(t *testing.T) {
		_, err := core.SyncUserDirectory(ctx, "", "", 0)
		require.ErrorIs(t, err, ErrNotAuthenticated)
	})
}

func TestSyncUserDirectoryNotReadyForFutureSequence(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	caller := mustCreateUser(t, ctx, core, SystemActorID, "sync-future", "Caller", "password123")
	require.NoError(t, core.WaitForProjectionsCurrent(ctx))

	// The cursor names a sequence that this replica has not applied. It
	// stands for a cursor from a replica that is ahead.
	cursor := userDirectorySyncTestCursor(t, core, caller.Id, func(c *userDirectorySyncCursor) {
		c.Position.Seq += 1000
	})
	_, err := core.SyncUserDirectory(ctx, caller.Id, cursor, 0)
	require.ErrorIs(t, err, ErrUserDirectorySyncNotReady)
	require.NoError(t, ctx.Err(), "the wait must end before the deadline of the request")
}

// appendUserDeactivation appends a deactivation fact directly, without the
// wait for the Users projection that the core operation makes.
func appendUserDeactivation(t *testing.T, ctx context.Context, core *ChattoCore, userID string) uint64 {
	t.Helper()
	event := newEvent(SystemActorID, &evtv1.Event{Event: &evtv1.Event_UserAccountDeactivationChanged{
		UserAccountDeactivationChanged: &evtv1.UserAccountDeactivationChangedEvent{UserId: userID, Deactivated: true},
	}})
	aggregate := evtstream.UserAggregate(userID)
	filterSeq, err := core.EventPublisher.LastSubjectSeq(ctx, aggregate.AllEventsFilter())
	require.NoError(t, err)
	seq, err := core.EventPublisher.AppendAt(ctx, aggregate.SubjectFor(event), event, events.ExpectFilterSeq(aggregate.AllEventsFilter(), filterSeq))
	require.NoError(t, err)
	return seq
}

// The rows of a sync come from the Server Content View, which is a different
// projector from the change projection. A sync must not answer with a cursor
// that includes a change while the content view cannot yet show that change.
func TestSyncUserDirectoryWaitsForRowsToReachTheFrontier(t *testing.T) {
	core, _ := setupTestCore(t)
	setupCtx := testContext(t)
	caller := mustCreateUser(t, setupCtx, core, SystemActorID, "sync-fresh", "Caller", "password123")
	target := mustCreateUser(t, setupCtx, core, SystemActorID, "sync-target", "Target", "password123")
	require.NoError(t, core.WaitForProjectionsCurrent(setupCtx))
	_, _, cursor := syncUserDirectoryToEnd(t, setupCtx, core, caller.Id, "", 0)

	// Stop the content view. The change projection continues.
	entered, release, barrierDone := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		barrierDone <- core.contentView.projector.WithReadBarrier(func(uint64) error {
			close(entered)
			<-release
			return nil
		})
	}()
	released := false
	releaseBarrier := func() {
		if !released {
			released = true
			close(release)
			require.NoError(t, <-barrierDone)
		}
	}
	t.Cleanup(releaseBarrier)
	<-entered

	ctx := testContext(t)
	seq := appendUserDeactivation(t, ctx, core, target.Id)
	require.NoError(t, core.userDirectoryChanges.Projector().WaitFor(ctx, events.SubjectPosition(evtstream.EventSubjectFilter(), seq)))
	require.False(t, core.userModel.deactivated(target.Id), "the content view must not have the change yet")

	// The change projection has the change, but the rows do not. The sync
	// must wait: it gives no page in this state.
	blockedCtx, cancelBlocked := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancelBlocked()
	page, err := core.SyncUserDirectory(blockedCtx, caller.Id, cursor, 0)
	require.Error(t, err)
	require.Nil(t, page)

	type syncResult struct {
		page *UserDirectorySyncPage
		err  error
		// deactivated is the row state immediately after the sync returned.
		deactivated bool
	}
	results := make(chan syncResult, 1)
	go func() {
		page, err := core.SyncUserDirectory(ctx, caller.Id, cursor, 0)
		results <- syncResult{page: page, err: err, deactivated: core.userModel.deactivated(target.Id)}
	}()
	releaseBarrier()
	result := <-results
	require.NoError(t, result.err)
	require.Equal(t, []UserDirectorySyncChange{{UserID: target.Id}}, result.page.Changes)
	require.True(t, result.deactivated, "the row must have the change when the sync returns")

	// The cursor of that page includes the change.
	ids, _, _ := syncUserDirectoryToEnd(t, ctx, core, caller.Id, result.page.NextCursor, 0)
	require.Empty(t, ids)
}

// A user that changes between two pages of a listing moves to the end of the
// order, so a later page lists it again with the new state.
func TestSyncUserDirectoryChangeBetweenPagesIsNotLost(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	first := mustCreateUser(t, ctx, core, SystemActorID, "sync-page-a", "A", "password123")
	second := mustCreateUser(t, ctx, core, SystemActorID, "sync-page-b", "B", "password123")
	third := mustCreateUser(t, ctx, core, SystemActorID, "sync-page-c", "C", "password123")
	require.NoError(t, core.WaitForProjectionsCurrent(ctx))

	page, err := core.SyncUserDirectory(ctx, first.Id, "", 2)
	require.NoError(t, err)
	require.Equal(t, []UserDirectorySyncChange{{UserID: first.Id}, {UserID: second.Id}}, page.Changes)
	require.True(t, page.HasMore)
	require.EqualValues(t, 3, page.DirectorySize)

	// The first user changes and the second is deleted after the client got
	// their rows.
	_, err = core.UpdateUserDisplayName(ctx, first.Id, "A changed")
	require.NoError(t, err)
	require.NoError(t, core.DeleteUser(ctx, SystemActorID, second.Id))
	require.NoError(t, core.WaitForProjectionsCurrent(ctx))

	rest, err := core.SyncUserDirectory(ctx, first.Id, page.NextCursor, 10)
	require.NoError(t, err)
	require.Equal(t, []UserDirectorySyncChange{{UserID: third.Id}, {UserID: first.Id}, {UserID: second.Id, Deleted: true}}, rest.Changes)
	require.False(t, rest.HasMore)
	require.EqualValues(t, 2, rest.DirectorySize)

	// A new complete listing has no tombstone.
	ids, _, _ := syncUserDirectoryToEnd(t, ctx, core, first.Id, "", 10)
	require.Equal(t, []string{third.Id, first.Id}, ids)
}
