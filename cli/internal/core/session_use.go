package core

import (
	"encoding/json"
	"time"
)

// Read-only access to the latest use of human sessions. The exporter derives
// active accounts from these RUNTIME_STATE records. It must not write them.
const (
	// AuthTokenRuntimeStatePrefix is the key prefix of `session.{hmac}`
	// records. Cookie sessions and bearer access records share it.
	AuthTokenRuntimeStatePrefix = authTokenKeyPrefix
	// RenewableSessionRuntimeStatePrefix is the key prefix of
	// `renewable_session.{hmac}` records.
	RenewableSessionRuntimeStatePrefix = renewableSessionKeyPrefix
)

// CookieSessionLastUse returns the user and the latest use of a cookie
// session from a `session.{hmac}` value. ttl must be the auth.token_ttl that
// the server uses. A renewal sets ExpiresAt to one TTL after the renewal, and
// the browser renews an in-use session once each
// cookieSessionRenewalInterval. Thus ExpiresAt minus ttl is the latest use,
// to that precision. The result is never before the session's creation. ok is
// false for a bearer access record and for a value that is not a valid cookie
// session.
func CookieSessionLastUse(value []byte, ttl time.Duration) (userID string, lastUse time.Time, ok bool) {
	var record struct {
		UserID       string                `json:"user_id"`
		Kind         AuthTokenKind         `json:"kind,omitempty"`
		Presentation AuthTokenPresentation `json:"presentation,omitempty"`
		CreatedAt    time.Time             `json:"created_at"`
		ExpiresAt    time.Time             `json:"expires_at,omitzero"`
	}
	if err := json.Unmarshal(value, &record); err != nil {
		return "", time.Time{}, false
	}
	data := AuthTokenData{Kind: record.Kind, Presentation: record.Presentation}
	if record.UserID == "" ||
		data.kindOrDefault() != AuthTokenKindFirstPartySession ||
		data.presentationOrDefault() != AuthTokenPresentationCookie ||
		record.CreatedAt.IsZero() || record.ExpiresAt.IsZero() {
		return "", time.Time{}, false
	}
	lastUse = record.ExpiresAt.Add(-ttl)
	if lastUse.Before(record.CreatedAt) {
		lastUse = record.CreatedAt
	}
	return record.UserID, lastUse, true
}

// RenewableSessionLastUse returns the user and the latest use of a human
// bearer session from a `renewable_session.{hmac}` value. A client rotates
// its refresh credential while it is in use, about once per access-token
// lifetime, and each rotation sets LastRotatedAt. A session that never
// rotated was last used when it was created. ok is false for a value that is
// not a valid renewable session.
func RenewableSessionLastUse(value []byte) (userID string, lastUse time.Time, ok bool) {
	var record struct {
		UserID        string    `json:"user_id"`
		CreatedAt     time.Time `json:"created_at"`
		LastRotatedAt time.Time `json:"last_rotated_at,omitzero"`
	}
	if err := json.Unmarshal(value, &record); err != nil || record.UserID == "" {
		return "", time.Time{}, false
	}
	lastUse = record.CreatedAt
	if record.LastRotatedAt.After(lastUse) {
		lastUse = record.LastRotatedAt
	}
	if lastUse.IsZero() {
		return "", time.Time{}, false
	}
	return record.UserID, lastUse, true
}
