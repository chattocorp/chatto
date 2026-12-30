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

type natsRecoveryResult struct {
	generation uint64
	err        error
}

// runNATSRecovery turns a NATS transport reconnect into an application-level
// recovery boundary. Core NATS subscriptions and JetStream consumers recover
// through the SDK, but realtime clients must reconnect across the unobservable
// gap and serving readiness must wait for local projections to catch up.
func (c *ChattoCore) runNATSRecovery(ctx context.Context, statuses <-chan nats.Status) error {
	ticker := time.NewTicker(natsRecoveryPollInterval)
	defer ticker.Stop()

	results := make(chan natsRecoveryResult, 1)
	continuityLost := false
	var generation, recoveringReconnects uint64
	var recoveryCancel context.CancelFunc

	suspend := func() {
		if !continuityLost || recoveryCancel != nil {
			generation++
		}
		continuityLost = true
		if recoveryCancel != nil {
			recoveryCancel()
			recoveryCancel = nil
		}
		c.suspendForNATSRecovery()
	}
	startRecovery := func() {
		if !continuityLost || recoveryCancel != nil || !c.nc.IsConnected() {
			return
		}
		recoveryCtx, cancel := context.WithCancel(ctx)
		recoveryCancel = cancel
		recoveringReconnects = c.nc.Stats().Reconnects
		workerGeneration := generation
		go func() {
			err := c.recoverNATSGeneration(recoveryCtx)
			select {
			case results <- natsRecoveryResult{generation: workerGeneration, err: err}:
			case <-ctx.Done():
			}
		}()
	}

	for {
		select {
		case <-ctx.Done():
			if recoveryCancel != nil {
				recoveryCancel()
			}
			return ctx.Err()
		case status, ok := <-statuses:
			if !ok {
				if err := ctx.Err(); err != nil {
					return err
				}
				return fmt.Errorf("NATS connection status listener stopped")
			}
			switch status {
			case nats.DISCONNECTED, nats.RECONNECTING:
				if !continuityLost {
					c.logger.Warn("NATS continuity lost; suspending readiness and realtime delivery")
				}
				suspend()
			case nats.CONNECTED:
				startRecovery()
			case nats.CLOSED:
				suspend()
				return fmt.Errorf("NATS connection permanently closed")
			}
		case result := <-results:
			if result.generation != generation {
				continue
			}
			if recoveryCancel != nil {
				recoveryCancel()
			}
			recoveryCancel = nil
			if result.err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				startRecovery()
				continue
			}
			if !c.nc.IsConnected() || recoveringReconnects != c.nc.Stats().Reconnects {
				suspend()
				startRecovery()
				continue
			}
			if c.myEventsModel != nil && c.myEventsModel.hub != nil {
				c.myEventsModel.hub.beginGeneration()
			}
			c.natsRecoveredReconnects.Store(recoveringReconnects)
			c.natsRecoveryState.Store(natsRecoveryReady)
			c.natsRecoveryStartedAt.Store(0)
			continuityLost = false
		case <-ticker.C:
			switch {
			case c.nc.IsClosed():
				suspend()
				return fmt.Errorf("NATS connection permanently closed")
			case !c.nc.IsConnected():
				if !continuityLost || recoveryCancel != nil {
					suspend()
				}
			case recoveryCancel != nil && recoveringReconnects != c.nc.Stats().Reconnects:
				// A second disconnect can interrupt a watch while it rebuilds.
				suspend()
				startRecovery()
			case c.natsRecoveredReconnects.Load() != c.nc.Stats().Reconnects:
				// Status callbacks are advisory and may be coalesced during a
				// fast local restart. The reconnect counter is monotonic, so it
				// also fences readiness when the transition notifications race.
				if !continuityLost {
					c.logger.Warn("NATS reconnect detected; suspending readiness and realtime delivery")
					suspend()
				}
				startRecovery()
			case continuityLost:
				startRecovery()
			}
		}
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
