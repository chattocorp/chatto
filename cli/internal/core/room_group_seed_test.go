package core

import (
	"context"
	"testing"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/testutil"

	"github.com/stretchr/testify/require"
)

// seedLobbyID returns the ID of the seed "Lobby" group.
func seedLobbyID(t *testing.T, core *ChattoCore) string {
	t.Helper()
	groups, err := core.ListRoomGroupsOrdered(testContext(t), KindChannel)
	require.NoError(t, err)
	for _, group := range groups {
		if group.GetName() == SeedDefaultRoomGroupName {
			return group.GetId()
		}
	}
	t.Fatal("seed Lobby group not found")
	return ""
}

// A fresh server gets only "Lobby". Conversations need no group (ADR-134).
func TestSeedRoomGroups_FreshServerGetsOnlyLobby(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	groups, err := core.ListRoomGroupsOrdered(ctx, KindChannel)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, SeedDefaultRoomGroupName, groups[0].GetName())
	grants, _, err := core.GetGroupRolePermissions(ctx, groups[0].GetId(), RoleEveryone)
	require.NoError(t, err)
	require.Empty(t, grants)
}

func TestSeedRoomGroups_AfterAllGroupsDeletedCreatesLobbyAgain(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	lobbyID := seedLobbyID(t, core)

	require.NoError(t, core.roomLayout.DeleteRoomGroup(ctx, SystemActorID, lobbyID))
	require.NoError(t, core.ensureChannelRoomsAreInAGroup(ctx))

	groups, err := core.ListRoomGroupsOrdered(ctx, KindChannel)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, SeedDefaultRoomGroupName, groups[0].GetName())
	require.NotEqual(t, lobbyID, groups[0].GetId())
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
		require.Equal(t, []string{SeedDefaultRoomGroupName}, names)
	}
}
