package web

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/chattocorp/chatto/authling/internal/accounts"
	"github.com/chattocorp/chatto/authling/internal/authorizations"
	"github.com/chattocorp/chatto/authling/internal/sessions"
)

// accountPageData contains only the records needed by the selected account section.
type accountPageData struct {
	accountID, email, section                                         string
	profile                                                           accounts.Profile
	authorizationGrants                                               []authorizations.Grant
	passwordChanged, emailChanged, profileUpdated, notificationFailed bool
	appRevoked, appMissing                                            bool
}

// mountAccount registers the account overview and connected-app management.
func mountAccount(mux *http.ServeMux, deps Dependencies, publicOrigin *url.URL) {
	accountHandler := func(w http.ResponseWriter, r *http.Request) {
		account, err := authenticatedAccount(r, deps)
		if errors.Is(err, sessions.ErrNotFound) {
			clearSessionCookie(w, deps.SecureCookies)
			redirect(w, r, "/login")
			return
		}
		if err != nil {
			http.Error(w, "account unavailable", http.StatusServiceUnavailable)
			return
		}
		email, err := deps.Accounts.EmailAddress(r.Context(), account.ID)
		if err != nil {
			http.Error(w, "account unavailable", http.StatusServiceUnavailable)
			return
		}
		section := strings.TrimPrefix(r.URL.Path, "/account/")
		if r.URL.Path == "/account" {
			section = "account"
		}
		var profile accounts.Profile
		if section == "account" {
			profile, err = deps.Accounts.Profile(r.Context(), account.ID)
			if err != nil {
				http.Error(w, "profile unavailable", http.StatusServiceUnavailable)
				return
			}
		}
		var authorizationGrants []authorizations.Grant
		if section == "apps" && deps.Authorizations != nil {
			authorizationGrants, err = deps.Authorizations.List(r.Context(), account.ID)
			if err != nil {
				http.Error(w, "authorized apps unavailable", http.StatusServiceUnavailable)
				return
			}
		}
		emailChanged := r.URL.Query().Get("email_changed") == "1"
		passwordChanged := r.URL.Query().Get("password_changed") == "1"
		render(w, r, http.StatusOK, accountPage(accountPageData{
			accountID: account.ID, email: email, section: section, profile: profile,
			authorizationGrants: authorizationGrants,
			passwordChanged:     passwordChanged, emailChanged: emailChanged,
			profileUpdated:     r.URL.Query().Get("profile_updated") == "1",
			notificationFailed: emailChanged && r.URL.Query().Get("email_notice_failed") == "1",
			appRevoked:         r.URL.Query().Get("app_revoked") == "1",
			appMissing:         r.URL.Query().Get("app_missing") == "1",
		}))
	}
	for _, path := range []string{"/account", "/account/apps"} {
		mux.HandleFunc("GET "+path, accountHandler)
	}
	// The Security section is now part of the account section, and browser
	// sessions show only in Administration. Keep old links and bookmarks
	// working.
	for _, path := range []string{"/account/security", "/account/sessions"} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			redirect(w, r, "/account")
		})
	}
	mux.HandleFunc("POST /account/authorizations/revoke", func(w http.ResponseWriter, r *http.Request) {
		if deps.Authorizations == nil {
			http.Error(w, "authorized app management unavailable", http.StatusServiceUnavailable)
			return
		}
		if !guardFormRequest(w, r, publicOrigin, 16<<10) {
			return
		}
		account, err := authenticatedAccount(r, deps)
		if errors.Is(err, sessions.ErrNotFound) {
			clearSessionCookie(w, deps.SecureCookies)
			redirect(w, r, "/login")
			return
		}
		if err != nil {
			http.Error(w, "account unavailable", http.StatusServiceUnavailable)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		err = deps.Authorizations.Revoke(r.Context(), account.ID, r.FormValue("grant_id"))
		switch {
		case errors.Is(err, authorizations.ErrNotFound):
			redirect(w, r, "/account/apps?app_missing=1")
		case err != nil:
			http.Error(w, "authorized app management unavailable", http.StatusServiceUnavailable)
		default:
			redirect(w, r, "/account/apps?app_revoked=1")
		}
	})
}
