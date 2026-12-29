package core

import (
	"context"
	"sort"
)

// ListRoomThreads returns one page of the established threads of a room.
// The viewer must be a room member with message.read, or with
// message.read-interactions for each returned thread. The result applies the
// read modes and the private-room history boundary of thread reads, and omits
// threads whose root message was retracted or is unavailable. Threads are
// sorted before pagination. Response assembly adds the viewer state.
func (c *ChattoCore) ListRoomThreads(ctx context.Context, actorID, roomID string, order ThreadOrder, limit, offset int) (*FollowedThreadsPage, error) {
	if err := requireAuthenticatedActor(actorID); err != nil {
		return nil, err
	}
	if err := order.Validate(); err != nil {
		return nil, err
	}
	room, err := c.FindRoomByID(ctx, roomID)
	if err != nil {
		return nil, err
	}
	kind := KindOfRoom(room)
	member, err := c.RoomMembershipExists(ctx, kind, actorID, roomID)
	if err != nil {
		return nil, err
	}
	if !member {
		return nil, ErrNotRoomMember
	}
	canAccess, err := c.CanAccessRoomMessages(ctx, actorID, kind, roomID)
	if err != nil {
		return nil, err
	}
	if !canAccess {
		return nil, ErrPermissionDenied
	}
	roots, err := c.authorization.ReadableThreadRoots(ctx, actorID, kind, roomID, c.roomModel.threads.Projection().RoomThreadRoots(roomID))
	if err != nil {
		return nil, err
	}
	threads := make([]*FollowedThread, 0, len(roots))
	for _, rootID := range roots {
		createdAt := c.threadFollows.rootCreatedAt(roomID, rootID)
		if createdAt == nil || c.roomModel.messageTombstoned(rootID) {
			continue
		}
		threads = append(threads, newFollowedThread(kind, roomID, rootID, c.roomModel.threadMetadata(rootID), createdAt))
	}
	sort.Slice(threads, func(i, j int) bool {
		return compareThreadDates(threads[i], threads[j], order) < 0
	})

	total := len(threads)
	offset = max(offset, 0)
	page := threads[min(offset, total):]
	if limit > 0 && len(page) > limit {
		page = page[:limit]
	}
	return &FollowedThreadsPage{Threads: page, TotalCount: total, HasMore: offset+len(page) < total}, nil
}
