package core

import (
	"context"
	"testing"

	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"github.com/stretchr/testify/require"
)

// The functions in this file create the data that a test starts from. Each
// one fails the test when the operation fails. Thus, a later step cannot use
// a nil result, and the test output shows the cause.

// mustCreateUser creates a user.
func mustCreateUser(t testing.TB, ctx context.Context, core *ChattoCore, actorID, login, displayName, password string) *readmodel.User {
	t.Helper()
	user, err := core.CreateUser(ctx, actorID, login, displayName, password)
	require.NoError(t, err, "create user %q", login)
	return user
}

// mustCreateRoom creates a room.
func mustCreateRoom(t testing.TB, ctx context.Context, core *ChattoCore, actorID string, kind RoomKind, groupID, name, description string, opts ...CreateRoomOption) *readmodel.Room {
	t.Helper()
	room, err := core.CreateRoom(ctx, actorID, kind, groupID, name, description, opts...)
	require.NoError(t, err, "create room %q", name)
	return room
}

// mustCreateRoomGroup creates a room group.
func mustCreateRoomGroup(t testing.TB, ctx context.Context, core *ChattoCore, actorID, name, description string) *readmodel.RoomGroup {
	t.Helper()
	group, err := core.roomLayout.CreateRoomGroup(ctx, actorID, name, description)
	require.NoError(t, err, "create room group %q", name)
	return group
}
