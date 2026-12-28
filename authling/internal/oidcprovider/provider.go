package oidcprovider

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chattocorp/chatto/authling/internal/authorizations"
	"github.com/chattocorp/chatto/authling/internal/config"
	"github.com/chattocorp/chatto/authling/internal/issuer"
	"github.com/chattocorp/chatto/authling/internal/keyvault"
	"github.com/chattocorp/chatto/authling/internal/storage"
	"github.com/rs/cors"
	liboidc "github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
)

// PromptCreate is the prompt value of OpenID Connect Prompt Create 1.0.
const PromptCreate = "create"

// supportedPrompts is advertised as prompt_values_supported.
var supportedPrompts = []string{liboidc.PromptNone, liboidc.PromptLogin, liboidc.PromptConsent, PromptCreate}

// Service owns Authling's OIDC protocol handler and user-consent operations.
type Service struct {
	issuer  *issuer.Service
	storage *Storage
	grants  *authorizations.Service
	cfg     config.Config
	vault   *keyvault.Vault

	mu       sync.RWMutex
	provider *op.Provider
	handler  http.Handler
}

// New constructs the provider boundary. Initialize must run after issuer initialization.
func New(cfg config.Config, issuerService *issuer.Service, storage *Storage, grants *authorizations.Service, vault *keyvault.Vault) *Service {
	storage.cfg, storage.grants = cfg.OIDC, grants
	return &Service{cfg: cfg, issuer: issuerService, storage: storage, grants: grants, vault: vault}
}

// Initialize constructs the protocol engine using the durable issuer identity.
func (s *Service) Initialize(ctx context.Context) error {
	state, ok := s.issuer.State()
	if !ok {
		return fmt.Errorf("OIDC issuer is not initialized")
	}
	key, err := s.issuer.SigningKey(ctx)
	if err != nil {
		return err
	}
	var legacyCryptoKey [32]byte
	digest := sha256.New()
	_, _ = digest.Write([]byte("authling:oidc-provider-crypto:v1\x00"))
	_, _ = digest.Write(key.Private.D.Bytes())
	copy(legacyCryptoKey[:], digest.Sum(nil))
	tokenKeyBytes, err := s.vault.OIDCTokenKey(ctx, legacyCryptoKey[:])
	if err != nil {
		return err
	}
	defer clear(tokenKeyBytes)
	var tokenKey [32]byte
	copy(tokenKey[:], tokenKeyBytes)
	crypto := accessTokenCrypto(tokenKey, legacyCryptoKey, key.ID)
	options := []op.Option{
		op.WithCustomEndpoints(
			op.NewEndpoint("oauth/authorize"), op.NewEndpoint("oauth/token"),
			op.NewEndpoint("oauth/userinfo"), op.NewEndpoint("oauth/revoke"),
			op.NewEndpoint("oauth/end-session"), op.NewEndpoint("oauth/jwks"),
		),
		op.WithCORSOptions(&cors.Options{}),
		op.WithCrypto(crypto),
	}
	parsed, _ := url.Parse(state.Issuer)
	if parsed != nil && parsed.Scheme == "http" {
		options = append(options, op.WithAllowInsecure())
	}
	provider, err := op.NewProvider(&op.Config{
		CryptoKey: tokenKey, CryptoKeyId: "authling-oidc-token-v1", CodeMethodS256: true, AuthMethodPost: true,
		SupportedClaims: []string{"sub", "preferred_username", "name", "picture", "email", "email_verified", "auth_time"}, SupportedScopes: []string{liboidc.ScopeOpenID, liboidc.ScopeProfile, liboidc.ScopeEmail, liboidc.ScopeOfflineAccess},
	}, s.storage, op.StaticIssuer(state.Issuer), options...)
	if err != nil {
		return fmt.Errorf("construct OIDC provider: %w", err)
	}
	s.mu.Lock()
	s.provider = provider
	s.handler = s.wrap(provider)
	s.mu.Unlock()
	return nil
}

func accessTokenCrypto(tokenKey, legacyKey [32]byte, legacyKeyID string) op.Crypto {
	stable := op.NewAES256GCMCrypto(tokenKey, "authling-oidc-token-v1")
	legacyGCM := op.NewAES256GCMCrypto(legacyKey, legacyKeyID)
	return op.NewCompositeCrypto(stable, []op.Decrypter{stable, legacyGCM, op.NewAESCrypto(legacyKey)})
}

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	handler := s.handler
	s.mu.RUnlock()
	if handler == nil {
		http.Error(w, "OIDC provider unavailable", http.StatusServiceUnavailable)
		return
	}
	handler.ServeHTTP(w, r)
}

// Consent returns the client metadata for a pending authorization request.
func (s *Service) Consent(ctx context.Context, id string) (ConsentRequest, error) {
	return s.storage.Consent(ctx, id)
}

// Authorize approves a pending request and returns the provider callback.
// accountID and authenticatedAt must come from the validated browser session.
func (s *Service) Authorize(ctx context.Context, id, accountID string, authenticatedAt time.Time) (string, error) {
	consent, err := s.storage.Consent(ctx, id)
	if err != nil {
		return "", err
	}
	if consent.Silent {
		return "", errOIDCStateNotFound
	}
	if consent.LocalhostClient {
		// Approval applies only to this expiring request. The self-asserted
		// client ID must never become a durable authorization grant.
		approvedID, err := s.storage.Authorize(ctx, id, accountID, authenticatedAt, "", "")
		if err != nil {
			return "", err
		}
		return s.callback(ctx, approvedID)
	}
	if s.grants == nil {
		return "", fmt.Errorf("OIDC authorization grants unavailable")
	}
	if err := s.storage.CheckAuthentication(ctx, id, authenticatedAt); err != nil {
		return "", err
	}
	grant, err := s.grants.Authorize(ctx, accountID, authorizations.Client{
		ID: consent.ClientID, Name: consent.ClientName, Host: consent.ClientHost,
	}, consent.Scopes, consent.Resource)
	if err != nil {
		return "", err
	}
	approvedID, err := s.storage.Authorize(ctx, id, accountID, authenticatedAt, grant.ID, grant.PasswordVersion)
	if err != nil {
		return "", err
	}
	return s.callback(ctx, approvedID)
}

// TryAuthorize approves a pending request from an existing durable grant.
// accountID and authenticatedAt must come from the validated browser session.
// A first-party client records a grant without a consent decision.
// prompt=consent requires an explicit decision even after fresh authentication.
// A CIMD request with a redirect URI on this device also requires one, because
// a different local application can use the same client identifier.
func (s *Service) TryAuthorize(ctx context.Context, id, accountID string, authenticatedAt time.Time) (string, bool, error) {
	consent, err := s.storage.Consent(ctx, id)
	if err != nil {
		return "", false, err
	}
	if err := s.storage.CheckAuthentication(ctx, id, authenticatedAt); err != nil {
		return "", false, err
	}
	if consent.ForceConsent || consent.LocalRedirect || s.grants == nil {
		return "", false, nil
	}
	grant, covered, err := s.grants.CoveringGrant(ctx, accountID, consent.ClientID, consent.Scopes, consent.Resource)
	if err != nil {
		return "", false, err
	}
	if !covered {
		if !s.firstParty(consent.ClientID) {
			return "", false, nil
		}
		// A first-party client gets the same durable grant as explicit consent,
		// so the account can list and revoke it. A revoked grant is recorded
		// again at the next authorization. The grant's disclosure version does
		// not prove that the consent page was shown.
		grant, err = s.grants.Authorize(ctx, accountID, authorizations.Client{
			ID: consent.ClientID, Name: consent.ClientName, Host: consent.ClientHost,
		}, consent.Scopes, consent.Resource)
		if err != nil {
			return "", false, err
		}
	}
	approvedID, err := s.storage.Authorize(ctx, id, accountID, authenticatedAt, grant.ID, grant.PasswordVersion)
	if err != nil {
		return "", false, err
	}
	target, err := s.callback(ctx, approvedID)
	return target, err == nil, err
}

// firstParty reads the configured clients that the resolver loaded at startup.
// A CIMD client is never first-party. Removing the setting stops new grants
// without consent after a restart; grants already recorded stay until revoked.
func (s *Service) firstParty(clientID string) bool {
	if s.storage == nil || s.storage.clients == nil {
		return false
	}
	client, ok := s.storage.clients.configured[clientID]
	return ok && client.Source == ClientSourceConfigured && client.FirstParty
}

func (s *Service) callback(ctx context.Context, id string) (string, error) {
	s.mu.RLock()
	provider := s.provider
	s.mu.RUnlock()
	if provider == nil {
		return "", fmt.Errorf("OIDC provider unavailable")
	}
	return op.AuthCallbackURL(provider)(ctx, id), nil
}

// Deny rejects and consumes a pending request.
func (s *Service) Deny(ctx context.Context, id string) (string, error) {
	return s.storage.Deny(ctx, id)
}

// RejectSilent ends a non-interactive request without displaying login or consent.
func (s *Service) RejectSilent(ctx context.Context, id string, loginRequired bool) (string, error) {
	consent, err := s.storage.Consent(ctx, id)
	if err != nil || !consent.Silent {
		return "", errOIDCStateNotFound
	}
	code := "consent_required"
	if loginRequired {
		code = "login_required"
	}
	return s.storage.reject(ctx, id, code)
}

func (s *Service) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/openid-configuration" {
			s.serveDiscovery(w, r)
			return
		}
		switch r.URL.Path {
		case "/healthz", "/ready", "/oauth/introspect", "/oauth/revoke", "/oauth/end-session", "/device_authorization":
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/oauth/authorize" {
			requirePKCE := true
			// Use only local configuration here. Bound parsing before admission;
			// CIMD resolution and state creation happen after request validation.
			if len(r.URL.RawQuery) <= 8<<10 && s.storage != nil && s.storage.clients != nil {
				if client := s.storage.clients.configured[r.URL.Query().Get("client_id")]; client != nil {
					requirePKCE = client.requiresPKCE()
				}
			}
			if err := validateAuthorizeRequest(r, requirePKCE); err != nil {
				if s.redirectAuthorizationError(w, r, err) {
					return
				}
				w.Header().Set("Cache-Control", "no-store")
				http.Error(w, "invalid authorization request", http.StatusBadRequest)
				return
			}
			// Reject before library error handling, which logs request metadata.
			// This also bounds client lookup work for syntactically valid requests.
			w.Header().Set("Cache-Control", "no-store")
			if s.storage == nil {
				http.Error(w, "authorization unavailable", http.StatusServiceUnavailable)
				return
			}
			if err := s.storage.admitAuthRequest(r.Context()); err != nil {
				if errors.Is(err, storage.ErrAdmissionLimited) {
					w.Header().Set("Retry-After", "600")
					http.Error(w, "authorization request limit reached; try again later", http.StatusTooManyRequests)
				} else {
					http.Error(w, "authorization unavailable", http.StatusServiceUnavailable)
				}
				return
			}
		}
		if browserEndpoint(r.URL.Path) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		if r.URL.Path == "/oauth/token" {
			if err := validateTokenRequest(w, r); err != nil {
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_request"}`))
				return
			}
		}
		if r.URL.Path == "/oauth/token" || r.URL.Path == "/oauth/userinfo" {
			w.Header().Set("Cache-Control", "no-store")
		}
		if r.URL.Path == "/oauth/jwks" {
			response := &jwksResponseWriter{ResponseWriter: w}
			next.ServeHTTP(response, r)
			response.WriteHeader(http.StatusOK)
			return
		}
		if r.URL.Path == "/oauth/token" {
			s.serveToken(w, r)
			return
		}
		if r.URL.Path == "/oauth/userinfo" {
			r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
			s.mu.RLock()
			provider := s.provider
			s.mu.RUnlock()
			if provider == nil {
				http.Error(w, "provider unavailable", http.StatusServiceUnavailable)
				return
			}
			token, err := op.ParseUserinfoRequest(r, provider.Decoder())
			if err != nil {
				http.Error(w, "invalid token", http.StatusUnauthorized)
				return
			}
			if strings.Count(token, ".") == 2 {
				s.serveJWTUserinfo(w, r, token)
				return
			}
		}
		if r.URL.Path == "/oauth/authorize" {
			resources := r.URL.Query()["resource"]
			if len(resources) > 1 || len(resources) == 1 && !config.ValidResource(resources[0], strings.HasPrefix(s.cfg.HTTP.PublicURLOrDefault(), "http://")) {
				if !s.redirectAuthorizationError(w, r, &authorizationRequestError{code: "invalid_target", redirectable: true}) {
					http.Error(w, "invalid target", http.StatusBadRequest)
				}
				return
			}
			// Reject policy errors here: the library logs client metadata on storage errors.
			// CreateAuthRequest reuses the resolved client, so CIMD resolves once.
			ctx := context.WithValue(r.Context(), resourceContextKey{}, r.URL.Query().Get("resource"))
			clientID := r.URL.Query().Get("client_id")
			client, err := s.storage.clients.Resolve(r.Context(), clientID)
			if isLocalhostClientID(clientID) && (err != nil || client.Source == ClientSourceLocalhost && !client.acceptsRedirectURI(r.URL.Query().Get("redirect_uri"))) {
				http.Error(w, "invalid authorization", http.StatusBadRequest)
				return
			}
			if err == nil {
				if err := s.storage.checkAuthorizationPolicy(client, strings.Fields(r.URL.Query().Get("scope")), r.URL.Query().Get("resource")); err != nil {
					if !s.redirectAuthorizationError(w, r, &authorizationRequestError{code: protocolErrorCode(err), redirectable: true}) {
						http.Error(w, "invalid authorization", http.StatusBadRequest)
					}
					return
				}
				// The library matches redirect URIs exactly. Pass a loopback URI
				// that differs from a registered one only in its port as a
				// registered URI of this request's client snapshot (RFC 8252).
				if redirect := r.URL.Query().Get("redirect_uri"); client.acceptsRedirectURI(redirect) && !slices.Contains(client.Redirects, redirect) {
					client = client.withRedirect(redirect)
				}
				ctx = context.WithValue(ctx, resolvedClientKey{}, client)
			}
			r = r.WithContext(ctx)
		}
		next.ServeHTTP(w, r)
	})
}

type authorizationRequestError struct {
	code         string
	redirectable bool
}

func (e *authorizationRequestError) Error() string { return "invalid authorization request" }

// redirectAuthorizationError returns a protocol error only after the exact
// client and redirect URI have been resolved. Unsafe or ambiguous requests stay
// local so an attacker cannot turn Authling into an open redirector.
func (s *Service) redirectAuthorizationError(w http.ResponseWriter, r *http.Request, requestErr *authorizationRequestError) bool {
	if !requestErr.redirectable || s.storage == nil {
		return false
	}
	query := r.URL.Query()
	client, err := s.storage.clients.Resolve(r.Context(), query.Get("client_id"))
	if err != nil {
		return false
	}
	redirectURI := query.Get("redirect_uri")
	if !client.acceptsRedirectURI(redirectURI) {
		return false
	}
	target, err := url.Parse(redirectURI)
	if err != nil || target.Scheme == "" || target.Host == "" || target.Fragment != "" {
		return false
	}
	parameters := target.Query()
	parameters.Set("error", requestErr.code)
	if state := query.Get("state"); state != "" {
		parameters.Set("state", state)
	}
	target.RawQuery = parameters.Encode()
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target.String(), http.StatusFound)
	return true
}

// jwksResponseWriter decides cacheability when the downstream status becomes
// known, preventing shared caches from retaining transient JWKS failures.
type jwksResponseWriter struct {
	http.ResponseWriter
	wroteHeader bool
}

func (w *jwksResponseWriter) WriteHeader(statusCode int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	if statusCode >= http.StatusOK && statusCode < http.StatusMultipleChoices {
		w.Header().Set("Cache-Control", "public, max-age=300")
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.ResponseWriter.WriteHeader(statusCode)
}

func (w *jwksResponseWriter) Write(body []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.ResponseWriter.Write(body)
}

// Unwrap lets net/http recover optional capabilities from the underlying
// response writer through http.ResponseController.
func (w *jwksResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Service) serveDiscovery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	state, ok := s.issuer.State()
	if !ok {
		http.Error(w, "OIDC provider unavailable", http.StatusServiceUnavailable)
		return
	}
	issuer := strings.TrimSuffix(state.Issuer, "/")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("Content-Type", "application/json")
	metadata := map[string]any{
		"issuer":                                issuer,
		"authorization_endpoint":                issuer + "/oauth/authorize",
		"token_endpoint":                        issuer + "/oauth/token",
		"userinfo_endpoint":                     issuer + "/oauth/userinfo",
		"jwks_uri":                              issuer + "/oauth/jwks",
		"scopes_supported":                      []string{"openid", "profile", "email", "offline_access"},
		"response_types_supported":              []string{"code"},
		"response_modes_supported":              []string{"query"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"token_endpoint_auth_methods_supported": []string{"none", "client_secret_basic", "client_secret_post"},
		"claims_supported":                      []string{"sub", "preferred_username", "name", "picture", "email", "email_verified", "auth_time"},
		"code_challenge_methods_supported":      []string{"S256"},
		"prompt_values_supported":               supportedPrompts,
		"request_parameter_supported":           false,
		"client_id_metadata_document_supported": s.storage != nil && s.storage.clients != nil && s.storage.clients.cimd != nil,
	}
	if s.storage != nil && s.storage.clients != nil && s.storage.clients.localhostEnabled {
		metadata["localhost_client_id_supported"] = true
	}
	_ = json.NewEncoder(w).Encode(metadata)
}

func validateAuthorizeRequest(r *http.Request, requirePKCE bool) *authorizationRequestError {
	localError := func() *authorizationRequestError {
		return &authorizationRequestError{code: "invalid_request"}
	}
	clientError := func(code string) *authorizationRequestError {
		return &authorizationRequestError{code: code, redirectable: true}
	}
	if r.Method != http.MethodGet {
		return localError()
	}
	if len(r.URL.RawQuery) > 8<<10 {
		return localError()
	}
	query := r.URL.Query()
	for _, name := range []string{"client_id", "redirect_uri", "response_type", "response_mode", "scope", "code_challenge", "code_challenge_method", "state", "nonce", "prompt", "max_age", "login_hint"} {
		if len(query[name]) > 1 {
			return localError()
		}
	}
	if query.Get("client_id") == "" || query.Get("redirect_uri") == "" {
		return localError()
	}
	if len(query.Get("client_id")) > 2048 || len(query.Get("redirect_uri")) > 2048 || len(query.Get("state")) > 1024 {
		return localError()
	}
	// The response mode determines how a protocol error can be returned. An
	// unsupported value therefore has no safe client redirect representation.
	if responseMode := query.Get("response_mode"); responseMode != "" && responseMode != string(liboidc.ResponseModeQuery) {
		return localError()
	}
	if query.Get("response_type") == "" {
		return clientError("invalid_request")
	}
	if query.Get("response_type") != string(liboidc.ResponseTypeCode) {
		return clientError("unsupported_response_type")
	}
	if !validAuthorizeScopes(query.Get("scope")) {
		return clientError("invalid_scope")
	}
	challenge := query.Get("code_challenge")
	if (requirePKCE || query.Has("code_challenge") || query.Has("code_challenge_method")) && (!validPKCEValue(challenge) || query.Get("code_challenge_method") != string(liboidc.CodeChallengeMethodS256)) {
		return clientError("invalid_request")
	}
	prompts := strings.Fields(query.Get("prompt"))
	seenPrompts := make(map[string]bool, len(prompts))
	for _, prompt := range prompts {
		if !slices.Contains(supportedPrompts, prompt) {
			return clientError("invalid_request")
		}
		// Prompt Create 1.0 recommends that create stand alone. Combined values
		// can conflict, so reject them as for none.
		exclusive := prompt == liboidc.PromptNone || prompt == PromptCreate
		if seenPrompts[prompt] || exclusive && len(prompts) != 1 {
			return clientError("invalid_request")
		}
		seenPrompts[prompt] = true
	}
	if query.Has("max_age") {
		raw := query.Get("max_age")
		// Decimal seconds only; uint matches the OIDC library without duration overflow.
		if raw == "" || strings.Trim(raw, "0123456789") != "" {
			return clientError("invalid_request")
		}
		if _, err := strconv.ParseUint(raw, 10, strconv.IntSize); err != nil {
			return clientError("invalid_request")
		}
	}
	if query.Get("request") != "" {
		return clientError("request_not_supported")
	}
	if len(query.Get("nonce")) > 1024 {
		return clientError("invalid_request")
	}
	return nil
}

func validAuthorizeScopes(raw string) bool {
	scopes := strings.Fields(raw)
	if len(scopes) == 0 {
		return false
	}
	seen := make(map[string]struct{}, len(scopes))
	for _, scope := range scopes {
		if scope != liboidc.ScopeOpenID && scope != liboidc.ScopeProfile && scope != liboidc.ScopeEmail && scope != liboidc.ScopeOfflineAccess {
			return false
		}
		if _, duplicate := seen[scope]; duplicate {
			return false
		}
		seen[scope] = struct{}{}
	}
	_, hasOpenID := seen[liboidc.ScopeOpenID]
	return hasOpenID
}

func validateTokenRequest(w http.ResponseWriter, r *http.Request) error {
	if r.Method != http.MethodPost {
		return fmt.Errorf("token exchange requires POST")
	}
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/x-www-form-urlencoded") {
		return fmt.Errorf("token exchange requires form encoding")
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		return err
	}
	// The library decodes the merged Form map. Reject query parameters so
	// credentials cannot be accepted from URLs or override body parameters.
	if r.URL.RawQuery != "" {
		return fmt.Errorf("token parameters must be in the body")
	}
	if r.PostForm.Has("client_assertion") || r.PostForm.Has("client_assertion_type") {
		return fmt.Errorf("unsupported client authentication")
	}
	if len(r.Header.Values("Authorization")) > 1 {
		return fmt.Errorf("multiple authorization headers")
	}
	if r.Header.Get("Authorization") != "" {
		if _, _, ok := r.BasicAuth(); !ok {
			return fmt.Errorf("unsupported authorization header")
		}
		if r.PostForm.Has("client_secret") {
			return fmt.Errorf("multiple client authentication methods")
		}
	}
	for _, name := range []string{"grant_type", "client_id", "client_secret", "redirect_uri", "code", "code_verifier", "refresh_token", "scope"} {
		if len(r.PostForm[name]) > 1 {
			return fmt.Errorf("duplicate token parameter")
		}
	}
	if (r.PostForm.Get("grant_type") != string(liboidc.GrantTypeCode) && r.PostForm.Get("grant_type") != string(liboidc.GrantTypeRefreshToken)) || (r.PostForm.Get("grant_type") == string(liboidc.GrantTypeCode) && r.PostForm.Get("code") == "") || (r.PostForm.Has("code_verifier") && !validPKCEValue(r.PostForm.Get("code_verifier"))) {
		return fmt.Errorf("unsupported token request")
	}
	if len(r.PostForm.Get("client_id")) > 2048 || len(r.PostForm.Get("redirect_uri")) > 2048 || len(r.PostForm.Get("code")) > 1024 || len(r.PostForm.Get("client_secret")) > 4096 {
		return fmt.Errorf("token parameter is too large")
	}
	return nil
}

func validPKCEValue(value string) bool {
	if len(value) < 43 || len(value) > 128 {
		return false
	}
	for _, char := range value {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || strings.ContainsRune("-._~", char) {
			continue
		}
		return false
	}
	return true
}

func browserEndpoint(path string) bool {
	return path == "/.well-known/openid-configuration" || path == "/oauth/jwks" || path == "/oauth/token" || path == "/oauth/userinfo"
}

// EqualSecret exists to keep secret comparisons at this boundary constant-time in tests and integrations.
func EqualSecret(left, right []byte) bool {
	return len(left) == len(right) && subtle.ConstantTimeCompare(left, right) == 1
}
