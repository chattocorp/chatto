package core

import (
	"encoding/json"
	"testing"
	"time"
)

func TestSessionLastUse(t *testing.T) {
	const ttl = 90 * 24 * time.Hour
	created := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	renewed := created.Add(30 * 24 * time.Hour)
	mustJSON := func(v any) []byte {
		value, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}

	cookieTests := []struct {
		name  string
		value []byte
		want  time.Time
		ok    bool
	}{
		{name: "renewed", value: mustJSON(AuthTokenData{UserID: "U1", Kind: AuthTokenKindFirstPartySession, Presentation: AuthTokenPresentationCookie, CreatedAt: created, ExpiresAt: renewed.Add(ttl)}), want: renewed, ok: true},
		{name: "never renewed", value: mustJSON(AuthTokenData{UserID: "U1", Presentation: AuthTokenPresentationCookie, CreatedAt: created, ExpiresAt: created.Add(ttl)}), want: created, ok: true},
		{name: "shorter expiry than the TTL", value: mustJSON(AuthTokenData{UserID: "U1", Presentation: AuthTokenPresentationCookie, CreatedAt: created, ExpiresAt: created.Add(time.Hour)}), want: created, ok: true},
		{name: "bearer access record", value: mustJSON(AuthTokenData{UserID: "U1", CreatedAt: created, ExpiresAt: created.Add(15 * time.Minute)})},
		{name: "OAuth access record", value: mustJSON(AuthTokenData{UserID: "U1", Kind: AuthTokenKindOAuthAccessToken, Presentation: AuthTokenPresentationCookie, CreatedAt: created, ExpiresAt: created.Add(ttl)})},
		{name: "no expiry", value: mustJSON(AuthTokenData{UserID: "U1", Presentation: AuthTokenPresentationCookie, CreatedAt: created})},
		{name: "no user", value: mustJSON(AuthTokenData{Presentation: AuthTokenPresentationCookie, CreatedAt: created, ExpiresAt: created.Add(ttl)})},
		{name: "not JSON", value: []byte("not json")},
	}
	for _, tt := range cookieTests {
		userID, lastUse, ok := CookieSessionLastUse(tt.value, ttl)
		if ok != tt.ok || (ok && (userID != "U1" || !lastUse.Equal(tt.want))) {
			t.Errorf("cookie %s: got %q %v %t, want U1 %v %t", tt.name, userID, lastUse, ok, tt.want, tt.ok)
		}
	}

	bearerTests := []struct {
		name  string
		value []byte
		want  time.Time
		ok    bool
	}{
		{name: "rotated", value: mustJSON(RenewableSession{UserID: "U1", CreatedAt: created, LastRotatedAt: renewed}), want: renewed, ok: true},
		{name: "never rotated", value: mustJSON(RenewableSession{UserID: "U1", CreatedAt: created}), want: created, ok: true},
		{name: "no user", value: mustJSON(RenewableSession{CreatedAt: created, LastRotatedAt: renewed})},
		{name: "no times", value: mustJSON(RenewableSession{UserID: "U1"})},
		{name: "not JSON", value: []byte("not json")},
	}
	for _, tt := range bearerTests {
		userID, lastUse, ok := RenewableSessionLastUse(tt.value)
		if ok != tt.ok || (ok && (userID != "U1" || !lastUse.Equal(tt.want))) {
			t.Errorf("bearer %s: got %q %v %t, want U1 %v %t", tt.name, userID, lastUse, ok, tt.want, tt.ok)
		}
	}
}
