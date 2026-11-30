package core

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/chattocorp/chatto/pkg/events"
)

func TestRetryOnConflict(t *testing.T) {
	conflict := fmt.Errorf("append: %w", events.ErrConflict)
	rejected := errors.New("rejected")
	projectionFailed := errors.New("projection failed")

	tests := []struct {
		name string
		// results is the error of each attempt in order. Nil is success.
		results         []error
		afterConflict   func(context.Context) error
		wantAttempts    int
		wantAfterCalls  int
		wantErr         error
		wantExhausted   bool
		cancelInAttempt int
	}{
		{name: "success on the first attempt", results: []error{nil}, wantAttempts: 1},
		{name: "a conflict runs the decision again", results: []error{conflict, conflict, nil}, wantAttempts: 3, wantAfterCalls: 2},
		{name: "another error ends the command", results: []error{conflict, rejected}, wantAttempts: 2, wantAfterCalls: 1, wantErr: rejected},
		{
			name:         "conflicts on every attempt",
			results:      []error{conflict, conflict, conflict, conflict, conflict, nil},
			wantAttempts: maxMutationAttempts, wantAfterCalls: maxMutationAttempts - 1,
			wantErr: events.ErrConflict, wantExhausted: true,
		},
		{
			name:    "an error after a conflict ends the command",
			results: []error{conflict, nil},
			afterConflict: func(context.Context) error {
				return projectionFailed
			},
			wantAttempts: 1, wantAfterCalls: 1, wantErr: projectionFailed,
		},
		{
			name:    "a cancelled context ends the wait",
			results: []error{conflict, nil}, cancelInAttempt: 1,
			wantAttempts: 1, wantAfterCalls: 1, wantErr: context.Canceled,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			attempts, afterCalls := 0, 0
			afterConflict := func(ctx context.Context) error {
				afterCalls++
				if test.afterConflict != nil {
					return test.afterConflict(ctx)
				}
				return nil
			}
			result, err := retryOnConflict(ctx, "test command", afterConflict, func(conflicts int) (string, error) {
				if conflicts != attempts {
					t.Fatalf("attempt got %d conflicts, want %d", conflicts, attempts)
				}
				attempts++
				if attempts == test.cancelInAttempt {
					cancel()
				}
				if err := test.results[attempts-1]; err != nil {
					return "", err
				}
				return "committed", nil
			})
			if attempts != test.wantAttempts || afterCalls != test.wantAfterCalls {
				t.Fatalf("attempts = %d, afterConflict calls = %d; want %d and %d", attempts, afterCalls, test.wantAttempts, test.wantAfterCalls)
			}
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("error = %v, want %v", err, test.wantErr)
			}
			if test.wantErr == nil && result != "committed" {
				t.Fatalf("result = %q, want the result of the successful attempt", result)
			}
			if exhausted := err != nil && errors.Is(err, events.ErrConflict) && err != conflict; exhausted != test.wantExhausted {
				t.Fatalf("exhausted = %v, want %v (error %v)", exhausted, test.wantExhausted, err)
			}
		})
	}
}

func TestRetryOnConflictWithoutAfterConflict(t *testing.T) {
	attempts := 0
	_, err := retryOnConflict(context.Background(), "test command", nil, func(int) (struct{}, error) {
		attempts++
		if attempts == 1 {
			return struct{}{}, events.ErrConflict
		}
		return struct{}{}, nil
	})
	if err != nil || attempts != 2 {
		t.Fatalf("attempts = %d, error = %v; want 2 attempts and no error", attempts, err)
	}
}

func TestRetryOnConflictStopRetry(t *testing.T) {
	stopped := fmt.Errorf("stable authorization: %w", events.ErrConflict)
	attempts, afterCalls := 0, 0
	result, err := retryOnConflict(context.Background(), "test command", func(context.Context) error {
		afterCalls++
		return nil
	}, func(int) (string, error) {
		attempts++
		return "partial", stopRetry(stopped)
	})
	if attempts != 1 || afterCalls != 0 {
		t.Fatalf("attempts = %d, afterConflict calls = %d; want 1 and 0", attempts, afterCalls)
	}
	if err != stopped {
		t.Fatalf("error = %v, want the error passed to stopRetry", err)
	}
	if !errors.Is(err, events.ErrConflict) {
		t.Fatalf("error = %v, want it to wrap events.ErrConflict", err)
	}
	if result != "partial" {
		t.Fatalf("result = %q, want the result of the stopped attempt", result)
	}
	if stopRetry(nil) != nil {
		t.Fatal("stopRetry(nil) is not nil")
	}
}
