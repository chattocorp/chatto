//go:build !linux

package testutil

func ephemeralStoreRoot() string { return "" }
