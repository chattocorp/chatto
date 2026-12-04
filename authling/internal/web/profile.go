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
		return profileView{profile: profile, maxPictureBytes: deps.MaxPictureBytes}, nil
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
		render(w, r, http.StatusOK, profilePage(view))
	})
	// Save profile applies the names and the picture change together, in one
	// atomic event batch. A rejected picture saves nothing.
	mux.HandleFunc("POST /account/profile", func(w http.ResponseWriter, r *http.Request) {
		if deps.Accounts == nil {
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
		form, readErr := readProfileForm(r, deps.MaxPictureBytes)
		view, err := loadView(r, account.ID)
		if err != nil {
			http.Error(w, "account unavailable", http.StatusServiceUnavailable)
			return
		}
		view.profile.PreferredUsername, view.profile.FullName = form.preferredUsername, form.fullName
		fail := func(status int, message string) {
			view.message = message
			render(w, r, status, profilePage(view))
		}
		failPicture := func(status int, message string) {
			view.pictureMessage = message
			render(w, r, status, profilePage(view))
		}
		switch {
		case errors.Is(readErr, errPictureTooLarge):
			failPicture(http.StatusRequestEntityTooLarge, fmt.Sprintf("Choose a picture no larger than %s.", formatBytes(deps.MaxPictureBytes)))
			return
		case readErr != nil:
			fail(http.StatusBadRequest, "Invalid form submission.")
			return
		}
		invalidNames := "Enter a preferred username between 2 and 64 characters and a full name no longer than 128 characters."
		if !accounts.ValidProfileNames(form.preferredUsername, form.fullName) {
			fail(http.StatusUnprocessableEntity, invalidNames)
			return
		}
		change := accounts.ProfileChange{PreferredUsername: form.preferredUsername, FullName: form.fullName, RemovePicture: form.removePicture}
		if form.picture != nil {
			if deps.Pictures == nil {
				failPicture(http.StatusServiceUnavailable, "Profile pictures are unavailable.")
				return
			}
			change.Picture, err = deps.Pictures.Prepare(r.Context(), account.ID, form.picture)
			switch {
			case errors.Is(err, pictures.ErrRateLimited):
				failPicture(http.StatusTooManyRequests, "You changed your picture too many times. Try again later.")
				return
			case errors.Is(err, pictures.ErrUnsupportedFormat):
				failPicture(http.StatusUnsupportedMediaType, "Choose a JPEG, PNG, or WebP picture.")
				return
			case errors.Is(err, pictures.ErrImageTooLarge):
				failPicture(http.StatusUnprocessableEntity, fmt.Sprintf("Choose a picture with at most %d pixels on each side.", pictures.MaxSourceSide))
				return
			case errors.Is(err, pictures.ErrInvalidImage):
				failPicture(http.StatusUnprocessableEntity, "We couldn't read this picture. Choose a different file.")
				return
			case err != nil:
				failPicture(http.StatusServiceUnavailable, "We couldn't process your picture. Please try again later.")
				return
			}
		}
		_, err = deps.Accounts.SaveProfile(r.Context(), account.ID, change)
		switch {
		case errors.Is(err, accounts.ErrInvalidProfile):
			fail(http.StatusUnprocessableEntity, invalidNames)
			return
		case err != nil:
			fail(http.StatusServiceUnavailable, "We couldn't save your profile. Please try again later.")
			return
		}
		redirect(w, r, "/account?profile_updated=1")
	})
}

// profileForm is one Save profile submission.
type profileForm struct {
	preferredUsername, fullName string
	// picture is the raw uploaded file, or nil when none was chosen.
	picture       []byte
	removePicture bool
}

// maxProfileFieldBytes bounds each text field of the profile form.
const maxProfileFieldBytes = 4 << 10

// readProfileForm reads the profile form. A multipart form is streamed: the
// picture is read into memory up to limit bytes and never stored on disk. An
// empty file part means that no picture was chosen.
func readProfileForm(r *http.Request, limit int64) (profileForm, error) {
	var form profileForm
	reader, err := r.MultipartReader()
	if errors.Is(err, http.ErrNotMultipart) {
		if err := r.ParseForm(); err != nil {
			return form, err
		}
		form.preferredUsername, form.fullName = r.PostFormValue("preferred_username"), r.PostFormValue("full_name")
		form.removePicture = r.PostFormValue("remove_picture") == "1"
		return form, nil
	}
	if err != nil {
		return form, err
	}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return form, nil
		}
		var maxBytes *http.MaxBytesError
		if errors.As(err, &maxBytes) {
			return form, errPictureTooLarge
		}
		if err != nil {
			return form, err
		}
		switch part.FormName() {
		case "picture":
			data, err := readPart(part, limit)
			switch {
			case errors.Is(err, errPictureMissing):
			case err != nil:
				return form, err
			default:
				form.picture = data
			}
		case "preferred_username", "full_name", "remove_picture":
			value, err := readField(part)
			if err != nil {
				return form, err
			}
			switch part.FormName() {
			case "preferred_username":
				form.preferredUsername = value
			case "full_name":
				form.fullName = value
			default:
				form.removePicture = value == "1"
			}
		default:
			_ = part.Close()
		}
	}
}

// readField reads one bounded text field of a multipart form.
func readField(part *multipart.Part) (string, error) {
	defer func() { _ = part.Close() }()
	data, err := io.ReadAll(io.LimitReader(part, maxProfileFieldBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxProfileFieldBytes {
		return "", fmt.Errorf("form field too large")
	}
	return string(data), nil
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
		// Relying parties show the picture on their own origins. CORS lets
		// their scripts read the bytes too; the URL is already public and the
		// response never depends on credentials.
		header.Set("Cross-Origin-Resource-Policy", "cross-origin")
		header.Set("Access-Control-Allow-Origin", "*")
		header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		header.Set("Content-Disposition", "inline")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
}
