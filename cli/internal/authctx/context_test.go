package authctx

import (
	"testing"

	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"github.com/stretchr/testify/require"
)

func TestPrincipalForContext(t *testing.T) {
	ctx := t.Context()
	_, state := PrincipalForContext(ctx)
	require.Equal(t, PrincipalAbsent, state)
	human := &readmodel.User{Id: "human"}
	bot := &readmodel.User{Id: "bot", IsBot: true}
	cookie := RuntimeCredential{Kind: RuntimeCredentialKindCookieSession, UserID: human.Id, Handle: "cookie"}
	key := RuntimeCredential{Kind: RuntimeCredentialKindBotAPIKey, UserID: bot.Id, Handle: bot.Id}
	for _, tc := range []struct {
		name       string
		user       *readmodel.User
		credential RuntimeCredential
		want       PrincipalKind
	}{
		{"cookie", human, cookie, PrincipalHuman},
		{"bearer", human, RuntimeCredential{Kind: RuntimeCredentialKindBearerToken, UserID: human.Id, Handle: "bearer"}, PrincipalHuman},
		{"bot", bot, key, PrincipalBot},
		{"credential alone", nil, key, PrincipalBot},
		{"no credential", human, RuntimeCredential{}, 0},
		{"no handle", human, RuntimeCredential{Kind: cookie.Kind, UserID: human.Id}, 0},
		{"no ID", nil, RuntimeCredential{Kind: cookie.Kind, Handle: "cookie"}, 0},
		{"unknown kind", nil, RuntimeCredential{Kind: "unknown", UserID: human.Id, Handle: "unknown"}, 0},
		{"wrong ID", human, key, 0},
		{"human with bot key", human, RuntimeCredential{Kind: key.Kind, UserID: human.Id, Handle: human.Id}, 0},
		{"bot with session", bot, RuntimeCredential{Kind: cookie.Kind, UserID: bot.Id, Handle: "cookie"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bound := WithAuthenticatedUser(ctx, tc.user, tc.credential)
			principal, state := PrincipalForContext(bound)
			_, ok := CredentialForContext(bound)
			if tc.want == 0 {
				require.Equal(t, PrincipalInvalid, state)
				require.Empty(t, principal)
				require.False(t, ok)
				require.Nil(t, ForContext(bound))
				return
			}
			require.Equal(t, PrincipalValid, state)
			require.Equal(t, Principal{Kind: tc.want, UserID: tc.credential.UserID}, principal)
			require.True(t, ok)
			require.Equal(t, tc.user, ForContext(bound))
		})
	}
	original := WithAuthenticatedUser(ctx, human, cookie)
	_, state = PrincipalForContext(WithCredential(original, key))
	require.Equal(t, PrincipalInvalid, state)
	replacement := WithAuthenticatedUser(original, bot, key)
	require.Same(t, bot, ForContext(replacement))
	require.Same(t, human, ForContext(original))
}

func TestSystemKeyPrincipal(t *testing.T) {
	ctx := WithSystem(t.Context(), "job")
	p, state := PrincipalForContext(ctx)
	if state != PrincipalValid || p.Kind != PrincipalSystem || p.SystemKeyName != "job" || p.IsAccount() || p.UserID != "" || ForContext(ctx) != nil {
		t.Fatal("system must have no account")
	}
	if _, ok := CredentialForContext(ctx); ok {
		t.Fatal("unexpected session")
	}
	if _, state := PrincipalForContext(WithSystem(ctx, "")); state != PrincipalInvalid {
		t.Fatal("empty name accepted")
	}
	if _, state := PrincipalForContext(WithAnonymous(ctx)); state != PrincipalAnonymous {
		t.Fatal("anonymous request retained authority")
	}
}
