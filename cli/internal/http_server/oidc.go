package http_server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/log"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"github.com/markbates/goth"
	"github.com/markbates/goth/providers/discord"
	"github.com/markbates/goth/providers/github"
	"github.com/markbates/goth/providers/gitlab"
	"github.com/markbates/goth/providers/google"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/endpoints"
	"golang.org/x/sync/singleflight"
)

// providerHTTPTimeout bounds each outbound request to an external login
// provider, including the response body. Without it, a provider that accepts a
// connection and never answers would hold sign-in requests indefinitely.
const providerHTTPTimeout = 10 * time.Second

// newProviderHTTPClient returns the client for all outbound requests of one
// provider. It has no fixed transport, so it uses http.DefaultTransport.
func newProviderHTTPClient() *http.Client {
	return &http.Client{Timeout: providerHTTPTimeout}
}

// oidcProvider discovers its issuer on the first sign-in and tries again after
// a failed attempt.
type oidcProvider struct {
	// httpClient makes discovery, token, UserInfo, and key-set requests.
	httpClient *http.Client
	// initFlight shares one discovery attempt among concurrent sign-ins.
	initFlight singleflight.Group
	// discovery is nil until discovery succeeds. It does not change after that.
	discovery atomic.Pointer[oidcDiscovery]
}

// oidcDiscovery is the result of one successful discovery. It is not changed.
type oidcDiscovery struct {
	provider     *oidc.Provider
	oauth2Config oauth2.Config
	verifier     *oidc.IDTokenVerifier
	authMethod   string
}

// init discovers the issuer once. Concurrent callers share one attempt, so an
// unavailable issuer delays each sign-in by at most one request timeout.
func (o *oidcProvider) init(issuerURL, clientID, clientSecret, redirectURL string, scopes []string, authMethod string) (*oidcDiscovery, error) {
	if discovery := o.discovery.Load(); discovery != nil {
		return discovery, nil
	}
	discovery, err, _ := o.initFlight.Do("", func() (any, error) {
		// An earlier attempt can finish between the check above and this one.
		if discovery := o.discovery.Load(); discovery != nil {
			return discovery, nil
		}
		return o.discover(issuerURL, clientID, clientSecret, redirectURL, scopes, authMethod)
	})
	if err != nil {
		return nil, err
	}
	return discovery.(*oidcDiscovery), nil
}

func (o *oidcProvider) discover(issuerURL, clientID, clientSecret, redirectURL string, scopes []string, authMethod string) (*oidcDiscovery, error) {
	// The provider and key set keep this context for later requests, so it must
	// not be a browser request context. The client timeout bounds each request.
	ctx := oidc.ClientContext(context.Background(), o.httpClient)
	provider, err := oidc.NewProvider(ctx, issuerURL)
	if err != nil {
		return nil, err
	}
	var metadata struct {
		Methods json.RawMessage `json:"token_endpoint_auth_methods_supported"`
	}
	if err := provider.Claims(&metadata); err != nil {
		return nil, err
	}
	method, style, err := selectOIDCTokenAuth(authMethod, clientSecret, metadata.Methods)
	if err != nil {
		return nil, err
	}

	oauth2Config := oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  redirectURL,
		Scopes:       append([]string(nil), scopes...),
	}
	// Set a concrete style before exchange. Auto-detection can consume a code
	// with the wrong method and then submit the same code a second time.
	oauth2Config.Endpoint.AuthStyle = style
	// Keep the library's signature verification and rotating-key cache while
	// ignoring unsupported JWK types/curves in mixed provider key sets. The
	// timeout matters: go-oidc shares one key-set request among verifications,
	// so a request that never ends would block every later verification.
	keyClient := &http.Client{Timeout: o.httpClient.Timeout, Transport: oidcKeyTransport{base: http.DefaultTransport}}
	discovery := &oidcDiscovery{
		provider:     provider,
		oauth2Config: oauth2Config,
		verifier:     provider.VerifierContext(oidc.ClientContext(ctx, keyClient), &oidc.Config{ClientID: clientID}),
		authMethod:   method,
	}
	o.discovery.Store(discovery)

	log.Info("OIDC provider initialized", "issuer", issuerURL)
	return discovery, nil
}

// selectOIDCTokenAuth gives explicit configuration precedence over discovery.
// Missing metadata means Basic; an explicit empty list is not a default.
func selectOIDCTokenAuth(override, secret string, advertised json.RawMessage) (string, oauth2.AuthStyle, error) {
	method := override
	if method == "" {
		if secret == "" {
			method = "none"
		} else if len(advertised) == 0 {
			method = "client_secret_basic"
		} else {
			var methods []string
			if err := json.Unmarshal(advertised, &methods); err != nil {
				return "", 0, errors.New("invalid token authentication metadata")
			}
			if slices.Contains(methods, "client_secret_basic") {
				method = "client_secret_basic"
			} else if slices.Contains(methods, "client_secret_post") {
				method = "client_secret_post"
			}
		}
	}
	switch method {
	case "none":
		if secret == "" {
			return method, oauth2.AuthStyleInParams, nil
		}
	case "client_secret_basic", "client_secret_post":
		if secret != "" {
			if method == "client_secret_basic" {
				return method, oauth2.AuthStyleInHeader, nil
			}
			return method, oauth2.AuthStyleInParams, nil
		}
	}
	return "", 0, errors.New("no supported token authentication method for client credentials")
}

// safeOAuthError prevents provider-controlled strings from entering logs.
func safeOAuthError(code string) string {
	switch code {
	case "invalid_request", "invalid_client", "invalid_grant", "unauthorized_client", "unsupported_grant_type", "invalid_scope", "access_denied", "server_error", "temporarily_unavailable", "login_required", "consent_required", "interaction_required":
		return code
	default:
		return "unknown"
	}
}

func (s *HTTPServer) setupOIDCRoutes() {
	providers := s.config.Auth.Providers
	if len(providers) == 0 {
		return
	}

	configured := make(map[string]*authProviderRuntime, len(providers))
	var legacyOIDCConfig *config.AuthProviderConfig
	var atproto *atprotoProvider
	var atprotoCallbacks []string
	for _, providerConfig := range providers {
		runtime, err := newAuthProviderRuntime(providerConfig, s.providerCallbackURL(providerConfig.ID))
		if err != nil {
			s.logger.Error("Skipping invalid auth provider", "provider_id", providerConfig.ID, "provider_type", providerConfig.Type, "error", err)
			continue
		}
		configured[providerConfig.ID] = runtime
		if runtime.atproto != nil && !runtime.atproto.loopback {
			runtime.atproto.signingKey = s.core.ATProtoSigningKey
			atproto = runtime.atproto
			atprotoCallbacks = append(atprotoCallbacks, runtime.callbackURL)
		}
		if providerConfig.Type == config.AuthProviderTypeOpenIDConnect {
			providerConfig := providerConfig
			if legacyOIDCConfig == nil || providerConfig.ID == "oidc" {
				legacyOIDCConfig = &providerConfig
			}
		}
	}
	if len(configured) == 0 {
		return
	}

	var legacyOIDCRuntime *authProviderRuntime
	if legacyOIDCConfig != nil {
		runtime, err := newAuthProviderRuntime(*legacyOIDCConfig, s.legacyOIDCCallbackURL())
		if err != nil {
			s.logger.Error("Skipping legacy OIDC auth route", "provider_id", legacyOIDCConfig.ID, "error", err)
		} else {
			legacyOIDCRuntime = runtime
		}
	}

	auth := s.router.Group("/auth")
	auth.Use(limitLegacyRequestBody())
	auth.Use(func(c *gin.Context) {
		s.requestContextWithAuditMetadata(c)
		c.Next()
	})

	auth.GET("providers/:providerID", func(c *gin.Context) {
		providerRuntime := configured[c.Param("providerID")]
		if providerRuntime == nil {
			c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_not_found")
			return
		}

		s.handleProviderStart(c, providerRuntime, providerStartIntent(c))
	})

	// Re-verification has its own route and callback state. An older replica
	// has neither, so it cannot run the attempt as an ordinary sign-in.
	auth.GET("providers/:providerID/reverify", func(c *gin.Context) {
		providerRuntime := configured[c.Param("providerID")]
		if providerRuntime == nil {
			c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_not_found")
			return
		}

		s.handleProviderStart(c, providerRuntime, "reverify")
	})

	if atproto != nil {
		s.router.GET(atprotoClientMetadataPath, func(c *gin.Context) {
			metadata, ttl, err := atproto.publicMetadata(c.Request.Context())
			if err != nil {
				c.Status(http.StatusServiceUnavailable)
				return
			}
			metadata.RedirectURIs = atprotoCallbacks
			s.writeATProtoMetadata(c, metadata, ttl)
		})
	}

	auth.GET("providers/:providerID/client-metadata.json", func(c *gin.Context) {
		providerRuntime := configured[c.Param("providerID")]
		if providerRuntime == nil || providerRuntime.atproto == nil || providerRuntime.atproto.loopback {
			c.Status(http.StatusNotFound)
			return
		}
		metadata := providerRuntime.atproto.app.Config.ClientMetadata()
		metadata.ClientID = legacyATProtoClientID(providerRuntime.callbackURL)
		s.writeATProtoMetadata(c, metadata, atprotoMetadataTTL)
	})

	auth.GET("providers/:providerID/callback", func(c *gin.Context) {
		providerRuntime := configured[c.Param("providerID")]
		if providerRuntime == nil {
			c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_not_found")
			return
		}

		s.handleProviderCallback(c, providerRuntime)
	})

	if legacyOIDCRuntime != nil {
		auth.GET("oidc", func(c *gin.Context) {
			s.handleProviderStart(c, legacyOIDCRuntime, providerStartIntent(c))
		})
		auth.GET("oidc/callback", func(c *gin.Context) {
			s.handleProviderCallback(c, legacyOIDCRuntime)
		})
	}
}

// providerStartIntent returns the intent of a request on the general provider
// start route. Re-verification starts only on its own route.
func providerStartIntent(c *gin.Context) string {
	if intent := c.Query("intent"); intent == "link" {
		return intent
	}
	return "login"
}

// handleProviderStart begins a provider flow with intent: "login", "link", or
// "reverify".
func (s *HTTPServer) handleProviderStart(c *gin.Context, providerRuntime *authProviderRuntime, intent string) {
	session := sessions.Default(c)

	// AT Protocol needs the handle first. Ask for it on the handle page, and
	// show an unknown handle there again, before any link token is consumed.
	var atprotoAuthURL, atprotoState string
	var atprotoErr error
	if providerRuntime.atproto != nil {
		hint := strings.TrimSpace(c.Query("login_hint"))
		if hint == "" {
			c.Redirect(http.StatusSeeOther, atprotoHandlePageURL(c.Request.URL, "", ""))
			return
		}
		atprotoAuthURL, atprotoState, atprotoErr = providerRuntime.atproto.authURL(c.Request.Context(), session, providerRuntime.config.ID, hint)
		if errors.Is(atprotoErr, errATProtoIdentityNotFound) {
			log.Warn("Failed to begin atproto auth", "provider_id", providerRuntime.config.ID, "identity_not_found", true)
			_ = session.Save()
			c.Redirect(http.StatusSeeOther, atprotoHandlePageURL(c.Request.URL, "atproto_identity_not_found", hint))
			return
		}
	}

	linkStartRedirect := ""
	// Re-verification keeps its state under its own key, so an older replica's
	// callback, which reads only the sign-in state, rejects it.
	stateKey := "state"
	if intent == "link" {
		start, err := s.core.ConsumePendingExternalIdentityLinkStart(c.Request.Context(), c.Query("link_start"))
		if err != nil || start.ProviderID != providerRuntime.config.ID {
			if err != nil {
				log.Warn("Provider link start token failed", "provider_id", providerRuntime.config.ID, "provider_type", providerRuntime.config.Type, "error", err)
			} else {
				log.Warn("Provider link start token provider mismatch", "provider_id", providerRuntime.config.ID, "provider_type", providerRuntime.config.Type)
			}
			c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_failed")
			return
		}
		session.Set(providerSessionKey(providerRuntime.config.ID, "intent"), "link")
		session.Set(providerSessionKey(providerRuntime.config.ID, "link_user_id"), start.BoundUserID)
		deleteReverificationState(session, providerRuntime.config.ID)
		if isValidInternalRedirect(start.RedirectPath) {
			linkStartRedirect = start.RedirectPath
		}
	} else if intent == "reverify" {
		userID, ok := s.startFreshAuthReverification(c, providerRuntime.config)
		if !ok {
			return
		}
		stateKey = "reverify_state"
		session.Delete(providerSessionKey(providerRuntime.config.ID, "state"))
		session.Delete(providerSessionKey(providerRuntime.config.ID, "intent"))
		session.Set(providerSessionKey(providerRuntime.config.ID, "reverify_user_id"), userID)
		session.Set(providerSessionKey(providerRuntime.config.ID, "reverify_started_at"), strconv.FormatInt(time.Now().Unix(), 10))
		session.Delete(providerSessionKey(providerRuntime.config.ID, "link_user_id"))
	} else {
		session.Set(providerSessionKey(providerRuntime.config.ID, "intent"), "login")
		session.Delete(providerSessionKey(providerRuntime.config.ID, "link_user_id"))
		deleteReverificationState(session, providerRuntime.config.ID)
		invitationID, _ := s.registrationInvitation(c, c.Query("admission"))
		if invitationID != "" {
			session.Set(providerSessionKey(providerRuntime.config.ID, "invitation_id"), invitationID)
		} else {
			session.Delete(providerSessionKey(providerRuntime.config.ID, "invitation_id"))
		}
	}

	// Store redirect URL if provided
	if linkStartRedirect != "" {
		session.Set("oauth_redirect", linkStartRedirect)
	} else if redirect := c.Query("redirect"); redirect != "" {
		if isValidInternalRedirect(redirect) {
			session.Set("oauth_redirect", redirect)
		}
	}

	state, err := randomString(32)
	if err != nil {
		log.Error("Failed to generate provider auth state", "provider_id", providerRuntime.config.ID, "error", err)
		c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_failed")
		return
	}

	session.Set(providerSessionKey(providerRuntime.config.ID, stateKey), state)

	var authURL string
	if providerRuntime.atproto != nil {
		// AT Protocol's pushed request chose the state above.
		if atprotoErr != nil {
			log.Warn("Failed to begin atproto auth", "provider_id", providerRuntime.config.ID, "identity_not_found", false)
			_ = session.Save()
			c.Redirect(http.StatusTemporaryRedirect, providerErrorPath(session, intent, "provider_failed"))
			return
		}
		authURL = atprotoAuthURL
		session.Set(providerSessionKey(providerRuntime.config.ID, "state"), atprotoState)
	} else if providerRuntime.config.Type == config.AuthProviderTypeOpenIDConnect {
		if !providerRuntime.ensureOIDC(c) {
			return
		}
		codeVerifier, err := randomString(64)
		if err != nil {
			log.Error("Failed to generate PKCE code verifier", "provider_id", providerRuntime.config.ID, "error", err)
			c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_failed")
			return
		}
		nonce, err := randomString(32)
		if err != nil {
			log.Error("Failed to generate OIDC nonce", "provider_id", providerRuntime.config.ID, "error", err)
			c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_failed")
			return
		}
		session.Set(providerSessionKey(providerRuntime.config.ID, "code_verifier"), codeVerifier)
		session.Set(providerSessionKey(providerRuntime.config.ID, "nonce"), nonce)
		codeChallenge := s256Challenge(codeVerifier)
		options := []oauth2.AuthCodeOption{
			oauth2.SetAuthURLParam("code_challenge", codeChallenge),
			oauth2.SetAuthURLParam("code_challenge_method", "S256"),
			oidc.Nonce(nonce),
		}
		if intent == "reverify" {
			// An existing provider session must not count. The callback
			// also checks auth_time, because a provider can ignore these.
			options = append(options,
				oauth2.SetAuthURLParam("prompt", "login"),
				oauth2.SetAuthURLParam("max_age", "0"),
			)
		}
		authURL = providerRuntime.oidc.discovery.Load().oauth2Config.AuthCodeURL(state, options...)
	} else {
		gothSession, err := providerRuntime.goth.BeginAuth(state)
		if err != nil {
			log.Error("Failed to begin provider auth", "provider_id", providerRuntime.config.ID, "provider_type", providerRuntime.config.Type, "error", err)
			c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_failed")
			return
		}
		session.Set(providerSessionKey(providerRuntime.config.ID, "session"), gothSession.Marshal())
		authURL, err = gothSession.GetAuthURL()
		if err != nil {
			log.Error("Failed to build provider auth URL", "provider_id", providerRuntime.config.ID, "provider_type", providerRuntime.config.Type, "error", err)
			c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_failed")
			return
		}
	}

	if err := session.Save(); err != nil {
		log.Error("Failed to save provider auth session", "provider_id", providerRuntime.config.ID, "error", err)
		c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_failed")
		return
	}

	c.Redirect(http.StatusTemporaryRedirect, authURL)
}

func (s *HTTPServer) handleProviderCallback(c *gin.Context, providerRuntime *authProviderRuntime) {
	if s.forwardATProtoLoopbackCallback(c, providerRuntime) {
		return
	}
	session := sessions.Default(c)
	ctx := c.Request.Context()

	// Verify state. A re-verification has its own state key, which also
	// selects its intent.
	expectedState, _ := session.Get(providerSessionKey(providerRuntime.config.ID, "state")).(string)
	reverifyState, _ := session.Get(providerSessionKey(providerRuntime.config.ID, "reverify_state")).(string)
	reverifying := reverifyState != "" && c.Query("state") == reverifyState
	session.Delete(providerSessionKey(providerRuntime.config.ID, "reverify_state"))
	if !reverifying && (expectedState == "" || c.Query("state") != expectedState) {
		log.Warn("Provider callback state mismatch", "provider_id", providerRuntime.config.ID, "provider_type", providerRuntime.config.Type)
		session.Delete(providerSessionKey(providerRuntime.config.ID, "state"))
		deleteProviderExchangeState(session, providerRuntime.config.ID)
		session.Delete(providerSessionKey(providerRuntime.config.ID, "invitation_id"))
		_ = session.Save()
		c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_failed")
		return
	}

	session.Delete(providerSessionKey(providerRuntime.config.ID, "state"))
	intent, _ := session.Get(providerSessionKey(providerRuntime.config.ID, "intent")).(string)
	if reverifying {
		intent = "reverify"
	} else if intent == "reverify" {
		intent = "login"
	}
	linkUserID, _ := session.Get(providerSessionKey(providerRuntime.config.ID, "link_user_id")).(string)
	invitationID, _ := session.Get(providerSessionKey(providerRuntime.config.ID, "invitation_id")).(string)
	reverifyUserID, _ := session.Get(providerSessionKey(providerRuntime.config.ID, "reverify_user_id")).(string)
	reverifyStartedAt, _ := session.Get(providerSessionKey(providerRuntime.config.ID, "reverify_started_at")).(string)
	session.Delete(providerSessionKey(providerRuntime.config.ID, "intent"))
	session.Delete(providerSessionKey(providerRuntime.config.ID, "link_user_id"))
	session.Delete(providerSessionKey(providerRuntime.config.ID, "invitation_id"))
	deleteReverificationState(session, providerRuntime.config.ID)

	// Check for error from provider
	if errCode := c.Query("error"); errCode != "" {
		log.Warn("Provider returned auth error", "provider_id", providerRuntime.config.ID, "error", safeOAuthError(errCode))
		deleteProviderExchangeState(session, providerRuntime.config.ID)
		_ = session.Save()
		c.Redirect(http.StatusTemporaryRedirect, providerErrorPath(session, intent, "provider_denied"))
		return
	}

	if providerRuntime.config.Type == config.AuthProviderTypeOpenIDConnect {
		if !providerRuntime.ensureOIDC(c) {
			return
		}
	}

	identity, err := providerRuntime.resolveIdentity(c, session)
	if err != nil {
		log.Error("Provider callback failed", "provider_id", providerRuntime.config.ID)
		deleteProviderExchangeState(session, providerRuntime.config.ID)
		_ = session.Save()
		c.Redirect(http.StatusTemporaryRedirect, providerErrorPath(session, intent, "provider_failed"))
		return
	}
	deleteProviderExchangeState(session, providerRuntime.config.ID)
	_ = session.Save()

	// The group restriction applies to every sign-in and link, also for linked
	// accounts. The error does not name the restriction.
	if !providerRuntime.config.AdmitsGroups(identity.groups.Groups) {
		log.Warn("Provider sign-in denied by group restriction", "provider_id", providerRuntime.config.ID, "provider_type", providerRuntime.config.Type)
		if intent == "link" || intent == "reverify" {
			c.Redirect(http.StatusTemporaryRedirect, providerReturnPathWithError(session, "/", "provider_access_denied"))
			return
		}
		// A user who may not sign in through the provider must not keep the
		// roles that it gave. The sign-in stays denied, also when this fails.
		user, err := s.core.GetUserByExternalIdentity(ctx, identity.issuer, identity.subject)
		if err != nil {
			log.Error("Failed to lookup user for provider group role revocation", "provider_id", providerRuntime.config.ID, "error", err)
		} else if user != nil {
			if err := s.core.RevokeProviderGroupRoles(ctx, user.Id, core.ProviderRoleSource{ProviderID: providerRuntime.config.ID, Issuer: identity.issuer}); err != nil {
				log.Error("Provider group role revocation failed after denied sign-in", "provider_id", providerRuntime.config.ID, "userId", user.Id, "error", err)
			}
		}
		c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_access_denied")
		return
	}

	// The authenticated link-start handoff already records consent and binds the
	// target account. Complete it only after the provider identity is verified;
	// linking must never replace the browser's current login session.
	if intent == "link" {
		if linkUserID == "" {
			c.Redirect(http.StatusTemporaryRedirect, "/login?error=authentication_required")
			return
		}
		if err := s.core.LinkExternalIdentity(ctx, providerRuntime.config.ID, providerRuntime.config.Type, identity.issuer, identity.subject, linkUserID); err != nil {
			errorCode := "provider_failed"
			if errors.Is(err, core.ErrExternalIdentityAlreadyClaimed) {
				errorCode = "external_identity_conflict"
			}
			c.Redirect(http.StatusTemporaryRedirect, providerReturnPathWithError(session, "/", errorCode))
			return
		}
		// The link is committed. A failed sync is repeated at the next sign-in.
		if err := s.core.SyncProviderGroupRoles(ctx, linkUserID, core.ProviderRoleSource{ProviderID: providerRuntime.config.ID, Issuer: identity.issuer, Subject: identity.subject}, providerRuntime.config.GroupRoleMappings(), identity.groups); err != nil {
			log.Warn("Provider group role sync failed after link", "provider_id", providerRuntime.config.ID, "userId", linkUserID, "error", err)
		}
		c.Redirect(http.StatusTemporaryRedirect, providerReturnPath(session, "/"))
		return
	}

	if intent == "reverify" {
		s.completeFreshAuthReverification(c, session, providerRuntime.config, identity, reverifyUserID, reverifyStartedAt)
		return
	}

	user, authGeneration, err := s.core.ResolveProviderLogin(ctx, providerRuntime.config, identity.issuer, identity.subject, identity.verifiedEmail)
	if errors.Is(err, core.ErrProviderEmailConflict) {
		log.Warn("Provider email match conflicts with an existing link", "provider_id", providerRuntime.config.ID, "provider_type", providerRuntime.config.Type)
		c.Redirect(http.StatusTemporaryRedirect, "/login?error=external_identity_conflict")
		return
	}
	if err != nil {
		log.Error("Failed to resolve provider login", "provider_id", providerRuntime.config.ID, "provider_type", providerRuntime.config.Type, "error_type", fmt.Sprintf("%T", err))
		c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_failed")
		return
	}
	if user == nil {
		log.Info("Provider login has no linked account", "provider_id", providerRuntime.config.ID, "provider_type", providerRuntime.config.Type)
		s.redirectPendingExternalIdentity(c, session, providerRuntime.config, identity, invitationID)
		return
	}

	log.Info("Provider login matched by external identity", "provider_id", providerRuntime.config.ID, "provider_type", providerRuntime.config.Type, "userId", user.Id)

	// Enrich upgraded hash-only links even when group-role sync is disabled.
	if providerRuntime.config.Type == config.AuthProviderTypeOpenIDConnect {
		if err := s.core.CompleteLegacyOIDCIdentityLink(ctx, user.Id, providerRuntime.config.ID, identity.issuer, identity.subject); err != nil {
			log.Error("Legacy OIDC identity completion failed", "provider_id", providerRuntime.config.ID, "userId", user.Id, "error", err)
			c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_failed")
			return
		}
	}

	if err := s.core.SyncProviderUsername(ctx, user.Id, providerRuntime.config.ID, identity.providerUsername); err != nil {
		log.Warn("Provider username sync failed", "provider_id", providerRuntime.config.ID, "user_id", user.Id, "error", err)
	}
	if identity.displayNameLookupFailed {
		if providerRuntime.config.UpdateDisplayNames {
			log.Warn("Provider display name sync skipped after profile lookup failed", "provider_id", providerRuntime.config.ID)
		}
	} else if err := s.core.SyncProviderDisplayName(ctx, user.Id, providerRuntime.config.ID, identity.issuer, identity.subject, identity.providerDisplayName); err != nil {
		log.Warn("Provider display name sync failed", "provider_id", providerRuntime.config.ID, "user_id", user.Id, "error", err)
	}

	// Sync before the session exists, so a failed revocation cannot leave a
	// signed-in user with a role that the provider removed.
	if err := s.core.SyncProviderGroupRoles(ctx, user.Id, core.ProviderRoleSource{ProviderID: providerRuntime.config.ID, Issuer: identity.issuer, Subject: identity.subject}, providerRuntime.config.GroupRoleMappings(), identity.groups); err != nil {
		log.Error("Provider group role sync failed", "provider_id", providerRuntime.config.ID, "userId", user.Id, "error", err)
		c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_failed")
		return
	}

	if identity.avatarURL != "" {
		existingAvatar, _ := s.core.GetUserAvatar(ctx, user.Id)
		if existingAvatar == nil {
			if err := s.core.ImportUserAvatarFromURL(ctx, user.Id, identity.avatarURL); err != nil {
				log.Warn("Failed to import provider avatar", "provider_id", providerRuntime.config.ID, "provider_type", providerRuntime.config.Type, "userId", user.Id, "error", err)
			}
		}
	}

	if err := s.completeProviderLogin(c, session, user.Id, authGeneration, providerRuntime.config); err != nil {
		log.Error("Failed to complete provider login", "provider_id", providerRuntime.config.ID, "provider_type", providerRuntime.config.Type, "userId", user.Id, "error", err)
		c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_failed")
		return
	}
}

type authProviderRuntime struct {
	config      config.AuthProviderConfig
	callbackURL string
	// httpClient makes every outbound request to this provider.
	httpClient *http.Client
	oidc       *oidcProvider
	goth       goth.Provider
	// atproto is set for AT Protocol providers (FDR-058).
	atproto *atprotoProvider
	// discordOAuth2 exchanges Discord codes. Goth's Discord session ignores
	// the provider client and would use http.DefaultClient without a timeout.
	discordOAuth2 *oauth2.Config
}

type resolvedProviderIdentity struct {
	issuer           string
	subject          string
	verifiedEmail    string
	avatarURL        string
	loginHint        string
	providerUsername string
	displayNameHint  string
	// providerDisplayName is the provider's display name for
	// manage_display_names: its profile name, else its username or handle.
	// It is never derived from an email address. See core.ProviderDisplayName.
	providerDisplayName string
	// A fallback is safe for signup, but a failed lookup must not replace an
	// existing account's name with a username or handle.
	displayNameLookupFailed bool
	// groups holds the OIDC groups claim when allowed_groups or group_roles
	// needs it.
	groups core.ProviderGroups
	// authTime is the OIDC auth_time claim: when the provider last
	// authenticated the user. It is zero when the ID token has none.
	authTime time.Time
}

func newAuthProviderRuntime(providerConfig config.AuthProviderConfig, callbackURL string) (*authProviderRuntime, error) {
	httpClient := newProviderHTTPClient()
	runtime := &authProviderRuntime{config: providerConfig, callbackURL: callbackURL, httpClient: httpClient}
	scopes := providerScopes(providerConfig)
	switch providerConfig.Type {
	case config.AuthProviderTypeOpenIDConnect:
		runtime.oidc = &oidcProvider{httpClient: httpClient}
	case config.AuthProviderTypeGitHub:
		provider := github.New(providerConfig.ClientID, providerConfig.ClientSecret, callbackURL, scopes...)
		provider.HTTPClient = httpClient
		runtime.goth = provider
	case config.AuthProviderTypeGitLab:
		provider := gitlab.New(providerConfig.ClientID, providerConfig.ClientSecret, callbackURL, scopes...)
		provider.HTTPClient = httpClient
		runtime.goth = provider
	case config.AuthProviderTypeGoogle:
		provider := google.New(providerConfig.ClientID, providerConfig.ClientSecret, callbackURL, scopes...)
		provider.HTTPClient = httpClient
		runtime.goth = provider
	case config.AuthProviderTypeDiscord:
		provider := discord.New(providerConfig.ClientID, providerConfig.ClientSecret, callbackURL, scopes...)
		provider.HTTPClient = httpClient
		runtime.goth = provider
		runtime.discordOAuth2 = &oauth2.Config{
			ClientID:     providerConfig.ClientID,
			ClientSecret: providerConfig.ClientSecret,
			RedirectURL:  callbackURL,
			Endpoint:     endpoints.Discord,
		}
	case config.AuthProviderTypeATProto:
		provider, err := newATProtoProvider(callbackURL)
		if err != nil {
			return nil, err
		}
		runtime.atproto = provider
	default:
		return nil, fmt.Errorf("unsupported auth provider type %q", providerConfig.Type)
	}
	if runtime.goth != nil {
		runtime.goth.SetName(providerConfig.ID)
	}
	return runtime, nil
}

func providerScopes(providerConfig config.AuthProviderConfig) []string {
	if len(providerConfig.Scopes) > 0 {
		scopes := append([]string(nil), providerConfig.Scopes...)
		if providerConfig.Type == config.AuthProviderTypeOpenIDConnect && !slices.Contains(scopes, oidc.ScopeOpenID) {
			scopes = append([]string{oidc.ScopeOpenID}, scopes...)
		}
		return scopes
	}
	if providerConfig.Type == config.AuthProviderTypeOpenIDConnect {
		scopes := []string{oidc.ScopeOpenID, "profile"}
		if providerConfig.RequestEmailOrDefault() {
			scopes = append(scopes, "email")
		}
		return scopes
	}
	if !providerConfig.RequestEmailOrDefault() {
		if providerConfig.Type == config.AuthProviderTypeGoogle {
			return []string{"openid", "profile"}
		}
		return nil
	}
	switch providerConfig.Type {
	case config.AuthProviderTypeGitHub:
		return []string{"read:user", "user:email"}
	case config.AuthProviderTypeGoogle:
		return []string{"openid", "profile", "email"}
	case config.AuthProviderTypeDiscord:
		return []string{discord.ScopeIdentify, discord.ScopeEmail}
	case config.AuthProviderTypeGitLab:
		return []string{"read_user"}
	default:
		return nil
	}
}

func (s *HTTPServer) providerCallbackURL(providerID string) string {
	return configuredWebserverOrigin(s.config.Webserver.URL) + "/auth/providers/" + url.PathEscape(providerID) + "/callback"
}

func (s *HTTPServer) legacyOIDCCallbackURL() string {
	return configuredWebserverOrigin(s.config.Webserver.URL) + "/auth/oidc/callback"
}

func providerSessionKey(providerID, name string) string {
	return "provider_" + providerID + "_" + name
}

// deleteProviderExchangeState removes the single-use values that bind one
// provider authorization to its callback. The caller saves the session.
func deleteProviderExchangeState(session sessions.Session, providerID string) {
	session.Delete(providerSessionKey(providerID, "code_verifier"))
	session.Delete(providerSessionKey(providerID, "nonce"))
	session.Delete(providerSessionKey(providerID, "session"))
	session.Delete(providerSessionKey(providerID, "atproto_request"))
	session.Delete(providerSessionKey(providerID, "atproto_server_client_state"))
}

func (r *authProviderRuntime) ensureOIDC(c *gin.Context) bool {
	if r.oidc == nil {
		return true
	}
	if _, err := r.oidc.init(r.config.IssuerURL, r.config.ClientID, r.config.ClientSecret, r.callbackURL, providerScopes(r.config), r.config.TokenEndpointAuthMethod); err != nil {
		log.Error("OIDC provider not available", "provider_id", r.config.ID)
		c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_failed")
		return false
	}
	return true
}

func (r *authProviderRuntime) resolveIdentity(c *gin.Context, session sessions.Session) (resolvedProviderIdentity, error) {
	if r.config.Type == config.AuthProviderTypeOpenIDConnect {
		return r.resolveOIDCIdentity(c, session)
	}
	if r.atproto != nil {
		return r.resolveATProtoIdentity(c, session)
	}
	return r.resolveGothIdentity(c, session)
}

func (r *authProviderRuntime) resolveOIDCIdentity(c *gin.Context, session sessions.Session) (resolvedProviderIdentity, error) {
	// The callback calls ensureOIDC first, so discovery has succeeded.
	discovery := r.oidc.discovery.Load()
	ctx := oidc.ClientContext(c.Request.Context(), r.httpClient)
	codeVerifier, _ := session.Get(providerSessionKey(r.config.ID, "code_verifier")).(string)
	if codeVerifier == "" {
		return resolvedProviderIdentity{}, fmt.Errorf("missing code verifier")
	}
	// A sign-in started before the nonce was introduced fails once; the user
	// starts again.
	nonce, _ := session.Get(providerSessionKey(r.config.ID, "nonce")).(string)
	if nonce == "" {
		return resolvedProviderIdentity{}, fmt.Errorf("missing nonce")
	}

	// Exchange authorization code for tokens
	token, err := discovery.oauth2Config.Exchange(ctx, c.Query("code"),
		oauth2.SetAuthURLParam("code_verifier", codeVerifier),
	)
	if err != nil {
		status, code := 0, "unknown"
		if responseError, ok := errors.AsType[*oauth2.RetrieveError](err); ok {
			if responseError.Response != nil {
				status = responseError.Response.StatusCode
			}
			code = safeOAuthError(responseError.ErrorCode)
		}
		log.Warn("OIDC token exchange failed", "provider_id", r.config.ID, "auth_method", discovery.authMethod, "http_status", status, "oauth_error", code)
		return resolvedProviderIdentity{}, errors.New("token exchange failed")
	}

	// Extract and verify the ID token
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok {
		return resolvedProviderIdentity{}, fmt.Errorf("token response missing id_token")
	}

	idToken, err := discovery.verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return resolvedProviderIdentity{}, fmt.Errorf("id token verification failed: %w", err)
	}
	// go-oidc does not check the nonce. It binds the ID token to this browser's
	// authorization request, so an ID token issued for another request fails.
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(nonce)) != 1 {
		return resolvedProviderIdentity{}, errors.New("id token nonce mismatch")
	}

	// Extract claims from the ID token first
	type profileClaims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		PreferredUser string `json:"preferred_username"`
		Picture       string `json:"picture"`
	}
	var claims profileClaims
	if err := idToken.Claims(&claims); err != nil {
		return resolvedProviderIdentity{}, fmt.Errorf("parse id token claims: %w", err)
	}

	log.Info("OIDC token verified", "provider_id", r.config.ID, "issuer", idToken.Issuer)
	authTime := idTokenAuthTime(idToken.Claims)

	// Chatto reads groups only for allowed_groups or group_roles. A groups
	// claim in the ID token wins over UserInfo, like the profile claims.
	needGroups := len(r.config.AllowedGroups) > 0 || len(r.config.GroupRoleMappings()) > 0
	var groups core.ProviderGroups
	if needGroups {
		groups.Groups, groups.Known = groupsFromClaims(idToken.Claims, r.config.GroupsClaimOrDefault())
	}

	// UserInfo can supply names even when the ID token already has email.
	usernameClaim := r.config.UsernameClaim
	if usernameClaim == "" {
		usernameClaim = "preferred_username"
	}
	providerUsername := ""
	if r.config.ManageUsernames {
		providerUsername = providerUsernameClaim(idToken.Claims, usernameClaim)
	}
	needUserInfo := claims.PreferredUser == "" || claims.Name == "" || (claims.Email == "" && slices.Contains(discovery.oauth2Config.Scopes, "email")) || (needGroups && !groups.Known) || (r.config.ManageUsernames && providerUsername == "")
	displayNameLookupFailed := false
	if needUserInfo && discovery.provider.UserInfoEndpoint() != "" {
		userInfo, err := discovery.provider.UserInfo(ctx, oauth2.StaticTokenSource(token))
		if err != nil {
			displayNameLookupFailed = claims.Name == ""
			log.Warn("OIDC userinfo fallback failed", "provider_id", r.config.ID)
		} else {
			if userInfo.Subject != idToken.Subject {
				return resolvedProviderIdentity{}, errors.New("userinfo subject mismatch")
			}
			if r.config.ManageUsernames && providerUsername == "" {
				providerUsername = providerUsernameClaim(userInfo.Claims, usernameClaim)
			}
			if needGroups && !groups.Known {
				groups.Groups, groups.Known = groupsFromClaims(userInfo.Claims, r.config.GroupsClaimOrDefault())
			}
			var supplemental profileClaims
			if err := userInfo.Claims(&supplemental); err != nil {
				displayNameLookupFailed = claims.Name == ""
				log.Warn("OIDC userinfo claims ignored", "provider_id", r.config.ID)
			} else {
				if claims.PreferredUser == "" {
					claims.PreferredUser = supplemental.PreferredUser
				}
				if claims.Name == "" {
					claims.Name = supplemental.Name
				}
				if claims.Picture == "" {
					claims.Picture = supplemental.Picture
				}
				// Never attach verification from one response to another email.
				if claims.Email == "" {
					claims.Email, claims.EmailVerified = supplemental.Email, supplemental.EmailVerified
				}
			}
		}
	}

	verifiedEmail := ""
	if claims.Email != "" && claims.EmailVerified {
		verifiedEmail = strings.ToLower(strings.TrimSpace(claims.Email))
	}
	return resolvedProviderIdentity{
		issuer:           idToken.Issuer,
		subject:          idToken.Subject,
		verifiedEmail:    verifiedEmail,
		avatarURL:        claims.Picture,
		loginHint:        loginHintFromParts(claims.PreferredUser, verifiedEmail, claims.Name),
		providerUsername: providerUsername,
		displayNameHint:  displayNameHintFromParts(claims.Name, claims.PreferredUser, verifiedEmail),
		// The OIDC standard claims: name, then preferred_username.
		providerDisplayName:     core.ProviderDisplayName(claims.Name, claims.PreferredUser),
		displayNameLookupFailed: displayNameLookupFailed,
		groups:                  groups,
		authTime:                authTime,
	}, nil
}

// idTokenAuthTime reads the auth_time claim in Unix seconds. A missing or
// malformed claim gives the zero time, which never counts as a new sign-in.
func idTokenAuthTime(decode func(any) error) time.Time {
	var claim struct {
		AuthTime json.Number `json:"auth_time"`
	}
	if err := decode(&claim); err != nil || claim.AuthTime == "" {
		return time.Time{}
	}
	seconds, err := claim.AuthTime.Float64()
	if err != nil || seconds <= 0 {
		return time.Time{}
	}
	return time.Unix(int64(seconds), 0)
}

// startFreshAuthReverification checks a re-verification start and returns
// the user of the browser's cookie session. Only a page of this server may
// start it, so a holder of a copied session cannot send the user a start
// link and gain freshness from the user's sign-in. Only an OIDC provider
// linked to that user can re-verify, because only OIDC can force a new
// provider sign-in and prove it. A rejected start returns to its redirect
// path with an error, or to the login page.
func (s *HTTPServer) startFreshAuthReverification(c *gin.Context, providerConfig config.AuthProviderConfig) (string, bool) {
	ctx := c.Request.Context()
	reject := func(reason string, err error) (string, bool) {
		log.Warn("Fresh-auth re-verification start rejected", "provider_id", providerConfig.ID, "reason", reason, "error", err)
		destination := "/login?error=provider_failed"
		if redirect := c.Query("redirect"); isValidInternalRedirect(redirect) {
			destination = withQueryParam(redirect, "error", "reverification_failed")
		}
		c.Redirect(http.StatusTemporaryRedirect, destination)
		return "", false
	}
	if c.GetHeader("Sec-Fetch-Site") != "same-origin" {
		return reject("cross_origin", nil)
	}
	cookieHandle, ok := s.browserSessionID(c)
	if !ok {
		return reject("no_session", nil)
	}
	userID, err := s.core.CookieSessionUser(ctx, cookieHandle)
	if err != nil {
		return reject("invalid_session", err)
	}
	identities, err := s.core.ExternalIdentitiesForUser(ctx, userID)
	if err != nil {
		return reject("identities_unavailable", err)
	}
	if !core.ProviderCanReverify(providerConfig, identities) {
		return reject("provider_unavailable", nil)
	}
	return userID, true
}

// deleteReverificationState removes the re-verification binding from the
// provider-flow session. The caller saves the session.
func deleteReverificationState(session sessions.Session, providerID string) {
	session.Delete(providerSessionKey(providerID, "reverify_state"))
	session.Delete(providerSessionKey(providerID, "reverify_user_id"))
	session.Delete(providerSessionKey(providerID, "reverify_started_at"))
}

// completeFreshAuthReverification marks the browser's cookie session fresh
// when the verified identity and that session belong to the user who started
// the re-verification. It never creates a session. The browser returns to the
// saved path with reverified=1, or with an error code.
func (s *HTTPServer) completeFreshAuthReverification(c *gin.Context, session sessions.Session, providerConfig config.AuthProviderConfig, identity resolvedProviderIdentity, userID, startedAt string) {
	ctx := c.Request.Context()
	returnPath := providerReturnPath(session, "/")
	startedUnix, parseErr := strconv.ParseInt(startedAt, 10, 64)
	err := core.ErrFreshAuthReverificationMismatch
	if parseErr == nil {
		cookieHandle, _ := s.browserSessionID(c)
		err = s.core.CompleteFreshAuthReverification(ctx, userID, time.Unix(startedUnix, 0), identity.issuer, identity.subject, identity.authTime, cookieHandle)
	}
	if err != nil {
		errorCode := "reverification_failed"
		if errors.Is(err, core.ErrFreshAuthReverificationMismatch) {
			errorCode = "reverification_mismatch"
		}
		log.Warn("Fresh-auth re-verification failed", "provider_id", providerConfig.ID, "mismatch", errorCode == "reverification_mismatch", "stale", errors.Is(err, core.ErrFreshAuthReverificationStale), "error", err)
		c.Redirect(http.StatusTemporaryRedirect, withQueryParam(returnPath, "error", errorCode))
		return
	}
	log.Info("Fresh-auth re-verification succeeded", "provider_id", providerConfig.ID, "userId", userID)
	c.Redirect(http.StatusTemporaryRedirect, withQueryParam(returnPath, "reverified", "1"))
}

// providerUsernameClaim reads only a string from the configured verified claim.
func providerUsernameClaim(read func(any) error, name string) string {
	var claims map[string]json.RawMessage
	if err := read(&claims); err != nil {
		return ""
	}
	var username string
	if err := json.Unmarshal(claims[name], &username); err != nil {
		return ""
	}
	return username
}

// mappedGroups returns the groups that group_roles names. Pending account
// creation stores only these, so it keeps no other group data of the user.
func mappedGroups(mappings []config.GroupRole, groups []string) []string {
	var mapped []string
	for _, group := range groups {
		if slices.ContainsFunc(mappings, func(mapping config.GroupRole) bool { return mapping.Group == group }) && !slices.Contains(mapped, group) {
			mapped = append(mapped, group)
		}
	}
	return mapped
}

// groupsFromClaims reads a groups claim that holds a string or a list of
// strings. It ignores list items that are not strings. Another shape, or a
// missing claim, returns false.
func groupsFromClaims(decode func(any) error, name string) ([]string, bool) {
	var claims map[string]any
	if err := decode(&claims); err != nil {
		return nil, false
	}
	switch value := claims[name].(type) {
	case string:
		return []string{value}, true
	case []any:
		groups := make([]string, 0, len(value))
		for _, item := range value {
			if group, ok := item.(string); ok {
				groups = append(groups, group)
			}
		}
		return groups, true
	default:
		return nil, false
	}
}

func (r *authProviderRuntime) resolveGothIdentity(c *gin.Context, session sessions.Session) (resolvedProviderIdentity, error) {
	storedSession, _ := session.Get(providerSessionKey(r.config.ID, "session")).(string)
	if storedSession == "" {
		return resolvedProviderIdentity{}, fmt.Errorf("missing provider session")
	}
	gothSession, err := r.goth.UnmarshalSession(storedSession)
	if err != nil {
		return resolvedProviderIdentity{}, fmt.Errorf("unmarshal provider session: %w", err)
	}
	if err := r.authorizeGothSession(c.Request.Context(), gothSession, c.Request.URL.Query()); err != nil {
		return resolvedProviderIdentity{}, fmt.Errorf("authorize provider session: %w", err)
	}
	gothUser, err := r.goth.FetchUser(gothSession)
	if err != nil {
		return resolvedProviderIdentity{}, fmt.Errorf("fetch provider user: %w", err)
	}
	if gothUser.UserID == "" {
		return resolvedProviderIdentity{}, fmt.Errorf("provider returned empty user id")
	}
	verifiedEmail := r.verifiedEmailFromGothUser(c.Request.Context(), gothUser)
	return resolvedProviderIdentity{
		issuer:              r.config.ID,
		subject:             gothUser.UserID,
		verifiedEmail:       verifiedEmail,
		avatarURL:           gothUser.AvatarURL,
		loginHint:           loginHintFromParts(gothUser.NickName, gothUser.Email, gothUser.Name),
		providerUsername:    r.managedUsernameFromGothUser(gothUser, verifiedEmail),
		displayNameHint:     displayNameHintFromParts(gothUser.Name, gothUser.NickName, gothUser.Email),
		providerDisplayName: r.providerDisplayNameFromGothUser(gothUser),
	}, nil
}

// providerDisplayNameFromGothUser selects the provider's profile name and
// falls back to its account name. It never uses the email address.
func (r *authProviderRuntime) providerDisplayNameFromGothUser(user goth.User) string {
	switch r.config.Type {
	case config.AuthProviderTypeDiscord:
		// Goth maps Discord's username to Name. The global display name is
		// only in the raw response and is null when the user did not set one.
		globalName, _ := user.RawData["global_name"].(string)
		return core.ProviderDisplayName(globalName, user.Name)
	case config.AuthProviderTypeGoogle:
		// Google has no username, and Goth's NickName repeats Name.
		return core.ProviderDisplayName(user.Name)
	default:
		// GitHub and GitLab: profile name, then login.
		return core.ProviderDisplayName(user.Name, user.NickName)
	}
}

// managedUsernameFromGothUser selects the provider's account identifier, never
// its display name. The verified email is supplied by the provider-specific check.
func (r *authProviderRuntime) managedUsernameFromGothUser(user goth.User, verifiedEmail string) string {
	if !r.config.ManageUsernames {
		return ""
	}
	switch r.config.Type {
	case config.AuthProviderTypeGitHub, config.AuthProviderTypeGitLab:
		return user.NickName
	case config.AuthProviderTypeDiscord:
		// Goth maps Discord's username to Name, not NickName. Discord's
		// global display name must not be used for the account identifier.
		return user.Name
	case config.AuthProviderTypeGoogle:
		// Google has no username. Its explicit source is the verified email's
		// local part; Goth's NickName contains the display name instead.
		local, domain, ok := strings.Cut(verifiedEmail, "@")
		if ok && local != "" && domain != "" && !strings.Contains(domain, "@") {
			return local
		}
	}
	return ""
}

// authorizeGothSession exchanges the provider code with the bounded client.
func (r *authProviderRuntime) authorizeGothSession(ctx context.Context, session goth.Session, params url.Values) error {
	discordSession, ok := session.(*discord.Session)
	if !ok {
		_, err := session.Authorize(r.goth, params)
		return err
	}
	token, err := r.discordOAuth2.Exchange(context.WithValue(ctx, oauth2.HTTPClient, r.httpClient), params.Get("code"))
	if err != nil {
		return err
	}
	if !token.Valid() {
		return errors.New("invalid token received from provider")
	}
	discordSession.AccessToken, discordSession.RefreshToken, discordSession.ExpiresAt = token.AccessToken, token.RefreshToken, token.Expiry
	return nil
}

func (r *authProviderRuntime) verifiedEmailFromGothUser(ctx context.Context, gothUser goth.User) string {
	switch r.config.Type {
	case config.AuthProviderTypeDiscord:
		if rawBool(gothUser.RawData, "verified") {
			return normalizeProviderEmail(gothUser.Email)
		}
	case config.AuthProviderTypeGoogle:
		if rawBool(gothUser.RawData, "verified_email") || rawBool(gothUser.RawData, "email_verified") {
			return normalizeProviderEmail(gothUser.Email)
		}
	case config.AuthProviderTypeGitHub:
		email, err := fetchGitHubVerifiedPrimaryEmail(ctx, r.httpClient, gothUser.AccessToken)
		if err == nil {
			return email
		}
	}
	return ""
}

func rawBool(raw map[string]any, key string) bool {
	if raw == nil {
		return false
	}
	value, ok := raw[key]
	if !ok {
		return false
	}
	switch v := value.(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true")
	default:
		return false
	}
}

func normalizeProviderEmail(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return ""
	}
	return email
}

func fetchGitHubVerifiedPrimaryEmail(ctx context.Context, client *http.Client, accessToken string) (string, error) {
	if strings.TrimSpace(accessToken) == "" {
		return "", fmt.Errorf("missing github access token")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, github.EmailURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("github email endpoint returned %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := json.Unmarshal(body, &emails); err != nil {
		return "", err
	}
	for _, email := range emails {
		if email.Primary && email.Verified {
			normalized := normalizeProviderEmail(email.Email)
			if normalized != "" {
				return normalized, nil
			}
		}
	}
	return "", fmt.Errorf("github account has no verified primary email")
}

func (s *HTTPServer) redirectPendingExternalIdentity(c *gin.Context, session sessions.Session, providerConfig config.AuthProviderConfig, identity resolvedProviderIdentity, invitationID string) {
	ctx := c.Request.Context()
	returnPath := providerReturnPath(session, "/")
	if !providerConfig.AutoProvisionOrDefault() {
		c.Redirect(http.StatusTemporaryRedirect, "/login?error=external_identity_unlinked")
		return
	}

	flow := core.PendingExternalIdentityFlow{
		ProviderID:          providerConfig.ID,
		ProviderType:        providerConfig.Type,
		ProviderLabel:       providerConfig.LabelOrDefault(),
		Issuer:              identity.issuer,
		Subject:             identity.subject,
		VerifiedEmail:       identity.verifiedEmail,
		AvatarURL:           identity.avatarURL,
		LoginHint:           identity.loginHint,
		ProviderUsername:    identity.providerUsername,
		DisplayNameHint:     identity.displayNameHint,
		ProviderDisplayName: identity.providerDisplayName,
		Groups:              mappedGroups(providerConfig.GroupRoleMappings(), identity.groups.Groups),
		GroupsKnown:         identity.groups.Known,
		RedirectPath:        returnPath,
		InvitationID:        invitationID,
	}
	token, err := s.core.CreatePendingExternalIdentityCreateFlow(ctx, flow)
	if err != nil {
		log.Error("Failed to create pending external identity flow", "provider_id", providerConfig.ID, "provider_type", providerConfig.Type, "error", err)
		c.Redirect(http.StatusTemporaryRedirect, "/login?error=provider_failed")
		return
	}
	if s.core.InvitationRequired() && invitationID == "" {
		c.Redirect(http.StatusTemporaryRedirect, "/register?external_identity="+url.QueryEscape(token))
		return
	}
	c.Redirect(http.StatusTemporaryRedirect, "/sso/confirm?token="+url.QueryEscape(token))
}

// withQueryParam returns path with one query parameter set.
func withQueryParam(path, name, value string) string {
	u, err := url.Parse(path)
	if err != nil {
		return path
	}
	q := u.Query()
	q.Set(name, value)
	u.RawQuery = q.Encode()
	return u.String()
}

func providerReturnPath(session sessions.Session, fallback string) string {
	if redirect := session.Get("oauth_redirect"); redirect != nil {
		if r, ok := redirect.(string); ok && r != "" && isValidInternalRedirect(r) {
			session.Delete("oauth_redirect")
			_ = session.Save()
			return r
		}
	}
	return fallback
}

// providerErrorPath returns the destination for a failed provider attempt.
// A failed link or re-verification returns to its saved path, which shows the
// error. A failed sign-in shows the error on the login page and keeps the
// saved return path.
func providerErrorPath(session sessions.Session, intent, errorCode string) string {
	if intent == "link" || intent == "reverify" {
		return providerReturnPathWithError(session, "/login", errorCode)
	}
	path := withQueryParam("/login", "error", errorCode)
	if returnPath := providerReturnPath(session, "/"); returnPath != "/" {
		path = withQueryParam(path, "redirect", returnPath)
	}
	return path
}

func providerReturnPathWithError(session sessions.Session, fallback, errorCode string) string {
	returnPath := providerReturnPath(session, fallback)
	u, err := url.Parse(returnPath)
	if err != nil {
		return fallback
	}
	q := u.Query()
	q.Set("error", errorCode)
	u.RawQuery = q.Encode()
	return u.String()
}

func loginHintFromParts(parts ...string) string {
	for _, part := range parts {
		hint := loginHint(part)
		if hint != "" {
			return hint
		}
	}
	return ""
}

func loginHint(value string) string {
	value = strings.TrimSpace(value)
	if emailName, _, ok := strings.Cut(value, "@"); ok {
		value = emailName
	}
	value = strings.ToLower(value)
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', strings.ContainsRune(core.LoginSeparators, r):
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	hint := core.NormalizeProviderUsername(b.String())
	hint = strings.TrimRight(hint[:min(len(hint), core.MaxLoginLength)], core.LoginSeparators)
	if len(hint) < 2 {
		return ""
	}
	return hint
}

func displayNameHintFromParts(parts ...string) string {
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if emailName, _, ok := strings.Cut(part, "@"); ok {
			part = emailName
		}
		if part != "" {
			return part
		}
	}
	return ""
}

func (s *HTTPServer) completeProviderLogin(c *gin.Context, session sessions.Session, userID string, authGeneration uint64, providerConfig config.AuthProviderConfig) error {
	ctx := c.Request.Context()
	source := providerConfig.Type + "_login"
	if err := s.createCookieSessionForGeneration(c, userID, source, authGeneration); err != nil {
		return fmt.Errorf("save cookie session: %w", err)
	}
	if err := s.ensureCSRFToken(c); err != nil {
		session = sessions.Default(c)
		cookieCredentialID, _ := s.browserSessionID(c)
		_ = s.core.RevokeCookieSession(ctx, cookieCredentialID)
		s.clearBrowserSessionCookie(c)
		clearCSRFCookie(c)
		return fmt.Errorf("create csrf token: %w", err)
	}
	s.core.RepairConfiguredOwnerAtSignIn(ctx, userID)
	if err := s.core.RecordLoginSucceeded(ctx, userID, providerConfig.Type+":"+providerConfig.ID); err != nil {
		session = sessions.Default(c)
		cookieCredentialID, _ := s.browserSessionID(c)
		_ = s.core.RevokeCookieSession(ctx, cookieCredentialID)
		s.clearBrowserSessionCookie(c)
		clearCSRFCookie(c)
		return fmt.Errorf("append login audit event: %w", err)
	}

	if hasPendingOAuthAuthorize(session) {
		// A provider-hinted authorize flow stores this return path for the
		// unlinked-account confirmation path. A matched account continues the
		// pending authorize request directly, so do not leave a stale redirect
		// in the browser session.
		session.Delete("oauth_redirect")
		_ = session.Save()
		s.continueOAuthAuthorize(c, userID, authGeneration)
		return nil
	}

	redirectURL := "/"
	if redirect := session.Get("oauth_redirect"); redirect != nil {
		if r, ok := redirect.(string); ok && r != "" && isValidInternalRedirect(r) {
			redirectURL = r
		}
		session.Delete("oauth_redirect")
		_ = session.Save()
	}

	c.Redirect(http.StatusTemporaryRedirect, redirectURL)
	return nil
}

// randomString generates a URL-safe random string of n bytes.
func randomString(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// s256Challenge computes the S256 PKCE code challenge from a code verifier.
func s256Challenge(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}
