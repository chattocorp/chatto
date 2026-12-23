package config

import (
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSystemKeyConfiguration(t *testing.T) {
	validCheckEnvironment(t)
	secret, hash := GenerateSystemKey()
	other, digest := GenerateSystemKey()
	path := filepath.Join(t.TempDir(), "chatto.toml")
	require.NoError(t, os.WriteFile(path, []byte("[[system_api_keys]]\nname='local'\nkey_hash='"+hash+"'\nallowed_cidrs=['::ffff:192.0.2.0/120']\n"), 0600))
	load := func() SystemKeys {
		c, err := ReadConfig(path)
		require.NoError(t, err)
		keys, err := c.CompileSystemKeys()
		require.NoError(t, err)
		return keys
	}
	addr := netip.MustParseAddr("192.0.2.255")
	name, ok := load().Authenticate(secret, addr)
	require.True(t, ok)
	require.Equal(t, "local", name)
	entries := []SystemAPIKey{{"old", hash, []string{"192.0.2.0/24"}}, {"new", digest, []string{"2001:db8::/64"}}}
	raw, err := json.Marshal(entries)
	require.NoError(t, err)
	t.Setenv(systemKeysEnv, string(raw))
	keys := load()
	for _, tc := range []struct{ secret, ip, want string }{
		{secret, "::ffff:192.0.2.0", "old"}, {secret, "192.0.3.0", ""}, {other, "192.0.2.0", ""}, {secret, "2001:db8::", ""}, {other, "2001:db8::1", "new"}, {other, "2001:db8:0:1::", ""},
	} {
		name, ok := keys.Authenticate(tc.secret, netip.MustParseAddr(tc.ip))
		require.Equal(t, tc.want, name)
		require.Equal(t, tc.want != "", ok)
	}
	t.Setenv(systemKeysEnv, "[]")
	_, ok = load().Authenticate(secret, addr)
	require.False(t, ok)
	for _, bad := range []string{"", "null", "[] []", "[{\"secret\":\"" + secret + "\"}]"} {
		t.Setenv(systemKeysEnv, bad)
		_, err := ReadConfig(path)
		require.Error(t, err)
		require.NotContains(t, err.Error(), secret)
	}
	for _, bad := range []SystemAPIKey{
		{"old", digest, []string{"::1/128"}}, {"other", verifierPrefix + strings.ToUpper(strings.TrimPrefix(hash, verifierPrefix)), []string{"::1/128"}}, {"bad name", digest, nil}, {"bad", secret, nil}, {"bad", digest, nil}, {"bad", digest, []string{"::/0"}}, {"bad", digest, []string{"0.0.0.0/0"}}, {"bad", digest, []string{"::ffff:192.0.2.1/96"}}, {"bad", digest, []string{"::ffff:192.0.2.1/95"}}, {"bad", digest, []string{"192.0.2.1"}},
	} {
		c := ChattoConfig{SystemAPIKeys: []SystemAPIKey{entries[0], bad}}
		_, err := c.CompileSystemKeys()
		require.Error(t, err)
		require.NotContains(t, err.Error(), secret)
		require.NotContains(t, err.Error(), digest)
	}
}
