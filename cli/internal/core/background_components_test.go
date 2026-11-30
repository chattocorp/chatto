package core

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBackgroundComponentStart(t *testing.T) {
	failure := errors.New("consumer is gone")
	canceled := fmt.Errorf("pull: %w", context.Canceled)
	tests := []struct {
		name     string
		result   error
		optional bool
		want     error
		message  string
	}{
		{name: "clean return"},
		{name: "failure names the component", result: failure, want: failure, message: "bot webhooks: consumer is gone"},
		{name: "cancellation is returned unchanged", result: canceled, want: context.Canceled, message: canceled.Error()},
		{name: "optional failure does not stop the core", result: failure, optional: true},
		{name: "optional cancellation is returned unchanged", result: canceled, optional: true, want: context.Canceled, message: canceled.Error()},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			component := backgroundComponent{
				name:     "bot webhooks",
				run:      func(context.Context) error { return test.result },
				optional: test.optional,
			}
			err := component.start(context.Background())
			if test.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, test.want)
			require.EqualError(t, err, test.message)
		})
	}
}
