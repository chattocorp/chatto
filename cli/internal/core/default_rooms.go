package core

import (
	"context"
	"errors"
	"fmt"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
)

// DefaultGlobalRoom describes a channel that ships with a fresh
// deployment. Universal rooms are available to every join-eligible
// server member without writing explicit memberships.
type DefaultGlobalRoom struct {
	Name        string
	Description string
	Universal   bool
}

// DefaultGlobalRooms is the list of channel rooms seeded on a fresh
// deployment. Each lands in the seed "Lobby" group. Normal rooms inherit the
// server-tier everyone defaults; the "announcements" room is universal and
// adds a room-tier everyone/message.post denial and message.post grants for
// admins and owners.
var DefaultGlobalRooms = []DefaultGlobalRoom{
	{Name: AnnouncementsRoomName, Description: "Announcements and news", Universal: true},
	{Name: "general", Description: "General discussion"},
}

// SeedDefaultRooms creates the default channel rooms
// (`announcements`, `general`) on a fresh server. Idempotent — returns
// nil without creating anything once any channel room exists, so an
// operator can delete the defaults without seeing them reappear on the
// next boot (as long as at least one channel room remains).
//
// The first room is guarded by the room history position that the decision
// read. When replicas boot together, only one of them seeds.
//
// Relies on `ensureChannelRoomsAreInAGroup` having run first so the
// seed "Lobby" group is already in the layout; `CreateRoom` with an
// empty groupID then auto-routes each new room into it.
func (c *ChattoCore) SeedDefaultRooms(ctx context.Context) error {
	position, err := c.EventPublisher.LastSubjectPosition(ctx, evtstream.RoomSubjectFilter())
	if err != nil {
		return fmt.Errorf("read room history position: %w", err)
	}
	if !position.IsZero() {
		if err := c.roomModel.waitForDirectory(ctx, position); err != nil {
			return fmt.Errorf("wait for room directory: %w", err)
		}
	}
	existing, err := c.ListRooms(ctx, KindChannel)
	if err != nil {
		return fmt.Errorf("list channel rooms: %w", err)
	}
	if len(existing) > 0 {
		return nil
	}

	for i, r := range DefaultGlobalRooms {
		options := []CreateRoomOption{WithUniversalRoom(r.Universal)}
		if r.Name == AnnouncementsRoomName {
			options = append(options, WithAnnouncementsRoomDefaults())
		}
		if i == 0 {
			options = append(options, withRoomHistorySeq(position.Seq))
		}
		if _, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", r.Name, r.Description, options...); err != nil {
			if i == 0 && errors.Is(err, errRoomHistoryChanged) {
				// A different replica seeds the default rooms.
				return nil
			}
			return fmt.Errorf("create default room %q: %w", r.Name, err)
		}
		c.logger.Info("Seeded default channel room", "name", r.Name)
	}
	return nil
}
