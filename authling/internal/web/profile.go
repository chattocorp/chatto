package web

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"

	"github.com/chattocorp/chatto/authling/internal/accounts"
	"github.com/chattocorp/chatto/authling/internal/pictures"
	"github.com/chattocorp/chatto/authling/internal/sessions"
)

// multipartOverhead is the request size that the multipart framing of the
// picture form can add to the file itself.
const multipartOverhead = 64 << 10

var (
	errPictureMissing  = errors.New("picture missing")
	errPictureTooLarge = errors.New("picture too large")
)

// mountProfile registers account profile forms.
func mountProfile(mux *http.ServeMux, deps Dependencies, publicOrigin *url.URL) {
	// profileView reads the stored profile for the signed-in account.
	loadView := func(r *http.Request, accountID string) (profileView, error) {
		profile, err := deps.Accounts.Profile(r.Context(), accountID)
		if err != nil {
			return profileView{}, err
		}
		email, err := deps.Accounts.EmailAddress(r.Context(), accountID)
		if err != nil {
			return profileView{}, err
		}
		return profileView{profile: profile, signedInAs: email, maxPictureBytes: deps.MaxPictureBytes}, nil
	}
	// signedIn returns the session account or writes the response itself.
	signedIn := func(w http.ResponseWriter, r *http.Request) (accounts.Account, bool) {
		account, err := authenticatedAccount(r, deps)
		if errors.Is(err, sessions.ErrNotFound) {
			clearSessionCookie(w, deps.SecureCookies)
			redirect(w, r, "/login")
			return accounts.Account{}, false
		}
		if err != nil {
			http.Error(w, "account unavailable", http.StatusServiceUnavailable)
			return accounts.Account{}, false
		}
		return account, true
	}
	mux.HandleFunc("GET /account/profile", func(w http.ResponseWriter, r *http.Request) {
		account, ok := signedIn(w, r)
		if !ok {
			return
		}
		view, err := loadView(r, account.ID)
		if err != nil {
			http.Error(w, "profile unavailable", http.StatusServiceUnavailable)
			return
		}
		view.pictureUpdated = r.URL.Query().Get("picture_updated") == "1"
		view.pictureRemoved = r.URL.Query().Get("picture_removed") == "1"
		render(w, r, http.StatusOK, profilePage(view))
	})
	mux.HandleFunc("POST /account/profile", func(w http.ResponseWriter, r *http.Request) {
		if deps.Accounts == nil {
			http.Error(w, "profile unavailable", http.StatusServiceUnavailable)
			return
		}
		if !guardFormRequest(w, r, publicOrigin, 16<<10) {
			return
		}
		account, ok := signedIn(w, r)
		if !ok {
			return
		}
		view, err := loadView(r, account.ID)
		if err != nil {
			http.Error(w, "account unavailable", http.StatusServiceUnavailable)
			return
		}
		if err := r.ParseForm(); err != nil {
			view.message = "Invalid form submission."
			render(w, r, http.StatusBadRequest, profilePage(view))
			return
		}
		view.profile.PreferredUsername, view.profile.FullName = r.FormValue("preferred_username"), r.FormValue("full_name")
		_, err = deps.Accounts.UpdateProfile(r.Context(), account.ID, view.profile.PreferredUsername, view.profile.FullName)
		if errors.Is(err, accounts.ErrInvalidProfile) {
			view.message = "Enter a preferred username between 2 and 64 characters and a full name no longer than 128 characters."
			render(w, r, http.StatusUnprocessableEntity, profilePage(view))
			return
		}
		if err != nil {
			view.message = "We couldn't update your profile. Please try again later."
			render(w, r, http.StatusServiceUnavailable, profilePage(view))
			return
		}
		redirect(w, r, "/account?profile_updated=1")
	})
	mux.HandleFunc("POST /account/profile/picture", func(w http.ResponseWriter, r *http.Request) {
		if deps.Accounts == nil || deps.Pictures == nil {
			http.Error(w, "profile unavailable", http.StatusServiceUnavailable)
			return
		}
		if !guardFormRequest(w, r, publicOrigin, deps.MaxPictureBytes+multipartOverhead) {
			return
		}
		account, ok := signedIn(w, r)
		if !ok {
			return
		}
		data, readErr := readPictureUpload(r, deps.MaxPictureBytes)
		view, err := loadView(r, account.ID)
		if err != nil {
			http.Error(w, "account unavailable", http.StatusServiceUnavailable)
			return
		}
		fail := func(status int, message string) {
			view.message = message
			render(w, r, status, profilePage(view))
		}
		switch {
		case errors.Is(readErr, errPictureTooLarge):
			fail(http.StatusRequestEntityTooLarge, fmt.Sprintf("Choose a picture no larger than %s.", formatBytes(deps.MaxPictureBytes)))
			return
		case readErr != nil:
			fail(http.StatusBadRequest, "Choose a picture to upload.")
			return
		}
		_, err = deps.Pictures.Upload(r.Context(), account.ID, data)
		switch {
		case err == nil:
			redirect(w, r, "/account/profile?picture_updated=1")
		case errors.Is(err, pictures.ErrRateLimited):
			fail(http.StatusTooManyRequests, "You changed your picture too many times. Try again later.")
		case errors.Is(err, pictures.ErrUnsupportedFormat):
			fail(http.StatusUnsupportedMediaType, "Choose a JPEG, PNG, or WebP picture.")
		case errors.Is(err, pictures.ErrImageTooLarge):
			fail(http.StatusUnprocessableEntity, fmt.Sprintf("Choose a picture with at most %d pixels on each side.", pictures.MaxSourceSide))
		case errors.Is(err, pictures.ErrInvalidImage):
			fail(http.StatusUnprocessableEntity, "We couldn't read this picture. Choose a different file.")
		default:
			fail(http.StatusServiceUnavailable, "We couldn't save your picture. Please try again later.")
		}
	})
	mux.HandleFunc("POST /account/profile/picture/remove", func(w http.ResponseWriter, r *http.Request) {
		if deps.Accounts == nil {
			http.Error(w, "profile unavailable", http.StatusServiceUnavailable)
			return
		}
		if !guardFormRequest(w, r, publicOrigin, 16<<10) {
			return
		}
		account, ok := signedIn(w, r)
		if !ok {
			return
		}
		if err := deps.Accounts.RemoveProfilePicture(r.Context(), account.ID); err != nil {
			view, loadErr := loadView(r, account.ID)
			if loadErr != nil {
				http.Error(w, "account unavailable", http.StatusServiceUnavailable)
				return
			}
			view.message = "We couldn't remove your picture. Please try again later."
			render(w, r, http.StatusServiceUnavailable, profilePage(view))
			return
		}
		redirect(w, r, "/account/profile?picture_removed=1")
	})
}

// readPictureUpload reads the "picture" file part of a multipart form. It
// reads at most limit+1 bytes of the file and never stores it on disk.
func readPictureUpload(r *http.Request, limit int64) ([]byte, error) {
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, errPictureMissing
	}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, errPictureMissing
		}
		var maxBytes *http.MaxBytesError
		if errors.As(err, &maxBytes) {
			return nil, errPictureTooLarge
		}
		if err != nil {
			return nil, errPictureMissing
		}
		if part.FormName() != "picture" {
			_ = part.Close()
			continue
		}
		return readPart(part, limit)
	}
}

func readPart(part *multipart.Part, limit int64) ([]byte, error) {
	defer func() { _ = part.Close() }()
	data, err := io.ReadAll(io.LimitReader(part, limit+1))
	var maxBytes *http.MaxBytesError
	if errors.As(err, &maxBytes) || int64(len(data)) > limit {
		return nil, errPictureTooLarge
	}
	if err != nil || len(data) == 0 {
		return nil, errPictureMissing
	}
	return data, nil
}

// pictureURL returns the relative public URL of a picture.
func pictureURL(pictureID string) string {
	return "/pictures/" + url.PathEscape(pictureID)
}

// formatBytes formats a size limit for people, such as "5 MB".
func formatBytes(size int64) string {
	switch {
	case size >= 1<<20 && size%(1<<20) == 0:
		return strconv.FormatInt(size>>20, 10) + " MB"
	case size >= 1<<10:
		return strconv.FormatInt(size>>10, 10) + " KB"
	}
	return strconv.FormatInt(size, 10) + " bytes"
}

// mountPictures serves current profile pictures without authentication. Each
// picture ID is used once, so a found response never changes and caches can
// keep it. Unknown, replaced, removed, and erased pictures are 404.
func mountPictures(mux *http.ServeMux, deps Dependencies) {
	mux.HandleFunc("GET /pictures/{id}", func(w http.ResponseWriter, r *http.Request) {
		if deps.Accounts == nil {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		data, mediaType, err := deps.Accounts.ReadProfilePicture(r.Context(), r.PathValue("id"))
		if errors.Is(err, accounts.ErrPictureNotFound) {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		if err != nil {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "picture unavailable", http.StatusServiceUnavailable)
			return
		}
		header := w.Header()
		header.Set("Content-Type", mediaType)
		header.Set("Content-Length", strconv.Itoa(len(data)))
		header.Set("Cache-Control", "public, max-age=31536000, immutable")
		// Relying parties show the picture on their own origins.
		header.Set("Cross-Origin-Resource-Policy", "cross-origin")
		header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		header.Set("Content-Disposition", "inline")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
}
