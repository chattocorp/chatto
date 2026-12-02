//go:build bootstrap

package core

import (
	"net/http"

	"github.com/chattocorp/chatto/cli/internal/core/linkpreview"
)

// newRemoteImageClient returns the development client for remote images. It
// also accepts localhost names that resolve only to loopback addresses, so a
// development server can import provider avatars from local services, such as
// Authling at authling.local.localhost. Other private addresses stay blocked.
// Release builds do not have the bootstrap tag and use the strict client.
func newRemoteImageClient() *http.Client {
	return linkpreview.NewSSRFSafeClientWithLocalhost(remoteImageFetchTimeout)
}
