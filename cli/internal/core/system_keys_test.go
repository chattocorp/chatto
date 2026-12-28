package core

import (
	"testing"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/stretchr/testify/require"
)

func TestSystemKeyPrivateHistory(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	system := authctx.WithSystem(ctx, "archive")
	sender := mustCreateUser(t, ctx, c, SystemActorID, "sender", "Sender", "password123")
	recipient := mustCreateUser(t, ctx, c, SystemActorID, "recipient", "Recipient", "password123")
	groupID := seedLobbyID(t, c)
	for _, perm := range []Permission{PermRoomCreate, PermRoomInvite} {
		require.NoError(t, c.GrantGroupPermission(ctx, SystemActorID, groupID, RoleEveryone, perm))
	}
	room, err := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: sender.Id, GroupID: groupID, Private: true})
	require.NoError(t, err)
	old, err := c.PostMessage(ctx, KindChannel, room.Id, sender.Id, "before", nil, "", "", nil, false)
	require.NoError(t, err)
	reads := c.RoomTimelineReads()
	_, err = reads.GetMessage(ctx, recipient.Id, room.Id, old.Id)
	require.Error(t, err)
	_, err = reads.GetMessage(ctx, SystemActorID, room.Id, old.Id)
	require.Error(t, err)
	invitation, err := c.RoomInvitations().Create(ctx, sender.Id, room.Id, recipient.Id, false)
	require.NoError(t, err)
	_, err = c.RoomInvitations().Respond(ctx, recipient.Id, invitation.ID, true)
	require.NoError(t, err)
	batch, err := reads.BatchGetMessages(ctx, recipient.Id, room.Id, []string{old.Id})
	require.NoError(t, err)
	require.Empty(t, batch.Events)
	require.NoError(t, c.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermMessageRead))
	_, err = reads.GetMessage(ctx, sender.Id, room.Id, old.Id)
	require.Error(t, err)
	one, err := reads.GetMessage(system, SystemActorID, room.Id, old.Id)
	require.NoError(t, err)
	require.Equal(t, old.Id, one.Event.Id)
	batch, err = reads.BatchGetMessages(system, SystemActorID, room.Id, []string{old.Id, "missing"})
	require.NoError(t, err)
	require.Len(t, batch.Events, 1)
}

func TestAnonymousRequestsCannotUseOwnerEntitlements(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	owner := mustCreateUser(t, ctx, c, SystemActorID, "testowner", "Test Owner", "password123")
	require.NoError(t, c.AssignServerRole(ctx, SystemActorID, owner.Id, RoleOwner))
	allowed, err := c.HasServerPermission(ctx, owner.Id, PermServerManage)
	require.NoError(t, err)
	require.True(t, allowed)
	allowed, err = c.HasServerPermission(authctx.WithAnonymous(ctx), owner.Id, PermServerManage)
	require.NoError(t, err)
	require.False(t, allowed)
}
