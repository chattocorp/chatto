package core

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/chattocorp/chatto/cli/internal/config"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

// seedGroupID returns the seed group that a fresh test core creates at boot.
func seedGroupID(t *testing.T, ctx context.Context, c *ChattoCore) string {
	t.Helper()
	groups, err := c.ListRoomGroupsOrdered(ctx, KindChannel)
	require.NoError(t, err)
	require.NotEmpty(t, groups)
	return groups[0].Id
}

// requireRoomWithoutGroup checks the room read model and every group layout.
func requireRoomWithoutGroup(t *testing.T, ctx context.Context, c *ChattoCore, roomID string) {
	t.Helper()
	room, err := c.GetRoom(ctx, KindChannel, roomID)
	require.NoError(t, err)
	require.Empty(t, room.GetGroupId())
	groups, err := c.ListRoomGroupsOrdered(ctx, KindChannel)
	require.NoError(t, err)
	for _, group := range groups {
		require.NotContains(t, group.GetRoomIds(), roomID, "group %s", group.GetId())
	}
}

func TestCreateRoomWithoutGroupRequiresServerScopeRoomCreate(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	lobby := seedGroupID(t, ctx, c)
	groupCreator := mustCreateUser(t, ctx, c, SystemActorID, "group-creator", "Group Creator", "password123")
	serverCreator := mustCreateUser(t, ctx, c, SystemActorID, "server-creator", "Server Creator", "password123")
	require.NoError(t, c.GrantUserGroupPermission(ctx, SystemActorID, lobby, groupCreator.Id, PermRoomCreate))
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, serverCreator.Id, PermRoomCreate))

	_, err := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: groupCreator.Id, Name: "no-group-denied"})
	require.ErrorIs(t, err, ErrPermissionDenied)

	grouped, err := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: groupCreator.Id, GroupID: lobby, Name: "grouped"})
	require.NoError(t, err)
	require.Equal(t, lobby, grouped.GetGroupId())

	room, err := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: serverCreator.Id, Name: "no-group", Private: true})
	require.NoError(t, err)
	require.Empty(t, room.GetGroupId())
	requireRoomWithoutGroup(t, ctx, c, room.Id)
	require.True(t, c.roomModel.hasExplicitRoomMembership(room.Id, serverCreator.Id))
}

func TestCreateRoomEmptyGroupKeepsDefaultGroupForInternalCallers(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	lobby := seedGroupID(t, ctx, c)

	defaulted := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, "", "defaulted", "")
	require.Equal(t, lobby, defaulted.GetGroupId())

	ungrouped := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, "", "ungrouped", "", WithoutRoomGroup())
	requireRoomWithoutGroup(t, ctx, c, ungrouped.Id)
}

func TestAdminRemoveRoomFromGroup(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	lobby := seedGroupID(t, ctx, c)
	room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, lobby, "removable", "")
	groupManager := mustCreateUser(t, ctx, c, SystemActorID, "group-manager", "Group Manager", "password123")
	serverManager := mustCreateUser(t, ctx, c, SystemActorID, "server-manager", "Server Manager", "password123")
	require.NoError(t, c.GrantUserGroupPermission(ctx, SystemActorID, lobby, groupManager.Id, PermRoomManage))
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, serverManager.Id, PermRoomManage))

	// The source group alone is not enough: "no group" resolves at server scope.
	_, err := c.RoomLayout().AdminRemoveRoomFromGroup(ctx, groupManager.Id, room.Id)
	require.ErrorIs(t, err, ErrPermissionDenied)
	got, err := c.GetRoom(ctx, KindChannel, room.Id)
	require.NoError(t, err)
	require.Equal(t, lobby, got.GetGroupId())

	removed, err := c.RoomLayout().AdminRemoveRoomFromGroup(ctx, serverManager.Id, room.Id)
	require.NoError(t, err)
	require.Empty(t, removed.GetGroupId())
	requireRoomWithoutGroup(t, ctx, c, room.Id)

	// Removing again is a no-op and appends nothing.
	before := eventStreamMsgCount(t, c)
	_, err = c.RoomLayout().AdminRemoveRoomFromGroup(ctx, serverManager.Id, room.Id)
	require.NoError(t, err)
	require.Equal(t, before, eventStreamMsgCount(t, c))

	// A room without a group can be assigned again.
	_, err = c.RoomLayout().AdminMoveRoomToGroup(ctx, serverManager.Id, room.Id, lobby)
	require.NoError(t, err)
	got, err = c.GetRoom(ctx, KindChannel, room.Id)
	require.NoError(t, err)
	require.Equal(t, lobby, got.GetGroupId())
}

func TestRoomWithoutGroupResolvesPermissionsFromServerScope(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	lobby := seedGroupID(t, ctx, c)
	room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, lobby, "scoped", "")
	viewer := mustCreateUser(t, ctx, c, SystemActorID, "scope-viewer", "Scope Viewer", "password123")
	require.NoError(t, c.GrantServerPermission(ctx, SystemActorID, RoleEveryone, PermRoomList))
	require.NoError(t, c.DenyGroupPermission(ctx, SystemActorID, lobby, RoleEveryone, PermRoomList))

	canSee, err := c.CanSeeRoom(ctx, viewer.Id, KindChannel, room.Id)
	require.NoError(t, err)
	require.False(t, canSee, "group deny applies while the room is in the group")

	require.NoError(t, c.roomLayout.MoveRoomToGroup(ctx, SystemActorID, room.Id, ""))
	canSee, err = c.CanSeeRoom(ctx, viewer.Id, KindChannel, room.Id)
	require.NoError(t, err)
	require.True(t, canSee, "server allow applies without a group")
}

func TestRoomWithoutGroupInheritsServerNotificationPolicy(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	lobby := seedGroupID(t, ctx, c)
	user := mustCreateUser(t, ctx, c, SystemActorID, "policy-user", "Policy User", "password123")
	room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, lobby, "policy-room", "")
	_, err := c.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)

	model := c.NotificationPolicy()
	mask := &fieldmaskpb.FieldMask{Paths: []string{"reactions"}}
	update := func(scope NotificationPolicyScope, mode evtv1.NotificationDeliveryMode) {
		t.Helper()
		_, err := model.UpdateScopedNotificationPolicy(ctx, user.Id, scope, &evtv1.NotificationDeliveryModes{Reactions: mode.Enum()}, mask)
		require.NoError(t, err)
	}
	update(NotificationPolicyScope{Kind: NotificationPolicyScopeServer}, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF)
	update(NotificationPolicyScope{Kind: NotificationPolicyScopeRoomGroup, ID: lobby}, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION)
	roomScope := NotificationPolicyScope{Kind: NotificationPolicyScopeRoom, ID: room.Id}

	policy, err := model.GetScopedNotificationPolicy(ctx, user.Id, roomScope)
	require.NoError(t, err)
	require.Equal(t, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION, policy.Effective.GetReactions())

	require.NoError(t, c.roomLayout.MoveRoomToGroup(ctx, SystemActorID, room.Id, ""))
	policy, err = model.GetScopedNotificationPolicy(ctx, user.Id, roomScope)
	require.NoError(t, err)
	require.Equal(t, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF, policy.Effective.GetReactions())
}

// TestRoomsWithoutGroupSurviveRestart verifies that boot does not repair a
// room without a group, and does not seed a group on a server that has rooms.
func TestRoomsWithoutGroupSurviveRestart(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	cfg := config.CoreConfig{
		SecretKey: "test-core-secret",
		Assets:    config.AssetsConfig{SigningSecret: "test-signing-secret"},
	}
	start := func(t *testing.T, c *ChattoCore) func() {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- c.Run(ctx) }()
		bootCtx, bootCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer bootCancel()
		if err := c.WaitForBoot(bootCtx); err != nil {
			cancel()
			t.Fatalf("WaitForBoot: %v", err)
		}
		return func() {
			cancel()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("core.Run did not stop within timeout")
			}
		}
	}

	ctx := testContext(t)
	first, err := NewChattoCore(ctx, nc, cfg)
	require.NoError(t, err)
	stopFirst := start(t, first)
	lobby := seedGroupID(t, ctx, first)
	created := mustCreateRoom(t, ctx, first, SystemActorID, KindChannel, "", "created-without-group", "", WithoutRoomGroup())
	removed := mustCreateRoom(t, ctx, first, SystemActorID, KindChannel, lobby, "removed-from-group", "")
	if err := first.roomLayout.MoveRoomToGroup(ctx, SystemActorID, removed.Id, ""); err != nil {
		stopFirst()
		t.Fatalf("remove room from group: %v", err)
	}
	// With every room out of it, the seed group can go too.
	if err := first.roomLayout.DeleteRoomGroup(ctx, SystemActorID, lobby); err != nil {
		stopFirst()
		t.Fatalf("delete seed group: %v", err)
	}
	eventsBeforeRestart := eventStreamMsgCount(t, first)
	stopFirst()

	second, err := NewChattoCore(ctx, nc, cfg)
	require.NoError(t, err)
	stopSecond := start(t, second)
	defer stopSecond()
	require.Equal(t, eventsBeforeRestart, eventStreamMsgCount(t, second), "boot must append no events")
	groups, err := second.ListRoomGroupsOrdered(ctx, KindChannel)
	require.NoError(t, err)
	require.Empty(t, groups)
	requireRoomWithoutGroup(t, ctx, second, created.Id)
	requireRoomWithoutGroup(t, ctx, second, removed.Id)
}
