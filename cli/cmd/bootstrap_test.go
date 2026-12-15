//go:build bootstrap

package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

// setupCore spins up an in-process NATS server + ChattoCore for cmd-layer tests.
// Mirrors the pattern used in core/core_test.go.
func setupCore(t *testing.T) *core.ChattoCore {
	t.Helper()

	_, nc := testutil.StartNATS(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	cfg := config.CoreConfig{
		SecretKey: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
		Assets:    config.AssetsConfig{SigningSecret: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"},
	}
	c, err := core.NewChattoCore(ctx, nc, cfg)
	if err != nil {
		t.Fatalf("new core: %v", err)
	}

	// Start core's background services (PresenceHub + projectors) — the
	// same set cmd/run.go boots via c.Run. Membership mutations need the
	// projector loops to advance so WaitForSeq returns.
	servicesCtx, servicesCancel := context.WithCancel(context.Background())
	servicesDone := make(chan error, 1)
	go func() { servicesDone <- c.Run(servicesCtx) }()
	t.Cleanup(func() {
		servicesCancel()
		select {
		case <-servicesDone:
		case <-time.After(5 * time.Second):
			t.Fatal("core.Run did not stop within timeout")
		}
	})
	bootCtx, bootCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer bootCancel()
	if err := c.WaitForBoot(bootCtx); err != nil {
		t.Fatalf("WaitForBoot: %v", err)
	}

	// Production `run.go` calls SeedDefaultRooms after WaitForBoot;
	// mirror that here so bootstrap tests see the same starting
	// state and the seeded rooms land in the Lobby group.
	if err := c.SeedDefaultRooms(ctx); err != nil {
		t.Fatalf("seed default rooms: %v", err)
	}

	return c
}

func eventCount(t *testing.T, c *core.ChattoCore) uint64 {
	t.Helper()

	ctx := context.Background()
	stream, err := c.EventStreamForDebug(ctx)
	if err != nil {
		t.Fatalf("event stream: %v", err)
	}
	info, err := stream.Info(ctx)
	if err != nil {
		t.Fatalf("event stream info: %v", err)
	}
	return info.State.Msgs
}

func TestApplyBootstrap_CreatesUsersAndServer(t *testing.T) {
	c := setupCore(t)
	ctx := context.Background()

	cfg := config.BootstrapConfig{
		Users: []config.BootstrapUser{
			{
				Login:       "alice",
				DisplayName: "Alice",
				Email:       "alice@example.com",
				Password:    "devpassword",
				ServerRole:  "owner",
			},
			{
				Login:    "bob",
				Email:    "bob@example.com",
				Password: "devpassword",
			},
		},
		Server: &config.BootstrapServer{
			Name:  "Engineering",
			Rooms: []string{"random", "qa"},
		},
	}
	applyBootstrap(ctx, c, cfg)

	alice, err := c.GetUserByLogin(ctx, "alice")
	if err != nil || alice == nil {
		t.Fatalf("expected alice to exist: %v", err)
	}
	bob, err := c.GetUserByLogin(ctx, "bob")
	if err != nil || bob == nil {
		t.Fatalf("expected bob to exist: %v", err)
	}

	if hasEmail, _ := c.HasVerifiedEmail(ctx, alice.Id); !hasEmail {
		t.Errorf("expected alice to have a verified email")
	}

	if isOwner, err := c.IsServerOwner(ctx, alice.Id); err != nil || !isOwner {
		t.Errorf("expected alice to have owner role (err=%v)", err)
	}
	if canCreate, err := c.CanCreateRoom(ctx, bob.Id, core.KindChannel, ""); err != nil || canCreate {
		t.Errorf("bootstrap should not let an ordinary member create rooms (allowed=%v, err=%v)", canCreate, err)
	}

	// The server config should carry the bootstrap name.
	cm := c.ConfigModel()
	if cm == nil {
		t.Fatal("expected ConfigModel to be available")
	}
	cfgServer := cm.GetServerConfig()
	if cfgServer == nil || cfgServer.ServerName != "Engineering" {
		t.Errorf("expected server name 'Engineering', got %+v", cfgServer)
	}

	rooms, err := c.ListRooms(ctx, "channel")
	if err != nil {
		t.Fatalf("list rooms: %v", err)
	}
	gotRooms := map[string]bool{}
	for _, r := range rooms {
		gotRooms[r.Name] = true
	}
	for _, want := range []string{"random", "qa"} {
		if !gotRooms[want] {
			t.Errorf("expected room %q after bootstrap, got rooms %v", want, gotRooms)
		}
	}
}

func TestApplyBootstrap_CreatesConfiguredBotAndCredential(t *testing.T) {
	c := setupCore(t)
	ctx := context.Background()
	credentialFile := filepath.Join(t.TempDir(), "credentials", "test_bot.key")

	applyBootstrap(ctx, c, config.BootstrapConfig{
		Users: []config.BootstrapUser{{
			Login: "alice", DisplayName: "Alice", Password: "devpassword", ServerRole: "owner",
		}},
		Bots: []config.BootstrapBot{{
			Login:              "test_bot",
			DisplayName:        "TestBot",
			Bio:                "A **development** assistant.",
			OwnerLogin:         "alice",
			APIKeyName:         "Local development",
			CredentialFile:     credentialFile,
			OutboundWebhookURL: "http://localhost:4003/api/runs/start/chatto",
			Permissions:        []string{"message.read-interactions", "message.post-in-interactions", "message.react", "message.attach"},
			Rooms:              []string{"general"},
		}},
		Server: &config.BootstrapServer{Name: "Engineering"},
	})

	owner, err := c.GetUserByLogin(ctx, "alice")
	if err != nil {
		t.Fatalf("get bot owner: %v", err)
	}
	bot, err := c.GetUserByLogin(ctx, "test_bot")
	if err != nil {
		t.Fatalf("get bootstrap bot: %v", err)
	}
	if bot.GetBio() != "A **development** assistant." {
		t.Fatal("bootstrap bot bio was not saved")
	}
	if !bot.GetIsBot() {
		t.Fatal("expected test_bot to be a bot account")
	}
	if bot.GetDisplayName() != "TestBot" {
		t.Fatalf("bot display name = %q, want TestBot", bot.GetDisplayName())
	}
	if bot.GetBotOwnerUserId() != owner.GetId() {
		t.Fatalf("bot owner = %q, want %q", bot.GetBotOwnerUserId(), owner.GetId())
	}

	credentialBytes, err := os.ReadFile(credentialFile)
	if err != nil {
		t.Fatalf("read bootstrap bot credential: %v", err)
	}
	credential := strings.TrimSpace(string(credentialBytes))
	if credential == "" {
		t.Fatal("bootstrap bot credential is empty")
	}
	info, err := os.Stat(credentialFile)
	if err != nil {
		t.Fatalf("stat bootstrap bot credential: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("credential mode = %04o, want 0600", got)
	}
	authenticated, err := c.ValidateBotAPIKey(ctx, credential)
	if err != nil {
		t.Fatalf("authenticate bootstrap bot credential: %v", err)
	}
	if authenticated.GetId() != bot.GetId() {
		t.Fatalf("authenticated user = %q, want %q", authenticated.GetId(), bot.GetId())
	}

	webhooks, err := c.ListBotOutboundWebhooks(ctx, owner.GetId(), bot.GetId())
	if err != nil {
		t.Fatalf("list bootstrap webhooks: %v", err)
	}
	if len(webhooks) != 1 || !webhooks[0].Enabled || webhooks[0].URL != "http://localhost:4003/api/runs/start/chatto" {
		t.Fatal("expected one enabled bootstrap webhook at the configured destination")
	}

	// Later starts preserve the existing credential and endpoint, even if the
	// bootstrap destination changes. Bootstrap is not a reconciliation loop.
	applyBootstrap(ctx, c, config.BootstrapConfig{Bots: []config.BootstrapBot{{
		Login: "test_bot", OwnerLogin: "alice", CredentialFile: credentialFile,
		OutboundWebhookURL: "http://localhost:5003/api/runs/start/chatto",
		Bio:                "Changed bootstrap bio",
	}}})
	botAfter, err := c.GetUserByLogin(ctx, "test_bot")
	if err != nil {
		t.Fatalf("get bot after later bootstrap: %v", err)
	}
	if botAfter.GetBio() != bot.GetBio() {
		t.Fatal("later bootstrap changed the existing bio")
	}
	after, err := c.ListBotOutboundWebhooks(ctx, owner.GetId(), bot.GetId())
	if err != nil || len(after) != 1 || after[0].ID != webhooks[0].ID || after[0].URL != webhooks[0].URL {
		t.Fatal("later bootstrap changed the existing endpoint")
	}
	keyAfter, err := os.ReadFile(credentialFile)
	if err != nil || string(keyAfter) != string(credentialBytes) {
		t.Fatal("later bootstrap changed the API key file")
	}

	rooms, err := c.ListRooms(ctx, core.KindChannel)
	if err != nil {
		t.Fatalf("list rooms: %v", err)
	}
	var generalID string
	for _, room := range rooms {
		if room.GetName() == "general" {
			generalID = room.GetId()
			break
		}
	}
	if generalID == "" {
		t.Fatal("general room not found")
	}
	member, err := c.RoomMembershipExists(ctx, core.KindChannel, bot.GetId(), generalID)
	if err != nil {
		t.Fatalf("check bot room membership: %v", err)
	}
	if !member {
		t.Fatal("expected bootstrap bot to join general")
	}
	for _, kind := range []core.RoomKind{core.KindChannel, core.KindDM} {
		roomID := ""
		if kind == core.KindChannel {
			roomID = generalID
		}
		for _, permission := range []core.Permission{
			core.PermMessageReadInteractions, core.PermMessagePostInInteractions,
			core.PermMessageReact, core.PermMessageAttach,
		} {
			decision, err := c.PermResolver().Resolve(ctx, bot.GetId(), kind, roomID, permission)
			if err != nil || decision != core.DecisionAllow {
				t.Errorf("bot %s in %s = %s, %v; want allow", permission, kind, decision, err)
			}
		}
		for _, permission := range []core.Permission{
			core.PermMessageRead, core.PermMessagePost, core.PermMessagePostInThread,
			core.PermMessageEcho, core.PermMessageManage, core.PermMessagePin,
			core.PermRoomJoin, core.PermRoomList,
		} {
			decision, err := c.PermResolver().Resolve(ctx, bot.GetId(), kind, roomID, permission)
			if err != nil || decision != core.DecisionDeny {
				t.Errorf("bot %s in %s = %s, %v; want deny", permission, kind, decision, err)
			}
		}
	}
}

func TestApplyBootstrap_SkipsBotWithoutHumanOwner(t *testing.T) {
	c := setupCore(t)
	ctx := context.Background()
	credentialFile := filepath.Join(t.TempDir(), "test_bot.key")

	applyBootstrap(ctx, c, config.BootstrapConfig{
		Bots: []config.BootstrapBot{{
			Login: "test_bot", OwnerLogin: "missing", CredentialFile: credentialFile,
		}},
	})

	if bot, err := c.GetUserByLogin(ctx, "test_bot"); err == nil && bot != nil {
		t.Fatal("expected bootstrap bot not to exist without a human owner")
	}
	if _, err := os.Stat(credentialFile); !os.IsNotExist(err) {
		t.Fatalf("credential file should not exist, stat error = %v", err)
	}
}

func TestApplyBootstrap_IsIdempotent(t *testing.T) {
	c := setupCore(t)
	ctx := context.Background()

	cfg := config.BootstrapConfig{
		Users: []config.BootstrapUser{
			{Login: "alice", Email: "alice@example.com", Password: "devpassword", ServerRole: "owner"},
		},
		Server: &config.BootstrapServer{Name: "OnlyOne"},
	}

	applyBootstrap(ctx, c, cfg)
	eventsAfterFirstRun := eventCount(t, c)
	applyBootstrap(ctx, c, cfg) // second run should be a no-op for the same entries
	eventsAfterSecondRun := eventCount(t, c)

	if eventsAfterSecondRun != eventsAfterFirstRun {
		t.Fatalf("expected second bootstrap to append no events, got %d -> %d", eventsAfterFirstRun, eventsAfterSecondRun)
	}

	// Bootstrap is idempotent at the room level: re-running shouldn't
	// duplicate the configured rooms (applyBootstrap skips existing names).
	rooms, err := c.ListRooms(ctx, "channel")
	if err != nil {
		t.Fatalf("list rooms: %v", err)
	}
	names := map[string]int{}
	for _, r := range rooms {
		names[r.Name]++
	}
	for name, count := range names {
		if count > 1 {
			t.Errorf("expected exactly one room named %q, got %d", name, count)
		}
	}
}

// TestApplyBootstrap_SkipsExistingRoomNames verifies that configured rooms
// whose names a channel already has are not created again. Room names are not
// unique, so bootstrap checks the names itself.
func TestApplyBootstrap_SkipsExistingRoomNames(t *testing.T) {
	c := setupCore(t)
	ctx := context.Background()
	if err := c.SeedDefaultRooms(ctx); err != nil {
		t.Fatalf("seed default rooms: %v", err)
	}

	applyBootstrap(ctx, c, config.BootstrapConfig{
		Users: []config.BootstrapUser{
			{Login: "alice", Email: "alice@example.com", Password: "devpassword", ServerRole: "owner"},
		},
		Server: &config.BootstrapServer{Name: "Rooms", Rooms: []string{"general", "GENERAL", "team"}},
	})

	rooms, err := c.ListRooms(ctx, core.KindChannel)
	if err != nil {
		t.Fatalf("list rooms: %v", err)
	}
	names := map[string]int{}
	for _, r := range rooms {
		names[strings.ToLower(r.Name)]++
	}
	if names["general"] != 1 || names["team"] != 1 {
		t.Fatalf("room names = %v, want one general and one team", names)
	}
	if len(rooms) != len(core.DefaultGlobalRooms)+1 {
		t.Fatalf("got %d rooms, want %d", len(rooms), len(core.DefaultGlobalRooms)+1)
	}
}

func TestApplyBootstrap_SkipsWhenServerHasData(t *testing.T) {
	c := setupCore(t)
	ctx := context.Background()
	credentialFile := filepath.Join(t.TempDir(), "test_bot.key")

	if _, err := c.CreateUser(ctx, "system", "existing", "Existing User", "devpassword"); err != nil {
		t.Fatalf("create existing user: %v", err)
	}
	eventsBeforeBootstrap := eventCount(t, c)

	cfg := config.BootstrapConfig{
		Users: []config.BootstrapUser{
			{Login: "alice", Email: "alice@example.com", Password: "devpassword", ServerRole: "owner"},
		},
		Bots: []config.BootstrapBot{{
			Login: "test_bot", OwnerLogin: "alice", CredentialFile: credentialFile,
		}},
		Server: &config.BootstrapServer{Name: "Should Not Apply", Rooms: []string{"random"}},
	}
	applyBootstrap(ctx, c, cfg)
	eventsAfterBootstrap := eventCount(t, c)

	if eventsAfterBootstrap != eventsBeforeBootstrap {
		t.Fatalf("expected bootstrap to append no events on non-empty server, got %d -> %d", eventsBeforeBootstrap, eventsAfterBootstrap)
	}
	if user, err := c.GetUserByLogin(ctx, "alice"); err == nil && user != nil {
		t.Fatal("expected bootstrap user not to be created on non-empty server")
	}
	if bot, err := c.GetUserByLogin(ctx, "test_bot"); err == nil && bot != nil {
		t.Fatal("expected bootstrap bot not to be created on non-empty server")
	}
	if _, err := os.Stat(credentialFile); !os.IsNotExist(err) {
		t.Fatalf("credential file should not exist, stat error = %v", err)
	}
}

func TestApplyBootstrap_EmptySectionIsNoOp(t *testing.T) {
	c := setupCore(t)
	ctx := context.Background()

	applyBootstrap(ctx, c, config.BootstrapConfig{}) // zero value, nothing to do

	if u, err := c.GetUserByLogin(ctx, "alice"); err == nil && u != nil {
		t.Errorf("expected no users to be created from an empty section")
	}
}

// Bootstrap users are auto-joined to the channel rooms, so non-owner users
// (alice/bob in the dev config) land in a room.
func TestApplyBootstrap_AutoJoinsServer(t *testing.T) {
	c := setupCore(t)
	ctx := context.Background()

	cfg := config.BootstrapConfig{
		Users: []config.BootstrapUser{
			{Login: "devuser", Email: "dev@example.com", Password: "devpassword", ServerRole: "owner"},
			{Login: "alice", Email: "alice@example.com", Password: "devpassword"},
			{Login: "bob", Email: "bob@example.com", Password: "devpassword"},
		},
		Server: &config.BootstrapServer{Name: "Engineering"},
	}
	applyBootstrap(ctx, c, cfg)

	// Server "membership" itself is implicit post-#330 — every authenticated
	// user counts as a member. Bootstrap's contribution is auto-joining the
	// user to the default rooms.
	rooms, err := c.ListRooms(ctx, "channel")
	if err != nil {
		t.Fatalf("ListRooms: %v", err)
	}
	if len(rooms) == 0 {
		t.Fatal("expected default rooms to exist after bootstrap")
	}
	defaultRoom := rooms[0]

	for _, login := range []string{"alice", "bob"} {
		u, err := c.GetUserByLogin(ctx, login)
		if err != nil || u == nil {
			t.Fatalf("expected %s to exist: %v", login, err)
		}
		isMember, err := c.RoomMembershipExists(ctx, "channel", u.Id, defaultRoom.Id)
		if err != nil {
			t.Fatalf("RoomMembershipExists(%s): %v", login, err)
		}
		if !isMember {
			t.Errorf("expected %s to be auto-joined to default room %s", login, defaultRoom.Id)
		}
	}
}

// When no user is marked as role=owner, the bootstrap falls back to
// the first defined user as the server owner.
func TestApplyBootstrap_DerivesOwnerFromFirstUser(t *testing.T) {
	c := setupCore(t)
	ctx := context.Background()

	cfg := config.BootstrapConfig{
		Users: []config.BootstrapUser{
			{Login: "first", Email: "first@example.com", Password: "devpassword"},
			{Login: "second", Email: "second@example.com", Password: "devpassword"},
		},
		Server: &config.BootstrapServer{Name: "Fallback"},
	}
	applyBootstrap(ctx, c, cfg)

	rooms, err := c.ListRooms(ctx, "channel")
	if err != nil {
		t.Fatalf("list rooms: %v", err)
	}
	if len(rooms) == 0 {
		t.Fatal("expected default rooms after bootstrap")
	}
}
