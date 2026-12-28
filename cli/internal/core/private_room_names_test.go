package core

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPrivateRoomNames covers the name rule from FDR-019: public channel rooms
// need a unique name, and private rooms can have no name or a shared name.
func TestPrivateRoomNames(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	creator := mustCreateUser(t, ctx, c, SystemActorID, "private-name-creator", "Creator", "password123")
	private := func(o *createRoomOptions) { o.private = true }
	createPrivate := func(name string) error {
		_, err := c.CreateRoom(ctx, creator.Id, KindChannel, "", name, "", private)
		return err
	}

	public := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, "", "Family", "")

	// A private room can have no name, also more than once.
	require.NoError(t, createPrivate(""))
	require.NoError(t, createPrivate("   "))
	// A private room can share a name with a public or a private room.
	require.NoError(t, createPrivate("family"))
	require.NoError(t, createPrivate("Family"))

	// A public room still needs a name, and private names do not block it.
	_, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "", "")
	require.Error(t, err)
	mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, "", "Friends", "")
	require.NoError(t, createPrivate("Secret"))
	mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, "", "secret", "")
	_, err = c.CreateRoom(ctx, SystemActorID, KindChannel, "", "FAMILY", "")
	require.ErrorIs(t, err, ErrRoomNameExists)

	// A private room can remove its name and take a name that a public room has.
	room, err := c.CreateRoom(ctx, creator.Id, KindChannel, "", "Book club", "", private)
	require.NoError(t, err)
	managerID := newRoomManagerForTest(t, ctx, c, "private-name-manager", room.Id)
	rename := func(roomID, name string) error {
		_, err := c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: managerID, RoomID: roomID, Name: new(name)})
		return err
	}
	require.NoError(t, rename(room.Id, ""))
	got, err := c.GetRoom(ctx, KindChannel, room.Id)
	require.NoError(t, err)
	require.Empty(t, got.Name)
	require.NoError(t, rename(room.Id, "Friends"))

	// A public room cannot remove its name or take another public room's name.
	publicManagerID := newRoomManagerForTest(t, ctx, c, "public-name-manager", public.Id)
	_, err = c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: publicManagerID, RoomID: public.Id, Name: new("")})
	require.ErrorIs(t, err, ErrInvalidArgument)
	_, err = c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: publicManagerID, RoomID: public.Id, Name: new("friends")})
	require.ErrorIs(t, err, ErrRoomNameExists)
	// A public room can take a name that only private rooms have.
	_, err = c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: publicManagerID, RoomID: public.Id, Name: new("Book club")})
	require.NoError(t, err)
}
