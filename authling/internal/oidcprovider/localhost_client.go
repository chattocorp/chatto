package oidcprovider

import (
	"net/url"
	"slices"
	"strings"

	liboidc "github.com/zitadel/oidc/v3/pkg/oidc"
)

const localhostClientID = "http://localhost"

// isLocalhostClientID recognizes only the special identifier and its query.
// A localhost URL with a document path still uses normal CIMD resolution.
func isLocalhostClientID(id string) bool {
	return id == localhostClientID || strings.HasPrefix(id, localhostClientID+"?")
}

// resolveLocalhostClient interprets the AT Protocol localhost convention for
// Authling's OIDC profile. The exact ID remains the token audience. Self-declared
// metadata is only valid for loopback callbacks and never grants offline access.
func resolveLocalhostClient(id string) (*Client, error) {
	if len(id) > 2048 || strings.Contains(id, "#") {
		return nil, clientNotFoundError{}
	}
	_, rawQuery, _ := strings.Cut(id, "?")
	params, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil, clientNotFoundError{}
	}
	for key := range params {
		if key != "redirect_uri" && key != "scope" {
			return nil, clientNotFoundError{}
		}
	}

	redirects := params["redirect_uri"]
	if len(redirects) == 0 {
		redirects = []string{"http://127.0.0.1/", "http://[::1]/"}
	}
	for _, redirect := range redirects {
		host, rest, ok := splitLoopbackRedirect(redirect)
		if !ok || (host != "127.0.0.1" && host != "[::1]") || !strings.HasPrefix(rest, "/") ||
			strings.ContainsFunc(redirect, func(r rune) bool { return r < '!' || r > '~' }) {
			return nil, clientNotFoundError{}
		}
	}

	scope := liboidc.ScopeOpenID
	if declared := params["scope"]; len(declared) != 0 {
		if len(declared) != 1 || !validAuthorizeScopes(declared[0]) {
			return nil, clientNotFoundError{}
		}
		scope = declared[0]
	}
	scopes := strings.Fields(scope)
	if slices.Contains(scopes, liboidc.ScopeOfflineAccess) {
		return nil, clientNotFoundError{}
	}

	return &Client{
		IDValue: id, NameValue: "Local development app", DisplayHost: "localhost",
		Redirects: redirects, Method: liboidc.AuthMethodNone, Source: ClientSourceLocalhost,
		localhostScopes: scopes,
	}, nil
}
