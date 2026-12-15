package core

import (
	"context"
	"testing"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/testutil"

	"github.com/stretchr/testify/require"
)

// seedGroups returns the IDs of the seed "Lobby" and "Conversations" groups.
func seedGroups(t *testing.T, core *ChattoCore) (lobbyID, conversationsID string) {
	t.Helper()
	groups, err := core.ListRoomGroupsOrdered(testContext(t), KindChannel)
	require.NoError(t, err)
	for _, group := range groups {
		switch group.GetName() {
		case SeedDefaultRoomGroupName:
			lobbyID = group.GetId()
		case SeedConversationsRoomGroupName:
			conversationsID = group.GetId()
		}
	}
	require.NotEmpty(t, lobbyID, "seed Lobby group")
	require.NotEmpty(t, conversationsID, "seed Conversations group")
	return lobbyID, conversationsID
}

func TestSeedRoomGroups_ConversationsAllowsEveryoneToCreateRooms(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	lobbyID, conversationsID := seedGroups(t, core)

	grants, denials, err := core.GetGroupRolePermissions(ctx, conversationsID, RoleEveryone)
	require.NoError(t, err)
	require.Equal(t, []Permission{PermRoomCreate}, grants)
	require.Empty(t, denials)

	member := mustCreateUser(t, ctx, core, SystemActorID, "seed-member", "Member", "password")
	canCreate, err := core.CanCreateRoom(ctx, member.Id, KindChannel, conversationsID)
	require.NoError(t, err)
	require.True(t, canCreate, "members can create rooms in Conversations")

	canCreate, err = core.CanCreateRoom(ctx, member.Id, KindChannel, lobbyID)
	require.NoError(t, err)
	require.False(t, canCreate, "the Conversations grant does not apply to Lobby")
}

func TestSeedRoomGroups_OnlyWhenNoGroupsExist(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	_, conversationsID := seedGroups(t, core)

	// An operator deletes Conversations. The next boot does not create it
	// again, because the server has a group (ADR-113).
	require.NoError(t, core.roomLayout.DeleteRoomGroup(ctx, SystemActorID, conversationsID))
	require.NoError(t, core.ensureChannelRoomsAreInAGroup(ctx))

	groups, err := core.ListRoomGroupsOrdered(ctx, KindChannel)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, SeedDefaultRoomGroupName, groups[0].GetName())
}

func TestSeedRoomGroups_AfterAllGroupsDeletedCreatesOnlyLobby(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	lobbyID, conversationsID := seedGroups(t, core)

	// The server has group history but no group. It gets "Lobby" again, but
	// no "Conversations" and no new everyone grant (ADR-113).
	require.NoError(t, core.roomLayout.DeleteRoomGroup(ctx, SystemActorID, conversationsID))
	require.NoError(t, core.roomLayout.DeleteRoomGroup(ctx, SystemActorID, lobbyID))
	require.NoError(t, core.ensureChannelRoomsAreInAGroup(ctx))

	groups, err := core.ListRoomGroupsOrdered(ctx, KindChannel)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, SeedDefaultRoomGroupName, groups[0].GetName())
	grants, _, err := core.GetGroupRolePermissions(ctx, groups[0].GetId(), RoleEveryone)
	require.NoError(t, err)
	require.Empty(t, grants)
}

// Replicas that boot a fresh server at the same time commit one seed only.
func TestSeedRoomGroups_ConcurrentFreshBootsSeedOnce(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	cfg := config.CoreConfig{
		SecretKey: "test-core-secret",
		Assets:    config.AssetsConfig{SigningSecret: "test-signing-secret"},
	}
	ctx := testContext(t)
	first, err := NewChattoCore(ctx, newReplicaConn(t, ns), cfg)
	require.NoError(t, err)
	second, err := NewChattoCore(ctx, newReplicaConn(t, ns), cfg)
	require.NoError(t, err)

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 2)
	for _, replica := range []*ChattoCore{first, second} {
		go func() { done <- replica.Run(runCtx) }()
	}
	t.Cleanup(func() {
		cancel()
		for range 2 {
			<-done
		}
	})
	require.NoError(t, first.WaitForBoot(ctx))
	require.NoError(t, second.WaitForBoot(ctx))

	for _, replica := range []*ChattoCore{first, second} {
		groups, err := replica.ListRoomGroupsOrdered(ctx, KindChannel)
		require.NoError(t, err)
		names := make([]string, 0, len(groups))
		for _, group := range groups {
			names = append(names, group.GetName())
		}
		require.Equal(t, []string{SeedDefaultRoomGroupName, SeedConversationsRoomGroupName}, names)
	}
}
