//go:build !bootstrap || test_endpoints

package core

import (
	"net/http"

	"github.com/chattocorp/chatto/cli/internal/core/linkpreview"
)

// newRemoteImageClient returns the release client for remote images. It
// refuses loopback and private addresses, including localhost names, so a
// remote image URL cannot reach services on the server's own network. Test
// builds (test_endpoints) use it too: that tag lets it reach loopback mock
// servers, including IP literals, which the development client refuses.
func newRemoteImageClient() *http.Client {
	return linkpreview.NewSSRFSafeClient(remoteImageFetchTimeout)
}
