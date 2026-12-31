package core

import (
	"context"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
)

const (
	natsRecoveryProbeTimeout  = 5 * time.Second
	natsRecoveryRetryWait     = 250 * time.Millisecond
	natsRecoveryPollInterval  = 250 * time.Millisecond
	natsRecoveryLivenessLimit = 5 * time.Minute
)

const (
	natsRecoveryStarting int32 = iota
	natsRecoveryReady
	natsRecoveryInProgress
)

type natsRecoveryAttempt struct {
	reconnects uint64
	cancel     context.CancelFunc
	done       <-chan error // nil disables the select case between attempts
}

func (a *natsRecoveryAttempt) stop() {
	if a.cancel != nil {
		a.cancel()
		*a = natsRecoveryAttempt{}
	}
}

// runNATSRecovery turns a NATS transport reconnect into an application-level
// recovery boundary. Core NATS subscriptions and JetStream consumers recover
// through the SDK, but realtime clients must reconnect across the unobservable
// gap and serving readiness must wait for local projections to catch up.
func (c *ChattoCore) runNATSRecovery(ctx context.Context, statuses <-chan nats.Status, rebuild func(context.Context) error) error {
	ticker := time.NewTicker(natsRecoveryPollInterval)
	defer ticker.Stop()

	var attempt natsRecoveryAttempt
	defer attempt.stop()
	suspended := false

	for {
		var interrupted, closed, finished bool
		var result error
		select {
		case <-ctx.Done():
			return ctx.Err()
		case status, ok := <-statuses:
			if !ok {
				if err := ctx.Err(); err != nil {
					return err
				}
				return fmt.Errorf("NATS connection status listener stopped")
			}
			interrupted = status == nats.DISCONNECTED || status == nats.RECONNECTING
			closed = status == nats.CLOSED
		case result, finished = <-attempt.done:
		case <-ticker.C:
		}

		// Reconcile every wake-up against the live connection, including a
		// successful rebuild. Fast reconnects can coalesce status events.
		if err := ctx.Err(); err != nil {
			return err
		}
		if closed || c.nc.IsClosed() {
			c.suspendForNATSRecovery()
			return fmt.Errorf("NATS connection permanently closed")
		}
		connected := !interrupted && c.nc.IsConnected()
		reconnects := c.nc.Stats().Reconnects
		expected := c.natsRecoveredReconnects.Load()
		if attempt.done != nil {
			expected = attempt.reconnects
		}

		// A queued disconnect still invalidates the attempt even if NATS
		// is already connected and boot has recorded the new counter.
		if !connected || reconnects != expected {
			if !suspended {
				c.logger.Warn("NATS continuity lost; suspending readiness and realtime delivery")
			}
			// Don't clear the cache again on each tick of the same outage.
			if interrupted || !suspended || attempt.done != nil {
				attempt.stop()
				c.suspendForNATSRecovery()
				suspended = true
			}
		} else if finished {
			attempt.stop()
			if result == nil {
				c.resumeAfterNATSRecovery(reconnects)
				suspended = false
			}
		}

		if !suspended || attempt.done != nil || !connected {
			continue
		}
		// Only this attempt can send to done. A cancelled worker can finish
		// without blocking or delivering its result to a later attempt.
		recoveryCtx, cancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		attempt = natsRecoveryAttempt{reconnects: reconnects, cancel: cancel, done: done}
		go func() { done <- rebuild(recoveryCtx) }()
	}
}

func (c *ChattoCore) suspendForNATSRecovery() {
	previous := c.natsRecoveryState.Swap(natsRecoveryInProgress)
	if previous != natsRecoveryInProgress {
		c.natsRecoveryStartedAt.CompareAndSwap(0, time.Now().UnixNano())
	}
	if c.eventReader != nil {
		// A reconnect can expose a recreated stream with reused sequence
		// numbers. Discard records from the previous continuity generation.
		c.eventReader.Clear()
	}
	if c.myEventsModel != nil && c.myEventsModel.hub != nil {
		c.myEventsModel.hub.quarantine("NATS connection interrupted")
	}
}

func (c *ChattoCore) resumeAfterNATSRecovery(reconnects uint64) {
	if c.myEventsModel != nil && c.myEventsModel.hub != nil {
		c.myEventsModel.hub.beginGeneration()
	}
	c.natsRecoveredReconnects.Store(reconnects)
	c.natsRecoveryState.Store(natsRecoveryReady)
	c.natsRecoveryStartedAt.Store(0)
}

// requestResync waits for the watch owner to accept and finish a rebuild.
// Its single reply must never block the owner if recovery is cancelled.
func requestResync(ctx context.Context, requests chan<- chan error) error {
	done := make(chan error, 1)
	select {
	case requests <- done:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

type natsRecoveryStep struct {
	name    string
	timeout time.Duration
	run     func(context.Context) error
}

func (c *ChattoCore) recoverNATSGeneration(ctx context.Context) error {
	return c.runNATSRecoverySteps(ctx, []natsRecoveryStep{
		{"RUNTIME_STATE", natsRecoveryProbeTimeout, c.runtimeStateReady},
		{"EVT", natsRecoveryProbeTimeout, func(ctx context.Context) error {
			_, err := c.currentEventStreamInfo(ctx)
			return err
		}},
		{"MEMORY_CACHE", natsRecoveryProbeTimeout, func(ctx context.Context) error {
			_, err := c.js.CreateOrUpdateKeyValue(ctx, memoryCacheConfig(c.config))
			return err
		}},
		{"projections", 0, c.WaitForProjectionsCurrent},
		{"message UI", 0, c.messageUI.resynchronize},
		{"read state", 0, c.readStateModel.Resync},
		{"notifications", 0, c.notificationOccurrences.Resync},
		{"presence", 0, c.presenceModel.Resync},
	})
}

// Only the NATS probes have short deadlines. A watch rebuild runs in its
// owner goroutine. Timing out its waiter and submitting another request would
// discard a successful rebuild. A new connection cancels the whole generation.
func (c *ChattoCore) runNATSRecoverySteps(ctx context.Context, steps []natsRecoveryStep) error {
	started := time.Now()
	for _, step := range steps {
		begin := time.Now()
		for attempt := 1; ; attempt++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			var err error
			if step.timeout > 0 {
				probe, cancel := context.WithTimeout(ctx, step.timeout)
				err = step.run(probe)
				cancel()
			} else {
				slow := time.AfterFunc(30*time.Second, func() {
					c.logger.Warn("NATS recovery step still running", "step", step.name, "duration", time.Since(begin))
				})
				err = step.run(ctx)
				slow.Stop()
			}
			if err == nil {
				c.logger.Debug("NATS recovery step complete", "step", step.name, "duration", time.Since(begin), "attempts", attempt)
				break
			}
			if attempt == 1 || attempt%10 == 0 {
				c.logger.Warn("NATS recovery step failed", "step", step.name, "attempt", attempt, "error", err)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(natsRecoveryRetryWait):
			}
		}
	}
	c.logger.Info("NATS recovery complete", "duration", time.Since(started))
	return ctx.Err()
}

// NATSRecoveryLivenessError reports recovery that has exceeded the grace
// period in which keeping this process alive is more useful than replacing it.
func (c *ChattoCore) NATSRecoveryLivenessError(now time.Time) error {
	startedAt := c.natsRecoveryStartedAt.Load()
	if startedAt == 0 || now.Sub(time.Unix(0, startedAt)) < natsRecoveryLivenessLimit {
		return nil
	}
	return fmt.Errorf("NATS recovery exceeded %s", natsRecoveryLivenessLimit)
}
