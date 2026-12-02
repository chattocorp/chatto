package web

import (
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/chattocorp/chatto/authling/internal/accounts"
	"github.com/chattocorp/chatto/authling/internal/oidcprovider"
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
		redirect(w, r, "/account")
	})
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
			if err := deps.Sessions.Revoke(r.Context(), cookie.Value); err != nil {
				http.Error(w, "logout unavailable", http.StatusServiceUnavailable)
				return
			}
		} else if !errors.Is(err, http.ErrNoCookie) {
			http.Error(w, "invalid session cookie", http.StatusBadRequest)
			return
		}
		clearSessionCookie(w, deps.SecureCookies)
		redirect(w, r, "/login")
	})
}
