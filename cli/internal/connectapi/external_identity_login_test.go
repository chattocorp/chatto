package connectapi

import (
	"regexp"
	"strings"
	"testing"

	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/stretchr/testify/require"
)

func TestAvailableExternalIdentityLoginKeepsAvailableHint(t *testing.T) {
	env := newConnectAPITestEnv(t)
	if got := availableExternalIdentityLogin(env.core, "flow-token", "alice"); got != "alice" {
		t.Fatalf("available hint = %q, want alice", got)
	}
}

func TestAvailableExternalIdentityLoginSuffixesUnavailableHint(t *testing.T) {
	env := newConnectAPITestEnv(t)
	first := availableExternalIdentityLogin(env.core, "flow-token", "admin")
	second := availableExternalIdentityLogin(env.core, "flow-token", "admin")
	if first != second {
		t.Fatalf("suggestion changed across reads: %q then %q", first, second)
	}
	if !regexp.MustCompile(`^admin-[0-9]{4}$`).MatchString(first) {
		t.Fatalf("suffixed hint = %q", first)
	}
	if !env.core.IsLoginAvailable(first) {
		t.Fatalf("suffixed hint %q is unavailable", first)
	}
}

func TestAvailableExternalIdentityLoginTrimsTruncatedSeparators(t *testing.T) {
	env := newConnectAPITestEnv(t)
	limit := env.core.LoginLengthLimit()
	for _, sep := range []string{".", "_", "-"} {
		prefix := strings.Repeat("a", limit-1)
		require.Equal(t, prefix, availableExternalIdentityLogin(env.core, "token", prefix+sep+"b"))

		base := strings.Repeat("a", limit-6)
		hint := base + sep + "abcde"
		_, err := env.core.CreateUser(env.ctx, core.SystemActorID, hint, "Test user", "password123")
		require.NoError(t, err)
		got := availableExternalIdentityLogin(env.core, "token", hint)
		require.Regexp(t, "^"+base+"-[0-9]{4}$", got)
	}
}
