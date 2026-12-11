package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	pubsubv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"

	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var (
	// ErrCookieSessionNotFound is returned when a cookie session does not exist,
	// has expired, is malformed, or does not belong to the supplied user.
	ErrCookieSessionNotFound = errors.New("cookie session not found")
)

// CookieSessionStoreEntry is the revisioned value loaded by an HTTP session
// store adapter. The revision must be supplied when a request changes or
// conditionally deletes the value so replicas cannot overwrite one another.
type CookieSessionStoreEntry struct {
	Value    []byte
	Revision uint64
}

func (c *ChattoCore) cookieSessionTTL() time.Duration {
	return c.authTokenTTL()
}

// CreateCookieSession creates a first-party runtime credential for same-origin
// cookie presentation and returns the opaque handle that should be stored in the
// signed browser cookie.
func (c *ChattoCore) CreateCookieSession(ctx context.Context, userID, source string) (string, *runtimestatev1.CookieSession, error) {
	authGeneration, err := c.CurrentAuthGeneration(ctx, userID)
	if err != nil {
		return "", nil, err
	}
	return c.CreateCookieSessionForGeneration(ctx, userID, source, authGeneration)
}

// CreateCookieSessionForGeneration creates a first-party cookie-presentation
// runtime credential for an authentication that proved credentials against
// authGeneration.
func (c *ChattoCore) CreateCookieSessionForGeneration(ctx context.Context, userID, source string, authGeneration uint64) (string, *runtimestatev1.CookieSession, error) {
	now := time.Now()
	return c.createCookieSessionForGeneration(ctx, userID, source, authGeneration, now, freshAuthMethodForSource(source), source)
}

func (c *ChattoCore) createCookieSessionForGeneration(ctx context.Context, userID, source string, authGeneration uint64, freshAuthAt time.Time, freshAuthMethod, freshAuthSource string) (string, *runtimestatev1.CookieSession, error) {
	tokenData, err := c.newCookieSessionDataForGeneration(ctx, userID, source, authGeneration, freshAuthAt, freshAuthMethod, freshAuthSource)
	if err != nil {
		return "", nil, err
	}

	sessionID := NewAuthToken()
	data, err := json.Marshal(tokenData)
	if err != nil {
		return "", nil, fmt.Errorf("failed to marshal cookie session: %w", err)
	}
	if err := c.CreateCookieSessionValue(ctx, sessionID, data, time.Now()); err != nil {
		return "", nil, err
	}

	return sessionID, c.cookieSessionRecordFromAuthTokenData(tokenData), nil
}

// NewCookieSessionData validates a browser authentication and returns the
// typed record that a session-store adapter can commit under its own opaque
// token.
func (c *ChattoCore) NewCookieSessionData(ctx context.Context, userID, source string) (AuthTokenData, error) {
	authGeneration, err := c.CurrentAuthGeneration(ctx, userID)
	if err != nil {
		return AuthTokenData{}, err
	}
	return c.NewCookieSessionDataForGeneration(ctx, userID, source, authGeneration)
}

// NewCookieSessionDataForGeneration returns a typed browser-session record for
// an authentication that proved credentials against authGeneration.
func (c *ChattoCore) NewCookieSessionDataForGeneration(ctx context.Context, userID, source string, authGeneration uint64) (AuthTokenData, error) {
	now := time.Now()
	return c.newCookieSessionDataForGeneration(ctx, userID, source, authGeneration, now, freshAuthMethodForSource(source), source)
}

func (c *ChattoCore) newCookieSessionDataForGeneration(ctx context.Context, userID, source string, authGeneration uint64, freshAuthAt time.Time, freshAuthMethod, freshAuthSource string) (AuthTokenData, error) {
	if userID == "" {
		return AuthTokenData{}, ErrCookieSessionNotFound
	}
	if err := c.requireHumanUser(ctx, userID); err != nil {
		if errors.Is(err, ErrHumanAccountRequired) || errors.Is(err, ErrNotFound) {
			return AuthTokenData{}, ErrCookieSessionNotFound
		}
		return AuthTokenData{}, err
	}
	if err := c.RequireAuthenticationAllowed(ctx, userID, authGeneration); err != nil {
		if !errors.Is(err, ErrAuthenticationRevoked) {
			return AuthTokenData{}, err
		}
		return AuthTokenData{}, ErrCookieSessionNotFound
	}

	now := freshAuthAt
	if now.IsZero() {
		now = time.Now()
	}
	tokenData := AuthTokenData{
		UserID:         userID,
		Kind:           AuthTokenKindFirstPartySession,
		Presentation:   AuthTokenPresentationCookie,
		Source:         source,
		Request:        auditRequestMetadata(ctx),
		CreatedAt:      now,
		ExpiresAt:      now.Add(c.cookieSessionTTL()),
		AuthGeneration: authGeneration,
	}
	if !freshAuthAt.IsZero() {
		tokenData.FreshAuthAt = freshAuthAt
		tokenData.FreshAuthMethod = freshAuthMethod
		tokenData.FreshAuthSource = freshAuthSource
	}
	return tokenData, nil
}

// LoadCookieSessionValue returns a well-formed, unexpired cookie-session value
// together with the exact KV revision observed by the caller. Malformed or
// expired records fail closed and are removed with a revision fence.
func (c *ChattoCore) LoadCookieSessionValue(ctx context.Context, sessionID string, now time.Time) (CookieSessionStoreEntry, error) {
	if sessionID == "" {
		return CookieSessionStoreEntry{}, ErrCookieSessionNotFound
	}
	key := c.authTokenKey(sessionID)
	// The returned revision fences later saves and deletes, so read the latest.
	entry, err := c.storage.runtimeStateKV.Get(ctx, key)
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return CookieSessionStoreEntry{}, ErrCookieSessionNotFound
		}
		return CookieSessionStoreEntry{}, fmt.Errorf("failed to load cookie session: %w", err)
	}
	if _, err := decodeCookieSessionValue(entry.Value(), now); err != nil {
		_ = c.deleteRuntimeStateKey(ctx, key, jetstream.LastRevision(entry.Revision()))
		return CookieSessionStoreEntry{}, ErrCookieSessionNotFound
	}
	return CookieSessionStoreEntry{Value: append([]byte(nil), entry.Value()...), Revision: entry.Revision()}, nil
}

// CreateCookieSessionValue commits a new opaque cookie session with physical
// retention through the record's authoritative expiry.
func (c *ChattoCore) CreateCookieSessionValue(ctx context.Context, sessionID string, value []byte, now time.Time) error {
	tokenData, err := decodeCookieSessionValue(value, now)
	if err != nil {
		return err
	}
	if _, err := c.storage.runtimeStateKV.Create(ctx, c.authTokenKey(sessionID), value, jetstream.KeyTTL(runtimeStateRetention(tokenData.ExpiresAt.Sub(now)))); err != nil {
		return fmt.Errorf("failed to store cookie session: %w", err)
	}
	return nil
}

// UpdateCookieSessionValue changes one cookie session only when the caller
// still owns the revision it loaded. The updated message receives a fresh
// per-message TTL rounded up to cover the authoritative expiry in the value.
func (c *ChattoCore) UpdateCookieSessionValue(ctx context.Context, sessionID string, value []byte, revision uint64, now time.Time) error {
	tokenData, err := decodeCookieSessionValue(value, now)
	if err != nil {
		return err
	}
	if _, err := c.updateRuntimeStateUntil(ctx, c.authTokenKey(sessionID), value, revision, tokenData.ExpiresAt, now); err != nil {
		return fmt.Errorf("failed to update cookie session: %w", err)
	}
	return nil
}

// DeleteCookieSessionValue removes a cookie session only if it still has the
// revision loaded by the request. This is intended for conditional cleanup;
// explicit logout uses RevokeCookieSession so it fences every earlier writer.
func (c *ChattoCore) DeleteCookieSessionValue(ctx context.Context, sessionID string, revision uint64) error {
	if sessionID == "" {
		return nil
	}
	return c.deleteRuntimeStateKey(ctx, c.authTokenKey(sessionID), jetstream.LastRevision(revision))
}

func decodeCookieSessionValue(value []byte, now time.Time) (AuthTokenData, error) {
	var tokenData AuthTokenData
	if err := json.Unmarshal(value, &tokenData); err != nil ||
		tokenData.UserID == "" ||
		tokenData.kindOrDefault() != AuthTokenKindFirstPartySession ||
		tokenData.presentationOrDefault() != AuthTokenPresentationCookie ||
		tokenData.CreatedAt.IsZero() ||
		tokenData.ExpiresAt.IsZero() ||
		!now.Before(tokenData.ExpiresAt) {
		return AuthTokenData{}, ErrCookieSessionNotFound
	}
	return tokenData, nil
}

// ValidateCookieCredential validates a typed cookie-presentation runtime
// credential. The credential carries its user ID in the runtime-state record,
// so callers do not need to trust or duplicate a user ID in the signed browser
// cookie.
func (c *ChattoCore) ValidateCookieCredential(ctx context.Context, sessionID string) (*runtimestatev1.CookieSession, error) {
	if sessionID == "" {
		return nil, ErrCookieSessionNotFound
	}
	credential, err := c.ValidatePresentedRuntimeCredential(ctx, sessionID, AuthTokenPresentationCookie)
	if err != nil {
		if errors.Is(err, ErrAuthTokenNotFound) {
			return nil, ErrCookieSessionNotFound
		}
		return nil, err
	}
	if credential.CreatedAt.IsZero() || credential.Kind != AuthTokenKindFirstPartySession {
		return nil, ErrCookieSessionNotFound
	}

	return c.cookieSessionRecordFromValidatedCredential(credential), nil
}

// cookieSessionRenewalInterval is the longest time that an in-use cookie
// session goes without a renewal. A renewal sets ExpiresAt to one TTL after
// the renewal, so ExpiresAt minus the TTL is the latest renewal. The exporter
// uses that time as the latest use of the session. This interval is therefore
// the precision of that use. Each in-use session costs one RUNTIME_STATE
// write per interval.
const cookieSessionRenewalInterval = 24 * time.Hour

// cookieSessionRenewalWindow is the remaining lifetime at or below which a
// renewal advances the session: a full day after the latest renewal, or the
// final quarter of a TTL of less than about 32 hours.
func cookieSessionRenewalWindow(ttl time.Duration) time.Duration {
	return max(ttl/4, ttl-cookieSessionRenewalInterval)
}

// CookieSessionRenewAfter returns the time after which a renewal advances a
// cookie session that expires at expiresAt. The browser renewal route gives
// it to the client as the next renewal time.
func CookieSessionRenewAfter(expiresAt time.Time, ttl time.Duration) time.Time {
	return expiresAt.Add(-cookieSessionRenewalWindow(ttl))
}

// RenewCookieSession advances one cookie session's expiry in place when its
// latest renewal is at least cookieSessionRenewalInterval old. The expected KV revision serializes
// renewal with other replicas and makes an unrevisioned logout delete fence a
// concurrent renewal without changing the browser's opaque handle.
func (c *ChattoCore) RenewCookieSession(ctx context.Context, sessionID string, now time.Time) (*runtimestatev1.CookieSession, bool, error) {
	if sessionID == "" {
		return nil, false, ErrCookieSessionNotFound
	}
	ttl := c.cookieSessionTTL()
	if ttl <= 0 {
		return nil, false, fmt.Errorf("cookie session TTL must be positive")
	}

	key := c.authTokenKey(sessionID)
	for range 8 {
		entry, err := c.storage.runtimeStateKV.Get(ctx, key)
		if err != nil {
			if errors.Is(err, jetstream.ErrKeyNotFound) {
				return nil, false, ErrCookieSessionNotFound
			}
			return nil, false, fmt.Errorf("failed to get cookie session for renewal: %w", err)
		}

		var tokenData AuthTokenData
		if err := json.Unmarshal(entry.Value(), &tokenData); err != nil ||
			tokenData.UserID == "" ||
			tokenData.kindOrDefault() != AuthTokenKindFirstPartySession ||
			tokenData.presentationOrDefault() != AuthTokenPresentationCookie ||
			tokenData.CreatedAt.IsZero() ||
			tokenData.ExpiresAt.IsZero() {
			_ = c.deleteRuntimeStateKey(ctx, key, jetstream.LastRevision(entry.Revision()))
			return nil, false, ErrCookieSessionNotFound
		}
		if !now.Before(tokenData.ExpiresAt) {
			_ = c.deleteRuntimeStateKey(ctx, key, jetstream.LastRevision(entry.Revision()))
			return nil, false, ErrCookieSessionNotFound
		}

		if err := c.RequireAuthenticationAllowed(ctx, tokenData.UserID, tokenData.AuthGeneration); err != nil {
			if errors.Is(err, ErrAuthenticationRevoked) {
				_ = c.deleteRuntimeStateKey(ctx, key, jetstream.LastRevision(entry.Revision()))
				return nil, false, ErrCookieSessionNotFound
			}
			return nil, false, err
		}

		if tokenData.ExpiresAt.Sub(now) > cookieSessionRenewalWindow(ttl) {
			return c.cookieSessionRecordFromAuthTokenData(tokenData), false, nil
		}

		tokenData.ExpiresAt = now.Add(ttl)
		value, err := json.Marshal(tokenData)
		if err != nil {
			return nil, false, fmt.Errorf("failed to marshal renewed cookie session: %w", err)
		}
		if _, err := c.updateRuntimeStateUntil(ctx, key, value, entry.Revision(), tokenData.ExpiresAt, now); err != nil {
			if jetstreamutil.IsSequenceConflict(err) {
				continue
			}
			return nil, false, fmt.Errorf("failed to renew cookie session: %w", err)
		}
		return c.cookieSessionRecordFromAuthTokenData(tokenData), true, nil
	}
	return nil, false, fmt.Errorf("renew cookie session: too much contention")
}

func (c *ChattoCore) cookieSessionRecordFromAuthTokenData(tokenData AuthTokenData) *runtimestatev1.CookieSession {
	return c.cookieSessionRecordFromValidatedCredential(validatedRuntimeCredentialFromAuthToken("", tokenData))
}

func (c *ChattoCore) cookieSessionRecordFromValidatedCredential(credential ValidatedRuntimeCredential) *runtimestatev1.CookieSession {
	record := &runtimestatev1.CookieSession{
		UserId:         credential.UserID,
		CreatedAt:      timestamppb.New(credential.CreatedAt),
		ExpiresAt:      timestamppb.New(credential.ExpiresAt),
		Source:         credential.Source,
		Request:        credential.Request,
		AuthGeneration: credential.AuthGeneration,
	}
	if !credential.FreshAuthAt.IsZero() {
		record.FreshAuthAt = timestamppb.New(credential.FreshAuthAt)
		record.FreshAuthMethod = credential.FreshAuthMethod
		record.FreshAuthSource = credential.FreshAuthSource
	}
	if !credential.PrivilegedModeExpiresAt.IsZero() {
		record.PrivilegedRoles = credential.PrivilegedRoles
		record.PrivilegedModeExpiresAt = timestamppb.New(credential.PrivilegedModeExpiresAt)
	}
	return record
}

// RevokeCookieSession deletes one typed cookie session. It is idempotent.
func (c *ChattoCore) RevokeCookieSession(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	if err := c.deleteRuntimeStateKey(ctx, c.authTokenKey(sessionID)); err != nil {
		return fmt.Errorf("failed to revoke cookie session token: %w", err)
	}
	return nil
}

// RevokeCookieSessionsForUser deletes all cookie sessions for a user. The scan reads every
// `session.*` record on the server, including bearer access records, so do not
// call it on latency-sensitive paths. Password changes and resets revoke
// sessions through the auth generation.
func (c *ChattoCore) RevokeCookieSessionsForUser(ctx context.Context, userID string) (int, error) {
	if userID == "" {
		return 0, nil
	}

	deleted := 0
	tokenLister, err := c.storage.runtimeStateKV.ListKeysFiltered(ctx, authTokenKeyPrefix+"*")
	if err != nil && !errors.Is(err, jetstream.ErrNoKeysFound) {
		return 0, fmt.Errorf("failed to list cookie session tokens: %w", err)
	}
	if err == nil {
		var tokenKeys []string
		for key := range tokenLister.Keys() {
			tokenKeys = append(tokenKeys, key)
		}
		for _, key := range tokenKeys {
			entry, err := c.storage.runtimeStateKV.Get(ctx, key)
			if err != nil {
				if errors.Is(err, jetstream.ErrKeyNotFound) {
					continue
				}
				return deleted, fmt.Errorf("failed to get cookie session token for revoke-all: %w", err)
			}
			var tokenData AuthTokenData
			if err := json.Unmarshal(entry.Value(), &tokenData); err != nil {
				c.logger.Warn("Skipping malformed auth token during cookie session revoke-all", "key", key, "error", err)
				continue
			}
			if tokenData.UserID != userID ||
				tokenData.kindOrDefault() != AuthTokenKindFirstPartySession ||
				tokenData.presentationOrDefault() != AuthTokenPresentationCookie {
				continue
			}
			if err := c.deleteRuntimeStateKey(ctx, key); err != nil {
				return deleted, fmt.Errorf("failed to revoke cookie session token: %w", err)
			}
			deleted++
		}
	}

	return deleted, nil
}

// PublishSessionTerminated publishes a SessionTerminatedEvent for the given user.
// This notifies all of the user's active subscriptions (across tabs/devices) that
// their session has been terminated. The subscription handler closes the stream
// after forwarding this event, tearing down the WebSocket connection server-side.
//
// Reasons include "logout_all", "password_changed", "password_reset", and
// "account_deleted". Ordinary session-scoped logout must not publish this event.
func (c *ChattoCore) PublishSessionTerminated(ctx context.Context, userID, reason string) error {
	event := newPubSubEvent(userID, &pubsubv1.PubSubEvent{
		Event: &pubsubv1.PubSubEvent_SessionTerminated{
			SessionTerminated: &pubsubv1.SessionTerminatedEvent{
				Reason: reason,
			},
		},
	})
	return c.publishUserPubSubEvent(ctx, userID, event)
}

// RevokeUserSessions starts a new auth generation after the caller has proved
// a valid session for userID. It waits for local projection application before
// returning. Other replicas use the same ADR-127 bound as password changes.
// An older replica that does not know this fact keeps accepting old sessions
// until upgraded. Bot API keys belong to separate bot accounts and are unchanged.
func (c *ChattoCore) RevokeUserSessions(ctx context.Context, userID string) error {
	event := newEvent(userID, &evtv1.Event{Event: &evtv1.Event_UserSessionsRevoked{
		UserSessionsRevoked: &evtv1.UserSessionsRevokedEvent{UserId: userID},
	}})
	_, err := c.appendUserEvent(ctx, userID, event, "", nil)
	return err
}

// ValidateLogoutCredential checks current authority without deleting it. Global
// logout must keep this proof available until its durable fact commits, so an
// append failure can be retried. Invalid credentials return no user ID.
func (c *ChattoCore) ValidateLogoutCredential(ctx context.Context, token string, presentation AuthTokenPresentation) (string, bool, error) {
	credential, err := c.validateRuntimeCredential(ctx, token, presentation, authoritativeCredentialRead)
	if errors.Is(err, ErrAuthTokenNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return credential.UserID, true, nil
}

// ValidateLogoutRefreshToken checks the signed refresh proof, current authority,
// expiry, client policy, and strict auth generation without rotating or deleting
// a valid session. Superseded or resource-scoped proofs cannot authorize
// user-wide revocation; a scoped grant can revoke only its own session.
func (c *ChattoCore) ValidateLogoutRefreshToken(ctx context.Context, token string) (string, bool, error) {
	id, generation, resourceBound, ok := c.parseRefreshTokenDetails(token)
	if !ok || resourceBound {
		return "", false, nil
	}
	session, _, err := c.validateRenewableSession(ctx, id, time.Now())
	if errors.Is(err, ErrRefreshTokenNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	valid := generation == session.CurrentGeneration || (generation < session.CurrentGeneration && session.UsedGeneration != nil && *session.UsedGeneration <= generation)
	if !valid || renewableSessionIsResourceBound(session) {
		return "", false, nil
	}
	return session.UserID, true, nil
}
