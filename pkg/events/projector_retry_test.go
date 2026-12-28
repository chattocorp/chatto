// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: Apache-2.0

package events

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

var errKeyStoreTimeout = errors.New("key store timeout")

// newRetryProjector returns a two-component projector. Preparation of the
// second component returns the error of prepare, if any.
func newRetryProjector(prepare func() error) (p *Projector, first, second *componentTestModel) {
	first, second = &componentTestModel{}, &componentTestModel{}
	apply := componentIncrementReducer(second, -1)
	projection := NewComponentizedProjection([]string{"evt.>"}, "cohort-v1",
		NewProjectionComponent("first", first, componentIncrementReducer(first, -1)),
		NewProjectionComponent("second", second, EventReducerFunc[int](func(event int, seq uint64) (PreparedMutation, error) {
			if err := prepare(); err != nil {
				return nil, err
			}
			return apply.Prepare(event, seq)
		})),
	)
	return must(NewDecodedPreparedProjector(stubJetStream{}, stubStream{}, projection,
		func([]byte) (DecodedEvent[int], error) { return DecodedEvent[int]{}, nil }, ProjectorOptions{})), first, second
}

func applyRetryEvent(ctx context.Context, p *Projector) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, err := p.applyEvent(ctx, typedDecodedEvent[int]{event: 3, id: "event"}, "evt.test.changed", 7)
		done <- err
	}()
	return done
}

func TestProjectorRetriesRetryableErrorUntilItEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		p, first, second := newRetryProjector(func() error {
			if time.Since(start) < 30*time.Second {
				return Retryable(fmt.Errorf("load key: %w", errKeyStoreTimeout))
			}
			return nil
		})
		done := applyRetryEvent(t.Context(), p)

		time.Sleep(10 * time.Second)
		synctest.Wait()
		// Reads continue on the state before the event.
		if err := p.WithReadBarrier(func(sequence uint64) error {
			if sequence != 0 || first.Value() != 0 || second.Value() != 0 {
				t.Errorf("state during retries = seq %d, values %d and %d, want no change", sequence, first.Value(), second.Value())
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if status := p.Status(); status.Err != nil || status.CurrentOperation != ProjectorRetrying {
			t.Fatalf("status during retries = %#v", status)
		}

		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if waited := time.Since(start); waited > 32*time.Second {
			t.Errorf("event applied after %s, want at most one pause after the outage", waited)
		}
		if p.LastSeq() != 7 || first.Value() != 3 || second.Value() != 3 || p.Status().CurrentOperation != ProjectorIdle {
			t.Fatalf("seq = %d, values = %d and %d, status = %#v, want the event applied once", p.LastSeq(), first.Value(), second.Value(), p.Status())
		}
	})
}

func TestProjectorFailsAfterRetryLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		p, first, _ := newRetryProjector(func() error { return Retryable(errKeyStoreTimeout) })
		if err := <-applyRetryEvent(t.Context(), p); !errors.Is(err, errKeyStoreTimeout) {
			t.Fatalf("applyEvent = %v, want the cause", err)
		}
		if waited := time.Since(start); waited < projectionRetryLimit || waited > projectionRetryLimit+projectionRetryLastPause {
			t.Errorf("failed after %s, want %s", waited, projectionRetryLimit)
		}
		status := p.Status()
		if !errors.Is(status.Err, ErrProjectionFailed) || !errors.Is(status.Err, errKeyStoreTimeout) || status.FailedSeq != 7 || status.LastSeq != 0 || first.Value() != 0 {
			t.Fatalf("status = %#v, value = %d, want failure at seq 7 without change", status, first.Value())
		}
	})
}

func TestProjectorDoesNotRetryOtherErrors(t *testing.T) {
	attempts := 0
	p, _, _ := newRetryProjector(func() error { attempts++; return errKeyStoreTimeout })
	if err := <-applyRetryEvent(t.Context(), p); !errors.Is(err, errKeyStoreTimeout) || attempts != 1 || p.Err() == nil {
		t.Fatalf("applyEvent = %v after %d attempts, Err = %v, want one attempt and failure", err, attempts, p.Err())
	}
}

func TestProjectorStopsRetriesOnShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, _ := newRetryProjector(func() error { return Retryable(errKeyStoreTimeout) })
		ctx, cancel := context.WithCancel(t.Context())
		done := applyRetryEvent(ctx, p)
		time.Sleep(5 * time.Second)
		start := time.Now()
		cancel()
		if err := <-done; err != nil || p.Err() != nil || p.LastSeq() != 0 || time.Since(start) != 0 {
			t.Fatalf("applyEvent = %v after %s, Err = %v, seq = %d, want a prompt stop without failure", err, time.Since(start), p.Err(), p.LastSeq())
		}
	})
}

func TestRetryableKeepsNilAndCause(t *testing.T) {
	if Retryable(nil) != nil {
		t.Error("Retryable(nil) is not nil")
	}
	if err := Retryable(errKeyStoreTimeout); !errors.Is(err, errKeyStoreTimeout) || err.Error() != errKeyStoreTimeout.Error() {
		t.Errorf("Retryable = %v, want the cause unchanged", err)
	}
}
