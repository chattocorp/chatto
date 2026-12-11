package exporter

import (
	"context"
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

func TestActiveAccounts(t *testing.T) {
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
			require.Equal(t, map[string]int{"human": tt.human, "bot": tt.bots}, stats.snapshot(nil).ActiveAccounts)
		})
	}
}

// TestActiveAccountsMatchUserLimit replays the EVT stream that a real core
// wrote and compares the exporter's metric with the count of the user limit.
func TestActiveAccountsMatchUserLimit(t *testing.T) {
	_, nc := chattotest.StartNATS(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	coreCfg := config.CoreConfig{SecretKey: "test-core-secret", Assets: config.AssetsConfig{SigningSecret: "test-signing-secret"}}
	chatto, err := core.NewChattoCore(ctx, nc, coreCfg)
	require.NoError(t, err)
	chattotest.StartService(t, "ChattoCore", chatto.Run, chatto.WaitForBoot)

	createUser := func(login string) string {
		user, err := chatto.CreateUser(ctx, core.SystemActorID, login, login, "password-123")
		require.NoError(t, err)
		return user.GetId()
	}
	link := func(userID, subject string) {
		require.NoError(t, chatto.LinkExternalIdentity(ctx, "oidc", "oidc", "https://issuer.example", subject, userID))
	}

	createUser("unverified")
	verified := createUser("verified")
	require.NoError(t, chatto.AddVerifiedEmailDirect(ctx, verified, "verified@example.com"))
	link(verified, "verified-subject")
	link(createUser("external"), "external-subject")
	unlinked := createUser("unlinked")
	link(unlinked, "unlinked-subject")
	require.NoError(t, chatto.DisconnectExternalIdentityAs(ctx, unlinked, unlinked,
		core.ExternalIdentityHash("https://issuer.example", "unlinked-subject"),
		core.ExternalIdentitySignInPolicy{PasswordLoginEnabled: true}))
	gone := createUser("gone")
	require.NoError(t, chatto.AddVerifiedEmailDirect(ctx, gone, "gone@example.com"))
	require.NoError(t, chatto.DeleteUser(ctx, core.SystemActorID, gone))

	require.NoError(t, chatto.AssignConfiguredOwnerRole(ctx, verified))
	_, err = chatto.CreateBot(ctx, verified, "keptbot", "Kept Bot")
	require.NoError(t, err)
	goneBot, err := chatto.CreateBot(ctx, verified, "gonebot", "Gone Bot")
	require.NoError(t, err)
	require.NoError(t, chatto.DeleteUser(ctx, core.SystemActorID, goneBot.User.GetId()))

	limitCount, err := chatto.CountUserLimitAccounts(ctx)
	require.NoError(t, err)
	require.Equal(t, 3, limitCount)

	server, err := New(Options{NC: nc, Core: coreCfg})
	require.NoError(t, err)
	server.js, err = jetstream.New(nc)
	require.NoError(t, err)
	require.NoError(t, server.initResources(ctx))
	chattotest.StartService(t, "EVT replay", server.runEVTReplay, func(ctx context.Context) error {
		for !server.stats.snapshot(nil).ReplayComplete {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(10 * time.Millisecond):
			}
		}
		return nil
	})

	require.NoError(t, testutil.CollectAndCompare(newCollector(server), strings.NewReader(`
# HELP chatto_active_accounts Current number of accounts that count toward the user limit, by kind.
# TYPE chatto_active_accounts gauge
chatto_active_accounts{kind="bot"} 1
chatto_active_accounts{kind="human"} 2
`), "chatto_active_accounts"))
}
