package config

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadConfig_AuthProvidersFromEnv(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get working directory: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to change to temp directory: %v", err)
	}
	t.Cleanup(func() { os.Chdir(originalDir) })

	t.Setenv("CHATTO_WEBSERVER_URL", "https://chat.example")
	t.Setenv("CHATTO_WEBSERVER_PORT", "4000")
	t.Setenv("CHATTO_WEBSERVER_COOKIE_SIGNING_SECRET", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	t.Setenv("CHATTO_CORE_SECRET_KEY", "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789")
	t.Setenv("CHATTO_CORE_ASSETS_SIGNING_SECRET", "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_ID", "hub")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_TYPE", "oidc")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_LABEL", "Chatto Hub")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_ISSUER_URL", "https://id.example")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_CLIENT_ID", "chatto")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_CLIENT_SECRET", "secret")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_TOKEN_ENDPOINT_AUTH_METHOD", "client_secret_post")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_SCOPES", "openid, profile, groups, email")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_REQUEST_EMAIL", "false")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_MATCH_BY_VERIFIED_EMAIL", "true")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_MATCH_EMAIL_DOMAINS", "example.com, Example.org")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_AUTO_PROVISION", "true")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_MANAGE_USERNAMES", "true")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_UPDATE_USERNAMES", "true")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_MANAGE_DISPLAY_NAMES", "true")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_UPDATE_DISPLAY_NAMES", "true")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_ALLOW_UNLINKING", "false")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_USERNAME_CLAIM", "handle")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_ALLOWED_GROUPS", "chat-users, admins")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_GROUPS_CLAIM", "roles")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_GROUP_ROLES", "chat-mods:moderator it-ops:admin")
	t.Setenv("CHATTO_AUTH_PROVIDERS_1_ID", "github-main")
	t.Setenv("CHATTO_AUTH_PROVIDERS_1_TYPE", "github")
	t.Setenv("CHATTO_AUTH_PROVIDERS_1_CLIENT_ID", "github-id")
	t.Setenv("CHATTO_AUTH_PROVIDERS_1_CLIENT_SECRET", "github-secret")

	cfg, err := ReadConfig("")
	if err != nil {
		t.Fatalf("ReadConfig() failed: %v", err)
	}
	if len(cfg.Auth.Providers) != 2 {
		t.Fatalf("Auth.Providers len = %d, want 2", len(cfg.Auth.Providers))
	}
	if cfg.Auth.Providers[0].TokenEndpointAuthMethod != "client_secret_post" {
		t.Fatal("token authentication override was not loaded")
	}
	if got := cfg.Auth.Providers[0]; got.ID != "hub" || got.Type != AuthProviderTypeOpenIDConnect || got.Label != "Chatto Hub" || got.IssuerURL != "https://id.example" || got.ClientID != "chatto" || got.ClientSecret != "secret" {
		t.Fatalf("Auth.Providers[0] = %+v", got)
	}
	if got := cfg.Auth.Providers[0]; got.RequestEmail == nil || *got.RequestEmail {
		t.Fatalf("Auth.Providers[0].RequestEmail = %v, want false", got.RequestEmail)
	}
	if got := cfg.Auth.Providers[0]; !got.ManageUsernames || !got.UpdateUsernames || !got.ManageDisplayNames || !got.UpdateDisplayNames || got.AllowUnlinking == nil || *got.AllowUnlinking || got.UsernameClaim != "handle" {
		t.Fatal("provider account policy did not load from environment")
	}
	if got := cfg.Auth.Providers[0]; got.AutoProvision == nil || !*got.AutoProvision {
		t.Fatalf("Auth.Providers[0].AutoProvision = %v, want true", got.AutoProvision)
	}
	if got := strings.Join(cfg.Auth.Providers[0].Scopes, ","); got != "openid,profile,groups,email" {
		t.Fatalf("Auth.Providers[0].Scopes = %q", got)
	}
	if got := cfg.Auth.Providers[0].GroupRoles; got != "chat-mods:moderator it-ops:admin" {
		t.Fatalf("Auth.Providers[0].GroupRoles = %q", got)
	}
	for email, want := range map[string]bool{
		"user@example.org": true, "user@example.com": true, "user@sub.example.com": false, "user@badexample.com": false, "user@@example.com": false, "": false,
	} {
		if cfg.Auth.Providers[0].CanMatchVerifiedEmail(email) != want || cfg.Auth.Providers[1].CanMatchVerifiedEmail(email) {
			t.Fatal("unexpected provider email match policy")
		}
	}
	if got := cfg.Auth.Providers[0]; strings.Join(got.AllowedGroups, ",") != "chat-users,admins" || got.GroupsClaim != "roles" {
		t.Fatalf("Auth.Providers[0] group restriction = %v from %q", got.AllowedGroups, got.GroupsClaim)
	}
	if got := cfg.Auth.Providers[1]; got.ID != "github-main" || got.Type != AuthProviderTypeGitHub || got.ClientID != "github-id" || got.ClientSecret != "github-secret" {
		t.Fatalf("Auth.Providers[1] = %+v", got)
	}
}

func TestAuthProviderConfig_RequestEmailDefault(t *testing.T) {
	if got := (AuthProviderConfig{}).RequestEmailOrDefault(); got {
		t.Fatalf("RequestEmailOrDefault() = %v, want false", got)
	}
}

func TestReadConfig_AuthProvidersEnvOverridesFile(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get working directory: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to change to temp directory: %v", err)
	}
	t.Cleanup(func() { os.Chdir(originalDir) })

	configContent := `
[webserver]
url = "https://chat.example"
port = 4000
cookie_signing_secret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

[core]
secret_key = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"

[core.assets]
signing_secret = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

[[auth.providers]]
id = "toml-github"
type = "github"
client_id = "toml-id"
client_secret = "toml-secret"
request_email = true
match_by_verified_email = true
match_email_domains = ["example.org"]
`
	if err := os.WriteFile(filepath.Join(tmpDir, "chatto.toml"), []byte(configContent), 0644); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}
	t.Setenv("CHATTO_AUTH_PROVIDERS_7_FUTURE", "ignored")
	fromFile, err := ReadConfig("")
	if err != nil {
		t.Fatal(err)
	}
	if len(fromFile.Auth.Providers) != 1 || fromFile.Auth.Providers[0].ID != "toml-github" {
		t.Fatal("unknown field replaced the file provider")
	}
	if provider := fromFile.Auth.Providers[0]; !provider.CanMatchVerifiedEmail("user@example.org") || provider.CanMatchVerifiedEmail("user@example.net") {
		t.Fatal("incorrect TOML email match policy")
	}
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_ID", "env-discord")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_TYPE", "discord")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_CLIENT_ID", "env-id")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_CLIENT_SECRET", "env-secret")

	cfg, err := ReadConfig("")
	if err != nil {
		t.Fatalf("ReadConfig() failed: %v", err)
	}
	if len(cfg.Auth.Providers) != 1 {
		t.Fatalf("Auth.Providers len = %d, want 1", len(cfg.Auth.Providers))
	}
	if got := cfg.Auth.Providers[0]; got.ID != "env-discord" || got.Type != AuthProviderTypeDiscord {
		t.Fatalf("Auth.Providers[0] = %+v", got)
	}
}

func TestReadConfig_UnknownIndexedEnvFields(t *testing.T) {
	t.Chdir(t.TempDir())
	validCheckEnvironment(t)
	var warnings strings.Builder
	previous := log.Writer()
	log.SetOutput(&warnings)
	t.Cleanup(func() { log.SetOutput(previous) })

	names := []string{
		"CHATTO_AUTH_PROVIDERS_0_FUTURE_SECRET",
		"CHATTO_AUTH_PROVIDERS_42_NEW_OPTION",
		"CHATTO_BOOTSTRAP_USERS_1_NEW_OPTION",
		"CHATTO_BOOTSTRAP_BOTS_9_NEW_OPTION",
	}
	for _, name := range names {
		t.Setenv(name, "private-sentinel=hidden")
	}
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_ID", "github")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_TYPE", "github")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_CLIENT_ID", "client")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_CLIENT_SECRET", "private-sentinel")

	cfg, err := ReadServerConfig("")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Auth.Providers) != 1 || cfg.Auth.Providers[0].ID != "github" {
		t.Fatal("expected only the configured GitHub provider")
	}
	if len(cfg.Bootstrap.Users) != 0 || len(cfg.Bootstrap.Bots) != 0 {
		t.Fatal("unknown fields created bootstrap entries")
	}
	if strings.Contains(warnings.String(), "private-sentinel") || strings.Contains(warnings.String(), "hidden") {
		t.Fatal("warning exposed a configuration value")
	}
	for _, name := range names {
		if strings.Count(warnings.String(), name) != 1 {
			t.Errorf("want one warning for %s", name)
		}
	}
}

func TestAuthProviderEnvRejectsInvalidInput(t *testing.T) {
	cleanCheckEnvironment(t)
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_FUTURE", "ignored")
	for _, tc := range []struct{ suffix, want string }{
		{"0", "must use"},
		{"0_", "must use"},
		{"0_BAD-NAME", "must use"},
		{"-1_FUTURE", "invalid provider index"},
		{"+1_FUTURE", "invalid provider index"},
		{"abc_FUTURE", "invalid provider index"},
		{"999999999999999999999_FUTURE", "invalid provider index"},
		{"0_MATCH_BY_VERIFIED_EMAIL", "must be a boolean"},
		{"0_MANAGE_DISPLAY_NAMES", "must be a boolean"},
	} {
		t.Run(tc.suffix, func(t *testing.T) {
			t.Setenv("CHATTO_AUTH_PROVIDERS_"+tc.suffix, "private-sentinel")
			err := applyAuthProviderEnv(&ChattoConfig{})
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private-sentinel") {
				t.Fatalf("want %q without the value", tc.want)
			}
		})
	}
}

func TestEmptyMatchEmailDomainsEnv(t *testing.T) {
	cleanCheckEnvironment(t)
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_MATCH_EMAIL_DOMAINS", " , ")
	if err := applyAuthProviderEnv(&ChattoConfig{}); err == nil || !strings.Contains(err.Error(), "must list at least one value") {
		t.Fatalf("expected empty domain restriction error, got %v", err)
	}
}

func TestReadConfig_EmptyAuthProviderAllowedGroupsEnv(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("CHATTO_WEBSERVER_URL", "https://chat.example")
	t.Setenv("CHATTO_WEBSERVER_PORT", "4000")
	t.Setenv("CHATTO_WEBSERVER_COOKIE_SIGNING_SECRET", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	t.Setenv("CHATTO_CORE_SECRET_KEY", "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789")
	t.Setenv("CHATTO_CORE_ASSETS_SIGNING_SECRET", "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_ID", "hub")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_ALLOWED_GROUPS", " , ")

	_, err := ReadConfig("")
	if err == nil || !strings.Contains(err.Error(), "must list at least one value") {
		t.Fatalf("ReadConfig() error = %v, want empty restriction error", err)
	}
}

func TestReadConfig_InvalidAuthProvidersEnvIndexGap(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get working directory: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to change to temp directory: %v", err)
	}
	t.Cleanup(func() { os.Chdir(originalDir) })

	t.Setenv("CHATTO_WEBSERVER_URL", "https://chat.example")
	t.Setenv("CHATTO_WEBSERVER_PORT", "4000")
	t.Setenv("CHATTO_WEBSERVER_COOKIE_SIGNING_SECRET", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	t.Setenv("CHATTO_CORE_SECRET_KEY", "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789")
	t.Setenv("CHATTO_CORE_ASSETS_SIGNING_SECRET", "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_FUTURE", "ignored")
	t.Setenv("CHATTO_AUTH_PROVIDERS_1_ID", "github")

	_, err = ReadConfig("")
	if err == nil || !strings.Contains(err.Error(), "indexes must be contiguous") {
		t.Fatalf("ReadConfig() error = %v, want contiguous index error", err)
	}
}

func TestReadConfig_LegacyOIDCEnv(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get working directory: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to change to temp directory: %v", err)
	}
	t.Cleanup(func() { os.Chdir(originalDir) })

	t.Setenv("CHATTO_WEBSERVER_URL", "https://chat.example")
	t.Setenv("CHATTO_WEBSERVER_PORT", "4000")
	t.Setenv("CHATTO_WEBSERVER_COOKIE_SIGNING_SECRET", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	t.Setenv("CHATTO_CORE_SECRET_KEY", "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789")
	t.Setenv("CHATTO_CORE_ASSETS_SIGNING_SECRET", "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_FUTURE", "ignored")
	t.Setenv("CHATTO_AUTH_OIDC_ENABLED", "true")
	t.Setenv("CHATTO_AUTH_OIDC_ISSUER_URL", "https://id.example")
	t.Setenv("CHATTO_AUTH_OIDC_CLIENT_ID", "chatto")
	t.Setenv("CHATTO_AUTH_OIDC_CLIENT_SECRET", "secret")

	cfg, err := ReadConfig("")
	if err != nil {
		t.Fatalf("ReadConfig() failed: %v", err)
	}
	if len(cfg.Auth.Providers) != 1 {
		t.Fatalf("Auth.Providers len = %d, want 1", len(cfg.Auth.Providers))
	}
	got := cfg.Auth.Providers[0]
	if got.ID != "oidc" || got.Type != AuthProviderTypeOpenIDConnect || got.Label != "Chatto Hub" || got.IssuerURL != "https://id.example" || got.ClientID != "chatto" || got.ClientSecret != "secret" {
		t.Fatalf("legacy OIDC provider = %+v", got)
	}
}

func TestReadConfig_LegacyOIDCEnvCannotCombineWithAuthProvidersEnv(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get working directory: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to change to temp directory: %v", err)
	}
	t.Cleanup(func() { os.Chdir(originalDir) })

	t.Setenv("CHATTO_WEBSERVER_URL", "https://chat.example")
	t.Setenv("CHATTO_WEBSERVER_PORT", "4000")
	t.Setenv("CHATTO_WEBSERVER_COOKIE_SIGNING_SECRET", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	t.Setenv("CHATTO_CORE_SECRET_KEY", "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789")
	t.Setenv("CHATTO_CORE_ASSETS_SIGNING_SECRET", "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_ID", "github")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_TYPE", "github")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_CLIENT_ID", "id")
	t.Setenv("CHATTO_AUTH_PROVIDERS_0_CLIENT_SECRET", "secret")
	t.Setenv("CHATTO_AUTH_OIDC_ENABLED", "true")

	_, err = ReadConfig("")
	if err == nil || !strings.Contains(err.Error(), "cannot be combined") {
		t.Fatalf("ReadConfig() error = %v, want combined provider env error", err)
	}
}
