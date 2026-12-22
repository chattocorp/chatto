package core

import (
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

func TestAdminRoomLayoutManagementAuthorization(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	actor, err := core.CreateUser(ctx, SystemActorID, "admin-layout-actor", "Admin Layout Actor", "password")
	if err != nil {
		t.Fatalf("CreateUser actor: %v", err)
	}
	groups, err := core.ListRoomGroupsOrdered(ctx, KindChannel)
	if err != nil {
		t.Fatalf("ListRoomGroupsOrdered: %v", err)
	}
	if len(groups) == 0 {
		t.Fatal("expected seeded room group")
	}
	sourceGroupID := groups[0].Id

	if _, err := core.RoomLayout().AdminCreateRoomGroup(ctx, actor.Id, "Managed", ""); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("AdminCreateRoomGroup without room.manage error = %v, want ErrPermissionDenied", err)
	}
	if err := core.GrantUserPermission(ctx, SystemActorID, actor.Id, PermRoomManage); err != nil {
		t.Fatalf("GrantUserPermission room.manage: %v", err)
	}
	targetGroup, err := core.RoomLayout().AdminCreateRoomGroup(ctx, actor.Id, "Managed", "")
	if err != nil {
		t.Fatalf("AdminCreateRoomGroup with room.manage: %v", err)
	}
	if err := core.ClearUserPermissionState(ctx, SystemActorID, actor.Id, PermRoomManage); err != nil {
		t.Fatalf("ClearUserPermissionState room.manage: %v", err)
	}

	if _, err := core.RoomLayout().AdminCreateSidebarLink(ctx, actor.Id, sourceGroupID, "Docs", "/docs"); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("AdminCreateSidebarLink without source room.manage error = %v, want ErrPermissionDenied", err)
	}
	if err := core.GrantGroupPermission(ctx, SystemActorID, sourceGroupID, RoleEveryone, PermRoomManage); err != nil {
		t.Fatalf("GrantGroupPermission source room.manage: %v", err)
	}
	link, err := core.RoomLayout().AdminCreateSidebarLink(ctx, actor.Id, sourceGroupID, "Docs", "/docs")
	if err != nil {
		t.Fatalf("AdminCreateSidebarLink with source room.manage: %v", err)
	}

	if _, err := core.RoomLayout().AdminMoveSidebarLinkToGroup(ctx, actor.Id, link.Id, targetGroup.Id); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("AdminMoveSidebarLinkToGroup without target room.manage error = %v, want ErrPermissionDenied", err)
	}
	if err := core.GrantGroupPermission(ctx, SystemActorID, targetGroup.Id, RoleEveryone, PermRoomManage); err != nil {
		t.Fatalf("GrantGroupPermission target room.manage: %v", err)
	}
	movedLink, err := core.RoomLayout().AdminMoveSidebarLinkToGroup(ctx, actor.Id, link.Id, targetGroup.Id)
	if err != nil {
		t.Fatalf("AdminMoveSidebarLinkToGroup with source and target room.manage: %v", err)
	}
	if movedLink.GetId() != link.Id {
		t.Fatalf("moved link id = %q, want %q", movedLink.GetId(), link.Id)
	}

	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, sourceGroupID, "layout-managed-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	movedRoom, err := core.RoomLayout().AdminMoveRoomToGroup(ctx, actor.Id, room.Id, targetGroup.Id)
	if err != nil {
		t.Fatalf("AdminMoveRoomToGroup with source and target room.manage: %v", err)
	}
	if movedRoom.GetGroupId() != targetGroup.Id {
		t.Fatalf("moved room group = %q, want %q", movedRoom.GetGroupId(), targetGroup.Id)
	}
}

func TestAdminRelativeRoomLayoutMoves(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	actor, err := core.CreateUser(ctx, SystemActorID, "relative-layout-actor", "Relative Layout Actor", "password")
	if err != nil {
		t.Fatalf("CreateUser actor: %v", err)
	}
	if err := core.GrantUserPermission(ctx, SystemActorID, actor.Id, PermRoomManage); err != nil {
		t.Fatalf("GrantUserPermission room.manage: %v", err)
	}
	first, err := core.RoomLayout().AdminCreateRoomGroup(ctx, actor.Id, "Relative First", "")
	if err != nil {
		t.Fatalf("AdminCreateRoomGroup first: %v", err)
	}
	second, err := core.RoomLayout().AdminCreateRoomGroup(ctx, actor.Id, "Relative Second", "")
	if err != nil {
		t.Fatalf("AdminCreateRoomGroup second: %v", err)
	}
	third, err := core.RoomLayout().AdminCreateRoomGroup(ctx, actor.Id, "Relative Third", "")
	if err != nil {
		t.Fatalf("AdminCreateRoomGroup third: %v", err)
	}
	if err := core.RoomLayout().AdminMoveRoomGroup(ctx, actor.Id, third.Id, first.Id); err != nil {
		t.Fatalf("AdminMoveRoomGroup: %v", err)
	}
	groups, err := core.ListRoomGroupsOrdered(ctx, KindChannel)
	if err != nil {
		t.Fatalf("ListRoomGroupsOrdered: %v", err)
	}
	groupIDs := make([]string, 0, len(groups))
	for _, group := range groups {
		groupIDs = append(groupIDs, group.Id)
	}
	if slices.Index(groupIDs, third.Id)+1 != slices.Index(groupIDs, first.Id) {
		t.Fatalf("group order = %v, want %s immediately before %s", groupIDs, third.Id, first.Id)
	}

	if err := core.ClearUserPermissionState(ctx, SystemActorID, actor.Id, PermRoomManage); err != nil {
		t.Fatalf("ClearUserPermissionState room.manage: %v", err)
	}
	for _, groupID := range []string{first.Id, second.Id} {
		if err := core.GrantGroupPermission(ctx, SystemActorID, groupID, RoleEveryone, PermRoomManage); err != nil {
			t.Fatalf("GrantGroupPermission(%s): %v", groupID, err)
		}
	}

	movingRoom, err := core.CreateRoom(ctx, SystemActorID, KindChannel, first.Id, "relative-moving-room", "")
	if err != nil {
		t.Fatalf("CreateRoom moving: %v", err)
	}
	firstTargetRoom, err := core.CreateRoom(ctx, SystemActorID, KindChannel, second.Id, "relative-target-first", "")
	if err != nil {
		t.Fatalf("CreateRoom first target: %v", err)
	}
	secondTargetRoom, err := core.CreateRoom(ctx, SystemActorID, KindChannel, second.Id, "relative-target-second", "")
	if err != nil {
		t.Fatalf("CreateRoom second target: %v", err)
	}
	link, err := core.RoomLayout().AdminCreateSidebarLink(ctx, actor.Id, first.Id, "Relative docs", "/relative-docs")
	if err != nil {
		t.Fatalf("AdminCreateSidebarLink: %v", err)
	}

	roomRef := &evtv1.SidebarGroupEntry{Kind: evtv1.SidebarGroupEntry_ROOM, Id: movingRoom.Id}
	beforeSecond := &evtv1.SidebarGroupEntry{Kind: evtv1.SidebarGroupEntry_ROOM, Id: secondTargetRoom.Id}
	if _, err := core.RoomLayout().AdminMoveSidebarItem(ctx, actor.Id, roomRef, second.Id, beforeSecond); err != nil {
		t.Fatalf("AdminMoveSidebarItem room across groups: %v", err)
	}
	target, err := core.GetRoomGroup(ctx, second.Id)
	if err != nil {
		t.Fatalf("GetRoomGroup target: %v", err)
	}
	wantTargetOrder := []string{
		"room:" + firstTargetRoom.Id,
		"room:" + movingRoom.Id,
		"room:" + secondTargetRoom.Id,
	}
	if got := sidebarEntryKeys(target.GetEntries()); !slices.Equal(got, wantTargetOrder) {
		t.Fatalf("target order = %v, want %v", got, wantTargetOrder)
	}

	linkRef := &evtv1.SidebarGroupEntry{Kind: evtv1.SidebarGroupEntry_SIDEBAR_LINK, Id: link.Id}
	beforeFirst := &evtv1.SidebarGroupEntry{Kind: evtv1.SidebarGroupEntry_ROOM, Id: firstTargetRoom.Id}
	if _, err := core.RoomLayout().AdminMoveSidebarItem(ctx, actor.Id, linkRef, second.Id, beforeFirst); err != nil {
		t.Fatalf("AdminMoveSidebarItem link across groups: %v", err)
	}
	target, err = core.GetRoomGroup(ctx, second.Id)
	if err != nil {
		t.Fatalf("GetRoomGroup target after link move: %v", err)
	}
	wantTargetOrder = append([]string{"link:" + link.Id}, wantTargetOrder...)
	if got := sidebarEntryKeys(target.GetEntries()); !slices.Equal(got, wantTargetOrder) {
		t.Fatalf("target order after link move = %v, want %v", got, wantTargetOrder)
	}

	secondTargetRef := &evtv1.SidebarGroupEntry{Kind: evtv1.SidebarGroupEntry_ROOM, Id: secondTargetRoom.Id}
	if _, err := core.RoomLayout().AdminMoveSidebarItem(ctx, actor.Id, secondTargetRef, second.Id, beforeFirst); err != nil {
		t.Fatalf("AdminMoveSidebarItem within group: %v", err)
	}
	wantTargetOrder = []string{
		"link:" + link.Id,
		"room:" + secondTargetRoom.Id,
		"room:" + firstTargetRoom.Id,
		"room:" + movingRoom.Id,
	}
	target, err = core.GetRoomGroup(ctx, second.Id)
	if err != nil {
		t.Fatalf("GetRoomGroup target after intra-group move: %v", err)
	}
	if got := sidebarEntryKeys(target.GetEntries()); !slices.Equal(got, wantTargetOrder) {
		t.Fatalf("target order after intra-group move = %v, want %v", got, wantTargetOrder)
	}

	if err := core.DenyGroupPermission(ctx, SystemActorID, second.Id, RoleEveryone, PermRoomManage); err != nil {
		t.Fatalf("DenyGroupPermission target room.manage: %v", err)
	}
	if _, err := core.RoomLayout().AdminMoveSidebarItem(ctx, actor.Id, linkRef, second.Id, beforeSecond); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("no-op placement after authorization loss error = %v, want ErrPermissionDenied", err)
	}
}

func sidebarEntryKeys(entries []*evtv1.SidebarGroupEntry) []string {
	keys := make([]string, 0, len(entries))
	for _, entry := range entries {
		keys = append(keys, sidebarEntryKey(entry))
	}
	return keys
}

func TestAdminRoomGroupLayoutAuthority(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	layout := c.RoomLayout()
	user := mustCreateUser(t, ctx, c, SystemActorID, "group-layout-manager", "Manager", "password")
	group, err := layout.CreateRoomGroup(ctx, SystemActorID, "Managed", "")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, group.Id, "managed", "")
	require.NoError(t, err)
	_, err = c.RoomMemberships().JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	noAccess := func() {
		t.Helper()
		result, err := layout.GetRoomGroupLayout(ctx, user.Id, group.Id)
		require.ErrorIs(t, err, ErrPermissionDenied)
		require.Nil(t, result)
	}
	noAccess()
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, user.Id, PermRoomManage))
	noAccess()
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, user.Id, PermRoomManage))
	read, err := layout.GetRoomGroupLayout(ctx, user.Id, group.Id)
	require.NoError(t, err)
	require.True(t, read.CanManageRoom[room.Id])
	require.NoError(t, c.DenyGroupPermission(ctx, SystemActorID, group.Id, RoleEveryone, PermRoomManage))
	noAccess()
}

func TestAdminRoomGroupLayoutLegacyDeletion(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	layout := c.RoomLayout()
	user := mustCreateUser(t, ctx, c, SystemActorID, "legacy-layout", "Manager", "password")
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, user.Id, PermRoomManage))
	group, err := layout.CreateRoomGroup(ctx, SystemActorID, "Legacy", "")
	require.NoError(t, err)
	link, err := layout.CreateSidebarLink(ctx, SystemActorID, group.Id, "Docs", "/docs")
	require.NoError(t, err)
	deleted, err := c.CreateRoom(ctx, SystemActorID, KindChannel, group.Id, "deleted", "")
	require.NoError(t, err)
	kept, err := c.CreateRoom(ctx, SystemActorID, KindChannel, group.Id, "kept", "")
	require.NoError(t, err)
	// Reproduce a deletion committed before the group removal (ADR-086).
	deleteCatalogRoomOnly(t, ctx, c, deleted.Id)
	before, err := c.EventPublisher.LastStreamSeq(ctx)
	require.NoError(t, err)
	result, err := layout.GetRoomGroupLayout(ctx, user.Id, group.Id)
	require.NoError(t, err)
	require.Equal(t, []string{"link:" + link.Id, "room:" + kept.Id}, sidebarEntryKeys(result.Group.Entries))
	require.Equal(t, []string{kept.Id}, result.Group.RoomIds)
	require.Len(t, result.RoomsByID, 1)
	require.True(t, result.CanManageRoom[kept.Id])
	stored, err := layout.GetRoomGroup(ctx, group.Id)
	require.NoError(t, err)
	require.Equal(t, []string{"link:" + link.Id, "room:" + deleted.Id, "room:" + kept.Id}, sidebarEntryKeys(stored.Entries))
	after, err := c.EventPublisher.LastStreamSeq(ctx)
	require.NoError(t, err)
	require.Equal(t, before, after)

	require.NoError(t, c.ensureChannelRoomsAreInAGroup(ctx))
	stored, err = layout.GetRoomGroup(ctx, group.Id)
	require.NoError(t, err)
	require.Equal(t, result.Group.RoomIds, stored.RoomIds)
	require.Equal(t, sidebarEntryKeys(result.Group.Entries), sidebarEntryKeys(stored.Entries))
	require.Empty(t, layout.rooms.roomGroupForRoom(deleted.Id))
	require.ErrorIs(t, layout.AdminDeleteRoomGroup(ctx, user.Id, group.Id), ErrRoomGroupHasRooms)

	// A group with only a stale reference cannot be deleted until repair.
	require.NoError(t, layout.DeleteSidebarLink(ctx, SystemActorID, link.Id))
	deleteCatalogRoomOnly(t, ctx, c, kept.Id)
	result, err = layout.GetRoomGroupLayout(ctx, user.Id, group.Id)
	require.NoError(t, err)
	require.Empty(t, result.Group.Entries)
	require.ErrorIs(t, layout.AdminDeleteRoomGroup(ctx, user.Id, group.Id), ErrRoomGroupHasRooms)
	require.NoError(t, c.ensureChannelRoomsAreInAGroup(ctx))
	require.NoError(t, layout.AdminDeleteRoomGroup(ctx, user.Id, group.Id))
}

func TestAdminRoomGroupLayoutRejectsWrongKind(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	layout := c.RoomLayout()
	user := mustCreateUser(t, ctx, c, SystemActorID, "layout-manager", "Manager", "password")
	peer := mustCreateUser(t, ctx, c, SystemActorID, "layout-peer", "Peer", "password")
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, user.Id, PermRoomManage))
	group, err := layout.CreateRoomGroup(ctx, SystemActorID, "Invalid", "")
	require.NoError(t, err)
	dm, _, err := c.FindOrCreateDM(ctx, user.Id, []string{peer.Id})
	require.NoError(t, err)
	_, err = layout.appendGroupLayoutMutation(ctx, evtstream.GroupAggregate(group.Id), newEvent(SystemActorID, roomAddedToGroupEvent(group.Id, dm.Id)), func() error { return nil })
	require.NoError(t, err)
	require.NoError(t, c.ensureChannelRoomsAreInAGroup(ctx))
	require.Equal(t, group.Id, layout.rooms.roomGroupForRoom(dm.Id))
	result, err := layout.GetRoomGroupLayout(ctx, user.Id, group.Id)
	require.ErrorContains(t, err, "non-channel")
	require.Nil(t, result)
}
