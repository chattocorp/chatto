//go:build bootstrap || test_endpoints

package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// SeedFixture is a curated development dataset: people with complete
// profiles, channels, and back-dated conversations. Development bootstrap
// applies the dataset once and checks for its Call room on each start.
type SeedFixture struct {
	Users []SeedFixtureUser `yaml:"users"`
	// Profiles complete existing accounts, such as the bootstrap users. Only
	// login is required; missing accounts are skipped.
	Profiles []SeedFixtureUser `yaml:"profiles"`
	Rooms    []SeedFixtureRoom `yaml:"rooms"`
	// CallRoom is an optional Call room with a fixed name and explicit membership.
	CallRoom *SeedFixtureCallRoom `yaml:"call_room"`
	// Server sets branding images that the server does not have yet.
	Server *SeedFixtureServer `yaml:"server"`
}

// SeedFixtureServer holds image paths relative to the fixture file.
type SeedFixtureServer struct {
	Logo   string `yaml:"logo"`
	Banner string `yaml:"banner"`
}

// SeedFixtureCallRoom names the Call room to create if the name is available.
type SeedFixtureCallRoom struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

// ImagePaths lists every image path in the fixture, in order of appearance.
// The loader reads these files; ApplySeedFixture receives them by path.
func (f *SeedFixture) ImagePaths() []string {
	paths := []string{}
	if f.Server != nil {
		paths = append(paths, f.Server.Logo, f.Server.Banner)
	}
	for _, u := range append(append([]SeedFixtureUser{}, f.Users...), f.Profiles...) {
		paths = append(paths, u.Avatar)
	}
	return slices.DeleteFunc(paths, func(path string) bool { return path == "" })
}

// SeedFixtureUser is one passwordless person with a complete public profile.
type SeedFixtureUser struct {
	Login       string `yaml:"login"`
	DisplayName string `yaml:"display_name"`
	// Avatar is an image path relative to the fixture file. The loader reads it.
	Avatar string `yaml:"avatar"`
	Bio    string `yaml:"bio"`
	// Timezone is an IANA zone. The user shares it on their profile.
	Timezone string                 `yaml:"timezone"`
	Status   *SeedFixtureUserStatus `yaml:"status"`
}

// SeedFixtureUserStatus is an optional custom status without expiry.
type SeedFixtureUserStatus struct {
	Emoji string `yaml:"emoji"`
	Text  string `yaml:"text"`
}

// SeedFixtureRoom is one channel. Members may name fixture users or existing
// accounts such as the bootstrap users; missing existing accounts are skipped.
// Message authors and reactors join automatically.
type SeedFixtureRoom struct {
	Name          string                    `yaml:"name"`
	Description   string                    `yaml:"description"`
	Members       []string                  `yaml:"members"`
	Conversations []SeedFixtureConversation `yaml:"conversations"`
	// CommunityGroup places the room in a fixture group where everyone can create rooms.
	CommunityGroup string `yaml:"community_group"`
}

// SeedFixtureConversation is a run of messages. Ago is the time of the first
// message before seeding, such as "3d2h" or "45m".
type SeedFixtureConversation struct {
	Ago      string               `yaml:"ago"`
	Messages []SeedFixtureMessage `yaml:"messages"`
}

// SeedFixtureMessage is one post. After is the gap to the previous message in
// its conversation or thread (default one minute). Replies form its thread.
type SeedFixtureMessage struct {
	From      string               `yaml:"from"`
	After     string               `yaml:"after"`
	Text      string               `yaml:"text"`
	Reactions map[string][]string  `yaml:"reactions"`
	Replies   []SeedFixtureMessage `yaml:"replies"`
}

var seedFixtureAgo = regexp.MustCompile(`^(?:(\d+)d)?(.*)$`)

// parseSeedFixtureDuration accepts Go durations with an optional leading day count.
func parseSeedFixtureDuration(value string) (time.Duration, error) {
	match := seedFixtureAgo.FindStringSubmatch(strings.TrimSpace(value))
	var total time.Duration
	if match[1] != "" {
		days, err := strconv.Atoi(match[1])
		if err != nil {
			return 0, err
		}
		total = time.Duration(days) * 24 * time.Hour
	}
	if match[2] != "" {
		rest, err := time.ParseDuration(match[2])
		if err != nil {
			return 0, err
		}
		total += rest
	}
	if match[1] == "" && match[2] == "" {
		return 0, fmt.Errorf("empty duration")
	}
	return total, nil
}

// Validate rejects a malformed fixture before any write. It does not check
// references to accounts outside the fixture, which exist only on a server.
func (f *SeedFixture) Validate() error {
	if len(f.Users) == 0 {
		return errors.New("fixture needs at least one user")
	}
	logins := map[string]bool{}
	for i, u := range append(append([]SeedFixtureUser{}, f.Users...), f.Profiles...) {
		if u.Login == "" || (i < len(f.Users) && u.DisplayName == "") {
			return fmt.Errorf("user %d needs login and display_name; profiles need login", i+1)
		}
		if logins[u.Login] {
			return fmt.Errorf("duplicate user %q", u.Login)
		}
		logins[u.Login] = true
		if u.Timezone != "" {
			if _, err := time.LoadLocation(u.Timezone); err != nil {
				return fmt.Errorf("user %q: invalid timezone: %w", u.Login, err)
			}
		}
		if u.Status != nil && (u.Status.Emoji == "" || u.Status.Text == "") {
			return fmt.Errorf("user %q: status needs emoji and text", u.Login)
		}
	}
	rooms := map[string]bool{}
	if r := f.CallRoom; r != nil {
		if err := validateRoomNameAndDescription(r.Name, r.Description, false); err != nil {
			return fmt.Errorf("call_room: %w", err)
		}
	}
	for _, r := range f.Rooms {
		if r.Name == "" || rooms[r.Name] {
			return fmt.Errorf("room names must be unique and non-empty (%q)", r.Name)
		}
		if f.CallRoom != nil && canonicalRoomName(r.Name) == canonicalRoomName(f.CallRoom.Name) {
			return fmt.Errorf("room %q shares the call_room name", r.Name)
		}
		if r.CommunityGroup != "" {
			if err := validateRoomGroupMetadata(strings.TrimSpace(r.CommunityGroup), ""); err != nil {
				return fmt.Errorf("room %q community_group: %w", r.Name, err)
			}
		}
		rooms[r.Name] = true
		for ci, conv := range r.Conversations {
			if _, err := parseSeedFixtureDuration(conv.Ago); err != nil {
				return fmt.Errorf("room %q conversation %d: invalid ago: %w", r.Name, ci+1, err)
			}
			if err := validateSeedFixtureMessages(conv.Messages, true); err != nil {
				return fmt.Errorf("room %q conversation %d: %w", r.Name, ci+1, err)
			}
		}
	}
	return nil
}

func validateSeedFixtureMessages(messages []SeedFixtureMessage, roots bool) error {
	if len(messages) == 0 {
		return errors.New("needs at least one message")
	}
	for i, m := range messages {
		if m.From == "" || strings.TrimSpace(m.Text) == "" {
			return fmt.Errorf("message %d needs from and text", i+1)
		}
		if m.After != "" {
			if _, err := parseSeedFixtureDuration(m.After); err != nil {
				return fmt.Errorf("message %d: invalid after: %w", i+1, err)
			}
		}
		if len(m.Replies) > 0 {
			if !roots {
				return fmt.Errorf("message %d: replies cannot have replies", i+1)
			}
			if err := validateSeedFixtureMessages(m.Replies, false); err != nil {
				return fmt.Errorf("message %d thread: %w", i+1, err)
			}
		}
	}
	return nil
}

// ApplySeedFixture creates the fixture through normal domain services and the
// historical import operations, so conversations keep their back-dated times.
// Each run checks for the Call room. The result reports whether it applied
// the one-time dataset, which it skips once the first fixture login exists.
// Images maps fixture image paths to their bytes. A failure leaves the earlier
// writes in place.
func (c *ChattoCore) ApplySeedFixture(ctx context.Context, f *SeedFixture, images map[string][]byte, now time.Time) (bool, error) {
	if err := f.Validate(); err != nil {
		return false, err
	}
	if r := f.CallRoom; r != nil {
		// The usual name claim also prevents duplicates when two replicas start
		// together. An existing room with this name keeps its settings.
		_, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", r.Name, r.Description,
			WithRoomFormat(evtv1.RoomFormat_ROOM_FORMAT_CALL))
		if err != nil && !errors.Is(err, ErrRoomNameExists) {
			return false, fmt.Errorf("seed call room %q: %w", r.Name, err)
		}
	}
	if _, err := c.GetUserByLogin(ctx, f.Users[0].Login); err == nil {
		return false, nil
	} else if !errors.Is(err, ErrNotFound) {
		return false, err
	}

	if err := c.applySeedFixtureServer(ctx, f.Server, images); err != nil {
		return true, fmt.Errorf("seed server branding: %w", err)
	}
	ids := map[string]string{}
	for _, u := range f.Users {
		if err := c.applySeedFixtureUser(ctx, u, images, ids); err != nil {
			return true, fmt.Errorf("seed user %q: %w", u.Login, err)
		}
	}
	for _, p := range f.Profiles {
		user, err := c.GetUserByLogin(ctx, p.Login)
		if errors.Is(err, ErrNotFound) {
			continue
		} else if err != nil {
			return true, err
		}
		ids[p.Login] = user.Id
		if err := c.applySeedFixtureProfile(ctx, user.Id, p, images); err != nil {
			return true, fmt.Errorf("seed profile %q: %w", p.Login, err)
		}
	}
	resolve := func(login string) (string, error) {
		if id, ok := ids[login]; ok {
			return id, nil
		}
		user, err := c.GetUserByLogin(ctx, login)
		if err != nil {
			return "", err
		}
		ids[login] = user.Id
		return user.Id, nil
	}
	// Only grant access to groups created by this fixture, never to an
	// existing group that happens to have the same display name.
	communityGroups := map[string]string{}
	for _, r := range f.Rooms {
		name := strings.TrimSpace(r.CommunityGroup)
		if name != "" && communityGroups[name] == "" {
			group, err := c.roomLayout.CreateRoomGroup(ctx, SystemActorID, name, "")
			if err != nil {
				return true, fmt.Errorf("seed community group %q: %w", name, err)
			}
			if err := c.GrantGroupPermission(ctx, SystemActorID, group.Id, RoleEveryone, PermRoomCreate); err != nil {
				return true, fmt.Errorf("grant room creation in %q: %w", name, err)
			}
			communityGroups[name] = group.Id
		}
		if err := c.applySeedFixtureRoom(ctx, communityGroups[name], r, resolve, now); err != nil {
			return true, fmt.Errorf("seed room %q: %w", r.Name, err)
		}
	}
	return true, c.WaitForProjectionsCurrent(ctx)
}

// applySeedFixtureServer sets the fixture logo and banner where the server has none.
func (c *ChattoCore) applySeedFixtureServer(ctx context.Context, s *SeedFixtureServer, images map[string][]byte) error {
	if s == nil {
		return nil
	}
	for _, item := range []struct {
		path   string
		get    func(context.Context) (*evtv1.AssetRecord, error)
		upload func(context.Context, io.Reader) (*evtv1.AssetRecord, error)
		set    func(context.Context, string, *evtv1.AssetRecord) error
	}{
		{s.Logo, c.GetServerLogo, c.UploadServerLogo, c.SetServerLogo},
		{s.Banner, c.GetServerBanner, c.UploadServerBanner, c.SetServerBanner},
	} {
		if item.path == "" {
			continue
		}
		if current, err := item.get(ctx); err != nil {
			return err
		} else if current != nil {
			continue
		}
		image, ok := images[item.path]
		if !ok {
			return fmt.Errorf("image %q was not loaded", item.path)
		}
		asset, err := item.upload(ctx, bytes.NewReader(image))
		if err != nil {
			return fmt.Errorf("%s: %w", item.path, err)
		}
		if err := item.set(ctx, SystemActorID, asset); err != nil {
			return fmt.Errorf("%s: %w", item.path, err)
		}
	}
	return nil
}

func (c *ChattoCore) applySeedFixtureUser(ctx context.Context, u SeedFixtureUser, images map[string][]byte, ids map[string]string) error {
	user, err := c.CreateUser(ctx, SystemActorID, u.Login, u.DisplayName, "")
	if err != nil {
		return err
	}
	ids[u.Login] = user.Id
	return c.applySeedFixtureProfile(ctx, user.Id, u, images)
}

// applySeedFixtureProfile sets the optional profile fields of one account.
func (c *ChattoCore) applySeedFixtureProfile(ctx context.Context, userID string, u SeedFixtureUser, images map[string][]byte) error {
	if u.DisplayName != "" {
		if _, err := c.UpdateUserDisplayName(ctx, userID, u.DisplayName); err != nil {
			return fmt.Errorf("display name: %w", err)
		}
	}
	if u.Avatar != "" {
		image, ok := images[u.Avatar]
		if !ok {
			return fmt.Errorf("avatar %q was not loaded", u.Avatar)
		}
		if _, err := c.UpdateUserAvatar(ctx, userID, userID, bytes.NewReader(image)); err != nil {
			return fmt.Errorf("avatar: %w", err)
		}
	}
	if u.Bio != "" {
		if _, err := c.UpdateUserBio(ctx, userID, strings.TrimSpace(u.Bio)); err != nil {
			return fmt.Errorf("bio: %w", err)
		}
	}
	if u.Timezone != "" {
		share := true
		if _, err := c.UpdateUserSettings(ctx, userID, UserSettingsInput{Timezone: &u.Timezone, ShareTimezone: &share}); err != nil {
			return fmt.Errorf("timezone: %w", err)
		}
	}
	if u.Status != nil {
		if _, err := c.SetUserCustomStatus(ctx, userID, u.Status.Emoji, u.Status.Text, nil); err != nil {
			return fmt.Errorf("status: %w", err)
		}
	}
	return nil
}

func (c *ChattoCore) applySeedFixtureRoom(ctx context.Context, groupID string, r SeedFixtureRoom, resolve func(string) (string, error), now time.Time) error {
	room, err := c.createSeedRoom(ctx, groupID, r.Name, r.Description)
	if err != nil {
		return err
	}
	// Members join shortly before the first conversation, so the timeline
	// starts with the joins instead of ending with them.
	earliest := now
	for _, conv := range r.Conversations {
		ago, _ := parseSeedFixtureDuration(conv.Ago)
		earliest = earlierTime(earliest, now.Add(-ago))
	}
	logins := append([]string{}, r.Members...)
	for _, conv := range r.Conversations {
		logins = appendSeedFixtureParticipants(logins, conv.Messages)
	}
	joined := map[string]bool{}
	joinAt := earliest.Add(-time.Duration(len(logins)+1) * time.Minute)
	for _, login := range logins {
		id, err := resolve(login)
		if errors.Is(err, ErrNotFound) {
			continue
		} else if err != nil {
			return err
		}
		if joined[id] {
			continue
		}
		joined[id] = true
		joinAt = joinAt.Add(time.Minute)
		at := joinAt
		if err := c.ImportHistoricalRoomChange(ctx, HistoricalRoomChange{RoomID: room.Id, OperationKey: uuid.NewString(),
			ActorID: id, Kind: "joined", Value: id, OccurredAt: &at}); err != nil {
			return fmt.Errorf("join %q: %w", login, err)
		}
	}
	for ci, conv := range r.Conversations {
		ago, _ := parseSeedFixtureDuration(conv.Ago)
		if _, err := c.importSeedFixtureMessages(ctx, room.Id, "", conv.Messages, now.Add(-ago), now, resolve); err != nil {
			return fmt.Errorf("conversation %d: %w", ci+1, err)
		}
	}
	return nil
}

// importSeedFixtureMessages posts messages in order from start and returns
// the time of the last one. Threads follow their root; times stay before now.
func (c *ChattoCore) importSeedFixtureMessages(ctx context.Context, roomID, threadRootID string, messages []SeedFixtureMessage,
	start, now time.Time, resolve func(string) (string, error)) (time.Time, error) {
	at := start
	for i, m := range messages {
		if i > 0 {
			gap := time.Minute
			if m.After != "" {
				gap, _ = parseSeedFixtureDuration(m.After)
			}
			at = at.Add(gap)
		}
		createdAt := earlierTime(at, now.Add(-time.Second))
		authorID, err := resolve(m.From)
		if err != nil {
			return at, fmt.Errorf("author %q: %w", m.From, err)
		}
		event, err := c.ImportHistoricalMessage(ctx, HistoricalMessageInput{RoomID: roomID, AuthorID: authorID,
			CreatedAt: createdAt, Body: strings.TrimSpace(m.Text), ThreadRootEventID: threadRootID,
			OperationKey: uuid.NewString()})
		if err != nil {
			return at, fmt.Errorf("message %d: %w", i+1, err)
		}
		if err := c.importSeedFixtureReactions(ctx, roomID, event.Id, m.Reactions, createdAt, now, resolve); err != nil {
			return at, fmt.Errorf("message %d reactions: %w", i+1, err)
		}
		if len(m.Replies) > 0 {
			if _, err := c.importSeedFixtureMessages(ctx, roomID, event.Id, m.Replies, createdAt.Add(2*time.Minute), now, resolve); err != nil {
				return at, fmt.Errorf("message %d thread: %w", i+1, err)
			}
		}
	}
	return at, nil
}

func (c *ChattoCore) importSeedFixtureReactions(ctx context.Context, roomID, messageID string, reactions map[string][]string,
	createdAt, now time.Time, resolve func(string) (string, error)) error {
	changes := []HistoricalMessageChange{}
	at := earlierTime(createdAt.Add(time.Minute), now.Add(-time.Second))
	for emoji, logins := range reactions {
		for _, login := range logins {
			userID, err := resolve(login)
			if errors.Is(err, ErrNotFound) {
				continue
			} else if err != nil {
				return err
			}
			reactedAt := at
			changes = append(changes, HistoricalMessageChange{RoomID: roomID, MessageID: messageID, OperationKey: uuid.NewString(),
				ActorID: userID, Kind: "reaction", UserID: userID, Emoji: emoji, Present: true, OccurredAt: &reactedAt})
		}
	}
	if len(changes) == 0 {
		return nil
	}
	return c.ImportHistoricalReactionChanges(ctx, changes)
}

// appendSeedFixtureParticipants adds authors and reactors in first-appearance order.
func appendSeedFixtureParticipants(logins []string, messages []SeedFixtureMessage) []string {
	for _, m := range messages {
		logins = append(logins, m.From)
		for _, reactors := range m.Reactions {
			logins = append(logins, reactors...)
		}
		logins = appendSeedFixtureParticipants(logins, m.Replies)
	}
	return logins
}

func earlierTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
