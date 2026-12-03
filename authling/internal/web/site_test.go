package web

import (
	"context"
	"html"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/chattocorp/chatto/authling/internal/accounts"
	"github.com/chattocorp/chatto/authling/internal/config"
	"github.com/chattocorp/chatto/authling/internal/oidcprovider"
	"golang.org/x/image/font/opentype"
)

func TestSiteSettingsAreLocalToEachHandler(t *testing.T) {
	first := Handler(Dependencies{Site: config.SiteConfig{Name: "chatto.id", Description: "Your account for Chatto."}})
	second := Handler(Dependencies{Site: config.SiteConfig{Name: "Other accounts"}})
	for _, test := range []struct {
		handler http.Handler
		name    string
	}{{first, "chatto.id"}, {second, "Other accounts"}, {first, "chatto.id"}} {
		for _, path := range []string{"/login", "/signup", "/password-reset"} {
			response := httptest.NewRecorder()
			test.handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), test.name) {
				t.Fatalf("%s did not use site name", path)
			}
			if strings.Contains(response.Body.String(), "Authling") {
				t.Fatalf("%s exposes software branding", path)
			}
		}
	}
	handler := Handler(Dependencies{PublicURL: "https://accounts.example.com:8443"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "https://accounts.example.com:8443/login", nil))
	if !strings.Contains(response.Body.String(), "<title>Sign in · accounts.example.com</title>") {
		t.Fatal("missing configured hostname fallback")
	}
}

func TestSiteCopyIsEscapedAcrossBrowserPages(t *testing.T) {
	site := config.SiteConfig{Name: `Accounts <script>alert(1)</script>`, Description: `Description " onload="alert(1)`}
	ctx := context.WithValue(t.Context(), siteContextKey{}, site)
	for name, page := range map[string]templ.Component{
		"login": loginPage("", "", "", ""), "signup": signupPage("", "", ""),
		"password reset": newPasswordPage("", "", 10, ""),
		"email change":   emailChangePage(""), "email confirmation": emailChangeConfirmPage("", ""),
		"password change": passwordChangePage("", 10),
		"account":         accountPage(accountPageData{accountID: "acc_test"}),
		"consent":         consentPage(oidcprovider.ConsentRequest{ClientName: "Example app"}, "", "acc_test", accounts.Profile{}),
		"delete":          deleteAccountPage(""), "deleted": accountDeletedPage(),
	} {
		t.Run(name, func(t *testing.T) {
			var body strings.Builder
			if err := page.Render(ctx, &body); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(body.String(), "<script>") || strings.Contains(body.String(), `content="Description "`) {
				t.Fatal("site text escaped its HTML context")
			}
			if !strings.Contains(body.String(), html.EscapeString(site.Name)) {
				t.Fatal("missing escaped site name")
			}
			if strings.Contains(body.String(), "Authling") {
				t.Fatal("software name remains in browser copy")
			}
			if name == "consent" && !strings.Contains(body.String(), "Example app") {
				t.Fatal("branding replaced the connected app name")
			}
		})
	}
}

func TestOpenGraphUsesOnlyPublicSiteSettings(t *testing.T) {
	const origin = "https://accounts.example:8443"
	for _, test := range []struct{ name, description, wantName string }{
		{"North & South", "Your <account>", "North &amp; South"},
		{"", "", "accounts.example"},
	} {
		h := Handler(Dependencies{PublicURL: origin + "/", Site: config.SiteConfig{Name: test.name, Description: test.description}})
		response := httptest.NewRecorder()
		h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, origin+"/login?state=private", nil))
		body := response.Body.String()
		for property, want := range map[string]string{
			"og:type": "website", "og:title": test.wantName, "og:site_name": test.wantName,
			"og:url": origin + "/", "og:image": origin + previewImagePath, "og:image:alt": test.wantName,
		} {
			if !strings.Contains(body, `property="`+property+`" content="`+want+`"`) {
				t.Errorf("missing %s with value %q", property, want)
			}
		}
		if test.description == "" {
			if strings.Contains(body, `property="og:description"`) {
				t.Error("empty preview description")
			}
		} else if !strings.Contains(body, `property="og:description" content="Your &lt;account&gt;"`) {
			t.Error("missing escaped description")
		}
		response = httptest.NewRecorder()
		h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, origin+previewImagePath, nil))
		revalidation := httptest.NewRequest(http.MethodGet, origin+previewImagePath, nil)
		revalidation.Header.Set("If-None-Match", response.Header().Get("ETag"))
		cached := httptest.NewRecorder()
		h.ServeHTTP(cached, revalidation)
		if response.Header().Get("ETag") == "" || cached.Code != http.StatusNotModified || cached.Body.Len() != 0 {
			t.Fatalf("revalidation response %d with %d bytes", cached.Code, cached.Body.Len())
		}
		card, err := jpeg.Decode(response.Body)
		if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "image/jpeg" || err != nil {
			t.Fatalf("image response %d: %v", response.Code, err)
		}
		if card.Bounds().Dx() != 1200 || card.Bounds().Dy() != 630 {
			t.Fatalf("unexpected preview size %v", card.Bounds())
		}
	}
}

func TestPreviewLinesBreakHostnames(t *testing.T) {
	typeface, err := opentype.Parse(previewFont)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(typeface, &opentype.FaceOptions{Size: 72, DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()
	got := previewLines(face, "login.example-community.org")
	if want := []string{"login.example-", "community.org"}; !slices.Equal(got, want) {
		t.Fatalf("lines %q, want %q", got, want)
	}
}
