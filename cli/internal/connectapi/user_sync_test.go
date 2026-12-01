// SPDX-License-Identifier: AGPL-3.0-or-later

package connectapi

import (
	"context"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

// userSyncResult is the content of all responses of one sync.
type userSyncResult struct {
	users         []*apiv1.DirectoryMember
	resets        []bool
	cursor        string
	directorySize int64
}

func (r userSyncResult) ids() []string {
	ids := make([]string, 0, len(r.users))
	for _, member := range r.users {
		ids = append(ids, member.GetUser().GetId())
	}
	return ids
}

// member returns the last row of userID, which is the current one.
func (r userSyncResult) member(t *testing.T, userID string) *apiv1.DirectoryMember {
	t.Helper()
	for _, member := range slices.Backward(r.users) {
		if member.GetUser().GetId() == userID {
			return member
		}
	}
	t.Fatalf("sync has no row for user %s", userID)
	return nil
}

// syncUsers sends SyncUsers requests until has_more is false.
func syncUsers(t *testing.T, env *connectAPITestEnv, ctx context.Context, cursor string, limit int32) userSyncResult {
	t.Helper()
	var result userSyncResult
	for range 100 {
		resp, err := env.users.SyncUsers(ctx, connect.NewRequest(&apiv1.SyncUsersRequest{Cursor: cursor, Limit: limit}))
		require.NoError(t, err)
		if limit > 0 {
			require.LessOrEqual(t, len(resp.Msg.GetUsers()), int(limit))
		}
		result.users = append(result.users, resp.Msg.GetUsers()...)
		result.resets = append(result.resets, resp.Msg.GetReset_())
		result.directorySize = resp.Msg.GetDirectorySize()
		cursor = resp.Msg.GetNextCursor()
		require.NotEmpty(t, cursor)
		result.cursor = cursor
		if !resp.Msg.GetHasMore() {
			return result
		}
	}
	t.Fatal("sync did not end")
	return result
}

// settleUserSync waits until each projection has applied the facts of the
// test. A sync that starts earlier can miss the newest change; the next sync
// then returns it.
func settleUserSync(t *testing.T, env *connectAPITestEnv) {
	t.Helper()
	require.NoError(t, env.core.WaitForProjectionsCurrent(env.ctx))
}

func createSyncUser(t *testing.T, env *connectAPITestEnv, login string) *readmodel.User {
	t.Helper()
	user, err := env.core.CreateUser(env.ctx, core.SystemActorID, login, "Name of "+login, "password123")
	require.NoError(t, err)
	return user
}

func TestSyncUsersRequiresAuthentication(t *testing.T) {
	env := newConnectAPITestEnv(t)
	_, err := env.users.SyncUsers(env.ctx, connect.NewRequest(&apiv1.SyncUsersRequest{}))
	requireConnectCode(t, err, connect.CodeUnauthenticated)
	_, err = env.users.ListPresences(env.ctx, connect.NewRequest(&apiv1.ListPresencesRequest{}))
	requireConnectCode(t, err, connect.CodeUnauthenticated)
}

func TestSyncUsersNotReadyIsUnavailable(t *testing.T) {
	require.Equal(t, connect.CodeUnavailable, errorCode(core.ErrUserDirectorySyncNotReady))
}

func TestSyncUsersCompleteListingInPages(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	want := []string{env.viewer.Id}
	for _, login := range []string{"sync-a", "sync-b", "sync-c", "sync-d"} {
		want = append(want, createSyncUser(t, env, login).Id)
	}
	settleUserSync(t, env)

	listing := syncUsers(t, env, ctx, "", 2)
	require.Equal(t, want, listing.ids(), "users are in the order of their last change")
	require.Equal(t, []bool{false, false, false}, listing.resets)
	require.EqualValues(t, 5, listing.directorySize)

	row := listing.member(t, want[1])
	require.Equal(t, "sync-a", row.GetUser().GetLogin())
	require.Equal(t, "Name of sync-a", row.GetUser().GetDisplayName())
	require.Equal(t, []string{core.RoleEveryone}, row.GetRoles())
	require.NotNil(t, row.GetCreatedAt())

	// The default limit gives the same users in one response.
	single := syncUsers(t, env, ctx, "", 0)
	require.Equal(t, want, single.ids())
	require.Len(t, single.resets, 1)

	// No user changed after the listing.
	delta := syncUsers(t, env, ctx, listing.cursor, 2)
	require.Empty(t, delta.users)
	require.Equal(t, []bool{false}, delta.resets)
	require.EqualValues(t, 5, delta.directorySize)
}

func TestSyncUsersDeltas(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	alice := createSyncUser(t, env, "sync-alice")
	bob := createSyncUser(t, env, "sync-bob")
	carol := createSyncUser(t, env, "sync-carol")
	_, err := env.core.CreateServerRole(env.ctx, core.SystemActorID, "sync-helpers", "Helpers", "")
	require.NoError(t, err)
	// Only an account manager can deactivate an account.
	require.NoError(t, env.core.AssignOwnerRole(env.ctx, env.viewer.Id))
	settleUserSync(t, env)
	cursor := syncUsers(t, env, ctx, "", 0).cursor

	// delta returns the sync after cursor and moves cursor forward.
	delta := func(t *testing.T) userSyncResult {
		t.Helper()
		settleUserSync(t, env)
		result := syncUsers(t, env, ctx, cursor, 0)
		require.Equal(t, []bool{false}, result.resets)
		cursor = result.cursor
		return result
	}

	t.Run("profile change", func(t *testing.T) {
		_, err := env.core.UpdateUserDisplayName(env.ctx, alice.Id, "Alice Changed")
		require.NoError(t, err)
		result := delta(t)
		require.Equal(t, []string{alice.Id}, result.ids())
		require.Equal(t, "Alice Changed", result.member(t, alice.Id).GetUser().GetDisplayName())
	})

	t.Run("role assignment", func(t *testing.T) {
		require.NoError(t, env.core.AssignServerRole(env.ctx, core.SystemActorID, bob.Id, core.RoleModerator))
		result := delta(t)
		require.Equal(t, []string{bob.Id}, result.ids())
		require.Equal(t, []string{core.RoleEveryone, core.RoleModerator}, result.member(t, bob.Id).GetRoles())
	})

	t.Run("role revocation", func(t *testing.T) {
		require.NoError(t, env.core.RevokeServerRole(env.ctx, core.SystemActorID, bob.Id, core.RoleModerator))
		result := delta(t)
		require.Equal(t, []string{bob.Id}, result.ids())
		require.Equal(t, []string{core.RoleEveryone}, result.member(t, bob.Id).GetRoles())
	})

	t.Run("role deletion", func(t *testing.T) {
		require.NoError(t, env.core.AssignServerRole(env.ctx, core.SystemActorID, alice.Id, "sync-helpers"))
		require.NoError(t, env.core.AssignServerRole(env.ctx, core.SystemActorID, carol.Id, "sync-helpers"))
		assigned := delta(t)
		require.ElementsMatch(t, []string{alice.Id, carol.Id}, assigned.ids())
		require.Contains(t, assigned.member(t, carol.Id).GetRoles(), "sync-helpers")

		require.NoError(t, env.core.DeleteServerRole(env.ctx, core.SystemActorID, "sync-helpers"))
		result := delta(t)
		require.ElementsMatch(t, []string{alice.Id, carol.Id}, result.ids())
		require.Equal(t, []string{core.RoleEveryone}, result.member(t, alice.Id).GetRoles())
		require.Equal(t, []string{core.RoleEveryone}, result.member(t, carol.Id).GetRoles())
	})

	t.Run("avatar change", func(t *testing.T) {
		require.Nil(t, syncUsers(t, env, ctx, "", 0).member(t, carol.Id).GetUser().AvatarUrl)
		_, err := env.users.UploadAvatar(withCaller(env.ctx, carol), connect.NewRequest(&apiv1.UploadAvatarRequest{
			UserId: carol.Id,
			Image:  &apiv1.ImageUpload{Image: connectAPITestPNG(), Filename: "avatar.png", ContentType: "image/png"},
		}))
		require.NoError(t, err)
		result := delta(t)
		require.Equal(t, []string{carol.Id}, result.ids())
		require.NotEmpty(t, result.member(t, carol.Id).GetUser().GetAvatarUrl())
	})

	t.Run("deactivation", func(t *testing.T) {
		require.NoError(t, env.core.SetUserDeactivated(env.ctx, env.viewer.Id, bob.Id, true))
		result := delta(t)
		require.Equal(t, []string{bob.Id}, result.ids())
		require.True(t, result.member(t, bob.Id).GetUser().GetDeactivated())
	})

	t.Run("account deletion", func(t *testing.T) {
		before := syncUsers(t, env, ctx, "", 0).directorySize
		require.NoError(t, env.core.DeleteUser(env.ctx, core.SystemActorID, alice.Id))
		result := delta(t)
		require.Equal(t, []string{alice.Id}, result.ids())
		// A tombstone has only the ID and the deleted flag.
		require.True(t, proto.Equal(&apiv1.DirectoryMember{User: &apiv1.User{Id: alice.Id, Deleted: true}}, result.member(t, alice.Id)))
		require.Equal(t, before-1, result.directorySize)

		// A complete listing has no deleted account.
		listing := syncUsers(t, env, ctx, "", 0)
		require.NotContains(t, listing.ids(), alice.Id)
		require.Equal(t, before-1, listing.directorySize)
		require.Len(t, listing.users, int(listing.directorySize))
	})

	t.Run("no change", func(t *testing.T) {
		require.Empty(t, delta(t).users)
	})
}

func TestSyncUsersChangeBetweenPagesIsNotLost(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	alice := createSyncUser(t, env, "sync-paged-alice")
	bob := createSyncUser(t, env, "sync-paged-bob")
	settleUserSync(t, env)

	first, err := env.users.SyncUsers(ctx, connect.NewRequest(&apiv1.SyncUsersRequest{Limit: 2}))
	require.NoError(t, err)
	require.True(t, first.Msg.GetHasMore())
	require.Len(t, first.Msg.GetUsers(), 2)
	require.Equal(t, alice.Id, first.Msg.GetUsers()[1].GetUser().GetId())

	// Alice changes after the client got her row in the first response.
	_, err = env.core.UpdateUserDisplayName(env.ctx, alice.Id, "Alice Later")
	require.NoError(t, err)
	settleUserSync(t, env)

	rest := syncUsers(t, env, ctx, first.Msg.GetNextCursor(), 2)
	require.Equal(t, []string{bob.Id, alice.Id}, rest.ids())
	require.Equal(t, "Alice Later", rest.member(t, alice.Id).GetUser().GetDisplayName())
}

func TestSyncUsersUnusableCursorGivesResetListing(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	other := createSyncUser(t, env, "sync-reset-other")
	third := createSyncUser(t, env, "sync-reset-third")
	settleUserSync(t, env)
	all := []string{env.viewer.Id, other.Id, third.Id}
	foreign := syncUsers(t, env, withCaller(env.ctx, other), "", 0).cursor

	for name, cursor := range map[string]string{
		"invalid cursor":            "not-a-cursor",
		"cursor of another account": foreign,
	} {
		t.Run(name, func(t *testing.T) {
			listing := syncUsers(t, env, ctx, cursor, 1)
			require.Equal(t, all, listing.ids())
			require.Equal(t, []bool{true, true, true}, listing.resets, "each response of a reset listing has reset")

			next := syncUsers(t, env, ctx, listing.cursor, 1)
			require.Empty(t, next.users)
			require.Equal(t, []bool{false}, next.resets)
		})
	}

	// The owner of the cursor can use it.
	own := syncUsers(t, env, withCaller(env.ctx, other), foreign, 1)
	require.Empty(t, own.users)
	require.Equal(t, []bool{false}, own.resets)
}

func TestListPresences(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	online := createSyncUser(t, env, "presence-online")
	hidden := createSyncUser(t, env, "presence-hidden")
	busy := createSyncUser(t, env, "presence-busy")
	away := createSyncUser(t, env, "presence-away")
	createSyncUser(t, env, "presence-offline")

	_, err := env.core.SetPresencePreference(env.ctx, hidden.Id, apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, "")
	require.NoError(t, err)
	_, err = env.core.SetPresencePreference(env.ctx, busy.Id, apiv1.PresenceStatus_PRESENCE_STATUS_DO_NOT_DISTURB, "")
	require.NoError(t, err)
	require.NoError(t, env.core.SetPresence(env.ctx, online.Id, core.PresenceStatusOnline))
	require.NoError(t, env.core.SetPresence(env.ctx, hidden.Id, core.PresenceStatusOnline))
	require.NoError(t, env.core.SetPresence(env.ctx, busy.Id, core.PresenceStatusOnline))
	// The hub applies liveness records in order. When it shows this last
	// record, it has applied the records of the other users.
	require.NoError(t, env.core.SetPresence(env.ctx, away.Id, core.PresenceStatusAway))

	want := map[string]apiv1.PresenceStatus{
		online.Id: apiv1.PresenceStatus_PRESENCE_STATUS_ONLINE,
		busy.Id:   apiv1.PresenceStatus_PRESENCE_STATUS_DO_NOT_DISTURB,
		away.Id:   apiv1.PresenceStatus_PRESENCE_STATUS_AWAY,
	}
	var got []*apiv1.UserPresence
	require.Eventually(t, func() bool {
		resp, err := env.users.ListPresences(ctx, connect.NewRequest(&apiv1.ListPresencesRequest{}))
		require.NoError(t, err)
		got = resp.Msg.GetPresences()
		for _, presence := range got {
			if presence.GetUserId() == away.Id {
				return true
			}
		}
		return false
	}, 10*time.Second, 10*time.Millisecond)

	gotByID := make(map[string]apiv1.PresenceStatus, len(got))
	var ids []string
	for _, presence := range got {
		gotByID[presence.GetUserId()] = presence.GetStatus()
		ids = append(ids, presence.GetUserId())
	}
	require.Equal(t, want, gotByID, "a user who appears offline and an offline user are not in the list")
	require.IsIncreasing(t, ids, "presences are in user ID order")

	// The list agrees with the presence that the directory rows show.
	listing := syncUsers(t, env, ctx, "", 0)
	require.Equal(t, apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, listing.member(t, hidden.Id).GetUser().GetPresenceStatus())
	require.Equal(t, apiv1.PresenceStatus_PRESENCE_STATUS_AWAY, listing.member(t, away.Id).GetUser().GetPresenceStatus())
}
