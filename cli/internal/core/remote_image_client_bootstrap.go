//go:build bootstrap && !test_endpoints

package core

import (
	"net/http"

	"github.com/chattocorp/chatto/cli/internal/core/linkpreview"
)

// newRemoteImageClient returns the development client for remote images. It
// also accepts localhost names that resolve only to loopback addresses, so a
// development server can import provider avatars from local services, such as
// Authling at authling.local.localhost. Other private addresses stay blocked.
// Release builds do not have the bootstrap tag and use the strict client;
// test builds keep it too, see remote_image_client.go.
func newRemoteImageClient() *http.Client {
	return linkpreview.NewSSRFSafeClientWithLocalhost(remoteImageFetchTimeout)
}
