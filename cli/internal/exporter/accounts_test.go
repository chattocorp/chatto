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

	withID := func(id string, event *evtv1.Event) *evtv1.Event {
		event.Id = id
		return event
	}

	// Every human has a creation fact, as in real EVT history.
	humans := func(ids ...string) []*evtv1.Event {
		events := make([]*evtv1.Event, 0, len(ids))
		for _, id := range ids {
			events = append(events, created(id))
		}
		return events
	}
	with := func(base []*evtv1.Event, events ...*evtv1.Event) []*evtv1.Event {
		return append(base, events...)
	}

	// The counts are active humans, unverified humans, deactivated humans,
	// active bots and deactivated bots.
	tests := []struct {
		name                                                  string
		events                                                []*evtv1.Event
		human, unverified, deactivated, bots, deactivatedBots int
	}{
		{name: "no events"},
		{name: "unverified human", events: humans("U1"), unverified: 1},
		{name: "verify email", events: with(humans("U1"), email("U1"), email("U1")), human: 1},
		{name: "link external identity", events: with(humans("U1"), link("E1", "U1", "H1")), human: 1},
		{name: "legacy OIDC link", events: with(humans("U1"), legacyLink("U1")), human: 1},
		{name: "email and identity count once", events: with(humans("U1"), email("U1"), link("E1", "U1", "H1")), human: 1},
		{name: "last identity unlinked", events: with(humans("U1"), link("E1", "U1", "H1"), unlink("U1", "H1")), unverified: 1},
		{name: "one of two identities unlinked", events: with(humans("U1"), link("E1", "U1", "H1"), link("E2", "U1", "H2"), unlink("U1", "H1")), human: 1},
		{name: "legacy identity unlinked", events: with(humans("U1"), legacyLink("U1"), unlink("U1", core.ExternalIdentityHash("https://issuer.example", "subject"))), unverified: 1},
		{name: "unlink keeps verified email", events: with(humans("U1"), email("U1"), link("E1", "U1", "H1"), unlink("U1", "H1")), human: 1},
		{name: "unlink by a different account", events: with(humans("U1", "U2"), link("E1", "U1", "H1"), unlink("U2", "H1")), human: 1, unverified: 1},
		{name: "identity moves to a different account", events: with(humans("U1", "U2"), link("E1", "U1", "H1"), link("E2", "U2", "H1")), human: 1, unverified: 1},
		{name: "repeated link event after unlink", events: with(humans("U1"), link("E1", "U1", "H1"), unlink("U1", "H1"), link("E1", "U1", "H1")), unverified: 1},
		{name: "repeated unlink event after new link", events: with(humans("U1"), link("E1", "U1", "H1"), withID("E2", unlink("U1", "H1")), link("E3", "U1", "H1"), withID("E2", unlink("U1", "H1"))), human: 1},
		{name: "repeated reactivation event after deactivation", events: with(humans("U1"), email("U1"), withID("E1", deactivation("U1", true)), withID("E2", deactivation("U1", false)), withID("E3", deactivation("U1", true)), withID("E2", deactivation("U1", false))), deactivated: 1},
		{name: "repeated deactivation event after reactivation", events: with(humans("U1"), email("U1"), withID("E1", deactivation("U1", true)), withID("E2", deactivation("U1", false)), withID("E1", deactivation("U1", true))), human: 1},
		{name: "bot", events: []*evtv1.Event{bot("B1")}, bots: 1},
		{name: "verified bot counts as bot", events: []*evtv1.Event{bot("B1"), email("B1"), link("E1", "B1", "H1")}, bots: 1},
		{name: "delete", events: with(humans("U1", "U2", "U3"), email("U1"), link("E1", "U2", "H2"), bot("B1"), deleted("U1"), deleted("U2"), deleted("U3"), deleted("B1"))},
		{name: "facts after deletion", events: with(humans("U1"), deleted("U1"), email("U1"), link("E1", "U1", "H1"))},
		{name: "link after deletion keeps the holder", events: with(humans("U1", "U2"), link("E1", "U1", "H1"), deleted("U2"), link("E2", "U2", "H1")), human: 1},
		{name: "key shredding requested", events: with(humans("U1"), email("U1"), bot("B1"), shredRequested("U1"), shredRequested("B1"))},
		{name: "key shredded", events: with(humans("U1"), link("E1", "U1", "H1"), bot("B1"), shredded("U1"), shredded("B1"))},
		{name: "deactivate", events: with(humans("U1", "U2"), email("U1"), bot("B1"), deactivation("U1", true), deactivation("U2", true), deactivation("B1", true)), deactivated: 2, deactivatedBots: 1},
		{name: "reactivate", events: with(humans("U1", "U2"), email("U1"), bot("B1"), deactivation("U1", true), deactivation("U2", true), deactivation("B1", true), deactivation("U1", false), deactivation("U2", false), deactivation("B1", false)), human: 1, unverified: 1, bots: 1},
		{name: "verify while deactivated", events: with(humans("U1"), deactivation("U1", true), email("U1")), deactivated: 1},
		{name: "delete while deactivated", events: with(humans("U1"), email("U1"), deactivation("U1", true), deleted("U1"), deactivation("U1", false))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stats := newEVTStats()
			for i, event := range tt.events {
				stats.apply(event, uint64(i+1))
			}
			require.Equal(t, map[accountSeries]int{
				{"human", "active"}:      tt.human,
				{"human", "unverified"}:  tt.unverified,
				{"human", "deactivated"}: tt.deactivated,
				{"bot", "active"}:        tt.bots,
				{"bot", "deactivated"}:   tt.deactivatedBots,
			}, stats.snapshot(nil).Accounts)
		})
	}
}

// TestAccountMetricsMatchUserLimit runs a real core, then replays its EVT
// stream like a started exporter. The active accounts must equal the count of
// the user limit without the deactivated accounts. Verification, identity
// links, deactivation, reactivation and deletion must change the gauge while
// the exporter follows EVT.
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
	unverified := createUser("unverified", false)
	linker := createUser("linker", false)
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

	// Active humans: botowner, alice and gone. Unverified: unverified and
	// linker. The deprecated chatto_users_total is unchanged: it counts every
	// account, bots included, by verified email.
	require.NoError(t, testutil.CollectAndCompare(collector, strings.NewReader(`
# HELP chatto_accounts Current number of non-deleted accounts by kind and status. active: not deactivated and, for humans, with a verified email address or a linked external identity. deactivated: deactivated, whatever the verification. unverified: humans without either that are not deactivated. Bots are never unverified.
# TYPE chatto_accounts gauge
chatto_accounts{kind="bot",status="deactivated"} 1
chatto_accounts{kind="bot",status="active"} 1
chatto_accounts{kind="human",status="deactivated"} 1
chatto_accounts{kind="human",status="active"} 3
chatto_accounts{kind="human",status="unverified"} 2
# HELP chatto_exporter_ready Whether the Chatto exporter has completed initial EVT replay and can collect deployment-wide metrics.
# TYPE chatto_exporter_ready gauge
chatto_exporter_ready 1
# HELP chatto_users_total Deprecated: use chatto_accounts. Current number of registered, non-deleted users by verified-email status.
# TYPE chatto_users_total gauge
chatto_users_total{email_status="unverified"} 8
chatto_users_total{email_status="verified"} 0
`), "chatto_accounts", "chatto_exporter_ready", "chatto_users_total"))

	// waitForAccounts waits until the exporter shows the counts: active,
	// unverified and deactivated humans, then active and deactivated bots.
	waitForAccounts := func(human, unverifiedHumans, deactivatedHumans, bots, deactivatedBots int) {
		t.Helper()
		want := map[accountSeries]int{
			{"human", "active"}:      human,
			{"human", "unverified"}:  unverifiedHumans,
			{"human", "deactivated"}: deactivatedHumans,
			{"bot", "active"}:        bots,
			{"bot", "deactivated"}:   deactivatedBots,
		}
		require.NoError(t, waitFor(func(s statsSnapshot) bool {
			return maps.Equal(s.Accounts, want)
		})(ctx), "want accounts %v", want)
	}
	// Verify an email address, then link an external identity.
	require.NoError(t, chatto.AddVerifiedEmailDirect(ctx, unverified, "unverified@example.com"))
	waitForAccounts(4, 1, 1, 1, 1)
	_, err = chatto.LinkExternalIdentityAs(ctx, core.SystemActorID, "oidc", "oidc", "https://issuer.example", "linker-subject", linker)
	require.NoError(t, err)
	waitForAccounts(5, 0, 1, 1, 1)

	// Reactivate.
	require.NoError(t, chatto.SetUserDeactivated(ctx, owner, paused, false))
	require.NoError(t, chatto.SetUserDeactivated(ctx, owner, pausedBot.User.GetId(), false))
	waitForAccounts(6, 0, 0, 2, 0)
	limitCount, err = chatto.CountUserLimitAccounts(ctx)
	require.NoError(t, err)
	require.Equal(t, 8, limitCount, "without deactivated accounts, the active accounts equal the user limit count")

	// Deactivate, then delete.
	require.NoError(t, chatto.SetUserDeactivated(ctx, owner, paused, true))
	waitForAccounts(5, 0, 1, 2, 0)
	require.NoError(t, chatto.DeleteUser(ctx, core.SystemActorID, gone))
	waitForAccounts(4, 0, 1, 2, 0)
}
