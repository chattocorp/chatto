package testutil

import (
	"os"
	"syscall"
)

// Prefer tmpfs for short-lived servers. JetStream still uses its file store,
// but creating and deleting the streams for each test costs less. Respect an
// explicit TMPDIR and avoid small shared memory mounts in containers.
// If the process is killed before cleanup, remove its chatto-nats-* directory
// from /dev/shm to reclaim the space.
func ephemeralStoreRoot() string {
	const root = "/dev/shm"
	const minFree = 512 << 20 // Leave room for concurrent test packages.
	var stat syscall.Statfs_t
	if os.Getenv("TMPDIR") != "" || syscall.Statfs(root, &stat) != nil ||
		stat.Bavail*uint64(stat.Bsize) < minFree {
		return ""
	}
	return root
}
