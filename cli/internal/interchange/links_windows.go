package interchange

import "os"

// Reject files when this directory reader cannot verify their link count.
func singleLink(os.FileInfo) bool { return false }
