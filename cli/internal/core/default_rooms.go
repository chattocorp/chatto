package core

import (
	"context"
	"errors"
	"fmt"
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
// Relies on `ensureSeedRoomGroup` having run first so the seed "Lobby"
// group is already in the layout on a fresh server; `CreateRoom` with an
// empty groupID then selects the first group of the layout.
func (c *ChattoCore) SeedDefaultRooms(ctx context.Context) error {
	existing, err := c.ListRooms(ctx, KindChannel)
	if err != nil {
		return fmt.Errorf("list channel rooms: %w", err)
	}
	if len(existing) > 0 {
		return nil
	}

	for _, r := range DefaultGlobalRooms {
		options := []CreateRoomOption{WithUniversalRoom(r.Universal)}
		if r.Name == AnnouncementsRoomName {
			options = append(options, WithAnnouncementsRoomDefaults())
		}
		if _, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", r.Name, r.Description, options...); err != nil {
			if errors.Is(err, ErrRoomNameExists) {
				continue
			}
			return fmt.Errorf("create default room %q: %w", r.Name, err)
		}
		c.logger.Info("Seeded default channel room", "name", r.Name)
	}
	return nil
}
