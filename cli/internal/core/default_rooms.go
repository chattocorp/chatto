package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// DefaultGlobalRoom describes a channel that ships with a fresh
// deployment. Universal rooms are available to every join-eligible
// server member without writing explicit memberships.
type DefaultGlobalRoom struct {
	Name        string
	Description string
	Universal   bool
	DefaultRoom bool
}

// DefaultGlobalRooms is the list of channel rooms seeded on a fresh
// deployment. Each lands in the seed "Lobby" group. Normal rooms inherit the
// server-tier everyone defaults; the "announcements" room is universal and
// adds a room-tier everyone/message.post denial and message.post grants for
// admins and owners.
var DefaultGlobalRooms = []DefaultGlobalRoom{
	{Name: AnnouncementsRoomName, Description: "Announcements and news", Universal: true},
	{Name: "general", Description: "General discussion", DefaultRoom: true},
}

func seedIfAbsent(o *createRoomOptions) { o.seedIfAbsent = true }

// EnsureSeedRoom creates a public channel only if setup has not already
// supplied it. Only startup and development fixtures use this guard.
func (c *ChattoCore) EnsureSeedRoom(ctx context.Context, actorID, name, description string, opts ...CreateRoomOption) error {
	_, err := c.CreateRoom(ctx, actorID, KindChannel, "", name, description, append(opts, seedIfAbsent)...)
	if errors.Is(err, errSeedRoomExists) {
		return nil
	}
	return err
}

// SeedDefaultRooms creates the default channel rooms
// (`announcements`, `general`) on a fresh server. Idempotent — returns
// nil without creating anything once any channel room exists, so an
// operator can delete the defaults without seeing them reappear on the
// next boot (as long as at least one channel room remains).
//
// Relies on `ensureChannelRoomsAreInAGroup` having run first so the
// seed "Lobby" group is already in the layout; `CreateRoom` with an
// empty groupID then auto-routes each new room into it.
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
		if r.DefaultRoom {
			options = append(options, func(o *createRoomOptions) { o.defaultRoom = true })
		}
		if r.Name == AnnouncementsRoomName {
			options = append(options, WithAnnouncementsRoomDefaults())
		}
		if err := c.EnsureSeedRoom(ctx, SystemActorID, r.Name, r.Description, options...); err != nil {
			return fmt.Errorf("create default room %q: %w", r.Name, err)
		}
	}
	return nil
}

// Bound the extra events written atomically with account creation.
const maxDefaultRooms = 50

func (c *ChattoCore) defaultJoins(ctx context.Context, userID string) ([]string, error) {
	ctx = withPrivilegedModeEvaluation(ctx, userID, false)
	// Account creation already guards the entire EVT tail. Wait for the
	// projections once. A concurrent change forces the composer to run again.
	positions, err := c.authorization.authorizationInputPositions(ctx, true)
	if err != nil {
		return nil, err
	}
	if err := c.authorization.waitForAuthorizationInputs(ctx, positions); err != nil {
		return nil, err
	}
	var joined []string
	for _, id := range c.roomModel.directory.Projection().Catalog.defaultRoomIDs(true) {
		ok, err := c.authorization.canJoinRoomAt(ctx, userID, KindChannel, id)
		if err != nil {
			return nil, err
		}
		if ok {
			joined = append(joined, id)
		}
	}
	slices.Sort(joined)
	return joined, nil
}
