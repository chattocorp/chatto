package authctx

import (
	"context"
	"time"

	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

type contextKey struct{}

// PrincipalKind identifies the actor independently of credential transport.
type PrincipalKind uint8

const (
	PrincipalHuman PrincipalKind = iota + 1
	PrincipalBot
	// PrincipalSystem authenticates a configured key and has no account.
	PrincipalSystem
)

// Principal contains no credential handles or profile data.
type Principal struct {
	Kind   PrincipalKind
	UserID string
	// SystemKeyName is safe audit metadata, never a secret or a user ID.
	SystemKeyName string
}

// IsAccount reports whether a caller can supply a user identity.
func (p Principal) IsAccount() bool {
	return p.UserID != "" && (p.Kind == PrincipalHuman || p.Kind == PrincipalBot)
}

// PrincipalState distinguishes internal work from broken authentication.
// Absence alone never authenticates a public request.
type PrincipalState uint8

const (
	PrincipalAbsent PrincipalState = iota
	PrincipalValid
	PrincipalInvalid
	PrincipalAnonymous
)

// RuntimeCredentialKind identifies the runtime credential that authenticated a
// request.
type RuntimeCredentialKind string

const (
	RuntimeCredentialKindBearerToken    RuntimeCredentialKind = "bearer_token"
	RuntimeCredentialKindCookieSession  RuntimeCredentialKind = "cookie_session"
	RuntimeCredentialKindPersonalAPIKey RuntimeCredentialKind = "personal_api_key"
	RuntimeCredentialKindBotAPIKey      RuntimeCredentialKind = "bot_api_key"
)

// RuntimeCredential identifies the concrete runtime credential that
// authenticated a request. Handle identifies the credential for follow-up
// lifecycle checks. It is the presented opaque value for runtime tokens and
// sessions, but a stable, non-secret identifier for credentials such as bot
// API keys. OAuthClientID is present only for OAuth access tokens and lets
// long-lived transports enforce client policy after their initial
// authentication. BotAPIKeyVerifier is the non-secret HMAC verifier generation
// for a bot key; it lets those transports observe durable key rotation without
// retaining the raw key.
type RuntimeCredential struct {
	// AuthGeneration binds credential issuance to the original sign-in.
	AuthGeneration    uint64
	Kind              RuntimeCredentialKind
	UserID            string
	Handle            string
	OAuthClientID     string
	BotAPIKeyVerifier []byte
	ExpiresAt         time.Time
	// PrivilegedModeExpiresAt is the absolute end of the current explicit
	// privilege activation. A zero or past value keeps elevated permissions off.
	PrivilegedModeExpiresAt time.Time
	PrivilegedRoles         []string
}

// IsSession reports whether this credential supports human session operations.
func (k RuntimeCredentialKind) IsSession() bool {
	return k == RuntimeCredentialKindCookieSession || k == RuntimeCredentialKindBearerToken
}

type anonymousRequest struct{}

// WithAnonymous distinguishes unauthenticated public requests from internal work.
func WithAnonymous(ctx context.Context) context.Context {
	return context.WithValue(ctx, contextKey{}, anonymousRequest{})
}

// WithSystem binds only the validated configuration identifier. System keys
// have no runtime session, profile or user ID.
func WithSystem(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, contextKey{}, Principal{Kind: PrincipalSystem, SystemKeyName: name})
}

type authentication struct {
	user       *readmodel.User
	credential RuntimeCredential
}

func (a *authentication) principal() (Principal, PrincipalState) {
	c := &a.credential
	if c.UserID == "" || c.Handle == "" {
		return Principal{}, PrincipalInvalid
	}
	var kind PrincipalKind
	switch {
	case c.Kind.IsSession() || c.Kind == RuntimeCredentialKindPersonalAPIKey:
		kind = PrincipalHuman
	case c.Kind == RuntimeCredentialKindBotAPIKey:
		kind = PrincipalBot
	default:
		return Principal{}, PrincipalInvalid
	}
	if a.user != nil && (a.user.GetId() != c.UserID || a.user.GetIsBot() != (kind == PrincipalBot)) {
		return Principal{}, PrincipalInvalid
	}
	return Principal{Kind: kind, UserID: c.UserID}, PrincipalValid
}

// PrincipalForContext derives the actor from the verified credential and
// checks the loaded profile when present. MCP supplies only a credential.
func PrincipalForContext(ctx context.Context) (Principal, PrincipalState) {
	switch a := ctx.Value(contextKey{}).(type) {
	case nil:
		return Principal{}, PrincipalAbsent
	case anonymousRequest:
		return Principal{}, PrincipalAnonymous
	case *authentication:
		return a.principal()
	case Principal:
		if a.Kind == PrincipalSystem && a.SystemKeyName != "" && a.UserID == "" {
			return a, PrincipalValid
		}
	}
	return Principal{}, PrincipalInvalid
}

// ForContext returns the authenticated profile, if loaded.
func ForContext(ctx context.Context) *readmodel.User {
	a, ok := ctx.Value(contextKey{}).(*authentication)
	if !ok {
		return nil
	}
	if _, state := a.principal(); state != PrincipalValid {
		return nil
	}
	return a.user
}

// WithAuthenticatedUser replaces the entire identity. A realtime subscription
// can present a different credential from the opening HTTP request.
func WithAuthenticatedUser(ctx context.Context, user *readmodel.User, credential RuntimeCredential) context.Context {
	return context.WithValue(ctx, contextKey{}, &authentication{user: user, credential: credential})
}

// CredentialForContext returns only valid credentials. Use PrincipalForContext
// when the distinction between absent and invalid matters.
func CredentialForContext(ctx context.Context) (RuntimeCredential, bool) {
	a, ok := ctx.Value(contextKey{}).(*authentication)
	if !ok {
		return RuntimeCredential{}, false
	}
	if _, state := a.principal(); state != PrincipalValid {
		return RuntimeCredential{}, false
	}
	return a.credential, true
}

// WithCredential binds a verified credential or updates its privileged mode.
// Preserve any loaded profile so a mismatched update fails closed.
func WithCredential(ctx context.Context, credential RuntimeCredential) context.Context {
	var user *readmodel.User
	if a, ok := ctx.Value(contextKey{}).(*authentication); ok {
		user = a.user
	}
	return WithAuthenticatedUser(ctx, user, credential)
}
