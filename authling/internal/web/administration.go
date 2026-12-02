package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/chattocorp/chatto/authling/internal/accounts"
	"github.com/chattocorp/chatto/authling/internal/sessions"
	"github.com/chattocorp/chatto/authling/internal/web/ui"
)

// directoryPageSize is the number of users on one directory page.
const directoryPageSize = 50

// maxDirectoryPage bounds the page parameter so offsets cannot overflow.
const maxDirectoryPage = 1_000_000

// directoryView is the validated sort and page of the account directory. Its
// URL parameters contain no personal data: sort, order, and a page number.
type directoryView struct {
	sort       accounts.DirectorySort
	descending bool
	page       int
}

// defaultDirectoryView shows the newest registrations first.
var defaultDirectoryView = directoryView{sort: accounts.SortByRegistered, descending: true, page: 1}

// parseDirectoryView validates the sort, order, and page query parameters.
// Absent parameters use the default view; unknown values are rejected.
func parseDirectoryView(query url.Values) (directoryView, bool) {
	view := defaultDirectoryView
	if raw := query.Get("sort"); raw != "" {
		view.sort = accounts.DirectorySort(raw)
		if !view.sort.Valid() {
			return directoryView{}, false
		}
		view.descending = defaultDescending(view.sort)
	}
	switch query.Get("order") {
	case "":
	case "asc":
		view.descending = false
	case "desc":
		view.descending = true
	default:
		return directoryView{}, false
	}
	if raw := query.Get("page"); raw != "" {
		page, err := strconv.Atoi(raw)
		if err != nil || page < 1 || page > maxDirectoryPage {
			return directoryView{}, false
		}
		view.page = page
	}
	return view, true
}

// defaultDescending puts the newest registrations first; other columns start
// in ascending order.
func defaultDescending(sort accounts.DirectorySort) bool {
	return sort == accounts.SortByRegistered
}

// query converts the view to an account query for its page.
func (v directoryView) query() accounts.DirectoryQuery {
	return accounts.DirectoryQuery{Sort: v.sort, Descending: v.descending, Offset: (v.page - 1) * directoryPageSize, Limit: directoryPageSize}
}

// url returns the directory URL for this view. It omits default values.
func (v directoryView) url() string {
	values := url.Values{}
	if v.sort != defaultDirectoryView.sort {
		values.Set("sort", string(v.sort))
	}
	if v.descending != defaultDescending(v.sort) {
		if v.descending {
			values.Set("order", "desc")
		} else {
			values.Set("order", "asc")
		}
	}
	if v.page > 1 {
		values.Set("page", strconv.Itoa(v.page))
	}
	if len(values) == 0 {
		return "/admin"
	}
	return "/admin?" + values.Encode()
}

// column returns a header that sorts by the given column from the first page.
// The current sort column reverses its order; another column uses its default.
func (v directoryView) column(label string, sort accounts.DirectorySort) ui.Column {
	target := directoryView{sort: sort, descending: defaultDescending(sort), page: 1}
	direction := ui.Unsorted
	if v.sort == sort {
		target.descending = !v.descending
		direction = ui.Ascending
		if v.descending {
			direction = ui.Descending
		}
	}
	return ui.Column{Label: label, SortURL: target.url(), Direction: direction}
}

// firstPageURL returns the first page in the same order, or "" on page one.
func (v directoryView) firstPageURL() string {
	if v.page == 1 {
		return ""
	}
	v.page = 1
	return v.url()
}

// nextPageURL returns the following page in the same order, or "" if none.
func (v directoryView) nextPageURL(more bool) string {
	if !more {
		return ""
	}
	v.page++
	return v.url()
}

// timelineLimit is the number of newest history entries that the
// administration account page shows.
const timelineLimit = 100

// accountView is the data of the administration account page.
type accountView struct {
	account         accounts.RegisteredAccount
	browserSessions []sessions.BrowserSession
	// timeline is the account's history, newest first.
	timeline []accounts.TimelineEntry
	// olderEntries reports that the timeline leaves out older entries.
	olderEntries   bool
	pictureRemoved bool
}

// appNamer decrypts app names for the account timeline, or returns nil when
// the authorizations service is not configured.
func appNamer(deps Dependencies) accounts.AppNamer {
	if deps.Authorizations == nil {
		return nil
	}
	return deps.Authorizations.AppName
}

// requireAdministrator authenticates the request and checks current
// administrator access. It writes the response and returns false when the
// request cannot continue.
func requireAdministrator(w http.ResponseWriter, r *http.Request, deps Dependencies) (accounts.Account, accounts.AdministratorAccess, bool) {
	account, err := authenticatedAccount(r, deps)
	if errors.Is(err, sessions.ErrNotFound) {
		clearSessionCookie(w, deps.SecureCookies)
		redirect(w, r, "/login?return_to=%2Fadmin")
		return accounts.Account{}, accounts.AdministratorAccess{}, false
	}
	if err != nil {
		http.Error(w, "administration unavailable", http.StatusServiceUnavailable)
		return accounts.Account{}, accounts.AdministratorAccess{}, false
	}
	access, err := deps.Accounts.Administrator(r.Context(), account.ID, deps.Administration.AdminEmails)
	if err != nil {
		http.Error(w, "administration unavailable", http.StatusServiceUnavailable)
		return accounts.Account{}, accounts.AdministratorAccess{}, false
	}
	if !access.Allowed() {
		http.Error(w, "administrator access required", http.StatusForbidden)
		return accounts.Account{}, accounts.AdministratorAccess{}, false
	}
	return account, access, true
}

// mountAdministration exposes an authenticated account directory and a
// read-only page for each account. Its only change is the removal of a user's
// profile picture.
func mountAdministration(mux *http.ServeMux, deps Dependencies, publicOrigin *url.URL) {
	mux.HandleFunc("GET /admin", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		account, _, ok := requireAdministrator(w, r, deps)
		if !ok {
			return
		}
		view, ok := parseDirectoryView(r.URL.Query())
		if !ok {
			http.Error(w, "invalid directory query", http.StatusBadRequest)
			return
		}
		rows, more, err := deps.Accounts.RegisteredAccounts(r.Context(), view.query(), deps.Administration.AdminEmails)
		if err != nil {
			http.Error(w, "account directory unavailable", http.StatusServiceUnavailable)
			return
		}
		// A long directory read must not retain privileges revoked while it ran.
		access, err := deps.Accounts.Administrator(r.Context(), account.ID, deps.Administration.AdminEmails)
		if err != nil || !access.Allowed() {
			http.Error(w, "administration unavailable", http.StatusServiceUnavailable)
			return
		}
		render(w, r, http.StatusOK, administrationPage(rows, access.Configured, view, more))
	})
	mux.HandleFunc("GET /admin/accounts/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if _, _, ok := requireAdministrator(w, r, deps); !ok {
			return
		}
		row, err := deps.Accounts.RegisteredAccountByID(r.Context(), r.PathValue("id"), deps.Administration.AdminEmails)
		if errors.Is(err, accounts.ErrInvalidCredentials) {
			http.Error(w, "account not found", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "account unavailable", http.StatusServiceUnavailable)
			return
		}
		view := accountView{account: row, pictureRemoved: r.URL.Query().Get("picture_removed") == "1"}
		view.browserSessions, err = deps.Sessions.List(r.Context(), row.ID)
		if err != nil {
			http.Error(w, "browser sessions unavailable", http.StatusServiceUnavailable)
			return
		}
		view.timeline, view.olderEntries, err = deps.Accounts.Timeline(r.Context(), row.ID, timelineLimit, appNamer(deps))
		if errors.Is(err, accounts.ErrInvalidCredentials) {
			http.Error(w, "account not found", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "account history unavailable", http.StatusServiceUnavailable)
			return
		}
		render(w, r, http.StatusOK, administrationAccountPage(view))
	})
	mux.HandleFunc("POST /admin/accounts/{id}/picture/remove", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !guardFormRequest(w, r, publicOrigin, 16<<10) {
			return
		}
		account, err := authenticatedAccount(r, deps)
		if errors.Is(err, sessions.ErrNotFound) {
			clearSessionCookie(w, deps.SecureCookies)
			redirect(w, r, "/login?return_to=%2Fadmin")
			return
		}
		if err != nil {
			http.Error(w, "administration unavailable", http.StatusServiceUnavailable)
			return
		}
		// The command checks administrator access from current durable state.
		err = deps.Accounts.RemoveProfilePictureAsAdministrator(r.Context(), account.ID, r.PathValue("id"), deps.Administration.AdminEmails)
		switch {
		case errors.Is(err, accounts.ErrForbidden):
			http.Error(w, "administrator access required", http.StatusForbidden)
		case errors.Is(err, accounts.ErrInvalidCredentials):
			http.Error(w, "account not found", http.StatusNotFound)
		case err != nil:
			http.Error(w, "administration unavailable", http.StatusServiceUnavailable)
		default:
			redirect(w, r, "/admin/accounts/"+url.PathEscape(r.PathValue("id"))+"?picture_removed=1")
		}
	})
}
