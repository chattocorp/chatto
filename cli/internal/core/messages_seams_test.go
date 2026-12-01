package core

import (
	"context"
	"time"
)

// Test seams for message commands. Each installer sets a hook that the
// production command reads; production code never sets these hooks.

// withPostMessageAttemptPrepared installs a package-private test hook after
// source-time mention resolution but before the guarded append. It lets
// concurrency tests deterministically force an OCC retry at that exact
// boundary without exposing another production API.
func withPostMessageAttemptPrepared(hook func(context.Context) error) PostMessageOption {
	return func(options *postMessageOptions) {
		options.messageAttemptPrepared = hook
	}
}

// withEditMessageCommitAuthorization adds an operation-level check inside
// every OCC attempt. The built-in message policy still runs first; this hook is
// package-private so tests can deterministically place a concurrent authority
// change between that decision and the append.
func withEditMessageCommitAuthorization(authorize func(context.Context) error) EditMessageOption {
	return func(options *editMessageOptions) {
		options.commitAuthorize = authorize
	}
}

func withEditMessageClock(now func() time.Time) EditMessageOption {
	return func(options *editMessageOptions) {
		options.now = now
	}
}
