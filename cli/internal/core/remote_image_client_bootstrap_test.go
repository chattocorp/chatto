//go:build bootstrap && !test_endpoints

package core

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDevelopmentRemoteImageClientAcceptsLocalhostOnly(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	client := newRemoteImageClient()

	response, err := client.Get(strings.Replace(server.URL, "127.0.0.1", "authling.local.localhost", 1))
	if err != nil {
		t.Fatalf("the development client refused a localhost name: %v", err)
	}
	_ = response.Body.Close()

	// A loopback IP literal is not a localhost name and stays blocked.
	if response, err := client.Get(server.URL); err == nil {
		_ = response.Body.Close()
		t.Fatal("the development client fetched from a loopback IP literal")
	}
}
