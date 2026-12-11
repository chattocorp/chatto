package exporter

import (
	"context"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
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
	deactivation := func(id string, deactivated bool) *evtv1.Event {
		return &evtv1.Event{Event: &evtv1.Event_UserAccountDeactivationChanged{UserAccountDeactivationChanged: &evtv1.UserAccountDeactivationChangedEvent{
			UserId: id, Deactivated: deactivated,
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
		{name: "deactivated accounts do not count", events: []*evtv1.Event{email("U1"), bot("B1"), deactivation("U1", true), deactivation("B1", true)}},
		{name: "reactivated accounts count again", events: []*evtv1.Event{email("U1"), bot("B1"), deactivation("U1", true), deactivation("B1", true), deactivation("U1", false), deactivation("B1", false)}, human: 1, bots: 1},
		{name: "deactivated before verification", events: []*evtv1.Event{created("U1"), deactivation("U1", true), email("U1")}},
		{name: "reactivated unverified human", events: []*evtv1.Event{created("U1"), deactivation("U1", true), deactivation("U1", false)}},
		{name: "reactivation after deletion", events: []*evtv1.Event{email("U1"), deactivation("U1", true), deleted("U1"), deactivation("U1", false)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stats := newEVTStats()
			for i, event := range tt.events {
				stats.apply(event, uint64(i+1))
			}
			require.Equal(t, map[string]int{"human": tt.human, "bot": tt.bots}, stats.snapshot(nil).Accounts)
		})
	}
}

// TestAccountMetricsMatchUserLimit runs a real core, then replays its EVT
// stream like a started exporter. The seats must equal the count of the user
// limit without the deactivated accounts. Deactivation, reactivation and
// deletion must change the gauge while the exporter follows EVT.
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

	createUser := func(login string, verified bool) string {
		user, err := chatto.CreateUser(ctx, core.SystemActorID, login, login, "password-123")
		require.NoError(t, err)
		if verified {
			_, err = chatto.LinkExternalIdentityAs(ctx, core.SystemActorID, "oidc", "oidc", "https://issuer.example", login+"-subject", user.GetId())
			require.NoError(t, err)
		}
		return user.GetId()
	}
	owner := createUser("botowner", true)
	require.NoError(t, chatto.AssignConfiguredOwnerRole(ctx, owner))
	createUser("alice", true)
	paused := createUser("paused", true)
	gone := createUser("gone", true)
	createUser("unverified", false)
	_, err = chatto.CreateBot(ctx, owner, "activebot", "Active Bot")
	require.NoError(t, err)
	pausedBot, err := chatto.CreateBot(ctx, owner, "pausedbot", "Paused Bot")
	require.NoError(t, err)
	require.NoError(t, chatto.SetUserDeactivated(ctx, owner, paused, true))
	require.NoError(t, chatto.SetUserDeactivated(ctx, owner, pausedBot.User.GetId(), true))

	// The user limit also counts the two deactivated accounts: four verified
	// humans and two bots.
	limitCount, err := chatto.CountUserLimitAccounts(ctx)
	require.NoError(t, err)
	require.Equal(t, 6, limitCount)

	server, err := New(Options{NC: nc, Core: coreCfg})
	require.NoError(t, err)
	server.js = js
	require.NoError(t, server.initResources(ctx))
	collector := newCollector(server)
	require.NoError(t, testutil.CollectAndCompare(collector, strings.NewReader(`
# HELP chatto_exporter_ready Whether the Chatto exporter has completed initial EVT replay and can collect deployment-wide metrics.
# TYPE chatto_exporter_ready gauge
chatto_exporter_ready 0
`), "chatto_exporter_ready"), "the exporter is not ready before the replay")

	waitFor := func(done func(statsSnapshot) bool) func(context.Context) error {
		return func(ctx context.Context) error {
			for !done(server.stats.snapshot(nil)) {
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

	// Humans: botowner, alice and gone. Bots: activebot.
	require.NoError(t, testutil.CollectAndCompare(collector, strings.NewReader(`
# HELP chatto_accounts Current number of accounts by kind that exist and are not deactivated. Humans count only with a verified email address or a linked external identity.
# TYPE chatto_accounts gauge
chatto_accounts{kind="bot"} 1
chatto_accounts{kind="human"} 3
# HELP chatto_exporter_ready Whether the Chatto exporter has completed initial EVT replay and can collect deployment-wide metrics.
# TYPE chatto_exporter_ready gauge
chatto_exporter_ready 1
`), "chatto_accounts", "chatto_exporter_ready"))

	waitForSeats := func(human, bots int) {
		t.Helper()
		want := map[string]int{"human": human, "bot": bots}
		require.NoError(t, waitFor(func(s statsSnapshot) bool {
			return maps.Equal(s.Accounts, want)
		})(ctx), "want seats %v", want)
	}
	require.NoError(t, chatto.SetUserDeactivated(ctx, owner, paused, false))
	require.NoError(t, chatto.SetUserDeactivated(ctx, owner, pausedBot.User.GetId(), false))
	waitForSeats(4, 2)
	limitCount, err = chatto.CountUserLimitAccounts(ctx)
	require.NoError(t, err)
	require.Equal(t, 6, limitCount, "without deactivated accounts, the seats equal the user limit count")

	require.NoError(t, chatto.SetUserDeactivated(ctx, owner, paused, true))
	waitForSeats(3, 2)
	require.NoError(t, chatto.DeleteUser(ctx, core.SystemActorID, gone))
	waitForSeats(2, 2)
}
