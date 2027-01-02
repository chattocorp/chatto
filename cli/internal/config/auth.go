package config

import (
	"net/mail"
	"slices"
	"strings"
	"time"
)

const (
	// DefaultEmailOTPTTL is the fallback lifetime for registration and email-verification codes.
	DefaultEmailOTPTTL = 30 * time.Minute

	AuthProviderTypeOpenIDConnect = "oidc"
	AuthProviderTypeGitHub        = "github"
	AuthProviderTypeGitLab        = "gitlab"
	AuthProviderTypeGoogle        = "google"
	AuthProviderTypeDiscord       = "discord"
	// AuthProviderTypeATProto signs users in with their AT Protocol identity,
	// for example a Bluesky account. It needs no client registration (FDR-058).
	AuthProviderTypeATProto = "atproto"
)

var authProviderDefaultLabels = map[string]string{
	AuthProviderTypeOpenIDConnect: "OpenID Connect",
	AuthProviderTypeGitHub:        "GitHub",
	AuthProviderTypeGitLab:        "GitLab",
	AuthProviderTypeGoogle:        "Google",
	AuthProviderTypeDiscord:       "Discord",
	AuthProviderTypeATProto:       "Atmosphere account",
}

// AuthProviderConfig contains one configured external login provider. The ID is
// a stable local issuer namespace for OAuth-only providers and must not be
// changed after users link identities through it.
type AuthProviderConfig struct {
	// TokenEndpointAuthMethod overrides OIDC discovery for the token exchange.
	TokenEndpointAuthMethod string   `toml:"token_endpoint_auth_method,commented" comment:"OIDC token authentication: client_secret_basic, client_secret_post, or none. Omit to select from discovery."`
	ID                      string   `toml:"id" comment:"Stable provider ID used in callback URLs and external identity links. Do not change after users link accounts."`
	Type                    string   `toml:"type" comment:"Provider type: oidc, github, gitlab, google, discord, or atproto."`
	Label                   string   `toml:"label,commented" comment:"Button label shown on the login page. Defaults to the provider type's display name."`
	ClientID                string   `toml:"client_id" comment:"OAuth/OIDC client ID. Omit for atproto."`
	ClientSecret            string   `toml:"client_secret,commented" comment:"OAuth/OIDC client secret. NEVER SHARE THIS! Optional only for public OIDC clients."`
	IssuerURL               string   `toml:"issuer_url,commented" comment:"OIDC issuer URL. Required when type = 'oidc'."`
	Scopes                  []string `toml:"scopes,commented" comment:"Optional OAuth scopes. Defaults are provider-specific."`
	RequestEmail            *bool    `toml:"request_email,commented" comment:"Whether to request email scopes for providers that support it. Default: false. Chatto still matches by provider subject without an email claim."`
	AutoProvision           *bool    `toml:"auto_provision,commented" comment:"Whether unlinked external identities may create a new passwordless account after explicit confirmation. Default: false. The linked provider identity counts as a verified sign-in factor."`
	MatchByVerifiedEmail    bool     `toml:"match_by_verified_email,commented" comment:"Trust this provider to link an unknown identity to an existing account by verified email at sign-in. Includes owners. Requires request_email = true with default scopes or an explicit email scope. Default: false."`
	MatchEmailDomains       []string `toml:"match_email_domains,commented" comment:"Limit verified email matching to these exact domains. Omit to allow all domains. Does not limit other sign-ins or account creation."`
	ManageUsernames         bool     `toml:"manage_usernames,commented" comment:"Assign usernames from this provider and prevent local username edits for linked accounts. Default: false."`
	UsernameClaim           string   `toml:"username_claim,commented" comment:"OIDC top-level string claim for managed usernames. Default: preferred_username. No email or display-name fallback."`
	UpdateUsernames         bool     `toml:"update_usernames,commented" comment:"Update managed usernames at sign-in. Requires manage_usernames. Default: false; existing names remain unchanged."`
	ManageDisplayNames      bool     `toml:"manage_display_names,commented" comment:"Assign display names from this provider and prevent local display-name edits for linked accounts. Uses the provider's display name, or its username or handle when that is empty. Never uses an email address. Default: false."`
	UpdateDisplayNames      bool     `toml:"update_display_names,commented" comment:"Update managed display names at sign-in. Requires manage_display_names. Default: false; existing names remain unchanged."`
	AllowUnlinking          *bool    `toml:"allow_unlinking,commented" comment:"Allow users to disconnect this provider if another sign-in method remains. Operators can still disconnect it. Default: true."`
	// AllowedGroups and GroupsClaim restrict every sign-in and identity link
	// through this provider. See AdmitsGroups. GroupRoles maps the same groups
	// to Chatto roles. See GroupRoleMappings and FDR-050.
	AllowedGroups []string `toml:"allowed_groups,commented" comment:"OIDC only. Allow only users who are in at least one of these groups. Names must match exactly."`
	GroupsClaim   string   `toml:"groups_claim,commented" comment:"OIDC only. Top-level ID token or UserInfo claim that contains the user's groups. Default: groups."`
	GroupRoles    string   `toml:"group_roles,commented" comment:"OIDC only. Whitespace-separated group:role pairs, for example 'chat-mods:moderator it-ops:admin'. Users in a group get the role at sign-in. Chatto removes a role only if this provider assigned it."`
}

// CanMatchVerifiedEmail checks the scope of the provider's authority to link
// accounts. The caller must supply only an address verified by this provider.
func (c AuthProviderConfig) CanMatchVerifiedEmail(email string) bool {
	if !c.MatchByVerifiedEmail || strings.Count(email, "@") != 1 {
		return false
	}
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email {
		return false
	}
	_, domain, _ := strings.Cut(email, "@")
	return c.MatchEmailDomains == nil || slices.ContainsFunc(c.MatchEmailDomains, func(allowed string) bool {
		return strings.EqualFold(domain, allowed)
	})
}

// LabelOrDefault returns the configured label, or a provider-specific default.
func (c AuthProviderConfig) LabelOrDefault() string {
	if c.Label != "" {
		return c.Label
	}
	if label, ok := authProviderDefaultLabels[c.Type]; ok {
		return label
	}
	return c.ID
}

func (c AuthProviderConfig) RequestEmailOrDefault() bool {
	if c.RequestEmail == nil {
		return false
	}
	return *c.RequestEmail
}

// requestsEmail follows providerScopes: explicit scopes replace the defaults.
// A provider can still omit the address or decline to verify it.
func (c AuthProviderConfig) requestsEmail() bool {
	if len(c.Scopes) == 0 {
		return c.RequestEmailOrDefault()
	}
	switch c.Type {
	case AuthProviderTypeGitHub:
		return slices.Contains(c.Scopes, "user:email") || slices.Contains(c.Scopes, "user")
	case AuthProviderTypeGoogle:
		return slices.Contains(c.Scopes, "email") || slices.Contains(c.Scopes, "https://www.googleapis.com/auth/userinfo.email")
	default:
		return slices.Contains(c.Scopes, "email")
	}
}

func (c AuthProviderConfig) AutoProvisionOrDefault() bool {
	if c.AutoProvision == nil {
		return false
	}
	return *c.AutoProvision
}

// GroupsClaimOrDefault returns the claim that contains a user's groups.
func (c AuthProviderConfig) GroupsClaimOrDefault() string {
	if c.GroupsClaim == "" {
		return "groups"
	}
	return c.GroupsClaim
}

// AdmitsGroups reports whether the group restriction allows a sign-in. groups
// are the values of the groups claim. One exact match is sufficient. Without
// allowed_groups, every user is allowed.
func (c AuthProviderConfig) AdmitsGroups(groups []string) bool {
	return len(c.AllowedGroups) == 0 || slices.ContainsFunc(groups, func(group string) bool { return slices.Contains(c.AllowedGroups, group) })
}

// GroupRole maps one provider group to one Chatto role name.
type GroupRole struct {
	Group string
	Role  string
}

// reservedGroupRoles are role names that group_roles must not name: owner is
// never automatic, and everyone has no assignments.
var reservedGroupRoles = []string{"owner", "everyone"}

// IsReservedGroupRole reports whether group_roles must not map to roleName.
func IsReservedGroupRole(roleName string) bool {
	return slices.Contains(reservedGroupRoles, roleName)
}

// ParseGroupRoles parses whitespace-separated group:role pairs. Each pair is
// split at its last colon, because role names cannot contain colons. It
// rejects pairs without a group or role and repeated pairs.
func ParseGroupRoles(value string) ([]GroupRole, error) {
	var mappings []GroupRole
	for pair := range strings.FieldsSeq(value) {
		at := strings.LastIndex(pair, ":")
		if at <= 0 || at == len(pair)-1 {
			return nil, problemf("group_roles entry %d must use group:role", len(mappings)+1)
		}
		mapping := GroupRole{Group: pair[:at], Role: pair[at+1:]}
		if slices.Contains(mappings, mapping) {
			return nil, problemf("group_roles entry %d repeats a group:role pair", len(mappings)+1)
		}
		mappings = append(mappings, mapping)
	}
	return mappings, nil
}

// GroupRoleMappings returns the parsed group_roles pairs. Configuration
// validation rejects invalid values, so an invalid value returns nil.
func (c AuthProviderConfig) GroupRoleMappings() []GroupRole {
	mappings, err := ParseGroupRoles(c.GroupRoles)
	if err != nil {
		return nil
	}
	return mappings
}

func IsAllowedAuthProviderType(providerType string) bool {
	_, ok := authProviderDefaultLabels[providerType]
	return ok
}

type AuthConfig struct {
	DirectRegistration    *bool                `toml:"direct_registration" env:"CHATTO_AUTH_DIRECT_REGISTRATION" comment:"Enable direct (email/password) registration. When false, self-service account creation is disabled; existing accounts can still sign in. Has no effect when direct_login is false. Default: true."`
	DirectLogin           *bool                `toml:"direct_login" env:"CHATTO_AUTH_DIRECT_LOGIN" comment:"Enable direct login with a username or email address and password. When false, users must sign in via configured SSO providers. Default: true."`
	TokenTTL              Duration             `toml:"token_ttl,commented" env:"CHATTO_AUTH_TOKEN_TTL" comment:"Renewal window for active human sessions and lifetime of each same-origin cookie credential. Supports human-readable durations like '90d', '2160h'. Default: 90d."`
	AccessTokenTTL        Duration             `toml:"access_token_ttl,commented" env:"CHATTO_AUTH_ACCESS_TOKEN_TTL" comment:"Lifetime for renewable bearer access tokens. Supports human-readable durations like '15m'. Default: 15m."`
	LoopbackClientEnabled bool                 `toml:"loopback_client_enabled,commented" env:"CHATTO_AUTH_LOOPBACK_CLIENT_ENABLED" comment:"Let a Chatto web client that runs on a local address of the user's device, such as a development server on localhost, sign in to this server. Its sessions end at most 24 hours after sign-in. Disabling this setting also ends existing sessions of that client. Upgrade every serving replica before enabling, and use the same value on every replica; sign-ins made while replicas differ can end. Default: false."`
	EmailOTP              EmailOTPConfig       `toml:"email_otp,commented" comment:"Email OTP guardrails for registration and email verification."`
	Providers             []AuthProviderConfig `toml:"providers" comment:"External login providers. Configure as repeated [[auth.providers]] tables."`

	// RequestRateLimitEnabled enables the per-replica authentication allowance for each client network.
	RequestRateLimitEnabled bool `toml:"request_rate_limit_enabled,commented" env:"CHATTO_AUTH_REQUEST_RATE_LIMIT_ENABLED" comment:"Limit authentication requests from each client network. Password-attempt limits apply independently. Default: false."`
}

// EmailOTPConfig controls registration and email-verification one-time-password guardrails.
type EmailOTPConfig struct {
	ThrottlingEnabled *bool    `toml:"throttling_enabled,commented" env:"CHATTO_AUTH_EMAIL_OTP_THROTTLING_ENABLED" comment:"Enable email OTP throttling for registration and email verification. Default: true."`
	TTL               Duration `toml:"ttl,commented" env:"CHATTO_AUTH_EMAIL_OTP_TTL" comment:"How long registration and email-verification codes stay valid. Default: 30m."`
	MaxDeliveredCodes int      `toml:"max_delivered_codes,commented" env:"CHATTO_AUTH_EMAIL_OTP_MAX_DELIVERED_CODES" comment:"Maximum successfully delivered codes per email challenge before throttling. Default: 10."`
	MaxWrongAttempts  int      `toml:"max_wrong_attempts,commented" env:"CHATTO_AUTH_EMAIL_OTP_MAX_WRONG_ATTEMPTS" comment:"Maximum wrong-code attempts per email challenge before throttling. Default: 5."`
}

// ThrottlingEnabledOrDefault returns whether email OTP throttling is enabled (default: true).
func (c *EmailOTPConfig) ThrottlingEnabledOrDefault() bool {
	if c.ThrottlingEnabled == nil {
		return true
	}
	return *c.ThrottlingEnabled
}

// TTLOrDefault returns the configured email OTP TTL, or 30 minutes if unset.
func (c *EmailOTPConfig) TTLOrDefault() time.Duration {
	if c.TTL == 0 {
		return DefaultEmailOTPTTL
	}
	return c.TTL.Duration()
}

// MaxDeliveredCodesOrDefault returns the delivered-code limit, or 10 if unset.
func (c *EmailOTPConfig) MaxDeliveredCodesOrDefault() int {
	if c.MaxDeliveredCodes == 0 {
		return 10
	}
	return c.MaxDeliveredCodes
}

// MaxWrongAttemptsOrDefault returns the wrong-code attempt limit, or 5 if unset.
func (c *EmailOTPConfig) MaxWrongAttemptsOrDefault() int {
	if c.MaxWrongAttempts == 0 {
		return 5
	}
	return c.MaxWrongAttempts
}

// TokenTTLOrDefault returns the configured absolute human-session lifetime, or
// 90 days if not set.
func (c *AuthConfig) TokenTTLOrDefault() time.Duration {
	if c.TokenTTL == 0 {
		return 90 * 24 * time.Hour
	}
	return c.TokenTTL.Duration()
}

// AccessTokenTTLOrDefault returns the configured renewable bearer access-token
// lifetime, or 15 minutes if not set.
func (c *AuthConfig) AccessTokenTTLOrDefault() time.Duration {
	if c.AccessTokenTTL == 0 {
		return 15 * time.Minute
	}
	return c.AccessTokenTTL.Duration()
}

// DirectRegistrationOrDefault returns whether direct (email/password) registration is enabled (default: true).
func (c *AuthConfig) DirectRegistrationOrDefault() bool {
	if c.DirectRegistration == nil {
		return true
	}
	return *c.DirectRegistration
}

// DirectRegistrationEnabled reports whether the server accepts direct
// (email/password) registration. Direct registration requires direct login:
// an account created with a password must be able to sign in with it and reset
// it. When direct_login is false, this returns false even if
// direct_registration is true.
func (c *AuthConfig) DirectRegistrationEnabled() bool {
	return c.DirectRegistrationOrDefault() && c.DirectLoginOrDefault()
}

// DirectLoginOrDefault returns whether direct password login is enabled (default: true).
func (c *AuthConfig) DirectLoginOrDefault() bool {
	if c.DirectLogin == nil {
		return true
	}
	return *c.DirectLogin
}

// EnabledProviders returns a list of configured SSO provider IDs.
func (c *AuthConfig) EnabledProviders() []string {
	providers := make([]string, 0, len(c.Providers))
	for _, provider := range c.Providers {
		providers = append(providers, provider.ID)
	}
	return providers
}

// PublicProviders returns login metadata safe to expose before authentication.
func (c *AuthConfig) PublicProviders() []AuthProviderConfig {
	providers := make([]AuthProviderConfig, 0, len(c.Providers))
	for _, provider := range c.Providers {
		providers = append(providers, AuthProviderConfig{
			ID:            provider.ID,
			Type:          provider.Type,
			Label:         provider.LabelOrDefault(),
			IssuerURL:     provider.IssuerURL,
			AutoProvision: provider.AutoProvision,
		})
	}
	return providers
}
