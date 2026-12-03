package web

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/chattocorp/chatto/authling/internal/accounts"
	"github.com/chattocorp/chatto/authling/internal/oidcprovider"
	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"github.com/chattocorp/chatto/authling/internal/sessions"
)

// mountLogin registers local login and its OIDC return handling.
func mountLogin(mux *http.ServeMux, deps Dependencies, publicOrigin *url.URL) {
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		requestID := r.URL.Query().Get("id")
		returnPath := loginReturnPath(r.URL.Query().Get(loginReturnParameter))
		var consent oidcprovider.ConsentRequest
		if requestID != "" {
			var ok bool
			if deps.OIDC != nil {
				consent, ok = openConsentRequest(w, r, deps.OIDC, requestID)
			}
			if !ok {
				http.Error(w, "authorization request unavailable", http.StatusBadRequest)
				return
			}
		}
		if requestID == "" && returnPath == "" && serveSignedInHome(w, r, deps) {
			return
		}
		render(w, r, http.StatusOK, loginPage("", requestID, returnPath, consent.LoginHint))
	})
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		if deps.Authentication == nil || deps.Sessions == nil {
			http.Error(w, "login unavailable", http.StatusServiceUnavailable)
			return
		}
		if !guardFormRequest(w, r, publicOrigin, 64<<10) {
			return
		}
		if err := r.ParseForm(); err != nil {
			render(w, r, http.StatusBadRequest, loginPage("Invalid form submission.", "", "", ""))
			return
		}
		requestID := r.FormValue("oidc_request")
		returnPath := loginReturnPath(r.FormValue(loginReturnParameter))
		if requestID != "" && (deps.OIDC == nil || !validConsentRequest(w, r, deps.OIDC, requestID)) {
			http.Error(w, "authorization request unavailable", http.StatusBadRequest)
			return
		}
		authenticatedAt := time.Now().UTC()
		account, err := deps.Authentication.Login(r.Context(), r.FormValue("email"), r.FormValue("password"))
		if errors.Is(err, accounts.ErrInvalidCredentials) {
			render(w, r, http.StatusUnprocessableEntity, loginPage("The email address or password is incorrect.", requestID, returnPath, r.FormValue("email")))
			return
		}
		if err != nil {
			render(w, r, http.StatusServiceUnavailable, loginPage("We couldn't sign you in. Please try again later.", requestID, returnPath, r.FormValue("email")))
			return
		}
		// The sign-in is recorded before the session exists: without a
		// durable record, the browser is not signed in.
		if err := recordSignIn(r, deps, account.ID, corev1.SignInMethod_SIGN_IN_METHOD_PASSWORD); errors.Is(err, accounts.ErrInvalidCredentials) {
			render(w, r, http.StatusUnprocessableEntity, loginPage("The email address or password is incorrect.", requestID, returnPath, r.FormValue("email")))
			return
		} else if err != nil {
			render(w, r, http.StatusServiceUnavailable, loginPage("We couldn't sign you in. Please try again later.", requestID, returnPath, r.FormValue("email")))
			return
		}
		if err := establishSessionAtAuthenticationVersion(w, r, deps, account.ID, account.AuthenticationVersion, authenticatedAt); err != nil {
			render(w, r, http.StatusServiceUnavailable, loginPage("We couldn't sign you in. Please try again later.", requestID, returnPath, r.FormValue("email")))
			return
		}
		if requestID != "" {
			redirect(w, r, "/oidc/consent?id="+url.QueryEscape(requestID))
			return
		}
		if returnPath != "" {
			redirect(w, r, returnPath)
			return
		}
		redirect(w, r, "/")
	})
}

// serveSignedInHome handles valid sessions and session lookup failures.
// It clears a stale cookie and lets the caller show or redirect to sign-in.
func serveSignedInHome(w http.ResponseWriter, r *http.Request, deps Dependencies) bool {
	if _, err := sessionCookie(r, deps.SecureCookies); errors.Is(err, http.ErrNoCookie) {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	account, err := authenticatedAccount(r, deps)
	if errors.Is(err, sessions.ErrNotFound) {
		clearSessionCookie(w, deps.SecureCookies)
		return false
	}
	if err != nil {
		http.Error(w, "account unavailable", http.StatusServiceUnavailable)
		return true
	}
	profile, err := deps.Accounts.Profile(r.Context(), account.ID)
	if err != nil {
		http.Error(w, "profile unavailable", http.StatusServiceUnavailable)
		return true
	}
	render(w, r, http.StatusOK, signedInHomePage(profile))
	return true
}

// recordSignIn records an accepted sign-in. Without account services, as in
// some handler tests, there is nothing to record.
func recordSignIn(r *http.Request, deps Dependencies, accountID string, method corev1.SignInMethod) error {
	if deps.Accounts == nil {
		return nil
	}
	return deps.Accounts.RecordSignIn(r.Context(), accountID, method)
}

// mountLogout registers browser-session logout.
func mountLogout(mux *http.ServeMux, deps Dependencies, publicOrigin *url.URL) {
	mux.HandleFunc("POST /logout", func(w http.ResponseWriter, r *http.Request) {
		if deps.Sessions == nil {
			http.Error(w, "logout unavailable", http.StatusServiceUnavailable)
			return
		}
		if !requireSameOrigin(w, r, publicOrigin) {
			return
		}
		cookie, err := sessionCookie(r, deps.SecureCookies)
		if err == nil {
			// Read the account before the session is gone, so the sign-out
			// can be recorded.
			session, inspectErr := deps.Sessions.Inspect(r.Context(), cookie.Value)
			if err := deps.Sessions.Revoke(r.Context(), cookie.Value); err != nil {
				http.Error(w, "logout unavailable", http.StatusServiceUnavailable)
				return
			}
			// Signing out never depends on the audit record. A failed record
			// leaves a gap in the account's activity.
			if inspectErr == nil && deps.Accounts != nil {
				if err := deps.Accounts.RecordSignOut(r.Context(), session.AccountID); err != nil && !errors.Is(err, accounts.ErrInvalidCredentials) {
					slog.Warn("record sign-out failed", "error", err)
				}
			}
		} else if !errors.Is(err, http.ErrNoCookie) {
			http.Error(w, "invalid session cookie", http.StatusBadRequest)
			return
		}
		clearSessionCookie(w, deps.SecureCookies)
		redirect(w, r, "/login")
	})
}
