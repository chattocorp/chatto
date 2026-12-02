//go:build !bootstrap

package core

import (
	"net/http"

	"github.com/chattocorp/chatto/cli/internal/core/linkpreview"
)

// newRemoteImageClient returns the release client for remote images. It
// refuses loopback and private addresses, including localhost names, so a
// remote image URL cannot reach services on the server's own network.
func newRemoteImageClient() *http.Client {
	return linkpreview.NewSSRFSafeClient(remoteImageFetchTimeout)
}
