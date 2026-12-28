//go:build bootstrap || test_endpoints

package core

import (
	"io"
	"testing"
	"time"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/stretchr/testify/require"
)

func TestParseSeedFixtureDuration(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want time.Duration
		ok   bool
	}{
		{"45m", 45 * time.Minute, true},
		{"2d", 48 * time.Hour, true},
		{"1d3h30m", 27*time.Hour + 30*time.Minute, true},
		{"", 0, false},
		{"3x", 0, false},
	} {
		got, err := parseSeedFixtureDuration(tc.in)
		if !tc.ok {
			require.Error(t, err, tc.in)
			continue
		}
		require.NoError(t, err, tc.in)
		require.Equal(t, tc.want, got, tc.in)
	}
}

func TestApplySeedFixtureAddsCallRoomToExistingDevelopmentData(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	fixture := &SeedFixture{Users: []SeedFixtureUser{{Login: "maya", DisplayName: "Maya"}}}
	_, err := c.ApplySeedFixture(ctx, fixture, nil, time.Now())
	require.NoError(t, err)
	user, err := c.GetUserByLogin(ctx, "maya")
	require.NoError(t, err)

	fixture.CallRoom = &SeedFixtureCallRoom{Name: "voice-lounge", Description: "Drop in for a call."}
	var roomID string
	for range 2 {
		applied, err := c.ApplySeedFixture(ctx, fixture, nil, time.Now())
		require.NoError(t, err)
		require.False(t, applied, "the one-time dataset should stay applied")

		rooms, err := c.ListRooms(ctx, KindChannel)
		require.NoError(t, err)
		var matches int
		for _, room := range rooms {
			if room.Name != fixture.CallRoom.Name {
				continue
			}
			matches++
			require.Equal(t, evtv1.RoomFormat_ROOM_FORMAT_CALL, room.Format)
			require.False(t, room.Universal)
			member, err := c.RoomMembershipExists(ctx, KindChannel, user.Id, room.Id)
			require.NoError(t, err)
			require.False(t, member)
			if roomID == "" {
				roomID = room.Id
			}
			require.Equal(t, roomID, room.Id)
		}
		require.Equal(t, 1, matches)
	}
}

func TestApplySeedFixtureCommunityGroup(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	member, err := c.CreateUser(ctx, SystemActorID, "bob", "Bob", "password123")
	require.NoError(t, err)
	fixture := &SeedFixture{
		Users: []SeedFixtureUser{{Login: "maya", DisplayName: "Maya"}},
		Rooms: []SeedFixtureRoom{
			{Name: "community-chat", CommunityGroup: "Community Rooms", Members: []string{"bob"}},
			{Name: "projects", CommunityGroup: "Community Rooms"},
			{Name: "design"},
		},
	}
	for i := range 2 {
		applied, err := c.ApplySeedFixture(ctx, fixture, nil, time.Now())
		require.NoError(t, err)
		require.Equal(t, i == 0, applied)
	}

	groups, err := c.ListRoomGroupsOrdered(ctx, KindChannel)
	require.NoError(t, err)
	require.Len(t, groups, 2)
	community := groups[1]
	require.Equal(t, "Community Rooms", community.Name)
	grants, denials, err := c.GetGroupRolePermissions(ctx, community.Id, RoleEveryone)
	require.NoError(t, err)
	require.Equal(t, []Permission{PermRoomCreate}, grants)
	require.Empty(t, denials)
	canCreate, err := c.CanCreateRoom(ctx, member.Id, KindChannel, community.Id)
	require.NoError(t, err)
	require.True(t, canCreate)
	canManage, err := c.CanManageRoomGroup(ctx, member.Id, community.Id)
	require.NoError(t, err)
	require.False(t, canManage)
	lobbyID := seedLobbyID(t, c)
	canCreate, err = c.CanCreateRoom(ctx, member.Id, KindChannel, lobbyID)
	require.NoError(t, err)
	require.False(t, canCreate)

	rooms, err := c.ListRooms(ctx, KindChannel)
	require.NoError(t, err)
	require.Len(t, rooms, 3)
	for _, room := range rooms {
		if room.Name == "design" {
			require.Equal(t, lobbyID, room.GroupId)
			continue
		}
		require.Equal(t, community.Id, room.GroupId)
		require.False(t, room.Private)
		require.False(t, room.Universal)
		joined, err := c.RoomMembershipExists(ctx, KindChannel, member.Id, room.Id)
		require.NoError(t, err)
		require.Equal(t, room.Name == "community-chat", joined)
	}
}

func TestSeedFixtureValidateRejectsMalformedData(t *testing.T) {
	valid := func() SeedFixture {
		return SeedFixture{
			Users: []SeedFixtureUser{{Login: "maya", DisplayName: "Maya"}},
			Rooms: []SeedFixtureRoom{{Name: "lobby", Conversations: []SeedFixtureConversation{{
				Ago: "1h", Messages: []SeedFixtureMessage{{From: "maya", Text: "Hi"}}}}}},
		}
	}
	base := valid()
	require.NoError(t, base.Validate())
	for name, mutate := range map[string]func(*SeedFixture){
		"no users":          func(f *SeedFixture) { f.Users = nil },
		"duplicate user":    func(f *SeedFixture) { f.Users = append(f.Users, f.Users[0]) },
		"bad timezone":      func(f *SeedFixture) { f.Users[0].Timezone = "Not/AZone" },
		"incomplete status": func(f *SeedFixture) { f.Users[0].Status = &SeedFixtureUserStatus{Emoji: "🌴"} },
		"blank group":       func(f *SeedFixture) { f.Rooms[0].CommunityGroup = " " },
		"duplicate room":    func(f *SeedFixture) { f.Rooms = append(f.Rooms, f.Rooms[0]) },
		"bad ago":           func(f *SeedFixture) { f.Rooms[0].Conversations[0].Ago = "soon" },
		"empty message":     func(f *SeedFixture) { f.Rooms[0].Conversations[0].Messages[0].Text = " " },
		"nested thread": func(f *SeedFixture) {
			reply := SeedFixtureMessage{From: "maya", Text: "a", Replies: []SeedFixtureMessage{{From: "maya", Text: "b"}}}
			f.Rooms[0].Conversations[0].Messages[0].Replies = []SeedFixtureMessage{reply}
		},
	} {
		f := valid()
		mutate(&f)
		require.Error(t, f.Validate(), name)
	}
}

func TestApplySeedFixtureCreatesProfilesAndBackdatedConversations(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	existing, err := c.CreateUser(ctx, SystemActorID, "alice", "Alice", "")
	require.NoError(t, err)
	portrait, err := io.ReadAll(createTestImage(64, 64))
	require.NoError(t, err)
	banner, err := io.ReadAll(createTestImage(1200, 630))
	require.NoError(t, err)
	images := map[string][]byte{"maya.png": portrait, "logo.png": portrait, "banner.png": banner}

	fixture := &SeedFixture{
		Users: []SeedFixtureUser{
			{Login: "maya", DisplayName: "Maya Okafor", Avatar: "maya.png", Bio: "Designer.\n",
				Timezone: "Europe/Berlin", Status: &SeedFixtureUserStatus{Emoji: "🌴", Text: "On holiday"}},
			{Login: "leo", DisplayName: "Leo Park"},
		},
		Profiles: []SeedFixtureUser{
			{Login: "alice", Avatar: "maya.png", Bio: "Runs this server.", Timezone: "America/New_York"},
			{Login: "ghost", Bio: "Skipped: no such account."},
		},
		Server: &SeedFixtureServer{Logo: "logo.png", Banner: "banner.png"},
		Rooms: []SeedFixtureRoom{{
			Name: "design", Description: "Design talk", Members: []string{"alice", "missing-user"},
			Conversations: []SeedFixtureConversation{{Ago: "1d2h", Messages: []SeedFixtureMessage{
				{From: "maya", Text: "First", Reactions: map[string][]string{"🎉": {"leo", "alice"}},
					Replies: []SeedFixtureMessage{{From: "leo", Text: "Threaded"}}},
				{From: "leo", After: "5m", Text: "Second"},
			}}},
		}},
	}
	now := time.Now()
	applied, err := c.ApplySeedFixture(ctx, fixture, images, now)
	require.NoError(t, err)
	require.True(t, applied)

	maya, err := c.GetUserByLogin(ctx, "maya")
	require.NoError(t, err)
	require.Equal(t, "Designer.", maya.Bio)
	require.Equal(t, "🌴", maya.GetCustomStatus().GetEmoji())
	avatarURL, err := c.GetUserAvatarURL(ctx, maya.Id, nil, nil, "")
	require.NoError(t, err)
	require.NotEmpty(t, avatarURL)
	settings, err := c.GetUserSettings(ctx, maya.Id)
	require.NoError(t, err)
	require.Equal(t, "Europe/Berlin", settings.GetTimezone())
	require.True(t, settings.GetShareTimezone())

	alice, err := c.GetUser(ctx, existing.Id)
	require.NoError(t, err)
	require.Equal(t, "Runs this server.", alice.Bio)
	require.Equal(t, "Alice", alice.DisplayName, "a profile without display_name keeps the name")
	aliceSettings, err := c.GetUserSettings(ctx, existing.Id)
	require.NoError(t, err)
	require.True(t, aliceSettings.GetShareTimezone())
	logo, err := c.GetServerLogo(ctx)
	require.NoError(t, err)
	require.NotNil(t, logo)
	serverBanner, err := c.GetServerBanner(ctx)
	require.NoError(t, err)
	require.NotNil(t, serverBanner)

	rooms, err := c.ListRooms(ctx, KindChannel)
	require.NoError(t, err)
	var roomID string
	for _, room := range rooms {
		if room.Name == "design" {
			roomID = room.Id
		}
	}
	require.NotEmpty(t, roomID)
	isMember, err := c.RoomMembershipExists(ctx, KindChannel, existing.Id, roomID)
	require.NoError(t, err)
	require.True(t, isMember, "listed existing accounts join the room")

	page, err := c.GetRoomEvents(ctx, KindChannel, roomID, 50, nil)
	require.NoError(t, err)
	var posts []time.Time
	var lastJoin time.Time
	for _, event := range page.Events {
		switch {
		case event.GetMessagePosted() != nil && event.GetMessagePosted().GetInThread() == "":
			posts = append(posts, event.GetCreatedAt().AsTime())
		case event.GetUserJoinedRoom() != nil:
			lastJoin = event.GetCreatedAt().AsTime()
		}
	}
	require.Len(t, posts, 2)
	require.WithinDuration(t, now.Add(-26*time.Hour), posts[0], time.Second)
	require.Equal(t, 5*time.Minute, posts[1].Sub(posts[0]))
	require.True(t, lastJoin.Before(posts[0]), "members join before the first conversation")

	again, err := c.ApplySeedFixture(ctx, fixture, images, time.Now())
	require.NoError(t, err)
	require.False(t, again, "a fixture applies once")
}
