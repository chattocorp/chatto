package core

import (
	"slices"
	"strings"

	"github.com/chattocorp/chatto/pkg/events/table"
)

type roomUserKey struct{ roomID, userID string }

type roomUserRow interface{ roomUserKey() roomUserKey }

// roomUserTable holds one row per user in each room under the projection lock.
type roomUserTable[R roomUserRow] struct {
	*table.Table[roomUserKey, R]
	byRoom *table.Index[string, R]
}

func newRoomUserTable[R roomUserRow]() roomUserTable[R] {
	t := table.New(R.roomUserKey)
	return roomUserTable[R]{
		Table:  t,
		byRoom: table.NewIndex(t, func(row R) (string, bool) { return row.roomUserKey().roomID, true }),
	}
}

func (t roomUserTable[R]) deleteRoom(roomID string) {
	for row := range t.byRoom.Find(roomID) {
		t.Delete(row.roomUserKey())
	}
}

// snapshotRows preserves the user ID order of the snapshot codecs.
func (t roomUserTable[R]) snapshotRows(roomID string) []R {
	return slices.SortedFunc(t.byRoom.Find(roomID), func(a, b R) int {
		return strings.Compare(a.roomUserKey().userID, b.roomUserKey().userID)
	})
}
