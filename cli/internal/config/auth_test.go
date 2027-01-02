package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAuthConfig_DirectLogin(t *testing.T) {
	if !(&AuthConfig{}).DirectLoginOrDefault() {
		t.Fatal("unset password login = false, want true")
	}

	disabled := false
	if (&AuthConfig{DirectLogin: &disabled}).DirectLoginOrDefault() {
		t.Fatal("disabled password login = true, want false")
	}
}

func TestAuthConfig_DirectRegistrationEnabled(t *testing.T) {
	enabled, disabled := true, false
	tests := []struct {
		name         string
		registration *bool
		login        *bool
		want         bool
	}{
		{"defaults", nil, nil, true},
		{"registration disabled", &disabled, nil, false},
		{"login disabled", nil, &disabled, false},
		{"registration enabled, login disabled", &enabled, &disabled, false},
		{"both enabled", &enabled, &enabled, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := AuthConfig{DirectRegistration: tt.registration, DirectLogin: tt.login}
			if got := cfg.DirectRegistrationEnabled(); got != tt.want {
				t.Fatalf("DirectRegistrationEnabled() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAuthConfig_SessionTTLs(t *testing.T) {
	defaults := AuthConfig{}
	if got := defaults.TokenTTLOrDefault(); got != 90*24*time.Hour {
		t.Fatalf("TokenTTLOrDefault() = %v, want 90d", got)
	}
	if got := defaults.AccessTokenTTLOrDefault(); got != 15*time.Minute {
		t.Fatalf("AccessTokenTTLOrDefault() = %v, want 15m", got)
	}

	configured := AuthConfig{
		TokenTTL:       Duration(30 * 24 * time.Hour),
		AccessTokenTTL: Duration(5 * time.Minute),
	}
	if got := configured.TokenTTLOrDefault(); got != 30*24*time.Hour {
		t.Fatalf("configured TokenTTLOrDefault() = %v, want 30d", got)
	}
	if got := configured.AccessTokenTTLOrDefault(); got != 5*time.Minute {
		t.Fatalf("configured AccessTokenTTLOrDefault() = %v, want 5m", got)
	}
}

func TestReadConfig_AuthRequestRateLimitFromTOMLAndEnv(t *testing.T) {
	for _, test := range []struct {
		name string
		toml string
		env  string
		want bool
	}{
		{name: "disabled by default"},
		{name: "enabled in TOML", toml: "[auth]\nrequest_rate_limit_enabled = true", want: true},
		{name: "enabled in environment", env: "true", want: true},
		{name: "environment overrides TOML", toml: "[auth]\nrequest_rate_limit_enabled = true", env: "false"},
	} {
		t.Run(test.name, func(t *testing.T) {
			validCheckEnvironment(t)
			t.Chdir(t.TempDir())
			if err := os.WriteFile("chatto.toml", []byte(test.toml), 0600); err != nil {
				t.Fatal(err)
			}
			if test.env != "" {
				t.Setenv("CHATTO_AUTH_REQUEST_RATE_LIMIT_ENABLED", test.env)
			}
			cfg, err := ReadConfig("")
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.Auth.RequestRateLimitEnabled; got != test.want {
				t.Fatalf("RequestRateLimitEnabled = %v, want %v", got, test.want)
			}
		})
	}
}

func TestEmailOTPConfig_Defaults(t *testing.T) {
	c := &EmailOTPConfig{}
	if got := c.ThrottlingEnabledOrDefault(); got != true {
		t.Errorf("ThrottlingEnabledOrDefault() with unset = %v, want true", got)
	}
	if got := c.TTLOrDefault(); got != 30*time.Minute {
		t.Errorf("TTLOrDefault() with unset = %v, want 30m", got)
	}
	if got := c.MaxDeliveredCodesOrDefault(); got != 10 {
		t.Errorf("MaxDeliveredCodesOrDefault() with unset = %d, want 10", got)
	}
	if got := c.MaxWrongAttemptsOrDefault(); got != 5 {
		t.Errorf("MaxWrongAttemptsOrDefault() with unset = %d, want 5", got)
	}

	c = &EmailOTPConfig{
		ThrottlingEnabled: new(false),
		TTL:               Duration(45 * time.Minute),
		MaxDeliveredCodes: 3,
		MaxWrongAttempts:  2,
	}
	if got := c.ThrottlingEnabledOrDefault(); got != false {
		t.Errorf("ThrottlingEnabledOrDefault() with custom value = %v, want false", got)
	}
	if got := c.TTLOrDefault(); got != 45*time.Minute {
		t.Errorf("TTLOrDefault() with custom value = %v, want 45m", got)
	}
	if got := c.MaxDeliveredCodesOrDefault(); got != 3 {
		t.Errorf("MaxDeliveredCodesOrDefault() with custom value = %d, want 3", got)
	}
	if got := c.MaxWrongAttemptsOrDefault(); got != 2 {
		t.Errorf("MaxWrongAttemptsOrDefault() with custom value = %d, want 2", got)
	}
}

func TestReadConfig_EmailOTPFromTOML(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, _ := os.Getwd()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to change to temp directory: %v", err)
	}
	t.Cleanup(func() { os.Chdir(originalDir) })

	configContent := `
[webserver]
url = "http://localhost:4000"
port = 4000
cookie_signing_secret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

[core]
secret_key = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"

[core.assets]
signing_secret = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

[auth]
token_ttl = "30d"
access_token_ttl = "10m"

[auth.email_otp]
throttling_enabled = false
ttl = "30m"
max_delivered_codes = 4
max_wrong_attempts = 2
`
	if err := os.WriteFile(filepath.Join(tmpDir, "chatto.toml"), []byte(configContent), 0644); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	cfg, err := ReadConfig("")
	if err != nil {
		t.Fatalf("ReadConfig() failed: %v", err)
	}
	if got := cfg.Auth.EmailOTP.TTLOrDefault(); got != 30*time.Minute {
		t.Errorf("auth.email_otp.ttl from TOML = %v, want 30m", got)
	}
	if got := cfg.Auth.EmailOTP.ThrottlingEnabledOrDefault(); got != false {
		t.Errorf("auth.email_otp.throttling_enabled from TOML = %v, want false", got)
	}
	if got := cfg.Auth.EmailOTP.MaxDeliveredCodesOrDefault(); got != 4 {
		t.Errorf("auth.email_otp.max_delivered_codes from TOML = %d, want 4", got)
	}
	if got := cfg.Auth.EmailOTP.MaxWrongAttemptsOrDefault(); got != 2 {
		t.Errorf("auth.email_otp.max_wrong_attempts from TOML = %d, want 2", got)
	}
	if got := cfg.Auth.TokenTTLOrDefault(); got != 30*24*time.Hour {
		t.Errorf("auth.token_ttl from TOML = %v, want 30d", got)
	}
	if got := cfg.Auth.AccessTokenTTLOrDefault(); got != 10*time.Minute {
		t.Errorf("auth.access_token_ttl from TOML = %v, want 10m", got)
	}
}

func TestReadConfig_EmailOTPFromEnv(t *testing.T) {
	tmpDir := t.TempDir()
	originalDir, _ := os.Getwd()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to change to temp directory: %v", err)
	}
	t.Cleanup(func() { os.Chdir(originalDir) })

	t.Setenv("CHATTO_WEBSERVER_PORT", "4000")
	t.Setenv("CHATTO_WEBSERVER_URL", "http://localhost:4000")
	t.Setenv("CHATTO_WEBSERVER_COOKIE_SIGNING_SECRET", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	t.Setenv("CHATTO_CORE_SECRET_KEY", "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789")
	t.Setenv("CHATTO_CORE_ASSETS_SIGNING_SECRET", "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	t.Setenv("CHATTO_AUTH_EMAIL_OTP_THROTTLING_ENABLED", "false")
	t.Setenv("CHATTO_AUTH_EMAIL_OTP_TTL", "45m")
	t.Setenv("CHATTO_AUTH_EMAIL_OTP_MAX_DELIVERED_CODES", "6")
	t.Setenv("CHATTO_AUTH_EMAIL_OTP_MAX_WRONG_ATTEMPTS", "3")
	t.Setenv("CHATTO_AUTH_DIRECT_LOGIN", "false")
	t.Setenv("CHATTO_AUTH_TOKEN_TTL", "45d")
	t.Setenv("CHATTO_AUTH_ACCESS_TOKEN_TTL", "20m")

	cfg, err := ReadConfig("")
	if err != nil {
		t.Fatalf("ReadConfig() failed: %v", err)
	}
	if got := cfg.Auth.EmailOTP.TTLOrDefault(); got != 45*time.Minute {
		t.Errorf("CHATTO_AUTH_EMAIL_OTP_TTL = %v, want 45m", got)
	}
	if got := cfg.Auth.EmailOTP.ThrottlingEnabledOrDefault(); got != false {
		t.Errorf("CHATTO_AUTH_EMAIL_OTP_THROTTLING_ENABLED = %v, want false", got)
	}
	if got := cfg.Auth.EmailOTP.MaxDeliveredCodesOrDefault(); got != 6 {
		t.Errorf("CHATTO_AUTH_EMAIL_OTP_MAX_DELIVERED_CODES = %d, want 6", got)
	}
	if got := cfg.Auth.EmailOTP.MaxWrongAttemptsOrDefault(); got != 3 {
		t.Errorf("CHATTO_AUTH_EMAIL_OTP_MAX_WRONG_ATTEMPTS = %d, want 3", got)
	}
	if cfg.Auth.DirectLoginOrDefault() {
		t.Error("CHATTO_AUTH_DIRECT_LOGIN = true, want false")
	}
	if got := cfg.Auth.TokenTTLOrDefault(); got != 45*24*time.Hour {
		t.Errorf("CHATTO_AUTH_TOKEN_TTL = %v, want 45d", got)
	}
	if got := cfg.Auth.AccessTokenTTLOrDefault(); got != 20*time.Minute {
		t.Errorf("CHATTO_AUTH_ACCESS_TOKEN_TTL = %v, want 20m", got)
	}
}

func TestChattoConfig_Validate_EmailOTP(t *testing.T) {
	base := func() ChattoConfig {
		return ChattoConfig{
			Webserver: WebserverConfig{URL: "http://localhost:4000", Port: 4000, CookieSigningSecret: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"},
			Core:      CoreConfig{SecretKey: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789", Assets: AssetsConfig{SigningSecret: "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"}},
		}
	}

	tests := []struct {
		name      string
		mutate    func(*ChattoConfig)
		wantError string
	}{
		{
			name: "rejects negative ttl",
			mutate: func(c *ChattoConfig) {
				c.Auth.EmailOTP.TTL = Duration(-time.Minute)
			},
			wantError: "auth.email_otp.ttl",
		},
		{
			name: "rejects negative delivered-code limit",
			mutate: func(c *ChattoConfig) {
				c.Auth.EmailOTP.MaxDeliveredCodes = -1
			},
			wantError: "auth.email_otp.max_delivered_codes",
		},
		{
			name: "rejects negative wrong-attempt limit",
			mutate: func(c *ChattoConfig) {
				c.Auth.EmailOTP.MaxWrongAttempts = -1
			},
			wantError: "auth.email_otp.max_wrong_attempts",
		},
		{
			name: "accepts zero defaults and positive values",
			mutate: func(c *ChattoConfig) {
				c.Auth.EmailOTP = EmailOTPConfig{
					TTL:               Duration(10 * time.Minute),
					MaxDeliveredCodes: 1,
					MaxWrongAttempts:  1,
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := base()
			tt.mutate(&cfg)
			err := cfg.Validate()
			if tt.wantError == "" {
				if err != nil {
					t.Fatalf("Validate() unexpected error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("Validate() error = %v, want to contain %q", err, tt.wantError)
			}
		})
	}
}

func TestChattoConfig_Validate_SessionTTLs(t *testing.T) {
	for _, test := range []struct {
		name      string
		configure func(*ChattoConfig)
		want      string
	}{
		{
			name: "negative absolute lifetime",
			configure: func(cfg *ChattoConfig) {
				cfg.Auth.TokenTTL = Duration(-time.Minute)
			},
			want: "auth.token_ttl must not be negative",
		},
		{
			name: "negative access lifetime",
			configure: func(cfg *ChattoConfig) {
				cfg.Auth.AccessTokenTTL = Duration(-time.Minute)
			},
			want: "auth.access_token_ttl must not be negative",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := validTestConfig()
			test.configure(&cfg)
			if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Validate() error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestAuthConfig_EnabledProviders(t *testing.T) {
	tests := []struct {
		name string
		auth AuthConfig
		want []string
	}{
		{
			name: "empty config returns empty slice",
			auth: AuthConfig{},
			want: nil,
		},
		{
			name: "returns configured provider ids",
			auth: AuthConfig{Providers: []AuthProviderConfig{
				{ID: "hub", Type: AuthProviderTypeOpenIDConnect},
				{ID: "github-main", Type: AuthProviderTypeGitHub},
			}},
			want: []string{"hub", "github-main"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.auth.EnabledProviders()
			if len(got) != len(tt.want) {
				t.Errorf("EnabledProviders() = %v, want %v", got, tt.want)
				return
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("EnabledProviders()[%d] = %v, want %v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestAuthConfig_PublicProviders(t *testing.T) {
	autoProvision := true
	auth := AuthConfig{Providers: []AuthProviderConfig{
		{ID: "hub", Type: AuthProviderTypeOpenIDConnect, Label: "Chatto Hub", ClientID: "id", ClientSecret: "secret", IssuerURL: "https://issuer.example", AutoProvision: &autoProvision},
		{ID: "github-main", Type: AuthProviderTypeGitHub, ClientID: "id", ClientSecret: "secret"},
	}}

	got := auth.PublicProviders()
	if len(got) != 2 {
		t.Fatalf("PublicProviders() len = %d, want 2", len(got))
	}
	if got[0].ID != "hub" || got[0].Type != AuthProviderTypeOpenIDConnect || got[0].Label != "Chatto Hub" || got[0].IssuerURL != "https://issuer.example" {
		t.Fatalf("PublicProviders()[0] = %+v", got[0])
	}
	if !got[0].AutoProvisionOrDefault() {
		t.Fatalf("PublicProviders()[0].AutoProvision = %v, want true", got[0].AutoProvision)
	}
	if got[1].ID != "github-main" || got[1].Type != AuthProviderTypeGitHub || got[1].Label != "GitHub" {
		t.Fatalf("PublicProviders()[1] = %+v", got[1])
	}
	if got[0].ClientID != "" || got[0].ClientSecret != "" {
		t.Fatalf("PublicProviders leaked provider secrets/options: %+v", got[0])
	}
}

func TestChattoConfig_Validate_AuthProviders(t *testing.T) {
	baseConfig := func() ChattoConfig {
		return ChattoConfig{
			Webserver: WebserverConfig{
				URL:                 "https://chat.example",
				Port:                4000,
				CookieSigningSecret: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			},
			Core: CoreConfig{
				SecretKey: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
				Assets:    AssetsConfig{SigningSecret: "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"},
			},
		}
	}

	for _, providerType := range []string{AuthProviderTypeOpenIDConnect, AuthProviderTypeDiscord, AuthProviderTypeGoogle, AuthProviderTypeGitHub} {
		t.Run("email matching/"+providerType, func(t *testing.T) {
			scope := "email"
			if providerType == AuthProviderTypeGitHub {
				scope = "user:email"
			}
			for _, tc := range []struct {
				name    string
				request *bool
				scopes  []string
				valid   bool
			}{
				{"unset", nil, nil, false},
				{"disabled", new(false), nil, false},
				{"default scopes", new(true), nil, true},
				{"explicit scope", new(false), []string{scope}, true},
				{"overridden defaults", new(true), []string{"profile"}, false},
				{"combined entry", nil, []string{"openid " + scope}, false},
				{"github user", nil, []string{"user"}, providerType == AuthProviderTypeGitHub},
				{"google URL", nil, []string{"https://www.googleapis.com/auth/userinfo.email"}, providerType == AuthProviderTypeGoogle},
			} {
				t.Run(tc.name, func(t *testing.T) {
					cfg := baseConfig()
					cfg.Auth.Providers = []AuthProviderConfig{{
						ID: "login", Type: providerType, ClientID: "id", ClientSecret: "secret", IssuerURL: "https://issuer.example",
						MatchByVerifiedEmail: true, RequestEmail: tc.request, Scopes: tc.scopes,
					}}
					err := cfg.Validate()
					if tc.valid && err != nil {
						t.Fatal(err)
					}
					if !tc.valid && (err == nil || !strings.Contains(err.Error(), "match_by_verified_email requires email access") || !strings.Contains(err.Error(), scope)) {
						t.Fatalf("expected scope error for %s, got %v", scope, err)
					}
					cfg.Auth.Providers[0].MatchByVerifiedEmail = false
					if err := cfg.Validate(); err != nil {
						t.Fatal(err)
					}
				})
			}
		})
	}

	t.Run("accepts curated providers", func(t *testing.T) {
		cfg := baseConfig()
		cfg.Auth.Providers = []AuthProviderConfig{
			{ID: "hub", Type: AuthProviderTypeOpenIDConnect, ClientID: "id", ClientSecret: "secret", IssuerURL: "https://issuer.example"},
			{ID: "github-main", Type: AuthProviderTypeGitHub, ClientID: "id", ClientSecret: "secret"},
			{ID: "gitlab-main", Type: AuthProviderTypeGitLab, ClientID: "id", ClientSecret: "secret"},
			{ID: "google-main", Type: AuthProviderTypeGoogle, ClientID: "id", ClientSecret: "secret"},
			{ID: "discord-main", Type: AuthProviderTypeDiscord, ClientID: "id", ClientSecret: "secret"},
		}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("Validate() unexpected error = %v", err)
		}
	})

	for _, tc := range []struct {
		method, secret, kind string
		valid                bool
	}{
		{"", "", "oidc", true}, {"none", "", "oidc", true},
		{"client_secret_basic", "secret", "oidc", true}, {"client_secret_post", "secret", "oidc", true},
		{"none", "secret", "oidc", false}, {"client_secret_basic", "", "oidc", false},
		{"client_secret_post", "", "oidc", false}, {"unknown", "secret", "oidc", false},
		{"client_secret_post", "secret", "github", false},
	} {
		t.Run("token auth/"+tc.kind+"/"+tc.method+"/"+tc.secret, func(t *testing.T) {
			cfg := baseConfig()
			cfg.Auth.Providers = []AuthProviderConfig{{ID: "test", Type: tc.kind, ClientID: "id", ClientSecret: tc.secret, IssuerURL: "https://issuer.example", TokenEndpointAuthMethod: tc.method}}
			if err := cfg.Validate(); (err == nil) != tc.valid {
				t.Fatalf("Validate() = %v, valid %v", err, tc.valid)
			}
		})
	}

	t.Run("accepts public oidc client without secret", func(t *testing.T) {
		cfg := baseConfig()
		cfg.Auth.Providers = []AuthProviderConfig{{
			ID: "authling", Type: AuthProviderTypeOpenIDConnect,
			ClientID: "https://chat.example/oauth/client-metadata.json", IssuerURL: "https://auth.example",
		}}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("Validate() unexpected error = %v", err)
		}
	})

	t.Run("atproto needs no client and rejects client settings", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			provider AuthProviderConfig
			valid    bool
		}{
			{"minimal", AuthProviderConfig{ID: "bsky", Type: AuthProviderTypeATProto, ManageUsernames: true}, true},
			{"client id", AuthProviderConfig{ID: "bsky", Type: AuthProviderTypeATProto, ClientID: "id"}, false},
			{"client secret", AuthProviderConfig{ID: "bsky", Type: AuthProviderTypeATProto, ClientSecret: "secret"}, false},
			{"scopes", AuthProviderConfig{ID: "bsky", Type: AuthProviderTypeATProto, Scopes: []string{"transition:generic"}}, false},
			{"groups", AuthProviderConfig{ID: "bsky", Type: AuthProviderTypeATProto, AllowedGroups: []string{"staff"}}, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cfg := baseConfig()
				cfg.Auth.Providers = []AuthProviderConfig{tc.provider}
				if err := cfg.Validate(); (err == nil) != tc.valid {
					t.Fatalf("Validate() = %v, valid %v", err, tc.valid)
				}
			})
		}
	})

	t.Run("still requires secret for oauth-only provider", func(t *testing.T) {
		cfg := baseConfig()
		cfg.Auth.Providers = []AuthProviderConfig{{ID: "github", Type: AuthProviderTypeGitHub, ClientID: "id"}}
		err := cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), "client_secret is required") {
			t.Fatalf("Validate() error = %v, want client secret error", err)
		}
	})

	t.Run("rejects unknown provider", func(t *testing.T) {
		cfg := baseConfig()
		cfg.Auth.Providers = []AuthProviderConfig{{ID: "apple", Type: "apple", ClientID: "id", ClientSecret: "secret"}}
		err := cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), "auth.providers[0].type") {
			t.Fatalf("Validate() error = %v, want provider type error", err)
		}
	})

	t.Run("rejects microsoft provider for now", func(t *testing.T) {
		cfg := baseConfig()
		cfg.Auth.Providers = []AuthProviderConfig{{ID: "azure", Type: "microsoftonline", ClientID: "id", ClientSecret: "secret"}}
		err := cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), "auth.providers[0].type") {
			t.Fatalf("Validate() error = %v, want provider type error", err)
		}
	})

	t.Run("rejects duplicate provider ids", func(t *testing.T) {
		cfg := baseConfig()
		cfg.Auth.Providers = []AuthProviderConfig{
			{ID: "github", Type: AuthProviderTypeGitHub, ClientID: "id", ClientSecret: "secret"},
			{ID: "github", Type: AuthProviderTypeGitLab, ClientID: "id", ClientSecret: "secret"},
		}
		err := cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), "configured more than once") {
			t.Fatalf("Validate() error = %v, want duplicate id error", err)
		}
	})

	for _, tc := range []struct {
		name     string
		provider AuthProviderConfig
		wantErr  string
	}{
		{"group roles", AuthProviderConfig{Type: AuthProviderTypeOpenIDConnect, GroupRoles: "chat-mods:moderator urn:corp:it:admin"}, ""},
		{"managed google without email", AuthProviderConfig{Type: AuthProviderTypeGoogle, ManageUsernames: true}, "managed Google usernames require email access"},
		{"managed google email disabled", AuthProviderConfig{Type: AuthProviderTypeGoogle, ManageUsernames: true, RequestEmail: new(false)}, "managed Google usernames require email access"},
		{"managed google default email scopes", AuthProviderConfig{Type: AuthProviderTypeGoogle, ManageUsernames: true, RequestEmail: new(true)}, ""},
		{"managed google explicit scopes omit email", AuthProviderConfig{Type: AuthProviderTypeGoogle, ManageUsernames: true, RequestEmail: new(true), Scopes: []string{"openid", "profile"}}, "managed Google usernames require email access"},
		{"managed google explicit email scope", AuthProviderConfig{Type: AuthProviderTypeGoogle, ManageUsernames: true, Scopes: []string{"openid", "email"}}, ""},
		{"managed google email scope URL", AuthProviderConfig{Type: AuthProviderTypeGoogle, ManageUsernames: true, Scopes: []string{"https://www.googleapis.com/auth/userinfo.email"}}, ""},
		{"unmanaged google without email", AuthProviderConfig{Type: AuthProviderTypeGoogle}, ""},
		{"managed github without email", AuthProviderConfig{Type: AuthProviderTypeGitHub, ManageUsernames: true}, ""},
		{"update display names without manage", AuthProviderConfig{Type: AuthProviderTypeGitHub, UpdateDisplayNames: true}, "update_display_names requires manage_display_names"},
		{"managed display names", AuthProviderConfig{Type: AuthProviderTypeGitHub, ManageDisplayNames: true, UpdateDisplayNames: true}, ""},
		{"managed google display names without email", AuthProviderConfig{Type: AuthProviderTypeGoogle, ManageDisplayNames: true}, ""},
		{"group roles on github", AuthProviderConfig{Type: AuthProviderTypeGitHub, GroupRoles: "chat-mods:moderator"}, "only supported for OIDC"},
		{"group roles without role", AuthProviderConfig{Type: AuthProviderTypeOpenIDConnect, GroupRoles: "chat-mods:"}, "must use group:role"},
		{"group roles without colon", AuthProviderConfig{Type: AuthProviderTypeOpenIDConnect, GroupRoles: "chat-mods"}, "must use group:role"},
		{"repeated group role", AuthProviderConfig{Type: AuthProviderTypeOpenIDConnect, GroupRoles: "a:moderator a:moderator"}, "repeats"},
		{"group role owner", AuthProviderConfig{Type: AuthProviderTypeOpenIDConnect, GroupRoles: "admins:owner"}, "must not map to the owner role"},
		{"group role everyone", AuthProviderConfig{Type: AuthProviderTypeOpenIDConnect, GroupRoles: "all:everyone"}, "must not map to the owner role or the everyone role"},
		{"unsupported email", AuthProviderConfig{Type: AuthProviderTypeGitLab, MatchByVerifiedEmail: true}, "requires a provider"},
		{"empty domains", AuthProviderConfig{Type: AuthProviderTypeOpenIDConnect, MatchByVerifiedEmail: true, RequestEmail: new(true), MatchEmailDomains: []string{}}, "must list exact domains"},
		{"wildcard", AuthProviderConfig{Type: AuthProviderTypeOpenIDConnect, MatchByVerifiedEmail: true, RequestEmail: new(true), MatchEmailDomains: []string{"*.example.org"}}, "must list exact domains"},
		{"domains without matching", AuthProviderConfig{Type: AuthProviderTypeOpenIDConnect, MatchEmailDomains: []string{"example.org"}}, "requires match_by_verified_email"},
		{"oidc groups", AuthProviderConfig{Type: AuthProviderTypeOpenIDConnect, AllowedGroups: []string{"chat-users"}, GroupsClaim: "roles"}, ""},
		{"groups on github", AuthProviderConfig{Type: AuthProviderTypeGitHub, AllowedGroups: []string{"chat-users"}}, "only supported for OIDC"},
		{"groups claim on discord", AuthProviderConfig{Type: AuthProviderTypeDiscord, GroupsClaim: "groups"}, "only supported for OIDC"},
		{"empty group", AuthProviderConfig{Type: AuthProviderTypeOpenIDConnect, AllowedGroups: []string{""}}, "must not be empty"},
		{"padded group", AuthProviderConfig{Type: AuthProviderTypeOpenIDConnect, AllowedGroups: []string{" chat-users"}}, "leading or trailing spaces"},
		{"padded groups claim", AuthProviderConfig{Type: AuthProviderTypeOpenIDConnect, GroupsClaim: " groups"}, "leading or trailing spaces"},
	} {
		t.Run("groups/"+tc.name, func(t *testing.T) {
			cfg := baseConfig()
			provider := tc.provider
			provider.ID, provider.ClientID, provider.ClientSecret, provider.IssuerURL = "test", "id", "secret", "https://issuer.example"
			cfg.Auth.Providers = []AuthProviderConfig{provider}
			err := cfg.Validate()
			if tc.wantErr == "" && err != nil {
				t.Fatalf("Validate() unexpected error = %v", err)
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("Validate() error = %v, want %q", err, tc.wantErr)
			}
		})
	}

	t.Run("rejects oidc without issuer", func(t *testing.T) {
		cfg := baseConfig()
		cfg.Auth.Providers = []AuthProviderConfig{{ID: "hub", Type: AuthProviderTypeOpenIDConnect, ClientID: "id", ClientSecret: "secret"}}
		err := cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), "issuer_url is required") {
			t.Fatalf("Validate() error = %v, want issuer_url error", err)
		}
	})

	t.Run("rejects oidc with relative issuer", func(t *testing.T) {
		cfg := baseConfig()
		cfg.Auth.Providers = []AuthProviderConfig{{ID: "hub", Type: AuthProviderTypeOpenIDConnect, ClientID: "id", ClientSecret: "secret", IssuerURL: "chatto-id"}}
		err := cfg.Validate()
		if err == nil || !strings.Contains(err.Error(), "auth.providers[0].issuer_url must use http or https") {
			t.Fatalf("Validate() error = %v, want issuer_url absolute URL error", err)
		}
	})
}

func TestAuthProviderConfig_AdmitsGroups(t *testing.T) {
	restricted := AuthProviderConfig{AllowedGroups: []string{"chat-users", "admins"}}
	for _, tc := range []struct {
		name     string
		provider AuthProviderConfig
		groups   []string
		want     bool
	}{
		{"no restriction", AuthProviderConfig{}, nil, true},
		{"one group matches", restricted, []string{"other", "admins"}, true},
		{"group names match exactly", restricted, []string{"Chat-Users"}, false},
		{"missing groups", restricted, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.provider.AdmitsGroups(tc.groups); got != tc.want {
				t.Fatalf("AdmitsGroups(%v) = %v, want %v", tc.groups, got, tc.want)
			}
		})
	}
}

func TestAuthProviderConfig_GroupsClaimDefault(t *testing.T) {
	if got := (AuthProviderConfig{}).GroupsClaimOrDefault(); got != "groups" {
		t.Fatalf("GroupsClaimOrDefault() = %q, want groups", got)
	}
	if got := (AuthProviderConfig{GroupsClaim: "roles"}).GroupsClaimOrDefault(); got != "roles" {
		t.Fatalf("GroupsClaimOrDefault() = %q, want roles", got)
	}
}

func TestParseGroupRoles(t *testing.T) {
	got, err := ParseGroupRoles(" chat-mods:moderator\n urn:corp:it:admin  helpers:moderator ")
	if err != nil {
		t.Fatal(err)
	}
	want := []GroupRole{{"chat-mods", "moderator"}, {"urn:corp:it", "admin"}, {"helpers", "moderator"}}
	if !slices.Equal(got, want) {
		t.Fatalf("ParseGroupRoles() = %v, want %v", got, want)
	}
	if mappings, err := ParseGroupRoles(""); err != nil || len(mappings) != 0 {
		t.Fatalf("ParseGroupRoles(empty) = %v, %v", mappings, err)
	}
}

func TestChattoConfig_Validate_GroupRolesAcrossProviders(t *testing.T) {
	cfg := ChattoConfig{
		Webserver: WebserverConfig{URL: "https://chat.example", Port: 4000, CookieSigningSecret: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"},
		Core:      CoreConfig{SecretKey: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789", Assets: AssetsConfig{SigningSecret: "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"}},
	}
	cfg.Auth.Providers = []AuthProviderConfig{
		{ID: "a", Type: AuthProviderTypeOpenIDConnect, ClientID: "id", IssuerURL: "https://a.example", GroupRoles: "mods:moderator helpers:moderator"},
		{ID: "b", Type: AuthProviderTypeOpenIDConnect, ClientID: "id", IssuerURL: "https://b.example", GroupRoles: "staff:moderator"},
	}
	err := cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), `auth.providers[1].group_roles maps a role already mapped by auth.providers[0].group_roles`) {
		t.Fatalf("Validate() error = %v, want cross-provider role error", err)
	}
}
