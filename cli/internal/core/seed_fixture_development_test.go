//go:build bootstrap || test_endpoints

package core

import (
	"io"
	"testing"
	"time"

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

	fixture := &SeedFixture{
		Users: []SeedFixtureUser{
			{Login: "maya", DisplayName: "Maya Okafor", Avatar: "maya.png", Bio: "Designer.\n",
				Timezone: "Europe/Berlin", Status: &SeedFixtureUserStatus{Emoji: "🌴", Text: "On holiday"}},
			{Login: "leo", DisplayName: "Leo Park"},
		},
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
	applied, err := c.ApplySeedFixture(ctx, fixture, map[string][]byte{"maya.png": portrait}, now)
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

	again, err := c.ApplySeedFixture(ctx, fixture, map[string][]byte{"maya.png": portrait}, time.Now())
	require.NoError(t, err)
	require.False(t, again, "a fixture applies once")
}
