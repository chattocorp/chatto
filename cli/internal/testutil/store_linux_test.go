package testutil

import (
	"syscall"
	"testing"
)

func TestEphemeralStorePrefersSharedMemory(t *testing.T) {
	t.Setenv("TMPDIR", "")
	var stat syscall.Statfs_t
	if err := syscall.Statfs("/dev/shm", &stat); err != nil {
		t.Skip(err)
	}
	if stat.Bavail*uint64(stat.Bsize) < 512<<20 {
		t.Skip("less than 512 MiB free in /dev/shm")
	}
	if got := ephemeralStoreRoot(); got != "/dev/shm" {
		t.Fatalf("expected /dev/shm, got %q", got)
	}
}
