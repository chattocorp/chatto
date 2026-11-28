package core

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/chattocorp/chatto/cli/internal/config"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	"github.com/nats-io/nats.go/jetstream"
)

const (
	renewableSessionKeyPrefix = "renewable_session."
	refreshTokenPrefix        = "cht_RT_"
	// resourceRefreshTokenPrefix marks refresh credentials that are bound to
	// an OAuth resource. They also use a different MAC purpose, so a general
	// bearer parser rejects them.
	resourceRefreshTokenPrefix = "cht_RRT_"
	accessTokenPrefix          = "cht_AT"
	refreshRecoveryClockSkew   = time.Minute
	// generationUseGrace is the time after an access token's issue during
	// which its use does not mark the generation as used. Browsers write
	// device storage to disk in batches, a few seconds after a script stores
	// a value. A client that uses a new pair at once and is then ended by the
	// operating system can restart with the previous pair. Inside this grace
	// the server still treats that previous pair as a lost response.
	generationUseGrace = 30 * time.Second
)

var refreshRequestIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

var (
	// ErrRefreshTokenNotFound is returned for malformed, expired, revoked, or
	// otherwise unusable refresh credentials.
	ErrRefreshTokenNotFound = errors.New("refresh token not found")
	// ErrRefreshTokenReused is returned after a stale refresh credential is
	// presented under a different rotation request and the session is revoked.
	ErrRefreshTokenReused = errors.New("refresh token reuse detected")
	// ErrRefreshRequestIDInvalid is returned when rotation has no bounded opaque
	// idempotency key.
	ErrRefreshRequestIDInvalid = errors.New("refresh request ID is invalid")
	// ErrRefreshTokenClientMismatch prevents a public client from redeeming a
	// refresh credential issued to another client.
	ErrRefreshTokenClientMismatch = errors.New("refresh token client mismatch")
)

// BearerSessionCredentials is the show-once credential pair returned to a
// human client. Raw values are never persisted.
type BearerSessionCredentials struct {
	AccessToken          string
	RefreshToken         string
	AccessTokenExpiresAt time.Time
	// SessionExpiresAt is the end of the current renewable-session window.
	SessionExpiresAt time.Time
	// Scopes is a detached copy of the exact OAuth grant for these credentials.
	// First-party sessions have no OAuth scopes.
	Scopes []string
}

// RenewableSession is the latest-value authority stored in RUNTIME_STATE for
// one human bearer login. CurrentGeneration and the KV revision jointly fence
// refresh-token rotation across replicas.
type RenewableSession struct {
	UserID            string                      `json:"user_id"`
	ClientID          string                      `json:"client_id,omitempty"`
	Resource          string                      `json:"resource,omitempty"`
	Scopes            []string                    `json:"scopes,omitempty"`
	Kind              AuthTokenKind               `json:"kind"`
	Source            string                      `json:"source,omitempty"`
	Request           *evtv1.AuditRequestMetadata `json:"request,omitempty"`
	CreatedAt         time.Time                   `json:"created_at"`
	ExpiresAt         time.Time                   `json:"expires_at"`
	AuthGeneration    uint64                      `json:"auth_generation"`
	CurrentGeneration uint64                      `json:"current_generation"`
	// LastRefreshRequestVerifier is a purpose-separated HMAC of the show-once
	// recovery nonce. The raw nonce must not enter runtime state or backups.
	LastRefreshRequestVerifier string    `json:"last_refresh_request_verifier,omitempty"`
	LastRotatedAt              time.Time `json:"last_rotated_at,omitzero"`
	// UsedGeneration is the highest generation that a client has shown it
	// holds: its access token passed validation, or its refresh token rotated
	// successfully. No client used a generation newer than a stale refresh
	// generation at or above this value, so that client lost the rotation
	// responses, and refresh rotates again instead of revoking. Nil means that the record predates
	// this tracking, or that a replica without it rewrote the record; refresh
	// then treats every stale generation outside exact recovery as reuse.
	UsedGeneration  *uint64   `json:"used_generation,omitempty"`
	FreshAuthAt     time.Time `json:"fresh_auth_at,omitzero"`
	FreshAuthMethod string    `json:"fresh_auth_method,omitempty"`
	FreshAuthSource string    `json:"fresh_auth_source,omitempty"`
	// A separate storage field keeps older replicas from treating a partial
	// selection as permission to activate every role.
	PrivilegedModeExpiresAt time.Time `json:"selected_roles_expire_at,omitzero"`
	PrivilegedRoles         []string  `json:"privileged_roles,omitempty"`
}

func (c *ChattoCore) bearerAccessTokenTTL() time.Duration {
	if c.config.AuthAccessTokenTTL > 0 {
		return c.config.AuthAccessTokenTTL
	}
	return 15 * time.Minute
}

func (c *ChattoCore) renewableSessionTTL() time.Duration {
	return c.authTokenTTL()
}

// renewableSessionTTLForClient returns the initial session window for an OAuth
// client. Loopback-client sessions use a shorter fixed lifetime.
func (c *ChattoCore) renewableSessionTTLForClient(clientID string) time.Duration {
	ttl := c.renewableSessionTTL()
	if clientID == config.ChattoLoopbackClientID && (ttl <= 0 || ttl > config.ChattoLoopbackSessionLifetime) {
		return config.ChattoLoopbackSessionLifetime
	}
	return ttl
}

// clampLoopbackSessionWindow limits a loopback-client session to its fixed
// lifetime from creation. Validation applies it to every stored session, so a
// longer window written by a replica without this rule cannot outlive the cap.
func clampLoopbackSessionWindow(session RenewableSession) RenewableSession {
	if session.ClientID != config.ChattoLoopbackClientID {
		return session
	}
	if deadline := session.CreatedAt.Add(config.ChattoLoopbackSessionLifetime); deadline.Before(session.ExpiresAt) {
		session.ExpiresAt = deadline
	}
	return session
}

func (c *ChattoCore) renewableSessionWindowNeedsRenewal(session RenewableSession, now time.Time) bool {
	if session.ClientID == config.ChattoLoopbackClientID {
		return false
	}
	ttl := c.renewableSessionTTL()
	remaining := session.ExpiresAt.Sub(now)
	return ttl > 0 && remaining > 0 && remaining <= ttl/4
}

func (c *ChattoCore) renewableSessionKey(sessionID string) string {
	return c.runtimeTokenKey(renewableSessionKeyPrefix, sessionID)
}

func (c *ChattoCore) credentialMAC(purpose, sessionID string, generation uint64) []byte {
	mac := hmac.New(sha256.New, []byte(c.config.SecretKey))
	_, _ = mac.Write([]byte(purpose))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(sessionID))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(strconv.FormatUint(generation, 10)))
	return mac.Sum(nil)
}

func (c *ChattoCore) accessTokenForGeneration(sessionID string, generation uint64) string {
	return accessTokenPrefix + base64.RawURLEncoding.EncodeToString(c.credentialMAC("bearer-access-v1", sessionID, generation))
}

func (c *ChattoCore) refreshTokenForGeneration(sessionID string, generation uint64, resourceBound bool) string {
	prefix := refreshTokenPrefix
	purpose := "bearer-refresh-v1"
	if resourceBound {
		prefix = resourceRefreshTokenPrefix
		purpose = "resource-bearer-refresh-v1"
	}
	signature := base64.RawURLEncoding.EncodeToString(c.credentialMAC(purpose, sessionID, generation))
	return prefix + sessionID + "." + strconv.FormatUint(generation, 10) + "." + signature
}

func (c *ChattoCore) parseRefreshToken(token string) (string, uint64, bool) {
	sessionID, generation, _, ok := c.parseRefreshTokenDetails(token)
	return sessionID, generation, ok
}

func (c *ChattoCore) parseRefreshTokenDetails(token string) (string, uint64, bool, bool) {
	raw, ok := strings.CutPrefix(token, refreshTokenPrefix)
	resourceBound := false
	purpose := "bearer-refresh-v1"
	if !ok {
		raw, ok = strings.CutPrefix(token, resourceRefreshTokenPrefix)
		resourceBound = ok
		purpose = "resource-bearer-refresh-v1"
	}
	if !ok {
		return "", 0, false, false
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", 0, false, false
	}
	generation, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil {
		return "", 0, false, false
	}
	expected := c.credentialMAC(purpose, parts[0], generation)
	presented, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || subtle.ConstantTimeCompare(presented, expected) != 1 {
		return "", 0, false, false
	}
	return parts[0], generation, resourceBound, true
}

func renewableSessionIsResourceBound(session RenewableSession) bool {
	return session.Resource != "" || len(session.Scopes) > 0
}

func validRefreshRequestID(requestID string) bool {
	return refreshRequestIDPattern.MatchString(requestID)
}

func (c *ChattoCore) refreshRequestVerifier(requestID string) string {
	mac := hmac.New(sha256.New, []byte(c.config.SecretKey))
	_, _ = mac.Write([]byte("refresh-request-recovery-v1"))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(requestID))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func refreshRequestVerifierMatches(stored, presented string) bool {
	return stored != "" && subtle.ConstantTimeCompare([]byte(stored), []byte(presented)) == 1
}

// CreateBearerSessionWithSource creates a renewable first-party bearer session.
func (c *ChattoCore) CreateBearerSessionWithSource(ctx context.Context, userID, source string) (BearerSessionCredentials, error) {
	authGeneration, err := c.CurrentAuthGeneration(ctx, userID)
	if err != nil {
		return BearerSessionCredentials{}, err
	}
	return c.CreateBearerSessionWithSourceGeneration(ctx, userID, source, authGeneration)
}

// CreateBearerSessionWithSourceGeneration creates a renewable first-party
// bearer session for credentials proven against authGeneration.
func (c *ChattoCore) CreateBearerSessionWithSourceGeneration(ctx context.Context, userID, source string, authGeneration uint64) (BearerSessionCredentials, error) {
	return c.createBearerSession(ctx, userID, "", source, authGeneration)
}

// CreateOAuthBearerSessionForClient creates a renewable delegated bearer
// session bound to the public OAuth client that completed authorization.
func (c *ChattoCore) CreateOAuthBearerSessionForClient(ctx context.Context, userID, clientID string, authGeneration uint64) (BearerSessionCredentials, error) {
	return c.CreateOAuthBearerSessionForClientGrant(ctx, userID, clientID, "", nil, authGeneration)
}

// CreateOAuthBearerSessionForClientGrant creates a delegated bearer session
// bound to one OAuth resource and its normalized scope set.
func (c *ChattoCore) CreateOAuthBearerSessionForClientGrant(ctx context.Context, userID, clientID, resource string, scopes []string, authGeneration uint64) (BearerSessionCredentials, error) {
	if err := c.RequireOAuthClientAllowed(ctx, clientID); err != nil {
		return BearerSessionCredentials{}, err
	}
	credentials, err := c.createBearerSessionForGrant(ctx, userID, clientID, resource, scopes, "oauth_code_exchange", authGeneration)
	if err != nil {
		return BearerSessionCredentials{}, err
	}
	if err := c.RequireOAuthClientAllowed(ctx, clientID); err != nil {
		_ = c.RevokeRefreshTokenWithReason(ctx, credentials.RefreshToken, "oauth_client_blocked_during_issuance")
		return BearerSessionCredentials{}, err
	}
	return credentials, nil
}

func (c *ChattoCore) createBearerSession(ctx context.Context, userID, clientID, source string, authGeneration uint64) (BearerSessionCredentials, error) {
	return c.createBearerSessionForGrant(ctx, userID, clientID, "", nil, source, authGeneration)
}

func (c *ChattoCore) createBearerSessionForGrant(ctx context.Context, userID, clientID, resource string, scopes []string, source string, authGeneration uint64) (BearerSessionCredentials, error) {
	if userID == "" {
		return BearerSessionCredentials{}, ErrAuthTokenNotFound
	}
	if err := c.requireHumanUser(ctx, userID); err != nil {
		if errors.Is(err, ErrHumanAccountRequired) || errors.Is(err, ErrNotFound) {
			return BearerSessionCredentials{}, ErrAuthTokenNotFound
		}
		return BearerSessionCredentials{}, err
	}
	if err := c.RequireAuthenticationAllowed(ctx, userID, authGeneration); err != nil {
		if errors.Is(err, ErrAuthenticationRevoked) {
			return BearerSessionCredentials{}, ErrAuthTokenNotFound
		}
		return BearerSessionCredentials{}, err
	}

	now := time.Now()
	sessionID := newRenewableSessionID()
	session := RenewableSession{
		UserID:            userID,
		ClientID:          clientID,
		Resource:          resource,
		Scopes:            append([]string(nil), scopes...),
		Kind:              authTokenKindForSource(source),
		Source:            source,
		Request:           auditRequestMetadata(ctx),
		CreatedAt:         now,
		ExpiresAt:         now.Add(c.renewableSessionTTLForClient(clientID)),
		AuthGeneration:    authGeneration,
		CurrentGeneration: 0,
	}
	if sourceGrantsInitialFreshAuth(source) {
		session.FreshAuthAt = now
		session.FreshAuthMethod = freshAuthMethodForSource(source)
		session.FreshAuthSource = source
	}
	value, err := json.Marshal(session)
	if err != nil {
		return BearerSessionCredentials{}, fmt.Errorf("marshal renewable session: %w", err)
	}
	sessionKey := c.renewableSessionKey(sessionID)
	if _, err := c.storage.runtimeStateKV.Create(ctx, sessionKey, value, jetstream.KeyTTL(runtimeStateRetention(session.ExpiresAt.Sub(now)))); err != nil {
		return BearerSessionCredentials{}, fmt.Errorf("store renewable session: %w", err)
	}
	credentials := c.credentialsForGeneration(sessionID, session, now)
	if err := c.createAccessTokenRecord(ctx, sessionID, session, now, now); err != nil {
		_ = c.deleteRuntimeStateKey(ctx, sessionKey)
		return BearerSessionCredentials{}, err
	}
	if err := c.recordBearerTokenIssued(ctx, userID, credentials.AccessTokenExpiresAt, source); err != nil {
		_ = c.storage.runtimeStateKV.Delete(ctx, c.authTokenKey(credentials.AccessToken))
		_ = c.deleteRuntimeStateKey(ctx, sessionKey)
		return BearerSessionCredentials{}, err
	}
	return credentials, nil
}

func (c *ChattoCore) credentialsForGeneration(sessionID string, session RenewableSession, issuedAt time.Time) BearerSessionCredentials {
	return BearerSessionCredentials{
		AccessToken:          c.accessTokenForGeneration(sessionID, session.CurrentGeneration),
		RefreshToken:         c.refreshTokenForGeneration(sessionID, session.CurrentGeneration, renewableSessionIsResourceBound(session)),
		AccessTokenExpiresAt: c.bearerAccessExpiresAt(session, issuedAt),
		SessionExpiresAt:     session.ExpiresAt,
		Scopes:               append([]string(nil), session.Scopes...),
	}
}

func (c *ChattoCore) bearerAccessExpiresAt(session RenewableSession, issuedAt time.Time) time.Time {
	expiresAt := issuedAt.Add(c.bearerAccessTokenTTL())
	if session.ExpiresAt.Before(expiresAt) {
		return session.ExpiresAt
	}
	return expiresAt
}

func (c *ChattoCore) createAccessTokenRecord(ctx context.Context, sessionID string, session RenewableSession, issuedAt, storedAt time.Time) error {
	token := c.accessTokenForGeneration(sessionID, session.CurrentGeneration)
	expiresAt := c.bearerAccessExpiresAt(session, issuedAt)
	ttl := expiresAt.Sub(storedAt)
	if ttl <= 0 {
		return ErrRefreshTokenNotFound
	}
	data := AuthTokenData{
		UserID:             session.UserID,
		ClientID:           session.ClientID,
		Resource:           session.Resource,
		Scopes:             append([]string(nil), session.Scopes...),
		Kind:               session.Kind,
		Presentation:       accessTokenPresentationForSession(session),
		Source:             session.Source,
		Request:            session.Request,
		CreatedAt:          issuedAt,
		ExpiresAt:          expiresAt,
		AuthGeneration:     session.AuthGeneration,
		RenewableSessionID: sessionID,
		AccessGeneration:   session.CurrentGeneration,
	}
	value, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("marshal bearer access token: %w", err)
	}
	if _, err := c.storage.runtimeStateKV.Create(ctx, c.authTokenKey(token), value, jetstream.KeyTTL(runtimeStateRetention(ttl))); err != nil {
		if !jetstreamutil.IsSequenceConflict(err) {
			return fmt.Errorf("store bearer access token: %w", err)
		}
		entry, getErr := c.storage.runtimeStateKV.Get(ctx, c.authTokenKey(token))
		if getErr != nil || subtle.ConstantTimeCompare(entry.Value(), value) != 1 {
			return fmt.Errorf("store bearer access token: deterministic token collision")
		}
	}
	return nil
}

func accessTokenPresentationForSession(session RenewableSession) AuthTokenPresentation {
	if renewableSessionIsResourceBound(session) {
		return AuthTokenPresentationResourceBearer
	}
	return AuthTokenPresentationBearer
}

// loadRenewableSession reads the session authority through the stream leader.
// Rotation, revocation, and every read-modify-write of the record need the
// latest committed revision; a lagging replica would make a valid refresh
// look unknown or reused.
func (c *ChattoCore) loadRenewableSession(ctx context.Context, sessionID string) (RenewableSession, jetstream.KeyValueEntry, error) {
	return c.loadRenewableSessionWith(ctx, sessionID, authoritativeCredentialRead)
}

// loadRenewableSessionWith reads and decodes the session authority. A fast
// read can return an older revision and removes nothing; do not use its entry
// for an update.
func (c *ChattoCore) loadRenewableSessionWith(ctx context.Context, sessionID string, read credentialRead) (RenewableSession, jetstream.KeyValueEntry, error) {
	key := c.renewableSessionKey(sessionID)
	entry, err := read.get(ctx, c.storage.runtimeStateKV, key)
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return RenewableSession{}, nil, ErrRefreshTokenNotFound
		}
		return RenewableSession{}, nil, fmt.Errorf("get renewable session: %w", err)
	}
	var session RenewableSession
	if err := json.Unmarshal(entry.Value(), &session); err != nil || session.UserID == "" || session.ExpiresAt.IsZero() {
		read.discard(ctx, c.storage.runtimeStateKV, entry)
		return RenewableSession{}, nil, ErrRefreshTokenNotFound
	}
	return session, entry, nil
}

// validateRenewableSession loads the latest session authority through the
// stream leader and checks that it is still usable.
func (c *ChattoCore) validateRenewableSession(ctx context.Context, sessionID string, now time.Time) (RenewableSession, jetstream.KeyValueEntry, error) {
	return c.validateRenewableSessionWith(ctx, sessionID, now, authoritativeCredentialRead)
}

// validateRenewableSessionWith applies expiry, OAuth client policy, and auth
// generation to the session that read returns. A fast read permits the fast
// auth generation check; an authoritative read requires the strict check.
func (c *ChattoCore) validateRenewableSessionWith(ctx context.Context, sessionID string, now time.Time, read credentialRead) (RenewableSession, jetstream.KeyValueEntry, error) {
	session, entry, err := c.loadRenewableSessionWith(ctx, sessionID, read)
	if err != nil {
		return RenewableSession{}, nil, err
	}
	reject := func() (RenewableSession, jetstream.KeyValueEntry, error) {
		read.discard(ctx, c.storage.runtimeStateKV, entry)
		return RenewableSession{}, nil, ErrRefreshTokenNotFound
	}
	session = clampLoopbackSessionWindow(session)
	if !now.Before(session.ExpiresAt) {
		return reject()
	}
	if session.Kind == AuthTokenKindOAuthAccessToken {
		if err := c.RequireOAuthClientAllowed(ctx, session.ClientID); err != nil {
			if errors.Is(err, ErrOAuthClientBlocked) {
				return reject()
			}
			return RenewableSession{}, nil, err
		}
	}
	if err := c.requireAuthenticationAllowed(ctx, session.UserID, session.AuthGeneration, authGenerationCheckFor(read)); err != nil {
		if errors.Is(err, ErrAuthenticationRevoked) {
			return reject()
		}
		return RenewableSession{}, nil, err
	}
	return session, entry, nil
}

// RefreshBearerSession rotates a refresh credential using a client-persisted
// UUID version 4 recovery nonce. The immediately preceding committed rotation
// can be replayed only with the same nonce and only while its access token
// remains useful. Runtime state stores only a purpose-separated HMAC verifier.
func (c *ChattoCore) RefreshBearerSession(ctx context.Context, refreshToken, requestID, clientID string) (BearerSessionCredentials, error) {
	return c.refreshBearerSessionAt(ctx, refreshToken, requestID, clientID, time.Now())
}

func (c *ChattoCore) refreshBearerSessionAt(ctx context.Context, refreshToken, requestID, clientID string, now time.Time) (BearerSessionCredentials, error) {
	if !validRefreshRequestID(requestID) {
		return BearerSessionCredentials{}, ErrRefreshRequestIDInvalid
	}
	sessionID, presentedGeneration, resourceBound, ok := c.parseRefreshTokenDetails(refreshToken)
	if !ok {
		return BearerSessionCredentials{}, ErrRefreshTokenNotFound
	}
	requestVerifier := c.refreshRequestVerifier(requestID)

	for range 8 {
		session, entry, err := c.validateRenewableSession(ctx, sessionID, now)
		if err != nil {
			return BearerSessionCredentials{}, err
		}
		if session.ClientID != clientID {
			return BearerSessionCredentials{}, ErrRefreshTokenClientMismatch
		}
		if renewableSessionIsResourceBound(session) != resourceBound {
			return BearerSessionCredentials{}, ErrRefreshTokenNotFound
		}

		lostResponse := false
		if presentedGeneration != session.CurrentGeneration {
			if presentedGeneration+1 == session.CurrentGeneration &&
				refreshRequestVerifierMatches(session.LastRefreshRequestVerifier, requestVerifier) &&
				!session.LastRotatedAt.IsZero() {
				recoveryAge := now.Sub(session.LastRotatedAt)
				if recoveryAge < -refreshRecoveryClockSkew {
					return BearerSessionCredentials{}, fmt.Errorf("refresh recovery timestamp exceeds clock-skew allowance")
				}
				if recoveryAge < c.bearerAccessTokenTTL() {
					if err := c.createAccessTokenRecord(ctx, sessionID, session, session.LastRotatedAt, now); err != nil {
						return BearerSessionCredentials{}, err
					}
					return c.credentialsForGeneration(sessionID, session, session.LastRotatedAt), nil
				}
			}
			// No newer generation was ever used, so the client did not receive
			// the newer rotations. This happens when a mobile browser suspends
			// or ends the page after the server committed a rotation, or loses
			// the stored response before it reaches disk. Rotate again from
			// the current generation. The previous newer pair stays unused;
			// whichever pair a client uses first makes the other one stale.
			lostResponse = presentedGeneration < session.CurrentGeneration &&
				session.UsedGeneration != nil && *session.UsedGeneration <= presentedGeneration
			if !lostResponse {
				if err := c.revokeRenewableSession(ctx, sessionID, "refresh_token_reuse"); err != nil {
					return BearerSessionCredentials{}, err
				}
				return BearerSessionCredentials{}, ErrRefreshTokenReused
			}
		} else if refreshRequestVerifierMatches(session.LastRefreshRequestVerifier, requestVerifier) {
			return BearerSessionCredentials{}, ErrRefreshRequestIDInvalid
		}

		next := session
		next.UsedGeneration = maxUsedGeneration(session.UsedGeneration, presentedGeneration)
		next.CurrentGeneration++
		next.LastRefreshRequestVerifier = requestVerifier
		next.LastRotatedAt = now
		renewedWindow := c.renewableSessionWindowNeedsRenewal(next, now)
		if renewedWindow {
			next.ExpiresAt = now.Add(c.renewableSessionTTL())
		}
		value, err := json.Marshal(next)
		if err != nil {
			return BearerSessionCredentials{}, fmt.Errorf("marshal rotated renewable session: %w", err)
		}
		if !now.Before(next.ExpiresAt) {
			return BearerSessionCredentials{}, ErrRefreshTokenNotFound
		}
		if _, err := c.updateRuntimeStateUntil(ctx, c.renewableSessionKey(sessionID), value, entry.Revision(), next.ExpiresAt, now); err != nil {
			if jetstreamutil.IsSequenceConflict(err) {
				continue
			}
			return BearerSessionCredentials{}, fmt.Errorf("rotate renewable session: %w", err)
		}
		// Commit the rotation before publishing its access credential. If the
		// process fails between these operations, retrying the same persisted
		// request ID recreates the exact deterministic credential above.
		if err := c.createAccessTokenRecord(ctx, sessionID, next, now, now); err != nil {
			return BearerSessionCredentials{}, err
		}
		// Check for revocation after publishing the access record. Another
		// replica can commit a later rotation while this generation is still valid.
		if _, _, err := c.validateRenewableSession(ctx, sessionID, now); err != nil {
			return BearerSessionCredentials{}, err
		}
		if lostResponse {
			c.logger.Info("Rotated bearer session again after a lost refresh response")
		}
		return c.credentialsForGeneration(sessionID, next, now), nil
	}
	return BearerSessionCredentials{}, fmt.Errorf("rotate renewable session: too much contention")
}

// maxUsedGeneration returns a new used-generation marker that includes
// generation. It never lowers an existing marker.
func maxUsedGeneration(used *uint64, generation uint64) *uint64 {
	if used != nil && *used >= generation {
		generation = *used
	}
	return &generation
}

// markRenewableSessionGenerationUsed records that a client used the access
// token of generation, issued at issuedAt. A use inside generationUseGrace
// does not count yet; a later use of the same token records it. Access-token
// validation calls it with a session from
// a possibly lagging replica, so it writes only when that copy does not show
// the mark yet, and then decides again through the stream leader. Refresh
// relies on the mark to tell a lost rotation response from a copied refresh
// credential, so a failed write fails the request instead of being ignored.
func (c *ChattoCore) markRenewableSessionGenerationUsed(ctx context.Context, sessionID string, observed RenewableSession, generation uint64, issuedAt, now time.Time) error {
	if observed.UsedGeneration != nil && *observed.UsedGeneration >= generation {
		return nil
	}
	grace := generationUseGrace
	if c.generationUseGraceOverride != nil {
		grace = *c.generationUseGraceOverride
	}
	if now.Sub(issuedAt) < grace {
		return nil
	}
	for range 8 {
		session, entry, err := c.validateRenewableSession(ctx, sessionID, now)
		if err != nil {
			return err
		}
		if session.UsedGeneration != nil && *session.UsedGeneration >= generation {
			return nil
		}
		session.UsedGeneration = maxUsedGeneration(session.UsedGeneration, generation)
		value, err := json.Marshal(session)
		if err != nil {
			return fmt.Errorf("marshal used renewable session: %w", err)
		}
		if _, err := c.updateRuntimeStateUntil(ctx, c.renewableSessionKey(sessionID), value, entry.Revision(), session.ExpiresAt, now); err != nil {
			if jetstreamutil.IsSequenceConflict(err) {
				continue
			}
			return fmt.Errorf("mark renewable session generation used: %w", err)
		}
		return nil
	}
	return fmt.Errorf("mark renewable session generation used: too much contention")
}

func (c *ChattoCore) revokeRenewableSession(ctx context.Context, sessionID, reason string) error {
	session, _, err := c.loadRenewableSession(ctx, sessionID)
	if err != nil {
		if errors.Is(err, ErrRefreshTokenNotFound) {
			return nil
		}
		return err
	}
	// Delete the stable authority before the best-effort audit append. The
	// unrevisioned delete fences a rotation that raced this lookup and ensures
	// an audit outage cannot leave a credential active.
	if err := c.deleteRuntimeStateKey(ctx, c.renewableSessionKey(sessionID)); err != nil {
		return fmt.Errorf("revoke renewable session: %w", err)
	}
	if err := c.recordBearerTokenRevoked(ctx, session.UserID, reason); err != nil {
		c.logger.Warn("Failed to append bearer-token revocation audit event", "error", err)
	}
	return nil
}

// RevokeRefreshTokenWithReason revokes the whole renewable session identified
// by an authentic refresh token, regardless of whether that token is current.
func (c *ChattoCore) RevokeRefreshTokenWithReason(ctx context.Context, refreshToken, reason string) error {
	_, _, err := c.RevokeRefreshTokenWithReasonResult(ctx, refreshToken, reason)
	return err
}

// RevokeRefreshTokenWithReasonResult revokes a renewable session and returns
// the owning user when the presented refresh credential was authentic and the
// session still existed. A session that a newer auth generation already revoked
// is deleted and reported as not revoked, so logout does not terminate the
// user's current sessions.
func (c *ChattoCore) RevokeRefreshTokenWithReasonResult(ctx context.Context, refreshToken, reason string) (string, bool, error) {
	sessionID, _, resourceBound, ok := c.parseRefreshTokenDetails(refreshToken)
	if !ok {
		return "", false, nil
	}
	session, _, err := c.loadRenewableSession(ctx, sessionID)
	if err != nil {
		if errors.Is(err, ErrRefreshTokenNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	if renewableSessionIsResourceBound(session) != resourceBound {
		return "", false, nil
	}
	// If the generation check fails, revoke the session as a live logout.
	// Revocation must not depend on the user projection.
	if stale, err := c.revokedByAuthGeneration(ctx, session.UserID, session.AuthGeneration); err != nil {
		c.logger.Warn("Failed to check auth generation during refresh token revocation", "error", err)
	} else if stale {
		_ = c.deleteRuntimeStateKey(ctx, c.renewableSessionKey(sessionID))
		return "", false, nil
	}
	if err := c.revokeRenewableSession(ctx, sessionID, reason); err != nil {
		return "", false, err
	}
	return session.UserID, true, nil
}

func (c *ChattoCore) markRenewableSessionFresh(ctx context.Context, sessionID, method, source string, now time.Time) error {
	if sessionID == "" {
		return ErrAuthTokenNotFound
	}
	for range 8 {
		session, entry, err := c.validateRenewableSession(ctx, sessionID, now)
		if err != nil {
			if errors.Is(err, ErrRefreshTokenNotFound) {
				return ErrAuthTokenNotFound
			}
			return err
		}
		if session.Kind != AuthTokenKindFirstPartySession {
			return ErrFreshAuthRequired
		}
		session.FreshAuthAt = now
		session.FreshAuthMethod = method
		session.FreshAuthSource = source
		value, err := json.Marshal(session)
		if err != nil {
			return fmt.Errorf("marshal fresh renewable session: %w", err)
		}
		if !now.Before(session.ExpiresAt) {
			return ErrAuthTokenNotFound
		}
		if _, err := c.updateRuntimeStateUntil(ctx, c.renewableSessionKey(sessionID), value, entry.Revision(), session.ExpiresAt, now); err != nil {
			if jetstreamutil.IsSequenceConflict(err) {
				continue
			}
			return fmt.Errorf("mark renewable session fresh: %w", err)
		}
		return nil
	}
	return fmt.Errorf("mark renewable session fresh: too much contention")
}
