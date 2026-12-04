package oidcprovider

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/chattocorp/chatto/authling/internal/config"
	liboidc "github.com/zitadel/oidc/v3/pkg/oidc"
)

func TestLocalhostClientResolutionDoesNotFetch(t *testing.T) {
	fetches := 0
	cimd := newCIMDTestResolver(t, func(request *http.Request) (*http.Response, error) {
		fetches++
		return cimdTestResponse(request, "no-store"), nil
	})
	cfg := config.Config{OIDC: config.OIDCConfig{AllowUnregisteredClients: true}}
	resolver := NewResolver(cfg, cimd)
	id := localhostClientID + "?" + url.Values{
		"redirect_uri": {"http://127.0.0.1:5173/auth/callback", "http://[::1]:5173/other"},
		"scope":        {"openid profile"},
	}.Encode()
	client, err := resolver.Resolve(t.Context(), id)
	if err != nil || client.GetID() != id || client.Source != ClientSourceLocalhost || client.AuthMethod() != liboidc.AuthMethodNone ||
		!client.requiresPKCE() || !slices.Equal(client.GrantTypes(), []liboidc.GrantType{liboidc.GrantTypeCode}) ||
		!slices.Equal(client.localhostScopes, []string{"openid", "profile"}) {
		t.Fatalf("localhost client = %+v, %v", client, err)
	}
	for _, tc := range []struct {
		uri  string
		want bool
	}{
		{"http://127.0.0.1:61234/auth/callback", true},
		{"http://[::1]:61234/other", true},
		{"http://[::1]:5173/auth/callback", false},
		{"http://127.0.0.1:5173/other", false},
		{"http://localhost:5173/auth/callback", false},
		{"http://example.com:5173/auth/callback", false},
		{"http://127.0.0.1:5173/auth/callback?other=1", false},
	} {
		if client.acceptsRedirectURI(tc.uri) != tc.want {
			t.Errorf("redirect %s accepted = %t, want %t", tc.uri, !tc.want, tc.want)
		}
	}
	defaults, err := resolver.Resolve(t.Context(), localhostClientID)
	if err != nil || !defaults.acceptsRedirectURI("http://127.0.0.1:5173/") || !defaults.acceptsRedirectURI("http://[::1]:5173/") ||
		defaults.acceptsRedirectURI("http://127.0.0.1:5173/auth/callback") || !slices.Equal(defaults.localhostScopes, []string{"openid"}) {
		t.Fatalf("default localhost client = %+v, %v", defaults, err)
	}
	if _, err := resolver.ResolveForRefresh(t.Context(), id); err == nil {
		t.Fatal("localhost client resolved for refresh")
	}
	for _, invalid := range []string{
		"scope=openid&scope=openid", "scope=", "scope=openid+offline_access", "scope=openid+unknown",
		"client_name=Spoofed", "redirect_uri=", "redirect_uri=%zz", "scope=openid#fragment",
		"redirect_uri=http://localhost:5173/callback", "redirect_uri=http://example.com/callback",
		"redirect_uri=http://127.0.0.2:5173/callback", "redirect_uri=https://127.0.0.1/callback",
		"redirect_uri=http://127.0.0.1:65536/callback", "redirect_uri=http://127.0.0.1:5173/a%20b",
		"redirect_uri=http://127.0.0.1:5173/callback&redirect_uri=http://example.com/callback",
		"scope=" + strings.Repeat("a", 2048),
	} {
		if _, err := resolver.Resolve(t.Context(), localhostClientID+"?"+invalid); err == nil {
			t.Errorf("accepted invalid localhost client query %q", invalid)
		}
	}
	cfg.OIDC.AllowUnregisteredClients = false
	if _, err := NewResolver(cfg, cimd).Resolve(t.Context(), id); err == nil {
		t.Fatal("localhost client resolved with unregistered clients disabled")
	}
	if fetches != 0 {
		t.Fatalf("localhost resolution made %d metadata fetches", fetches)
	}

	regular, err := resolver.Resolve(t.Context(), "https://client.example/metadata.json")
	if err != nil || regular.Source != ClientSourceCIMD || fetches != 1 {
		t.Fatalf("HTTPS CIMD resolution = %+v, %v, fetches = %d", regular, err, fetches)
	}
	cfg.OIDC.Clients = []config.OIDCClientConfig{{ID: localhostClientID, Name: "Configured app"}}
	configured, err := NewResolver(cfg, cimd).Resolve(t.Context(), localhostClientID)
	if err != nil || configured.Source != ClientSourceConfigured || fetches != 1 {
		t.Fatalf("configured localhost resolution = %+v, %v, fetches = %d", configured, err, fetches)
	}
}
