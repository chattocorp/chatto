package http_server

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestValidateTrustedProxiesRejectsInvalidEntries(t *testing.T) {
	for _, entry := range []string{"proxy.internal", "::ffff:0.0.0.0/80"} {
		if err := validateTrustedProxies([]string{entry}); err == nil {
			t.Fatalf("validateTrustedProxies accepted %q", entry)
		}
	}
}

func TestTrustedProxiesAcceptIPv4MappedEntries(t *testing.T) {
	if err := validateTrustedProxies([]string{"::ffff:192.0.2.0/120", "::ffff:198.51.100.10", "10.0.0.0/8", "192.0.2.10"}); err != nil {
		t.Fatal(err)
	}

	router := gin.New()
	if err := router.SetTrustedProxies([]string{"::ffff:192.0.2.0/120"}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "[::ffff:192.0.2.25]:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.20")
	c := gin.CreateTestContextOnly(httptest.NewRecorder(), router)
	c.Request = req
	if got := c.ClientIP(); got != "203.0.113.20" {
		t.Fatalf("Gin ClientIP = %q, want forwarded client through same mapped proxy", got)
	}
}
