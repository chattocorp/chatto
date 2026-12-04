// Package config loads and validates Authling's standalone configuration.
package config

import (
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/chattocorp/chatto/pkg/appconfig"
)

const (
	DefaultPath                           = "authling.toml"
	DefaultPasswordMinimumLength          = 10
	DefaultSigningKeyRotationIntervalDays = 90
	// DefaultProfilePictureMaxUploadBytes is the default upload size limit.
	DefaultProfilePictureMaxUploadBytes = 5 << 20
	// MaxProfilePictureUploadBytes is the highest configurable upload limit.
	MaxProfilePictureUploadBytes = 20 << 20
)

// Config is Authling's canonical process configuration.
type Config struct {
	Bootstrap       BootstrapConfig       `toml:"bootstrap"`
	Administration  AdministrationConfig  `toml:"administration"`
	Site            SiteConfig            `toml:"site"`
	HTTP            HTTPConfig            `toml:"http"`
	Authentication  AuthenticationConfig  `toml:"authentication"`
	OIDC            OIDCConfig            `toml:"oidc"`
	ProfilePictures ProfilePicturesConfig `toml:"profile_pictures"`
	NATS            NATSConfig            `toml:"nats"`
	SMTP            SMTPConfig            `toml:"smtp"`
}

// BootstrapConfig enables the fixed development fixtures only in bootstrap-tag
// builds. Release builds reject attempts to enable it through TOML or ENV.
type BootstrapConfig struct {
	Enabled bool `toml:"enabled" env:"AUTHLING_BOOTSTRAP_ENABLED"`
}

// AdministrationConfig grants operator-managed access independently of stored
// administrator flags. Changes require a restart on every replica.
type AdministrationConfig struct {
	AdminEmails []string `toml:"admin_emails" env:"AUTHLING_ADMIN_EMAILS"`
}

// SiteConfig contains operator-controlled display text, independent of issuer identity.
type SiteConfig struct {
	// Name is the public service name, not the software name.
	Name string `toml:"name" env:"AUTHLING_SITE_NAME"`
	// Description is optional plain text for page metadata.
	Description string `toml:"description" env:"AUTHLING_SITE_DESCRIPTION"`
	// Introduction is optional plain text above the sign-in form.
	Introduction string `toml:"introduction" env:"AUTHLING_SITE_INTRODUCTION"`
}

// Resolve trims display text and defaults the name to the configured public
// hostname. Request headers never determine the site's identity.
func (c SiteConfig) Resolve(publicURL string) SiteConfig {
	c.Name = strings.TrimSpace(c.Name)
	c.Description = strings.TrimSpace(c.Description)
	c.Introduction = strings.TrimSpace(c.Introduction)
	if c.Name == "" {
		if parsed, err := url.Parse(publicURL); err == nil {
			c.Name = parsed.Hostname()
		}
		if c.Name == "" {
			c.Name = "Account service"
		}
	}
	return c
}

// Validate checks display text before it enters page metadata or email headers.
func (c SiteConfig) Validate() error {
	for _, field := range []struct {
		name, value string
		limit       int
	}{
		{"site.name", c.Name, 120}, {"site.description", c.Description, 500},
		{"site.introduction", c.Introduction, 500},
	} {
		if !utf8.ValidString(field.value) || utf8.RuneCountInString(field.value) > field.limit || strings.ContainsFunc(field.value, unicode.IsControl) {
			return fmt.Errorf("%s must be valid single-line text within its length limit", field.name)
		}
	}
	return nil
}

// OIDCConfig controls Authling's OpenID Provider and conventional clients.
// Registration-less CIMD clients require explicit operator opt-in.
type OIDCConfig struct {
	// Resources registers API audiences. CIMD admission is opt-in for each resource.
	Resources []OIDCResourceConfig `toml:"resources"`
	// Refresh lifetimes use days; zero selects the documented default.
	RefreshTokenLifetimeDays int `toml:"refresh_token_lifetime_days" env:"AUTHLING_OIDC_REFRESH_TOKEN_LIFETIME_DAYS"`
	RefreshTokenIdleDays     int `toml:"refresh_token_idle_days" env:"AUTHLING_OIDC_REFRESH_TOKEN_IDLE_DAYS"`
	// RefreshTokenReuseGrace is a Go duration from "0s" (disabled) to "60s".
	// An empty value selects the documented default of 10 seconds.
	RefreshTokenReuseGrace string `toml:"refresh_token_reuse_grace" env:"AUTHLING_OIDC_REFRESH_TOKEN_REUSE_GRACE"`
	// AllowUnregisteredClients permits clients not declared in operator configuration.
	// It defaults to false. It enables CIMD discovery and localhost client IDs.
	AllowUnregisteredClients bool `toml:"allow_unregistered_clients" env:"AUTHLING_OIDC_ALLOW_UNREGISTERED_CLIENTS"`
	// CIMDAllowEmail permits CIMD clients to request the email scope. It
	// defaults to false: CIMD clients cannot receive email addresses.
	CIMDAllowEmail                 bool               `toml:"cimd_allow_email" env:"AUTHLING_OIDC_CIMD_ALLOW_EMAIL"`
	Clients                        []OIDCClientConfig `toml:"clients"`
	CIMDTrustedPrivateHosts        []string           `toml:"cimd_trusted_private_hosts" env:"AUTHLING_OIDC_CIMD_TRUSTED_PRIVATE_HOSTS"`
	CIMDTrustedLoopbackHosts       []string           `toml:"cimd_trusted_loopback_hosts" env:"AUTHLING_OIDC_CIMD_TRUSTED_LOOPBACK_HOSTS"`
	SigningKeyRotationIntervalDays int                `toml:"signing_key_rotation_interval_days" env:"AUTHLING_OIDC_SIGNING_KEY_ROTATION_INTERVAL_DAYS"`
}

// SigningKeyRotationInterval returns how long an active OIDC signing key may
// remain in use before Authling automatically starts a rollover.
func (c OIDCConfig) SigningKeyRotationInterval() time.Duration {
	days := c.SigningKeyRotationIntervalDays
	if days == 0 {
		days = DefaultSigningKeyRotationIntervalDays
	}
	return time.Duration(days) * 24 * time.Hour
}

// OIDCClientConfig declares one conventional OpenID Connect client. An empty
// secret creates a public client; a non-empty secret enables client_secret_basic
// and client_secret_post.
type OIDCClientConfig struct {
	// AllowRefreshTokens defaults to true for configured clients.
	AllowRefreshTokens *bool `toml:"allow_refresh_tokens"`
	// Resources is the exact allowlist of API audiences this client can request.
	Resources []string `toml:"resources"`
	// AccessTokenClaims maps a resource in Resources to the identity scopes
	// ("email", "profile") whose claims its access tokens carry. Claims are
	// released only when the user also granted that scope. Access tokens for
	// other resources carry no identity claims.
	AccessTokenClaims map[string][]string `toml:"access_token_claims"`
	ID                string              `toml:"id"`
	Name              string              `toml:"name"`
	Secret            string              `toml:"secret"`
	RedirectURIs      []string            `toml:"redirect_uris"`
	// RequirePKCE defaults to true. Only clients with a secret may set it to false.
	RequirePKCE *bool `toml:"require_pkce"`
	// FirstParty marks a client that the operator runs as part of the same
	// service. Authorization records a grant for its requested scopes and
	// resource without the consent screen, unless the request uses
	// prompt=consent. Only configured clients can be first-party.
	FirstParty bool `toml:"first_party"`
}

// TrustedPrivateCIMDHosts returns normalized hostnames whose CIMD documents
// may resolve to private addresses. Other special-use destinations remain
// forbidden even for these explicitly trusted hosts.
func (c OIDCConfig) TrustedPrivateCIMDHosts() []string {
	return normalizeCIMDHosts(c.CIMDTrustedPrivateHosts)
}

// TrustedLoopbackCIMDHosts returns normalized hostnames whose CIMD documents
// may resolve to loopback addresses. This explicit development exception does
// not relax restrictions for any other special-use destination.
func (c OIDCConfig) TrustedLoopbackCIMDHosts() []string {
	return normalizeCIMDHosts(c.CIMDTrustedLoopbackHosts)
}

func normalizeCIMDHosts(configured []string) []string {
	hosts := make([]string, 0, len(configured))
	for _, host := range configured {
		hosts = append(hosts, normalizeCIMDHost(host))
	}
	return hosts
}

func normalizeCIMDHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
}

// AuthenticationConfig controls local authentication policy.
type AuthenticationConfig struct {
	PasswordMinimumLength int `toml:"password_minimum_length" env:"AUTHLING_AUTHENTICATION_PASSWORD_MINIMUM_LENGTH"`
}

// PasswordMinimumLengthOrDefault returns the configured minimum number of
// Unicode characters accepted for a local password.
func (c AuthenticationConfig) PasswordMinimumLengthOrDefault() int {
	if c.PasswordMinimumLength == 0 {
		return DefaultPasswordMinimumLength
	}
	return c.PasswordMinimumLength
}

// ProfilePicturesConfig limits profile-picture uploads and storage.
type ProfilePicturesConfig struct {
	// MaxUploadBytes limits the size of one uploaded file. Zero selects
	// DefaultProfilePictureMaxUploadBytes.
	MaxUploadBytes int64 `toml:"max_upload_bytes" env:"AUTHLING_PROFILE_PICTURES_MAX_UPLOAD_BYTES"`
	// StoreMaxBytes limits the total size of the AUTHLING_PROFILE_PICTURES
	// object store. Zero means no limit. Uploads fail when the store is full.
	StoreMaxBytes int64 `toml:"store_max_bytes" env:"AUTHLING_PROFILE_PICTURES_STORE_MAX_BYTES"`
}

// MaxUploadBytesOrDefault returns the effective upload size limit.
func (c ProfilePicturesConfig) MaxUploadBytesOrDefault() int64 {
	if c.MaxUploadBytes == 0 {
		return DefaultProfilePictureMaxUploadBytes
	}
	return c.MaxUploadBytes
}

// SMTPTLSPolicy controls SMTP transport encryption.
type SMTPTLSPolicy string

const (
	SMTPTLSMandatory     SMTPTLSPolicy = "mandatory"
	SMTPTLSOpportunistic SMTPTLSPolicy = "opportunistic"
	SMTPTLSImplicit      SMTPTLSPolicy = "implicit"
)

// SMTPConfig controls transactional email delivery.
type SMTPConfig struct {
	Enabled       bool          `toml:"enabled" env:"AUTHLING_SMTP_ENABLED"`
	Host          string        `toml:"host" env:"AUTHLING_SMTP_HOST"`
	Port          int           `toml:"port" env:"AUTHLING_SMTP_PORT"`
	TLS           SMTPTLSPolicy `toml:"tls" env:"AUTHLING_SMTP_TLS"`
	TLSServerName string        `toml:"tls_server_name" env:"AUTHLING_SMTP_TLS_SERVER_NAME"`
	TLSSkipVerify bool          `toml:"tls_skip_verify" env:"AUTHLING_SMTP_TLS_SKIP_VERIFY"`
	Username      string        `toml:"username" env:"AUTHLING_SMTP_USERNAME"`
	Password      string        `toml:"password" env:"AUTHLING_SMTP_PASSWORD"`
	From          string        `toml:"from" env:"AUTHLING_SMTP_FROM"`
}

// TLSPolicyOrDefault returns a fail-closed transport policy. Port 465 uses
// implicit TLS even when the policy is omitted or written as mandatory.
func (c SMTPConfig) TLSPolicyOrDefault() SMTPTLSPolicy {
	policy := SMTPTLSPolicy(strings.ToLower(strings.TrimSpace(string(c.TLS))))
	if c.Port == 465 && (policy == "" || policy == SMTPTLSMandatory) {
		return SMTPTLSImplicit
	}
	if policy == "" {
		return SMTPTLSMandatory
	}
	return policy
}

// InsecureTransportSettings returns the names of enabled SMTP settings that
// reduce transport security. Opportunistic TLS permits plaintext fallback, and
// skipped certificate verification permits interception. Both can expose
// verification and password-reset codes on the network. The result contains
// only configuration key names, so callers may log it. It is empty when SMTP
// is disabled.
func (c SMTPConfig) InsecureTransportSettings() []string {
	if !c.Enabled {
		return nil
	}
	var settings []string
	if c.TLSPolicyOrDefault() == SMTPTLSOpportunistic {
		settings = append(settings, "smtp.tls=opportunistic")
	}
	if c.TLSSkipVerify {
		settings = append(settings, "smtp.tls_skip_verify=true")
	}
	return settings
}

// HTTPConfig controls Authling's public HTTP listener.
type HTTPConfig struct {
	BindAddress string `toml:"bind_address" env:"AUTHLING_HTTP_BIND_ADDRESS"`
	// PublicURL is the externally visible origin. It determines whether browser
	// cookies require HTTPS and will become the basis of Authling's issuer URL.
	PublicURL string `toml:"public_url" env:"AUTHLING_HTTP_PUBLIC_URL"`
	// TrustProxyHeaders accepts the sanitized X-Forwarded-Host and
	// X-Forwarded-Proto supplied by the deployment's sole reverse proxy.
	TrustProxyHeaders bool `toml:"trust_proxy_headers" env:"AUTHLING_HTTP_TRUST_PROXY_HEADERS"`
}

// PublicURLOrDefault returns the configured browser origin. A loopback
// listener defaults to its own plain-HTTP origin for local development.
func (c HTTPConfig) PublicURLOrDefault() string {
	if strings.TrimSpace(c.PublicURL) != "" {
		return c.PublicURL
	}
	return "http://" + c.BindAddressOrDefault()
}

// SecureCookies reports whether the public origin requires HTTPS cookies.
// Validate must be called before this method.
func (c HTTPConfig) SecureCookies() bool {
	parsed, err := url.Parse(c.PublicURLOrDefault())
	return err == nil && strings.EqualFold(parsed.Scheme, "https")
}

// BindAddressOrDefault returns the configured listener address or the safe
// loopback-only default.
func (c HTTPConfig) BindAddressOrDefault() string {
	if strings.TrimSpace(c.BindAddress) == "" {
		return "127.0.0.1:8080"
	}
	return c.BindAddress
}

// NATSConfig selects Authling's dedicated NATS account and storage policy.
type NATSConfig struct {
	Replicas int                `toml:"replicas" env:"AUTHLING_NATS_REPLICAS"`
	Client   NATSClientConfig   `toml:"client"`
	Embedded EmbeddedNATSConfig `toml:"embedded"`
}

// ReplicasOrDefault returns the configured JetStream replica count.
func (c NATSConfig) ReplicasOrDefault() int {
	if c.Replicas == 0 {
		return 1
	}
	return c.Replicas
}

// NATSClientConfig connects Authling to an external, dedicated NATS account.
type NATSClientConfig struct {
	URL             string `toml:"url" env:"AUTHLING_NATS_CLIENT_URL"`
	CredentialsFile string `toml:"credentials_file" env:"AUTHLING_NATS_CLIENT_CREDENTIALS_FILE"`
}

// EmbeddedNATSConfig runs a private, in-process NATS server for simple
// single-process deployments.
type EmbeddedNATSConfig struct {
	Enabled bool   `toml:"enabled" env:"AUTHLING_NATS_EMBEDDED_ENABLED"`
	DataDir string `toml:"data_dir" env:"AUTHLING_NATS_EMBEDDED_DATA_DIR"`
}

// Read loads TOML, applies environment overrides, defaults derived values, and
// validates the result. A missing default file is allowed for environment-only
// deployments; an explicitly named missing file is an error.
func Read(path string) (Config, error) {
	cfg, err := appconfig.Load[Config](appconfig.Options{
		Path:                  path,
		DefaultPath:           DefaultPath,
		RequireExplicitFile:   true,
		DisallowUnknownFields: true,
	})
	if err != nil {
		return Config{}, err
	}
	cfg.applyDefaults()
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) applyDefaults() {
	if c.NATS.Embedded.Enabled && strings.TrimSpace(c.NATS.Embedded.DataDir) == "" {
		c.NATS.Embedded.DataDir = ".authling/nats"
	}
}

// Validate checks that Authling has exactly one usable NATS deployment mode.
func (c Config) Validate() error {
	var problems []string
	if c.Bootstrap.Enabled && !bootstrapAvailable {
		problems = append(problems, "bootstrap.enabled requires a development build with the bootstrap tag")
	}
	for _, raw := range c.Administration.AdminEmails {
		value := strings.TrimSpace(raw)
		address, err := mail.ParseAddress(value)
		if err != nil || address.Address != value || strings.ContainsAny(value, "\r\n") {
			problems = append(problems, "administration.admin_emails must contain plain email addresses")
			break
		}
	}
	if err := c.Site.Validate(); err != nil {
		problems = append(problems, err.Error())
	}
	if days := c.OIDC.SigningKeyRotationIntervalDays; days < 0 || days > 3650 {
		problems = append(problems, "oidc.signing_key_rotation_interval_days must be between 1 and 3650 when set")
	}
	if limit := c.ProfilePictures.MaxUploadBytesOrDefault(); limit < 1024 || limit > MaxProfilePictureUploadBytes {
		problems = append(problems, "profile_pictures.max_upload_bytes must be between 1024 and 20971520")
	}
	if c.ProfilePictures.StoreMaxBytes < 0 {
		problems = append(problems, "profile_pictures.store_max_bytes must be zero (no limit) or positive")
	}
	if minimum := c.Authentication.PasswordMinimumLengthOrDefault(); minimum < 8 || minimum > 128 {
		problems = append(problems, "authentication.password_minimum_length must be between 8 and 128")
	}
	host, portText, err := net.SplitHostPort(c.HTTP.BindAddressOrDefault())
	if err != nil {
		problems = append(problems, "http.bind_address must be a host:port listener address")
	} else {
		port, portErr := strconv.Atoi(portText)
		if portErr != nil || port < 0 || port > 65535 {
			problems = append(problems, "http.bind_address must contain a port from 0 to 65535")
		}
		if strings.ContainsAny(host, "\r\n") {
			problems = append(problems, "http.bind_address contains invalid characters")
		}
	}
	publicURL, publicURLErr := url.Parse(c.HTTP.PublicURLOrDefault())
	if publicURLErr != nil || publicURL.Host == "" ||
		(publicURL.Scheme != "http" && publicURL.Scheme != "https") ||
		publicURL.User != nil || (publicURL.Path != "" && publicURL.Path != "/") ||
		publicURL.RawQuery != "" || publicURL.Fragment != "" {
		problems = append(problems, "http.public_url must be an absolute HTTP(S) origin without credentials, paths, queries, or fragments")
	} else if publicURL.Scheme == "http" {
		bindHost, _, bindErr := net.SplitHostPort(c.HTTP.BindAddressOrDefault())
		if bindErr != nil || !IsLoopbackHost(bindHost) || !IsLoopbackHost(publicURL.Hostname()) {
			problems = append(problems, "http.public_url may use plain HTTP only when both the public URL and listener are loopback")
		}
	}
	if c.OIDC.RefreshTokenLifetimeDays < 0 || c.OIDC.RefreshTokenLifetimeDays > 365 || c.OIDC.RefreshTokenIdleDays < 0 || c.OIDC.RefreshTokenIdleDays > 365 || c.OIDC.RefreshIdleLifetime() > c.OIDC.RefreshLifetime() {
		problems = append(problems, "oidc refresh lifetimes must be 1 to 365 days with idle lifetime no greater than total lifetime")
	}
	if _, err := c.OIDC.parseRefreshReuseGrace(); err != nil {
		problems = append(problems, "oidc.refresh_token_reuse_grace must be a duration from 0s to 60s")
	}
	// A resource must not be the issuer or one of its endpoints, such as
	// UserInfo; a token for it would then pass that endpoint's audience check.
	resourceCollides := func(resource string) bool {
		issuer := strings.TrimSuffix(c.HTTP.PublicURLOrDefault(), "/")
		if trimmed := strings.TrimSuffix(resource, "/"); trimmed == issuer || strings.HasPrefix(trimmed, issuer+"/") {
			return true
		}
		for _, client := range c.OIDC.Clients {
			if resource == client.ID {
				return true
			}
		}
		return false
	}
	resources := map[string]bool{}
	for _, resource := range c.OIDC.Resources {
		if !ValidResource(resource.URI, strings.HasPrefix(c.HTTP.PublicURLOrDefault(), "http://")) || resources[resource.URI] || resourceCollides(resource.URI) {
			problems = append(problems, "oidc.resources must contain unique valid resource URIs")
		}
		resources[resource.URI] = true
	}
	for _, client := range c.OIDC.Clients {
		for resource, scopes := range client.AccessTokenClaims {
			seen := map[string]bool{}
			for _, scope := range scopes {
				if scope != "email" && scope != "profile" || seen[scope] {
					problems = append(problems, "oidc client access_token_claims must list email or profile once each")
				}
				seen[scope] = true
			}
			if !slices.Contains(client.Resources, resource) {
				problems = append(problems, "oidc client access_token_claims must name resources of the same client")
			}
		}
	}
	for _, client := range c.OIDC.Clients {
		seen := map[string]bool{}
		for _, resource := range client.Resources {
			if !ValidResource(resource, strings.HasPrefix(c.HTTP.PublicURLOrDefault(), "http://")) || seen[resource] || resourceCollides(resource) {
				problems = append(problems, "oidc client resources must contain unique valid resource URIs")
			}
			seen[resource] = true
		}
	}
	seenClients := make(map[string]struct{}, len(c.OIDC.Clients))
	for index, client := range c.OIDC.Clients {
		field := fmt.Sprintf("oidc.clients[%d]", index)
		clientID := strings.TrimSpace(client.ID)
		if !validConventionalClientID(client.ID) {
			problems = append(problems, field+".id must be a non-URL identifier no longer than 256 characters")
		} else if _, exists := seenClients[clientID]; exists {
			problems = append(problems, field+".id is duplicated")
		} else {
			seenClients[clientID] = struct{}{}
		}
		if strings.TrimSpace(client.Name) == "" || len(client.Name) > 100 {
			problems = append(problems, field+".name must contain between 1 and 100 characters")
		}
		if client.Secret != "" && len(client.Secret) < 32 {
			problems = append(problems, field+".secret must contain at least 32 characters when configured")
		}
		if client.RequirePKCE != nil && !*client.RequirePKCE && client.Secret == "" {
			problems = append(problems, field+".require_pkce may be false only for confidential clients")
		}
		if len(client.RedirectURIs) == 0 {
			problems = append(problems, field+".redirect_uris must contain at least one URI")
		}
		seenRedirects := make(map[string]struct{}, len(client.RedirectURIs))
		for _, redirect := range client.RedirectURIs {
			if len(redirect) > 2048 {
				problems = append(problems, field+".redirect_uris contains a URI longer than 2048 characters")
				continue
			}
			if _, exists := seenRedirects[redirect]; exists {
				problems = append(problems, field+".redirect_uris contains a duplicate URI")
				continue
			}
			seenRedirects[redirect] = struct{}{}
			if !validOIDCRedirectURI(redirect) {
				problems = append(problems, field+".redirect_uris must contain absolute HTTPS URIs or HTTP URIs on a loopback host")
			}
		}
	}
	seenCIMDHosts := make(map[string]string, len(c.OIDC.CIMDTrustedPrivateHosts)+len(c.OIDC.CIMDTrustedLoopbackHosts))
	validateCIMDHosts := func(name string, configured []string) {
		for index, raw := range configured {
			host := normalizeCIMDHost(raw)
			field := fmt.Sprintf("oidc.%s[%d]", name, index)
			parsed, err := url.Parse("https://" + host)
			if host == "" || err != nil || parsed.Host != host || parsed.Hostname() != host || parsed.Port() != "" {
				problems = append(problems, field+" must be one hostname without a scheme, port, path, query, or fragment")
				continue
			}
			if previous, exists := seenCIMDHosts[host]; exists {
				problems = append(problems, field+" duplicates "+previous)
			}
			seenCIMDHosts[host] = field
		}
	}
	validateCIMDHosts("cimd_trusted_private_hosts", c.OIDC.CIMDTrustedPrivateHosts)
	validateCIMDHosts("cimd_trusted_loopback_hosts", c.OIDC.CIMDTrustedLoopbackHosts)
	replicas := c.NATS.ReplicasOrDefault()
	if replicas != 1 && replicas != 3 && replicas != 5 {
		problems = append(problems, "nats.replicas must be 1, 3, or 5")
	}
	if c.SMTP.Enabled {
		if strings.TrimSpace(c.SMTP.Host) == "" {
			problems = append(problems, "smtp.host is required when SMTP is enabled")
		}
		if c.SMTP.Port < 1 || c.SMTP.Port > 65535 {
			problems = append(problems, "smtp.port must be between 1 and 65535 when SMTP is enabled")
		}
		if strings.TrimSpace(c.SMTP.From) == "" {
			problems = append(problems, "smtp.from is required when SMTP is enabled")
		}
	}
	switch c.SMTP.TLSPolicyOrDefault() {
	case SMTPTLSMandatory, SMTPTLSOpportunistic, SMTPTLSImplicit:
	default:
		problems = append(problems, "smtp.tls must be one of: mandatory, opportunistic, implicit")
	}

	externalConfigured := strings.TrimSpace(c.NATS.Client.URL) != "" ||
		strings.TrimSpace(c.NATS.Client.CredentialsFile) != ""
	switch {
	case c.NATS.Embedded.Enabled && externalConfigured:
		problems = append(problems, "configure either nats.embedded or nats.client, not both")
	case !c.NATS.Embedded.Enabled && !externalConfigured:
		problems = append(problems, "enable nats.embedded or configure nats.client")
	case c.NATS.Embedded.Enabled:
		if strings.TrimSpace(c.NATS.Embedded.DataDir) == "" {
			problems = append(problems, "nats.embedded.data_dir is required")
		}
	default:
		parsed, err := url.Parse(c.NATS.Client.URL)
		if err != nil ||
			parsed.Host == "" ||
			!validNATSScheme(parsed.Scheme) ||
			parsed.User != nil ||
			parsed.Path != "" ||
			parsed.RawQuery != "" ||
			parsed.Fragment != "" {
			problems = append(problems, "nats.client.url must be an absolute NATS URL without credentials, paths, queries, or fragments")
		}
		if strings.TrimSpace(c.NATS.Client.CredentialsFile) == "" {
			problems = append(problems, "nats.client.credentials_file is required for Authling's dedicated NATS account")
		}
	}

	if len(problems) > 0 {
		return fmt.Errorf("config validation failed:\n  - %s", strings.Join(problems, "\n  - "))
	}
	return nil
}

// validOIDCRedirectURI reports whether a configured client may register raw.
// HTTPS URIs are valid on any host. Plain-HTTP URIs are valid only on a
// loopback host, whatever the issuer is: RFC 8252 section 7.3 permits HTTP for
// loopback redirects because the response never leaves the user's machine.
// The provider matches redirect URIs exactly. Only a URI on a loopback IP
// literal matches on any port (RFC 8252 section 7.3), not one on localhost.
// CIMD clients have their own, stricter rule in the oidcprovider package.
func validOIDCRedirectURI(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return false
	}
	return parsed.Scheme == "https" || parsed.Scheme == "http" && IsLoopbackHost(parsed.Hostname())
}

func validConventionalClientID(value string) bool {
	if value == "" || value != strings.TrimSpace(value) || len(value) > 256 || strings.HasPrefix(strings.ToLower(value), "https://") {
		return false
	}
	for _, char := range value {
		if char <= 0x20 || char == 0x7f {
			return false
		}
	}
	return true
}

// IsLoopbackHost reports whether host is a loopback IP address, localhost, or
// a well-formed name beneath the special-use .localhost domain. RFC 6761
// reserves .localhost names for loopback, and browsers resolve them without
// DNS. Named loopback hosts give concurrent local development stacks separate
// cookie scopes while keeping plain HTTP restricted to the local machine.
func IsLoopbackHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "localhost" {
		return true
	}
	if address := net.ParseIP(host); address != nil {
		return address.IsLoopback()
	}
	labels, ok := strings.CutSuffix(host, ".localhost")
	if !ok {
		return false
	}
	for _, label := range strings.Split(labels, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, character := range label {
			if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '-' {
				return false
			}
		}
	}
	return true
}

func validNATSScheme(scheme string) bool {
	switch strings.ToLower(scheme) {
	case "nats", "tls", "ws", "wss":
		return true
	default:
		return false
	}
}

// OIDCResourceConfig registers an exact resource identifier without fetching it.
type OIDCResourceConfig struct {
	URI       string `toml:"uri"`
	AllowCIMD bool   `toml:"allow_cimd"`
}

// RefreshLifetime bounds the complete family, including all rotated credentials.
func (c OIDCConfig) RefreshLifetime() time.Duration {
	days := c.RefreshTokenLifetimeDays
	if days == 0 {
		days = 30
	}
	return time.Duration(days) * 24 * time.Hour
}

// RefreshIdleLifetime bounds time between successful refreshes.
func (c OIDCConfig) RefreshIdleLifetime() time.Duration {
	days := c.RefreshTokenIdleDays
	if days == 0 {
		days = 7
	}
	return time.Duration(days) * 24 * time.Hour
}

// RefreshReuseGrace is the time after a rotation in which the previous refresh
// token can repeat that rotation once. Zero disables the grace period.
// Validation rejects invalid values; an invalid value here selects zero.
func (c OIDCConfig) RefreshReuseGrace() time.Duration {
	grace, err := c.parseRefreshReuseGrace()
	if err != nil {
		return 0
	}
	return grace
}

func (c OIDCConfig) parseRefreshReuseGrace() (time.Duration, error) {
	if strings.TrimSpace(c.RefreshTokenReuseGrace) == "" {
		return 10 * time.Second, nil
	}
	grace, err := time.ParseDuration(strings.TrimSpace(c.RefreshTokenReuseGrace))
	if err != nil || grace < 0 || grace > time.Minute {
		return 0, fmt.Errorf("invalid refresh reuse grace")
	}
	return grace, nil
}

// ValidResource permits absolute HTTPS identifiers and loopback development HTTP.
// Queries and fragments are excluded to keep secrets and personal data out of identifiers.
func ValidResource(raw string, development bool) bool {
	u, err := url.Parse(raw)
	return err == nil && len(raw) <= 2048 && u.Hostname() != "" && u.User == nil && !u.ForceQuery && u.RawQuery == "" && u.Fragment == "" && !strings.Contains(raw, "#") && (u.Scheme == "https" || development && u.Scheme == "http" && IsLoopbackHost(u.Hostname()))
}
