package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/log"
	"github.com/chattocorp/chatto/cli/internal/runtimeunit"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
)

type failingRuntimeUnit struct {
	runs atomic.Int32
}

func (*failingRuntimeUnit) Name() string { return "failing" }
func (u *failingRuntimeUnit) Run(context.Context, runtimeunit.Env) error {
	u.runs.Add(1)
	return errors.New("unit failed")
}

func TestEffectiveLogFormat(t *testing.T) {
	tests := []struct {
		name             string
		configuredFormat string
		outputIsTerminal bool
		want             string
	}{
		{name: "auto uses text on terminal", configuredFormat: "auto", outputIsTerminal: true, want: "text"},
		{name: "auto uses json off terminal", configuredFormat: "auto", outputIsTerminal: false, want: "json"},
		{name: "empty defaults to auto text on terminal", configuredFormat: "", outputIsTerminal: true, want: "text"},
		{name: "empty defaults to auto json off terminal", configuredFormat: "", outputIsTerminal: false, want: "json"},
		{name: "explicit text", configuredFormat: "text", outputIsTerminal: false, want: "text"},
		{name: "explicit json", configuredFormat: "json", outputIsTerminal: true, want: "json"},
		{name: "explicit logfmt", configuredFormat: "logfmt", outputIsTerminal: true, want: "logfmt"},
		{name: "case insensitive", configuredFormat: "JSON", outputIsTerminal: false, want: "json"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := effectiveLogFormat(tt.configuredFormat, tt.outputIsTerminal); got != tt.want {
				t.Fatalf("effectiveLogFormat() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestShouldPrintBannerOnlyForTextLogs(t *testing.T) {
	if !shouldPrintBanner("text", false) {
		t.Fatal("expected text logs to print banner")
	}
	if shouldPrintBanner("json", true) {
		t.Fatal("expected json logs to suppress banner")
	}
	if shouldPrintBanner("auto", false) {
		t.Fatal("expected auto logs off terminal to suppress banner")
	}
}

func TestOptionalRuntimeUnitFailureRestartsWithoutStoppingServer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	unit := &failingRuntimeUnit{}
	done := make(chan error, 1)
	go func() {
		done <- superviseOptionalRuntimeUnit(ctx, runtimeunit.Env{
			Logger: log.New(io.Discard),
		}, unit, func(int) time.Duration { return time.Millisecond })
	}()

	deadline := time.Now().Add(time.Second)
	for unit.runs.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if unit.runs.Load() < 2 {
		t.Fatal("optional runtime unit was not restarted")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("superviseOptionalRuntimeUnit() = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("optional runtime unit supervisor did not stop after cancellation")
	}
}

func TestOptionalRuntimeUnitRetryDelayIsCapped(t *testing.T) {
	tests := []struct {
		attempt int
		want    time.Duration
	}{
		{attempt: 1, want: time.Second},
		{attempt: 2, want: 2 * time.Second},
		{attempt: 5, want: 16 * time.Second},
		{attempt: 6, want: 30 * time.Second},
		{attempt: 20, want: 30 * time.Second},
	}
	for _, test := range tests {
		if got := optionalRuntimeUnitRetryDelay(test.attempt); got != test.want {
			t.Errorf("optionalRuntimeUnitRetryDelay(%d) = %s, want %s", test.attempt, got, test.want)
		}
	}
}

func TestCloseNATSConnectionWaitsForDrainToComplete(t *testing.T) {
	ns, _ := testutil.StartNATS(t)

	nc, err := nats.Connect(
		nats.DefaultURL,
		nats.InProcessServer(ns),
		nats.DrainTimeout(200*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("connect to nats: %v", err)
	}
	t.Cleanup(nc.Close)

	callbackStarted := make(chan struct{})
	unblockCallback := make(chan struct{})

	_, err = nc.Subscribe("drain.wait", func(*nats.Msg) {
		close(callbackStarted)
		<-unblockCallback
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if err := nc.Flush(); err != nil {
		t.Fatalf("flush subscription: %v", err)
	}
	if err := nc.Publish("drain.wait", []byte("pending")); err != nil {
		t.Fatalf("publish: %v", err)
	}

	select {
	case <-callbackStarted:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for subscription callback to start")
	}

	drainReturned := make(chan struct{})
	go func() {
		runtimeunit.CloseNATSConnection(nc)
		close(drainReturned)
	}()

	select {
	case <-drainReturned:
		t.Fatal("closeNATSConnection returned before NATS drain completed")
	case <-time.After(50 * time.Millisecond):
	}

	close(unblockCallback)

	select {
	case <-drainReturned:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for closeNATSConnection to return")
	}
	if !nc.IsClosed() {
		t.Fatal("expected NATS connection to be closed after drain")
	}
}

// startupCore holds one startup step open until the service fails or the
// caller requests shutdown.
type startupCore struct {
	step    string
	entered chan struct{}
	stopped chan struct{}
	failure error
	signal  context.CancelFunc
}

func (c *startupCore) Run(ctx context.Context) error {
	defer close(c.stopped)
	select {
	case <-c.entered:
		if c.failure != nil {
			return c.failure
		}
		c.signal()
	case <-ctx.Done():
	}
	<-ctx.Done()
	return fmt.Errorf("stop core: %w", ctx.Err())
}

func (c *startupCore) wait(ctx context.Context, step string) error {
	if c.step != step {
		return nil
	}
	close(c.entered)
	<-ctx.Done()
	return ctx.Err()
}

func (c *startupCore) WaitForBoot(ctx context.Context) error {
	return c.wait(ctx, "boot")
}

func (c *startupCore) SeedDefaultRooms(ctx context.Context) error {
	return c.wait(ctx, "seed")
}

func TestRunServerServices(t *testing.T) {
	failure := errors.New("projector failed")
	setupErr := errors.New("HTTP setup failed")
	for _, tc := range []struct {
		name, step              string
		coreErr, setupErr, want error
	}{
		{"failure before boot", "boot", failure, nil, failure},
		{"failure during seeding", "seed", failure, nil, failure},
		{"failure after boot", "serve", failure, nil, failure},
		{"client canceled", "serve", context.Canceled, nil, context.Canceled},
		{"wrapped client cancellation", "boot", fmt.Errorf("consumer: %w", context.Canceled), nil, context.Canceled},
		{"setup failed", "serve", nil, setupErr, setupErr},
		{"signal during boot", "boot", nil, nil, nil},
		{"signal after boot", "serve", nil, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			parent, signal := context.WithCancel(ctx)
			defer signal()
			c := &startupCore{
				step: tc.step, entered: make(chan struct{}), stopped: make(chan struct{}),
				failure: tc.coreErr, signal: signal,
			}
			err := runServerServices(parent, c, func() {}, func(ctx context.Context, g *errgroup.Group) error {
				if tc.setupErr != nil {
					// An optional unit can already be running when HTTP setup fails.
					g.Go(func() error {
						<-ctx.Done()
						return ctx.Err()
					})
					return tc.setupErr
				}
				// HTTP shutdown succeeds. Core returns a wrapped cancellation.
				_ = c.wait(ctx, "serve")
				return nil
			})
			require.NoError(t, ctx.Err())
			var logs bytes.Buffer
			code := serverExitCode(parent, err, log.New(&logs))
			if tc.want == nil {
				require.Zero(t, code)
				require.Empty(t, logs.String())
			} else {
				require.ErrorIs(t, err, tc.want)
				require.Equal(t, 1, code)
				require.Equal(t, 1, strings.Count(logs.String(), tc.want.Error()))
			}
			select {
			case <-c.stopped:
			default:
				t.Fatal("returned before core stopped")
			}
		})
	}
}

func TestServerExitCodeRedactsConnectionDetails(t *testing.T) {
	var logs bytes.Buffer
	err := errors.New("connect nats://example:private@localhost:4222?key=hidden: dial tcp 192.0.2.1:4222: refused")
	require.Equal(t, 1, serverExitCode(t.Context(), err, log.New(&logs)))
	require.Contains(t, logs.String(), "refused")
	for _, value := range []string{"example", "private", "hidden", "192.0.2.1"} {
		require.NotContains(t, logs.String(), value)
	}
}
