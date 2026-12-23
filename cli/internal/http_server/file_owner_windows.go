package http_server

import "os"

// Windows file metadata does not expose Unix user and group IDs.
func fileOwnerIDs(os.FileInfo) (uint32, uint32, bool) {
	return 0, 0, false
}
