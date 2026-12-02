package web

import (
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/chattocorp/chatto/authling/internal/accounts"
	"github.com/chattocorp/chatto/authling/internal/sessions"
)

// mountPasswordChange registers signed-in password replacement.
func mountPasswordChange(mux *http.ServeMux, deps Dependencies, publicOrigin *url.URL) {
	mux.HandleFunc("GET "+accountPasswordPath, func(w http.ResponseWriter, r *http.Request) {
		_, err := authenticatedAccount(r, deps)
		if errors.Is(err, sessions.ErrNotFound) {
			clearSessionCookie(w, deps.SecureCookies)
			redirect(w, r, passwordChangeLoginURL())
			return
		} else if err != nil {
			http.Error(w, "account unavailable", http.StatusServiceUnavailable)
			return
		}
		if deps.Accounts == nil {
			http.Error(w, "password change unavailable", http.StatusServiceUnavailable)
			return
		}
		render(w, r, http.StatusOK, passwordChangePage("", deps.Accounts.PasswordMinimumLength()))
	})
	mux.HandleFunc("POST "+accountPasswordPath, func(w http.ResponseWriter, r *http.Request) {
		if deps.Accounts == nil || deps.Authentication == nil || deps.Sessions == nil {
			http.Error(w, "password change unavailable", http.StatusServiceUnavailable)
			return
		}
		if !guardFormRequest(w, r, publicOrigin, 64<<10) {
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
			render(w, r, http.StatusBadRequest, passwordChangePage("Invalid form submission.", deps.Accounts.PasswordMinimumLength()))
			return
		}
		newPassword := r.FormValue("new_password")
		if newPassword != r.FormValue("new_password_confirmation") {
			render(w, r, http.StatusUnprocessableEntity, passwordChangePage("New passwords do not match.", deps.Accounts.PasswordMinimumLength()))
			return
		}
		authenticatedAt := time.Now().UTC()
		changed, err := deps.Authentication.ChangePassword(r.Context(), account.ID, r.FormValue("current_password"), newPassword)
		switch {
		case errors.Is(err, accounts.ErrInvalidCredentials):
			render(w, r, http.StatusUnprocessableEntity, passwordChangePage("The current password is incorrect.", deps.Accounts.PasswordMinimumLength()))
			return
		case errors.Is(err, accounts.ErrInvalidPassword), errors.Is(err, accounts.ErrPasswordUnchanged):
			render(w, r, http.StatusUnprocessableEntity, passwordChangePage(err.Error(), deps.Accounts.PasswordMinimumLength()))
			return
		case errors.Is(err, accounts.ErrCredentialChanged):
			clearSessionCookie(w, deps.SecureCookies)
			redirect(w, r, "/login")
			return
		case err != nil:
			render(w, r, http.StatusServiceUnavailable, passwordChangePage("We couldn't change your password. Please try again later.", deps.Accounts.PasswordMinimumLength()))
			return
		}
		if err := establishSessionAtAuthenticationVersion(w, r, deps, changed.ID, changed.AuthenticationVersion, authenticatedAt); err != nil {
			clearSessionCookie(w, deps.SecureCookies)
			http.Error(w, "password changed, but a new session could not be established", http.StatusServiceUnavailable)
			return
		}
		redirect(w, r, "/account/security?password_changed=1")
	})
}
