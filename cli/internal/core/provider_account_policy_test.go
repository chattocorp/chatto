package core

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/chattocorp/chatto/cli/internal/config"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/stretchr/testify/require"
)

func TestNormalizeProviderUsername(t *testing.T) {
	for _, tt := range []struct {
		claim, want string
	}{
		{"  John..M...Doe  ", "john.m.doe"},
		{"_foo__bar_", "foo_bar"},
		{"-foo.-_bar-", "foo.bar"},
		{"foo--._bar", "foo-bar"},
		{"john..", "john"},
		{"..john", "john"},
		{"a_", "a"},
		{"._-", ""},
		{"john @ Doe", "john @ doe"},
	} {
		t.Run(tt.claim, func(t *testing.T) {
			require.Equal(t, tt.want, NormalizeProviderUsername(tt.claim))
		})
	}
}

func TestManagedProviderUsernameWithRepeatedPeriods(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	c.config.AuthProviders = []config.AuthProviderConfig{{ID: "company", Type: "github", ManageUsernames: true}}
	for subject, want := range []string{"john.doe", "john.doe-2"} {
		flow := &PendingExternalIdentityFlow{
			Kind: ExternalIdentityFlowKindCreate, ProviderID: "company", ProviderType: "github",
			Issuer: "company", Subject: fmt.Sprint(subject), ProviderUsername: "John..Doe",
		}
		suggestion, err := c.SuggestProviderUsername(flow.ProviderUsername)
		require.NoError(t, err)
		require.Equal(t, want, suggestion)

		user, err := c.CreateUserForExternalIdentity(ctx, "ignored", "John", flow)
		require.NoError(t, err)
		require.Equal(t, want, user.Login)
	}
}

func TestManagedProviderUsernameSyncKeepsLegacyFormatUntilProviderRenames(t *testing.T) {
	for _, tt := range []struct {
		login, claim string
		limit        int
	}{
		{"john..doe", " John..Doe ", 64},
		{"john..doe-2", "john..doe", 64},
		{"foo_", "foo_", 64},
		{"foo_-2", "foo_", 64},
		{"foo--bar-2", "foo--bar", 64},
		{"foo_-2", "foo_x", 6},
	} {
		t.Run(tt.login+" from "+tt.claim, func(t *testing.T) {
			c, _ := setupTestCore(t)
			ctx := testContext(t)
			c.config.AuthProviders = []config.AuthProviderConfig{{
				ID: "company", Type: "github", ManageUsernames: true, UpdateUsernames: true,
			}}
			user := mustCreateUser(t, ctx, c, SystemActorID, "historical-user", "John", "password123")
			recordLegacyLogin(t, ctx, c, user.Id, tt.login)
			require.NoError(t, c.LinkExternalIdentity(ctx, "company", "github", "company", "subject", user.Id))
			c.config.Accounts.MaxLoginLength = &tt.limit

			require.NoError(t, c.SyncProviderUsername(ctx, user.Id, "company", tt.claim))
			current, err := c.GetUser(ctx, user.Id)
			require.NoError(t, err)
			require.Equal(t, tt.login, current.Login)

			require.NoError(t, c.SyncProviderUsername(ctx, user.Id, "company", "New...X"))
			current, err = c.GetUser(ctx, user.Id)
			require.NoError(t, err)
			require.Equal(t, "new.x", current.Login)
		})
	}
}

func TestManagedProviderUsernameTruncatesBeforeSeparator(t *testing.T) {
	c, _ := setupTestCore(t)
	c.config.Accounts.MaxLoginLength = new(6)
	for _, sep := range []string{".", "_", "-"} {
		require.Equal(t, "foo-2", c.loginCandidate("foo"+sep+"x", 2))
	}
}

func TestManagedProviderAccountPolicy(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	c.config.AuthProviders = []config.AuthProviderConfig{{ID: "company", Type: "oidc", IssuerURL: "https://company.example", ManageUsernames: true, AllowUnlinking: new(false)}}
	existing, err := c.CreateUser(ctx, SystemActorID, "alice", "Existing", "password123")
	require.NoError(t, err)
	flow := &PendingExternalIdentityFlow{Kind: ExternalIdentityFlowKindCreate, ProviderID: "company", ProviderType: "oidc", Issuer: "https://company.example", Subject: "new-subject", ProviderUsername: " Alice "}
	user, err := c.CreateUserForExternalIdentity(ctx, "forged", "Alice", flow)
	require.NoError(t, err)
	require.Equal(t, "alice-2", user.Login)
	managed, err := c.UsernameManaged(ctx, user.Id)
	require.NoError(t, err)
	require.True(t, managed)
	_, err = c.UpdateUserLogin(ctx, user.Id, "edited")
	require.ErrorIs(t, err, ErrUsernameManaged)
	_, err = c.UpdateOwnUserProfile(ctx, user.Id, new("edited"), nil, nil)
	require.ErrorIs(t, err, ErrUsernameManaged)
	_, err = c.UpdateOwnUserProfile(ctx, user.Id, nil, new("New display name"), nil)
	require.NoError(t, err)
	require.NoError(t, c.SyncProviderUsername(ctx, user.Id, "company", "changed"))
	unchanged, err := c.GetUser(ctx, user.Id)
	require.NoError(t, err)
	require.Equal(t, "alice-2", unchanged.Login)
	c.config.AuthProviders[0].UpdateUsernames = true
	// Releasing the base name must not make a later sign-in drop the suffix.
	_, err = c.AdminUpdateUserLogin(ctx, existing.Id, "previous-alice")
	require.NoError(t, err)
	require.NoError(t, c.SyncProviderUsername(ctx, user.Id, "company", "alice"))
	unchanged, err = c.GetUser(ctx, user.Id)
	require.NoError(t, err)
	require.Equal(t, "alice-2", unchanged.Login, "sync must retain the existing collision suffix")
	require.NoError(t, c.SyncProviderUsername(ctx, user.Id, "company", "changed"))
	changed, err := c.GetUser(ctx, user.Id)
	require.NoError(t, err)
	require.Equal(t, "changed", changed.Login)
	require.Error(t, c.SyncProviderUsername(ctx, user.Id, "company", "invalid@name"))
	_, err = c.AdminUpdateUserLogin(ctx, user.Id, "operator-name")
	require.NoError(t, err)
	require.NoError(t, c.LinkExternalIdentity(ctx, "backup", "github", "backup", "backup-subject", user.Id))
	links, err := c.ExternalIdentitiesForUser(ctx, user.Id)
	require.NoError(t, err)
	policy := ExternalIdentitySignInPolicy{Issuers: []string{"https://company.example", "backup"}}
	for _, link := range links {
		if link.ProviderID != "company" {
			continue
		}
		err = c.DisconnectExternalIdentityAs(ctx, user.Id, user.Id, link.SubjectHash, policy)
		require.ErrorIs(t, err, ErrExternalIdentityUnlinkDisabled)
		require.NoError(t, c.DisconnectExternalIdentityAs(ctx, SystemActorID, user.Id, link.SubjectHash, policy))
	}
	managed, err = c.UsernameManaged(ctx, user.Id)
	require.NoError(t, err)
	require.False(t, managed)
	_, err = c.UpdateUserLogin(ctx, user.Id, "local-name")
	require.NoError(t, err)
}

func TestManagedProviderProfileKeepsUsername(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	c.config.AuthProviders = []config.AuthProviderConfig{{ID: "company", Type: "github", ManageUsernames: true}}
	user, err := c.CreateUserForExternalIdentity(ctx, "ignored", "Original", &PendingExternalIdentityFlow{
		Kind: ExternalIdentityFlowKindCreate, ProviderID: "company", ProviderType: "github",
		Issuer: "company", Subject: "profile-subject", ProviderUsername: "alice",
	})
	require.NoError(t, err)
	lastChange, err := c.GetLastLoginChange(ctx, user.Id)
	require.NoError(t, err)

	for _, login := range []string{"alice", "  alice  "} {
		t.Run(fmt.Sprintf("unchanged %q", login), func(t *testing.T) {
			displayName, bio := "Updated "+login, "Updated bio "+login
			updated, err := c.UpdateOwnUserProfile(ctx, user.Id, &login, &displayName, &bio)
			require.NoError(t, err)
			require.Equal(t, "alice", updated.Login)
			require.Equal(t, NormalizeDisplayName(displayName), updated.DisplayName)
			require.Equal(t, normalizeBio(bio), updated.Bio)
			stored, err := c.GetUser(ctx, user.Id)
			require.NoError(t, err)
			require.Equal(t, updated.DisplayName, stored.DisplayName)
			require.Equal(t, updated.Bio, stored.Bio)
			currentLastChange, err := c.GetLastLoginChange(ctx, user.Id)
			require.NoError(t, err)
			require.Equal(t, lastChange, currentLastChange, "an unchanged username must not start a cooldown")
		})
	}

	before, err := c.GetUser(ctx, user.Id)
	require.NoError(t, err)
	for _, login := range []string{"renamed", "Alice"} {
		t.Run("reject "+login, func(t *testing.T) {
			_, err := c.UpdateOwnUserProfile(ctx, user.Id, &login, new("Must not save"), new("Must not save"))
			require.ErrorIs(t, err, ErrUsernameManaged)
			stored, err := c.GetUser(ctx, user.Id)
			require.NoError(t, err)
			require.Equal(t, before.Login, stored.Login)
			require.Equal(t, before.DisplayName, stored.DisplayName)
			require.Equal(t, before.Bio, stored.Bio)
		})
	}
}

// A case-only sync must not retain its uniqueness exemption after a rename.
func TestManagedProviderCaseOnlySyncRejectsStaleUsername(t *testing.T) {
	for _, reclaim := range []bool{false, true} {
		t.Run(fmt.Sprintf("reclaimed=%t", reclaim), func(t *testing.T) {
			c, _ := setupTestCore(t)
			ctx := testContext(t)
			user, err := c.CreateUser(ctx, SystemActorID, "Alice", "First", "password123")
			require.NoError(t, err)
			intervened := false
			otherID := ""
			_, err = c.applyLoginChangeChecked(ctx, SystemActorID, user.Id, "alice", false, func() error {
				if intervened {
					return nil
				}
				intervened = true
				// Force a rename after the case-only decision, before the append.
				_, err := c.AdminUpdateUserLogin(ctx, user.Id, "renamed")
				require.NoError(t, err)
				if reclaim {
					other, err := c.CreateUser(ctx, SystemActorID, "alice", "Other", "password123")
					require.NoError(t, err)
					otherID = other.Id
				}
				return nil
			})
			require.ErrorIs(t, err, events.ErrConflict)
			stored, err := c.GetUser(ctx, user.Id)
			require.NoError(t, err)
			require.Equal(t, "renamed", stored.Login)
			if reclaim {
				other, err := c.GetUser(ctx, otherID)
				require.NoError(t, err)
				require.Equal(t, "alice", other.Login)
			}
		})
	}
}

func TestManagedProviderConcurrentCreation(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	cfg := testCoreConfig()
	cfg.AuthProviders = []config.AuthProviderConfig{{ID: "company", Type: "github", ManageUsernames: true}}
	c := startReplica(t, ns, cfg)
	second := startReplica(t, ns, cfg)
	ctx := testContext(t)
	var wg sync.WaitGroup
	results := make(chan string, 4)
	for i := range 4 {
		wg.Go(func() {
			replica := c
			if i%2 == 1 {
				replica = second
			}
			user, err := replica.CreateUserForExternalIdentity(ctx, "ignored", "Person", &PendingExternalIdentityFlow{
				Kind: ExternalIdentityFlowKindCreate, ProviderID: "company", ProviderType: "github", Issuer: "company", Subject: fmt.Sprint(i), ProviderUsername: "person",
			})
			if err != nil {
				t.Errorf("create: %v", err)
				return
			}
			results <- user.Login
		})
	}
	wg.Wait()
	close(results)
	names := map[string]bool{}
	for name := range results {
		require.False(t, names[name])
		names[name] = true
	}
	require.Len(t, names, 4)
	for _, name := range []string{"person", "person-2", "person-3", "person-4"} {
		require.True(t, names[name])
	}
	replayed := startReplica(t, ns, cfg)
	for i := range 4 {
		user, err := replayed.GetUserByExternalIdentity(ctx, "company", fmt.Sprint(i))
		require.NoError(t, err)
		require.NotNil(t, user)
		require.True(t, names[user.Login])
		managed, err := replayed.UsernameManaged(ctx, user.Id)
		require.NoError(t, err)
		require.True(t, managed)
	}
	_, err := c.SuggestProviderUsername("admin")
	require.True(t, errors.Is(err, ErrUsernameBlocked))
}

func TestManagedProviderUsernameValidation(t *testing.T) {
	c, _ := setupTestCore(t)
	c.config.Accounts.MaxLoginLength = new(80)
	ctx := testContext(t)
	c.config.AuthProviders = []config.AuthProviderConfig{{ID: "company", Type: "github", ManageUsernames: true}}
	for _, base := range []string{"", "person@example.com", "admin", "a", "a_", "._-", strings.Repeat("x", c.LoginLengthLimit()+1)} {
		_, err := c.CreateUserForExternalIdentity(ctx, "valid-override", "Person", &PendingExternalIdentityFlow{
			Kind: ExternalIdentityFlowKindCreate, ProviderID: "company", ProviderType: "github", Issuer: "company", Subject: "validation", ProviderUsername: base,
		})
		require.Error(t, err)
	}
	base := strings.Repeat("x", c.LoginLengthLimit())
	_, err := c.CreateUser(ctx, SystemActorID, base, "Existing", "password123")
	require.NoError(t, err)
	user, err := c.CreateUserForExternalIdentity(ctx, "ignored", "Person", &PendingExternalIdentityFlow{
		Kind: ExternalIdentityFlowKindCreate, ProviderID: "company", ProviderType: "github", Issuer: "company", Subject: "long", ProviderUsername: base,
	})
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("x", c.LoginLengthLimit()-2)+"-2", user.Login)
	_, err = c.CreateUserForExternalIdentity(ctx, "ignored", "Person", &PendingExternalIdentityFlow{
		Kind: ExternalIdentityFlowKindCreate, ProviderID: "company", ProviderType: "github", Issuer: "company", Subject: "long", ProviderUsername: "different",
	})
	require.ErrorIs(t, err, ErrExternalIdentityAlreadyClaimed)
}

func TestManagedProviderDoesNotRestrictBotUsername(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	owner, err := c.CreateUser(ctx, SystemActorID, "bot-policy-owner", "Owner", "password123")
	require.NoError(t, err)
	allowBotCreation(t, ctx, c, owner.Id)
	bot, err := c.CreateBot(ctx, owner.Id, "policy-bot", "Bot")
	require.NoError(t, err)
	c.config.AuthProviders = []config.AuthProviderConfig{{ID: "company", Type: "github", ManageUsernames: true}}
	_, err = c.UpdateOwnUserProfile(ctx, bot.User.Id, new("renamed-bot"), nil, nil)
	require.NoError(t, err)
}

func TestManagedProviderLegacyOIDCRestrictions(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	c.config.AuthProviders = []config.AuthProviderConfig{{ID: "company", Type: "oidc", IssuerURL: "https://company.example", ManageUsernames: true, AllowUnlinking: new(false)}}
	user, err := c.CreateUser(ctx, SystemActorID, "legacy-managed", "Legacy", "password123")
	require.NoError(t, err)
	hash := externalIdentityHash("https://company.example", "legacy-subject")
	_, err = c.appendUserEvent(ctx, user.Id, newEvent(SystemActorID, &evtv1.Event{Event: &evtv1.Event_UserOidcSubjectLinked{
		UserOidcSubjectLinked: &evtv1.UserOIDCSubjectLinkedEvent{UserId: user.Id, SubjectHash: hash},
	}}), "", nil)
	require.NoError(t, err)
	_, err = c.UpdateOwnUserProfile(ctx, user.Id, new("bypass"), nil, nil)
	require.ErrorIs(t, err, ErrUsernameManaged)
	err = c.DisconnectExternalIdentityAs(ctx, user.Id, user.Id, hash, ExternalIdentitySignInPolicy{PasswordLoginEnabled: true})
	require.ErrorIs(t, err, ErrExternalIdentityUnlinkDisabled)
	require.NoError(t, c.CompleteLegacyOIDCIdentityLink(ctx, user.Id, "company", "https://company.example", "legacy-subject"))
	managed, err := c.UsernameManaged(ctx, user.Id)
	require.NoError(t, err)
	require.True(t, managed)
}

func TestManagedProviderDisplayNamePolicy(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	c.config.AuthProviders = []config.AuthProviderConfig{{ID: "bsky", Type: config.AuthProviderTypeATProto, ManageDisplayNames: true}}
	flow := &PendingExternalIdentityFlow{
		Kind: ExternalIdentityFlowKindCreate, ProviderID: "bsky", ProviderType: config.AuthProviderTypeATProto,
		Issuer: "bsky", Subject: "did:plc:alice", ProviderDisplayName: " Alice in Bluesky ",
	}
	user, err := c.CreateUserForExternalIdentity(ctx, "alice", "Forged name", flow)
	require.NoError(t, err)
	require.Equal(t, "Alice in Bluesky", user.DisplayName, "client input must not replace a managed name")

	managed, err := c.DisplayNameManaged(ctx, user.Id)
	require.NoError(t, err)
	require.True(t, managed)
	usernameManaged, err := c.UsernameManaged(ctx, user.Id)
	require.NoError(t, err)
	require.False(t, usernameManaged, "display-name management must not manage the username")

	_, err = c.UpdateUserDisplayName(ctx, user.Id, "Edited")
	require.ErrorIs(t, err, ErrDisplayNameManaged)
	_, err = c.UpdateOwnUserProfile(ctx, user.Id, nil, new("Edited"), nil)
	require.ErrorIs(t, err, ErrDisplayNameManaged)
	// A full-profile submission with the unchanged name only edits other fields.
	updated, err := c.UpdateOwnUserProfile(ctx, user.Id, new("alice-renamed"), new("Alice in Bluesky"), new("bio"))
	require.NoError(t, err)
	require.Equal(t, "alice-renamed", updated.Login)
	require.Equal(t, "bio", updated.Bio)

	// Without update_display_names, sign-in leaves the name unchanged.
	require.NoError(t, c.SyncProviderDisplayName(ctx, user.Id, "bsky", "bsky", "did:plc:alice", "Renamed upstream"))
	stored, err := c.GetUser(ctx, user.Id)
	require.NoError(t, err)
	require.Equal(t, "Alice in Bluesky", stored.DisplayName)

	c.config.AuthProviders[0].UpdateDisplayNames = true
	require.NoError(t, c.SyncProviderDisplayName(ctx, user.Id, "bsky", "bsky", "did:plc:alice", "Renamed upstream"))
	stored, err = c.GetUser(ctx, user.Id)
	require.NoError(t, err)
	require.Equal(t, "Renamed upstream", stored.DisplayName)
	// An empty or invalid provider name keeps the current name.
	require.NoError(t, c.SyncProviderDisplayName(ctx, user.Id, "bsky", "bsky", "did:plc:alice", ""))
	require.NoError(t, c.SyncProviderDisplayName(ctx, user.Id, "bsky", "bsky", "did:plc:alice", "\u200b"))
	stored, err = c.GetUser(ctx, user.Id)
	require.NoError(t, err)
	require.Equal(t, "Renamed upstream", stored.DisplayName)

	// Operators can still change a managed name.
	_, err = c.AdminUpdateUserProfile(ctx, user.Id, nil, new("Operator name"), nil)
	require.NoError(t, err)

	// After unlinking, the provider neither manages nor updates the name.
	require.NoError(t, c.LinkExternalIdentity(ctx, "backup", "github", "backup", "backup-subject", user.Id))
	links, err := c.ExternalIdentitiesForUser(ctx, user.Id)
	require.NoError(t, err)
	policy := ExternalIdentitySignInPolicy{Issuers: []string{"bsky", "backup"}}
	for _, link := range links {
		if link.ProviderID == "bsky" {
			require.NoError(t, c.DisconnectExternalIdentityAs(ctx, user.Id, user.Id, link.SubjectHash, policy))
		}
	}
	managed, err = c.DisplayNameManaged(ctx, user.Id)
	require.NoError(t, err)
	require.False(t, managed)
	require.ErrorIs(t, c.SyncProviderDisplayName(ctx, user.Id, "bsky", "bsky", "did:plc:alice", "Upstream again"), ErrExternalIdentityNotFound)
	_, err = c.UpdateUserDisplayName(ctx, user.Id, "Local name")
	require.NoError(t, err)
}

func TestManagedProviderDisplayNameFallsBackToUsername(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	c.config.AuthProviders = []config.AuthProviderConfig{{ID: "company", Type: "github", ManageDisplayNames: true}}
	user, err := c.CreateUserForExternalIdentity(ctx, "octocat", "Forged name", &PendingExternalIdentityFlow{
		Kind: ExternalIdentityFlowKindCreate, ProviderID: "company", ProviderType: "github",
		Issuer: "company", Subject: "no-name-subject",
	})
	require.NoError(t, err)
	require.Equal(t, "octocat", user.DisplayName, "a flow without a provider name falls back to the username")

	emailUser, err := c.CreateUserForExternalIdentity(ctx, "mona", "Forged name", &PendingExternalIdentityFlow{
		Kind: ExternalIdentityFlowKindCreate, ProviderID: "company", ProviderType: "github",
		Issuer: "company", Subject: "email-name-subject", ProviderDisplayName: "mona@example.com",
	})
	require.NoError(t, err)
	require.Equal(t, "mona", emailUser.DisplayName, "an email-shaped provider name must not become public")
}

func TestProviderDisplayName(t *testing.T) {
	long := strings.Repeat("a", MaxDisplayNameLength-1) + "👍🏽"
	tests := []struct {
		name       string
		candidates []string
		want       string
	}{
		{"first valid", []string{" Alice ", "alice.bsky.social"}, "Alice"},
		{"empty falls back", []string{"", "alice.bsky.social"}, "alice.bsky.social"},
		{"invalid falls back", []string{"\u200b", "handle"}, "handle"},
		{"email skipped", []string{"alice@example.com", "alice"}, "alice"},
		{"only email", []string{"Alice.Person@example.com"}, ""},
		{"angle suffix", []string{" Foo Bar <foo@bar.com> "}, "Foo Bar"},
		{"parenthesis suffix", []string{"Foo Bar (foo@bar.com)"}, "Foo Bar"},
		{"suffix before truncation", []string{"Foo Bar <very.long.address@example.com>"}, "Foo Bar"},
		{"suffix only", []string{"<foo@bar.com>", "handle"}, "handle"},
		{"embedded email", []string{"Foo foo@bar.com Bar", "handle"}, "handle"},
		{"email remains", []string{"foo@bar.com <other@bar.com>", "handle"}, "handle"},
		{"ordinary suffix", []string{"Foo Bar (Team)"}, "Foo Bar (Team)"},
		{"at sign in a name", []string{"Alice @ Work"}, "Alice @ Work"},
		{"at-prefixed handle", []string{"@alice"}, "@alice"},
		{"none", []string{"", "  "}, ""},
		{"long cut at grapheme", []string{strings.Repeat("b", 40)}, strings.Repeat("b", MaxDisplayNameLength)},
		{"emoji not split", []string{long}, strings.Repeat("a", MaxDisplayNameLength-1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, ProviderDisplayName(tt.candidates...))
		})
	}
}

// Another linked identity of the same provider must not let an unlinked
// identity update the name.
func TestSyncProviderDisplayNameRequiresExactIdentity(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	c.config.AuthProviders = []config.AuthProviderConfig{{ID: "company", Type: "github", ManageDisplayNames: true, UpdateDisplayNames: true}}
	user := mustCreateUser(t, ctx, c, SystemActorID, "person", "Original", "password123")
	require.NoError(t, c.LinkExternalIdentity(ctx, "company", "github", "company", "first", user.Id))
	require.NoError(t, c.LinkExternalIdentity(ctx, "company", "github", "company", "second", user.Id))
	links, err := c.ExternalIdentitiesForUser(ctx, user.Id)
	require.NoError(t, err)
	policy := ExternalIdentitySignInPolicy{Issuers: []string{"company"}}
	for _, link := range links {
		if link.Subject == "first" {
			require.NoError(t, c.DisconnectExternalIdentityAs(ctx, SystemActorID, user.Id, link.SubjectHash, policy))
		}
	}
	require.ErrorIs(t, c.SyncProviderDisplayName(ctx, user.Id, "company", "company", "first", "From first"), ErrExternalIdentityNotFound)
	require.NoError(t, c.SyncProviderDisplayName(ctx, user.Id, "company", "company", "second", "From second"))
	stored, err := c.GetUser(ctx, user.Id)
	require.NoError(t, err)
	require.Equal(t, "From second", stored.DisplayName)
}
