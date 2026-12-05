package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chattocorp/chatto/authling/internal/config"
	"github.com/chattocorp/chatto/authling/internal/pictures"
	"github.com/chattocorp/chatto/authling/internal/storage"
	"github.com/chattocorp/chatto/authling/internal/web"
	"github.com/nats-io/nats.go/jetstream"
)

func testPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.Set(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// uploadPicture saves the multipart profile form with a picture.
func uploadPicture(t *testing.T, handler http.Handler, cookie *http.Cookie, origin string, file []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("preferred_username", "picture-person")
	part, err := form.CreateFormFile("picture", "picture.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(file)
	_ = form.Close()
	request := httptest.NewRequest(http.MethodPost, "http://localhost:8080/account/profile", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	request.Header.Set("Origin", origin)
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

// waitForObjectDeletion waits for the cleanup job to delete a picture object.
func waitForObjectDeletion(t *testing.T, store jetstream.ObjectStore, pictureID string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		_, err := store.GetInfo(t.Context(), pictureID)
		if errors.Is(err, jetstream.ErrObjectNotFound) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("object %s still exists: %v", pictureID, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestProfilePictureUploadServeClaimAndCleanup(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.HTTP = config.HTTPConfig{BindAddress: "127.0.0.1:8080", PublicURL: "http://localhost:8080"}
	cfg.OIDC.Clients = []config.OIDCClientConfig{{ID: "test-client", Name: "Test Client", RedirectURIs: []string{"http://localhost:9999/callback"}}}
	cfg.Administration.AdminEmails = []string{"admin@example.com"}
	runtime, cancel, runErrors := startTestRuntime(t, cfg)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "oidc@example.com", "a deliberately uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	admin, err := runtime.Accounts.CreateLocal(testContext(t), "admin@example.com", "a deliberately uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	cookieFor := func(accountID string) *http.Cookie {
		token, _, err := runtime.Sessions.Create(testContext(t), accountID)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Cookie{Name: "authling_session", Value: token}
	}
	cookie, adminCookie := cookieFor(account.ID), cookieFor(admin.ID)
	const maxBytes = 256 << 10
	handler := web.Handler(web.Dependencies{
		Administration: cfg.Administration, Accounts: runtime.Accounts, Pictures: runtime.Pictures, MaxPictureBytes: maxBytes,
		Authentication: runtime.Authentication, Sessions: runtime.Sessions, Authorizations: runtime.Authorizations, OIDC: runtime.OIDC,
		PublicURL: cfg.HTTP.PublicURLOrDefault(),
	})
	js, err := jetstream.New(runtime.connection.NATS)
	if err != nil {
		t.Fatal(err)
	}
	store, err := js.ObjectStore(t.Context(), storage.ProfilePictureStore)
	if err != nil {
		t.Fatal(err)
	}

	// Cross-origin and malformed uploads change nothing.
	if response := uploadPicture(t, handler, cookie, "https://attacker.example", testPNG(t, 40, 40)); response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin upload status = %d", response.Code)
	}
	if response := uploadPicture(t, handler, cookie, "http://localhost:8080", []byte("<svg/>")); response.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("unsupported upload status = %d", response.Code)
	}
	if response := uploadPicture(t, handler, cookie, "http://localhost:8080", make([]byte, maxBytes+1)); response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload status = %d", response.Code)
	}
	if id, err := runtime.Accounts.ProfilePictureID(testContext(t), account.ID); err != nil || id != "" {
		t.Fatalf("rejected uploads set picture %q: %v", id, err)
	}

	upload := func() string {
		t.Helper()
		response := uploadPicture(t, handler, cookie, "http://localhost:8080", testPNG(t, 600, 400))
		if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/account?profile_updated=1" {
			t.Fatalf("upload status/location = %d %q %s", response.Code, response.Header().Get("Location"), response.Body.String())
		}
		id, err := runtime.Accounts.ProfilePictureID(testContext(t), account.ID)
		if err != nil || !strings.HasPrefix(id, "pic_") {
			t.Fatalf("picture id = %q %v", id, err)
		}
		return id
	}
	first := upload()
	page := requestHandler(t, handler, http.MethodGet, "/account/profile", "", cookie)
	if !strings.Contains(page.Body.String(), `src="/pictures/`+first+`"`) {
		t.Fatal("profile page does not show the picture")
	}

	served := requestHandler(t, handler, http.MethodGet, "/pictures/"+first, "", nil)
	if served.Code != http.StatusOK || served.Header().Get("Content-Type") != "image/jpeg" || served.Header().Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(served.Header().Get("Cache-Control"), "immutable") || served.Header().Get("Cross-Origin-Resource-Policy") != "cross-origin" ||
		served.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("served status/headers = %d %v", served.Code, served.Header())
	}
	img, err := jpeg.Decode(served.Body)
	if err != nil || img.Bounds().Dx() != 400 || img.Bounds().Dy() != 400 {
		t.Fatalf("served image = %v %v", img.Bounds(), err)
	}
	// The stored object is ciphertext, not a JPEG.
	stored, err := store.GetBytes(t.Context(), first)
	if err != nil || bytes.HasPrefix(stored, []byte{0xFF, 0xD8}) {
		t.Fatalf("stored object is not encrypted: %v", err)
	}

	// The profile scope publishes the picture in the ID token and UserInfo.
	verifier := strings.Repeat("v", 43)
	tokens := issueOIDCTokens(t, handler, completeAuthorizationForScopes(t, handler, verifier, cookie, "openid profile"), verifier)
	want := "http://localhost:8080/pictures/" + first
	if claims := verifyIDToken(t, runtime, tokens.IDToken); claims["picture"] != want {
		t.Fatalf("ID token picture = %v, want %s", claims["picture"], want)
	}
	userinfo := httptest.NewRequest(http.MethodGet, "http://localhost:8080/oauth/userinfo", nil)
	userinfo.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	result := httptest.NewRecorder()
	handler.ServeHTTP(result, userinfo)
	var info map[string]any
	if result.Code != http.StatusOK || json.Unmarshal(result.Body.Bytes(), &info) != nil || info["picture"] != want {
		t.Fatalf("userinfo = %d %s", result.Code, result.Body.String())
	}
	tokens = issueOIDCTokens(t, handler, completeAuthorizationForScopes(t, handler, verifier, cookie, "openid"), verifier)
	if claims := verifyIDToken(t, runtime, tokens.IDToken); claims["picture"] != nil {
		t.Fatal("picture released without the profile scope")
	}
	discovery := requestHandler(t, handler, http.MethodGet, "/.well-known/openid-configuration", "", nil)
	if !strings.Contains(discovery.Body.String(), `"picture"`) {
		t.Fatal("claims_supported omits picture")
	}

	// A replacement makes the old URL 404 and the cleanup job deletes its object.
	second := upload()
	if second == first {
		t.Fatal("replacement reused the picture id")
	}
	if requestHandler(t, handler, http.MethodGet, "/pictures/"+first, "", nil).Code != http.StatusNotFound {
		t.Fatal("replaced picture is still served")
	}
	waitForObjectDeletion(t, store, first)

	// Only administrators can remove another account's picture.
	adminRemove := "/admin/accounts/" + account.ID + "/picture/remove"
	if response := requestHandler(t, handler, http.MethodPost, adminRemove, "x=1", cookie); response.Code != http.StatusForbidden {
		t.Fatalf("non-administrator removal status = %d", response.Code)
	}
	accountPage := requestHandler(t, handler, http.MethodGet, "/admin/accounts/"+account.ID, "", adminCookie)
	if !strings.Contains(accountPage.Body.String(), adminRemove) || !strings.Contains(accountPage.Body.String(), "oidc@example.com") {
		t.Fatal("account page omits the removal action or the email address")
	}
	if response := requestHandler(t, handler, http.MethodPost, adminRemove, "x=1", adminCookie); response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/admin/accounts/"+account.ID+"?picture_removed=1" {
		t.Fatalf("administrator removal status/location = %d %q %s", response.Code, response.Header().Get("Location"), response.Body.String())
	}
	if requestHandler(t, handler, http.MethodGet, "/pictures/"+second, "", nil).Code != http.StatusNotFound {
		t.Fatal("removed picture is still served")
	}
	waitForObjectDeletion(t, store, second)
	if event, _ := lastAccountEvent(t, runtime, account.ID); event.GetProfilePictureRemoved().GetAdministratorAccountId() != admin.ID {
		t.Fatal("removal event does not record the administrator")
	}
	// The account's activity names the administrator who removed the picture.
	activity := requestHandler(t, handler, http.MethodGet, "/admin/accounts/"+account.ID, "", adminCookie).Body.String()
	if !strings.Contains(activity, "Profile picture removed") || !strings.Contains(activity, `href="/admin/accounts/`+admin.ID+`">an administrator</a>`) {
		t.Fatalf("activity does not name the administrator: %s", activity)
	}

	// Self-service removal, then erasure deletes the current object.
	third := upload()
	if response := requestHandler(t, handler, http.MethodPost, "/account/profile", "preferred_username=picture-person&remove_picture=1", cookie); response.Code != http.StatusSeeOther {
		t.Fatalf("removal status = %d", response.Code)
	}
	waitForObjectDeletion(t, store, third)
	fourth := upload()
	if err := runtime.Accounts.RequestErasure(testContext(t), account.ID, account.AuthenticationVersion, nil); err != nil {
		t.Fatal(err)
	}
	if requestHandler(t, handler, http.MethodGet, "/pictures/"+fourth, "", nil).Code != http.StatusNotFound {
		t.Fatal("erased account's picture is still served")
	}
	waitForObjectDeletion(t, store, fourth)
}

func TestProfilePictureUploadsAreRateLimited(t *testing.T) {
	cfg := embeddedTestConfig(t)
	runtime, cancel, runErrors := startTestRuntime(t, cfg)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "limit@example.com", "a deliberately uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	// Invalid files count too, because each attempt can cost a decode.
	for range pictures.UploadLimit {
		if _, err := runtime.Pictures.Prepare(testContext(t), account.ID, []byte("not an image")); !errors.Is(err, pictures.ErrUnsupportedFormat) {
			t.Fatalf("upload error = %v", err)
		}
	}
	if _, err := runtime.Pictures.Prepare(testContext(t), account.ID, testPNG(t, 8, 8)); !errors.Is(err, pictures.ErrRateLimited) {
		t.Fatalf("upload over the limit error = %v", err)
	}
}
