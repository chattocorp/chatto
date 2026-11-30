package core

import (
	"context"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"time"

	"github.com/chattocorp/chatto/pkg/events"
)

// maxMutationAttempts is how many times a command runs its decision when
// other writers change the state that it guards.
const maxMutationAttempts = 5

// retryOnConflict runs attempt until it does not end in an OCC conflict.
//
// attempt makes one complete try of a command: it reads the current state,
// authorizes and validates the command against that state, builds the facts,
// and appends them with their OCC guards. It does all of this again on each
// call. Thus a retry decides from the intent of the command and never replays
// facts that an earlier try built for older state. The argument of attempt is
// the number of conflicts so far.
//
// When attempt returns an error that wraps events.ErrConflict,
// retryOnConflict calls afterConflict, waits a short time that grows with
// each conflict, and calls attempt again. afterConflict can be nil. A model
// uses it to wait until its projection has the write that caused the
// conflict. afterConflict and the wait run only before another attempt:
// after the last conflict, retryOnConflict returns the exhaustion error at
// once. An attempt can mark a conflict error with stopRetry; then
// retryOnConflict does not retry and returns the error that stopRetry got.
// Every other result of attempt, success included, ends the command with that
// result.
//
// name identifies the command in the error that reports too many conflicts.
// That error wraps events.ErrConflict.
func retryOnConflict[T any](
	ctx context.Context,
	name string,
	afterConflict func(context.Context) error,
	attempt func(conflicts int) (T, error),
) (T, error) {
	var zero T
	for conflicts := range maxMutationAttempts {
		result, err := attempt(conflicts)
		if stopped, ok := errors.AsType[*stoppedRetryError](err); ok {
			return result, stopped.err
		}
		if !errors.Is(err, events.ErrConflict) {
			return result, err
		}
		if conflicts == maxMutationAttempts-1 {
			break
		}
		if afterConflict != nil {
			if err := afterConflict(ctx); err != nil {
				return zero, err
			}
		}
		if err := waitBeforeConflictRetry(ctx, conflicts); err != nil {
			return zero, err
		}
	}
	return zero, fmt.Errorf("%s: OCC retry exhausted after %d attempts: %w", name, maxMutationAttempts, events.ErrConflict)
}

// waitBeforeConflictRetry waits 1, 2, 4, and then 8 milliseconds, each with up
// to 5 milliseconds of jitter. The jitter keeps writers that conflicted with
// each other from trying again at the same time.
func waitBeforeConflictRetry(ctx context.Context, conflicts int) error {
	timer := time.NewTimer(time.Duration(1<<conflicts)*time.Millisecond + mrand.N(5*time.Millisecond))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// stopRetry marks err so that retryOnConflict returns it without a retry.
//
// Only the OCC-guarded append of an attempt decides whether the command runs
// again. Use stopRetry on every other return of an attempt whose error can
// wrap events.ErrConflict, for example a stable-input authorization that did
// not become stable, or another command with its own retry. stopRetry(nil)
// returns nil.
func stopRetry(err error) error {
	if err == nil {
		return nil
	}
	return &stoppedRetryError{err: err}
}

// stoppedRetryError carries an error that retryOnConflict returns unchanged.
// It never leaves retryOnConflict.
type stoppedRetryError struct {
	err error
}

func (e *stoppedRetryError) Error() string { return e.err.Error() }

func (e *stoppedRetryError) Unwrap() error { return e.err }
