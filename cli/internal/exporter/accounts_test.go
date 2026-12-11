package exporter

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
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
			stats := newEVTStats()
			for i, event := range tt.events {
				stats.apply(event, uint64(i+1))
			}
			require.Equal(t, map[string]int{"human": tt.human, "bot": tt.bots}, stats.snapshot(nil, time.Now()).Accounts)
		})
	}
}

// TestAccountMetricsMatchUserLimit runs a real core, then replays its EVT
// stream and reads its `last_seen.{userId}` records like a started exporter.
// The sum of chatto_accounts over active must equal the count of the user
// limit. active="true" must count only accounts that used Chatto in the
// window, and the accounts must move to active="false" when the window moves
// past their last day.
func TestAccountMetricsMatchUserLimit(t *testing.T) {
	_, nc := chattotest.StartNATS(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	coreCfg := config.CoreConfig{SecretKey: "test-core-secret", Assets: config.AssetsConfig{SigningSecret: "test-signing-secret"}}
	chatto, err := core.NewChattoCore(ctx, nc, coreCfg)
	require.NoError(t, err)
	chattotest.StartService(t, "ChattoCore", chatto.Run, chatto.WaitForBoot)
	js, err := jetstream.New(nc)
	require.NoError(t, err)
	runtimeKV, err := js.KeyValue(ctx, natsresources.RuntimeState)
	require.NoError(t, err)

	// Each human counts toward the user limit through an identity that the
	// system linked. Thus only the use under test makes an account active.
	createUser := func(login string) string {
		user, err := chatto.CreateUser(ctx, core.SystemActorID, login, login, "password-123")
		require.NoError(t, err)
		_, err = chatto.LinkExternalIdentityAs(ctx, core.SystemActorID, "oidc", "oidc", "https://issuer.example", login+"-subject", user.GetId())
		require.NoError(t, err)
		return user.GetId()
	}
	waitForLastSeen := func(userID string, want bool) {
		t.Helper()
		for {
			// A removed account keeps a removal marker without a day.
			entry, err := runtimeKV.Get(ctx, core.LastSeenRuntimeStatePrefix+userID)
			if err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) {
				require.NoError(t, err)
			}
			present := false
			if err == nil {
				_, present = core.LastSeenDayFromValue(entry.Value())
			}
			if present == want {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("last seen present = %t, want %t", present, want)
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	useBrowser := func(userID string) {
		sessionID, _, err := chatto.CreateCookieSession(ctx, userID, "password_login")
		require.NoError(t, err)
		_, err = chatto.ValidateCookieCredential(ctx, sessionID)
		require.NoError(t, err)
	}
	useOAuth := func(userID, resource string, scopes []string, presentation core.AuthTokenPresentation) {
		generation, err := chatto.CurrentAuthGeneration(ctx, userID)
		require.NoError(t, err)
		credentials, err := chatto.CreateOAuthBearerSessionForClientGrant(ctx, userID, "https://client.example.test", resource, scopes, generation)
		require.NoError(t, err)
		_, err = chatto.ValidatePresentedRuntimeCredential(ctx, credentials.AccessToken, presentation)
		require.NoError(t, err)
	}

	// Inactive: an MCP integration with a resource-bound, scoped token.
	integration := createUser("integration")
	useOAuth(integration, "https://server.example.test/mcp", []string{"chatto:rooms:read"}, core.AuthTokenPresentationResourceBearer)
	// Active: only reads in a browser. The session is the only use.
	reader := createUser("reader")
	useBrowser(reader)
	// Active: chats through a full OAuth client.
	client := createUser("client")
	useOAuth(client, "", nil, core.AuthTokenPresentationBearer)
	// Inactive: last seen 31 days ago.
	stale := createUser("stale")
	staleValue, err := proto.Marshal(&runtimestatev1.LastSeenState{Day: timestamppb.New(core.LastSeenDay(time.Now()).AddDate(0, 0, -31))})
	require.NoError(t, err)
	_, err = runtimeKV.Put(ctx, core.LastSeenRuntimeStatePrefix+stale, staleValue)
	require.NoError(t, err)
	// Removed: used Chatto, then the account was deleted.
	gone := createUser("gone")
	useBrowser(gone)

	owner := createUser("botowner")
	require.NoError(t, chatto.AssignConfiguredOwnerRole(ctx, owner))
	usedBot, err := chatto.CreateBot(ctx, owner, "usedbot", "Used Bot")
	require.NoError(t, err)
	_, err = chatto.CreateBot(ctx, owner, "idlebot", "Idle Bot")
	require.NoError(t, err)
	_, _, err = chatto.ValidateBotAPIKeyCredential(ctx, usedBot.APIKey)
	require.NoError(t, err)

	// One writer stores the records in order, so the later records show that
	// the earlier uses were processed.
	waitForLastSeen(reader, true)
	waitForLastSeen(client, true)
	waitForLastSeen(gone, true)
	waitForLastSeen(usedBot.User.GetId(), true)
	waitForLastSeen(integration, false)
	require.NoError(t, chatto.DeleteUser(ctx, core.SystemActorID, gone))
	waitForLastSeen(gone, false)

	limitCount, err := chatto.CountUserLimitAccounts(ctx)
	require.NoError(t, err)
	require.Equal(t, 7, limitCount)

	server, err := New(Options{NC: nc, Core: coreCfg})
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
	chattotest.StartService(t, "last seen", server.runLastSeenWatch, waitFor(func(s statsSnapshot) bool { return s.LastSeenSynced }))

	// Humans: reader and client are active; integration, stale and owner are
	// not. Bots: usedbot is active; idlebot is not.
	require.NoError(t, testutil.CollectAndCompare(newCollector(server), strings.NewReader(`
# HELP chatto_accounts Current number of accounts that count toward the user limit, by kind. active is true for accounts that used Chatto on one of the last 30 UTC days, today included.
# TYPE chatto_accounts gauge
chatto_accounts{active="false",kind="bot"} 1
chatto_accounts{active="false",kind="human"} 3
chatto_accounts{active="true",kind="bot"} 1
chatto_accounts{active="true",kind="human"} 2
# HELP chatto_exporter_ready Whether the Chatto exporter has completed initial EVT replay and the initial load of account last-seen days, and can collect deployment-wide metrics.
# TYPE chatto_exporter_ready gauge
chatto_exporter_ready 1
`), "chatto_accounts", "chatto_exporter_ready"))

	// Without new data, the accounts leave the window.
	server.now = func() time.Time { return time.Now().AddDate(0, 0, activeAccountDays) }
	require.NoError(t, testutil.CollectAndCompare(newCollector(server), strings.NewReader(`
# HELP chatto_accounts Current number of accounts that count toward the user limit, by kind. active is true for accounts that used Chatto on one of the last 30 UTC days, today included.
# TYPE chatto_accounts gauge
chatto_accounts{active="false",kind="bot"} 2
chatto_accounts{active="false",kind="human"} 5
chatto_accounts{active="true",kind="bot"} 0
chatto_accounts{active="true",kind="human"} 0
`), "chatto_accounts"))
}
