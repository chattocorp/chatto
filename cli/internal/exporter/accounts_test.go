package exporter

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	chattotest "github.com/chattocorp/chatto/cli/internal/testutil"
)

func TestAccounts(t *testing.T) {
	created := func(id string) *evtv1.Event {
		return &evtv1.Event{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: id}}}
	}
	bot := func(id string) *evtv1.Event {
		return &evtv1.Event{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{
			UserId: id, IsBot: true, BotOwnerUserId: "OWNER",
			EncryptedLogin: &evtv1.EncryptedUserString{}, EncryptedDisplayName: &evtv1.EncryptedUserString{},
		}}}
	}
	email := func(id string) *evtv1.Event {
		return &evtv1.Event{Event: &evtv1.Event_UserVerifiedEmailAdded{UserVerifiedEmailAdded: &evtv1.UserVerifiedEmailAddedEvent{
			UserId: id, EncryptedEmail: &evtv1.EncryptedUserString{},
		}}}
	}
	link := func(eventID, id, hash string) *evtv1.Event {
		return &evtv1.Event{Id: eventID, Event: &evtv1.Event_UserExternalIdentityLinked{UserExternalIdentityLinked: &evtv1.UserExternalIdentityLinkedEvent{
			UserId: id, SubjectHash: hash,
		}}}
	}
	legacyLink := func(id string) *evtv1.Event {
		return &evtv1.Event{Event: &evtv1.Event_UserOidcSubjectLinked{UserOidcSubjectLinked: &evtv1.UserOIDCSubjectLinkedEvent{
			UserId: id, Issuer: "https://issuer.example", Subject: "subject",
		}}}
	}
	unlink := func(id, hash string) *evtv1.Event {
		return &evtv1.Event{Event: &evtv1.Event_UserExternalIdentityUnlinked{UserExternalIdentityUnlinked: &evtv1.UserExternalIdentityUnlinkedEvent{
			UserId: id, SubjectHash: hash,
		}}}
	}
	deleted := func(id string) *evtv1.Event {
		return &evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: id}}}
	}
	shredRequested := func(id string) *evtv1.Event {
		return &evtv1.Event{Event: &evtv1.Event_UserKeyShreddingRequested{UserKeyShreddingRequested: &evtv1.UserKeyShreddingRequestedEvent{UserId: id}}}
	}
	shredded := func(id string) *evtv1.Event {
		return &evtv1.Event{Event: &evtv1.Event_UserKeyShredded{UserKeyShredded: &evtv1.UserKeyShreddedEvent{UserId: id}}}
	}
	deactivated := func(id string) *evtv1.Event {
		return &evtv1.Event{Event: &evtv1.Event_UserAccountDeactivationChanged{UserAccountDeactivationChanged: &evtv1.UserAccountDeactivationChangedEvent{
			UserId: id, Deactivated: true,
		}}}
	}

	tests := []struct {
		name        string
		events      []*evtv1.Event
		human, bots int
	}{
		{name: "no events"},
		{name: "unverified human", events: []*evtv1.Event{created("U1")}},
		{name: "verified email", events: []*evtv1.Event{created("U1"), email("U1"), email("U1")}, human: 1},
		{name: "external identity", events: []*evtv1.Event{created("U1"), link("E1", "U1", "H1")}, human: 1},
		{name: "legacy OIDC link", events: []*evtv1.Event{created("U1"), legacyLink("U1")}, human: 1},
		{name: "email and identity count once", events: []*evtv1.Event{email("U1"), link("E1", "U1", "H1")}, human: 1},
		{name: "last identity unlinked", events: []*evtv1.Event{link("E1", "U1", "H1"), unlink("U1", "H1")}},
		{name: "one of two identities unlinked", events: []*evtv1.Event{link("E1", "U1", "H1"), link("E2", "U1", "H2"), unlink("U1", "H1")}, human: 1},
		{name: "legacy identity unlinked", events: []*evtv1.Event{legacyLink("U1"), unlink("U1", core.ExternalIdentityHash("https://issuer.example", "subject"))}},
		{name: "unlink keeps verified email", events: []*evtv1.Event{email("U1"), link("E1", "U1", "H1"), unlink("U1", "H1")}, human: 1},
		{name: "unlink by a different account", events: []*evtv1.Event{link("E1", "U1", "H1"), unlink("U2", "H1")}, human: 1},
		{name: "identity moves to a different account", events: []*evtv1.Event{link("E1", "U1", "H1"), link("E2", "U2", "H1")}, human: 1},
		{name: "repeated link event after unlink", events: []*evtv1.Event{link("E1", "U1", "H1"), unlink("U1", "H1"), link("E1", "U1", "H1")}},
		{name: "unverified bot", events: []*evtv1.Event{bot("B1")}, bots: 1},
		{name: "verified bot counts as bot", events: []*evtv1.Event{bot("B1"), email("B1"), link("E1", "B1", "H1")}, bots: 1},
		{name: "deleted accounts", events: []*evtv1.Event{email("U1"), link("E1", "U2", "H2"), bot("B1"), deleted("U1"), deleted("U2"), deleted("B1")}},
		{name: "facts after deletion", events: []*evtv1.Event{deleted("U1"), email("U1"), link("E1", "U1", "H1")}},
		{name: "link after deletion keeps the holder", events: []*evtv1.Event{link("E1", "U1", "H1"), deleted("U2"), link("E2", "U2", "H1")}, human: 1},
		{name: "key shredding requested", events: []*evtv1.Event{email("U1"), bot("B1"), shredRequested("U1"), shredRequested("B1")}},
		{name: "key shredded", events: []*evtv1.Event{link("E1", "U1", "H1"), bot("B1"), shredded("U1"), shredded("B1")}},
		{name: "deactivated accounts still count", events: []*evtv1.Event{email("U1"), bot("B1"), deactivated("U1"), deactivated("B1")}, human: 1, bots: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stats := newEVTStats(90 * 24 * time.Hour)
			for i, event := range tt.events {
				stats.apply(event, uint64(i+1))
			}
			require.Equal(t, map[string]int{"human": tt.human, "bot": tt.bots}, stats.snapshot(nil, time.Now()).Accounts)
		})
	}
}

// TestAccountMetricsMatchUserLimit runs a real core, then replays its EVT
// stream and reads its bot credential usage like a started exporter.
// The sum of chatto_accounts over active must equal the count of the user
// limit. active="true" must count only accounts that used Chatto in the
// window, and the accounts must move to active="false" when the window moves
// past their activity.
func TestAccountMetricsMatchUserLimit(t *testing.T) {
	_, nc := chattotest.StartNATS(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	const sessionTTL = 90 * 24 * time.Hour
	coreCfg := config.CoreConfig{SecretKey: "test-core-secret", Assets: config.AssetsConfig{SigningSecret: "test-signing-secret"}, AuthTokenTTL: sessionTTL}
	chatto, err := core.NewChattoCore(ctx, nc, coreCfg)
	require.NoError(t, err)
	chattotest.StartService(t, "ChattoCore", chatto.Run, chatto.WaitForBoot)

	createUser := func(login string) string {
		user, err := chatto.CreateUser(ctx, core.SystemActorID, login, login, "password-123")
		require.NoError(t, err)
		return user.GetId()
	}
	link := func(actorID, userID, subject string) {
		_, err := chatto.LinkExternalIdentityAs(ctx, actorID, "oidc", "oidc", "https://issuer.example", subject, userID)
		require.NoError(t, err)
	}

	createUser("unverified")
	// Active: the account itself verified its email and linked an identity.
	verified := createUser("verified")
	require.NoError(t, chatto.AddVerifiedEmailDirect(ctx, verified, "verified@example.com"))
	link(verified, verified, "verified-subject")
	// Inactive: only the system acted on the account, and another account
	// mentioned it, which makes the server follow the thread for it.
	external := createUser("external")
	link(core.SystemActorID, external, "external-subject")
	unlinked := createUser("unlinked")
	link(unlinked, unlinked, "unlinked-subject")
	require.NoError(t, chatto.DisconnectExternalIdentityAs(ctx, unlinked, unlinked,
		core.ExternalIdentityHash("https://issuer.example", "unlinked-subject"),
		core.ExternalIdentitySignInPolicy{PasswordLoginEnabled: true}))
	// Active: the account only reads in a browser. Its cookie session is the
	// only trace.
	reader := createUser("reader")
	link(core.SystemActorID, reader, "reader-subject")
	_, _, err = chatto.CreateCookieSession(ctx, reader, "password_login")
	require.NoError(t, err)
	// Active: the account only reads in an app with a bearer session.
	app := createUser("app")
	link(core.SystemActorID, app, "app-subject")
	_, err = chatto.CreateBearerSessionWithSource(ctx, app, "password_login")
	require.NoError(t, err)
	// Inactive: the cookie session was last used 31 days ago.
	stale := createUser("stale")
	link(core.SystemActorID, stale, "stale-subject")
	staleSession, err := chatto.NewCookieSessionData(ctx, stale, "password_login")
	require.NoError(t, err)
	staleSession.CreatedAt = staleSession.CreatedAt.Add(-31 * 24 * time.Hour)
	staleSession.ExpiresAt = staleSession.ExpiresAt.Add(-31 * 24 * time.Hour)
	staleValue, err := json.Marshal(staleSession)
	require.NoError(t, err)
	staleSessionID := core.NewAuthToken()
	require.NoError(t, chatto.CreateCookieSessionValue(ctx, staleSessionID, staleValue, time.Now()))
	gone := createUser("gone")
	require.NoError(t, chatto.AddVerifiedEmailDirect(ctx, gone, "gone@example.com"))
	require.NoError(t, chatto.DeleteUser(ctx, core.SystemActorID, gone))

	require.NoError(t, chatto.AssignConfiguredOwnerRole(ctx, verified))
	usedBot, err := chatto.CreateBot(ctx, verified, "usedbot", "Used Bot")
	require.NoError(t, err)
	_, err = chatto.CreateBot(ctx, verified, "idlebot", "Idle Bot")
	require.NoError(t, err)
	goneBot, err := chatto.CreateBot(ctx, verified, "gonebot", "Gone Bot")
	require.NoError(t, err)
	require.NoError(t, chatto.DeleteUser(ctx, core.SystemActorID, goneBot.User.GetId()))

	room, err := chatto.CreateRoom(ctx, core.SystemActorID, core.KindChannel, "", "General", "")
	require.NoError(t, err)
	_, err = chatto.JoinRoom(ctx, verified, core.KindChannel, verified, room.Id)
	require.NoError(t, err)
	_, err = chatto.JoinRoom(ctx, external, core.KindChannel, external, room.Id)
	require.NoError(t, err)
	mention, err := chatto.PostMessage(ctx, core.KindChannel, room.Id, verified, "Hello @external", nil, "", "", nil, false)
	require.NoError(t, err)
	following, err := chatto.IsFollowingThread(ctx, core.KindChannel, external, room.Id, mention.Id)
	require.NoError(t, err)
	require.True(t, following, "the mention must follow the thread for the mentioned account")

	limitCount, err := chatto.CountUserLimitAccounts(ctx)
	require.NoError(t, err)
	require.Equal(t, 7, limitCount)

	// A use of the bot API key: the core stores it as credential usage.
	_, _, err = chatto.ValidateBotAPIKeyCredential(ctx, usedBot.APIKey)
	require.NoError(t, err)
	js, err := jetstream.New(nc)
	require.NoError(t, err)
	runtimeKV, err := js.KeyValue(ctx, natsresources.RuntimeState)
	require.NoError(t, err)
	usageKey := core.CredentialUsageRuntimeStatePrefix + usedBot.User.GetId()
	for {
		if _, err := runtimeKV.Get(ctx, usageKey); err == nil {
			break
		} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
			require.NoError(t, err)
		}
		select {
		case <-ctx.Done():
			t.Fatal("bot credential usage was not stored")
		case <-time.After(10 * time.Millisecond):
		}
	}

	server, err := New(Options{NC: nc, Core: coreCfg, SessionTTL: sessionTTL})
	require.NoError(t, err)
	server.js = js
	require.NoError(t, server.initResources(ctx))
	waitFor := func(done func(statsSnapshot) bool) func(context.Context) error {
		return func(ctx context.Context) error {
			for !done(server.stats.snapshot(nil, time.Now())) {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(10 * time.Millisecond):
				}
			}
			return nil
		}
	}
	chattotest.StartService(t, "EVT replay", server.runEVTReplay, waitFor(func(s statsSnapshot) bool { return s.ReplayComplete }))
	for _, filter := range runtimeStateWatchFilters {
		chattotest.StartService(t, filter, func(ctx context.Context) error { return server.runRuntimeStateWatch(ctx, filter) }, func(context.Context) error { return nil })
	}
	require.NoError(t, waitFor(func(s statsSnapshot) bool { return s.RuntimeStateSynced })(ctx))

	require.NoError(t, testutil.CollectAndCompare(newCollector(server), strings.NewReader(`
# HELP chatto_accounts Current number of accounts that count toward the user limit, by kind. active is true for accounts that used a session, signed in, changed something, or used a bot credential in the last 30 days.
# TYPE chatto_accounts gauge
chatto_accounts{active="false",kind="bot"} 1
chatto_accounts{active="false",kind="human"} 2
chatto_accounts{active="true",kind="bot"} 1
chatto_accounts{active="true",kind="human"} 3
# HELP chatto_exporter_ready Whether the Chatto exporter has completed initial EVT replay and the initial load of sessions and bot credential usage, and can collect deployment-wide metrics.
# TYPE chatto_exporter_ready gauge
chatto_exporter_ready 1
`), "chatto_accounts", "chatto_exporter_ready"))

	// The browser opens the stale session again. Its latest renewal is more
	// than a day old, so the renewal rewrites it, and the watch sees the use.
	_, renewed, err := chatto.RenewCookieSession(ctx, staleSessionID, time.Now())
	require.NoError(t, err)
	require.True(t, renewed)
	require.NoError(t, waitFor(func(s statsSnapshot) bool { return s.ActiveAccounts["human"] == 4 })(ctx))

	// Without new data, the activity leaves the window.
	server.now = func() time.Time { return time.Now().Add(activeAccountWindow + time.Hour) }
	require.NoError(t, testutil.CollectAndCompare(newCollector(server), strings.NewReader(`
# HELP chatto_accounts Current number of accounts that count toward the user limit, by kind. active is true for accounts that used a session, signed in, changed something, or used a bot credential in the last 30 days.
# TYPE chatto_accounts gauge
chatto_accounts{active="false",kind="bot"} 2
chatto_accounts{active="false",kind="human"} 5
chatto_accounts{active="true",kind="bot"} 0
chatto_accounts{active="true",kind="human"} 0
`), "chatto_accounts"))
}
