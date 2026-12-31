package core

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// A blocked projection lock must not block projection diagnostics.
func TestBoundedProjectionEstimateDoesNotWaitForBlockedProjection(t *testing.T) {
	c := &ChattoCore{}
	release := make(chan struct{})
	finished := make(chan struct{})
	blocked := func() (int64, int64, []ProjectionAdminMetric) {
		defer close(finished)
		<-release
		return 1, 2, nil
	}

	start := time.Now()
	if _, ok := c.boundedProjectionEstimate(context.Background(), "blocked", blocked); ok {
		t.Fatal("blocked estimate reported as available")
	}
	if elapsed := time.Since(start); elapsed > 5*projectionEstimateTimeout {
		t.Fatalf("blocked estimate waited %s", elapsed)
	}

	// While the first estimate still waits, a later call starts no second one.
	start = time.Now()
	if _, ok := c.boundedProjectionEstimate(context.Background(), "blocked", func() (int64, int64, []ProjectionAdminMetric) {
		t.Error("second estimate started while the first one still runs")
		return 0, 0, nil
	}); ok {
		t.Fatal("estimate in flight reported as available")
	}
	if elapsed := time.Since(start); elapsed > projectionEstimateTimeout/2 {
		t.Fatalf("call with an estimate in flight waited %s", elapsed)
	}

	close(release)
	<-finished
	// The first goroutine removes its key after it returns.
	deadline := time.Now().Add(time.Second)
	for {
		estimate, ok := c.boundedProjectionEstimate(context.Background(), "blocked", func() (int64, int64, []ProjectionAdminMetric) {
			return 3, 4, nil
		})
		if ok {
			if estimate.entries != 3 || estimate.bytes != 4 {
				t.Fatalf("estimate = %#v", estimate)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("estimate stayed unavailable after the projection lock was released")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestProjectionMetricStatesUseLocalStatus(t *testing.T) {
	c, nc := newTestCore(t)
	before := nc.Stats().OutMsgs
	for _, state := range c.ProjectionMetricStates(testContext(t)) {
		if state.EstimateAvailable || !state.LastSourceCheckAt.IsZero() {
			t.Fatalf("unstarted projection %s reported a sample", state.Key)
		}
	}
	if got := nc.Stats().OutMsgs - before; got != 0 {
		t.Fatalf("metrics sent %d messages", got)
	}
	startCoreServices(t, c)
	for _, state := range c.ProjectionMetricStates(testContext(t)) {
		if state.LastSourceCheckAt.IsZero() || !state.EstimateAvailable {
			t.Fatalf("missing startup sample for %s", state.Key)
		}
	}
}

func TestMetricEstimateSurvivesSlowScrape(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &ChattoCore{}
		release := make(chan struct{})
		calls := 0
		p := projectionRegistration{key: "slow", estimate: func() (int64, int64, []ProjectionAdminMetric) {
			calls++
			<-release
			return int64(calls), 100, nil
		}}
		if _, ok := c.metricEstimate(t.Context(), p); ok {
			t.Fatal("blocked estimate reported as available")
		}
		close(release)
		synctest.Wait()
		got, ok := c.metricEstimate(t.Context(), p)
		if !ok || got.entries != 1 || calls != 1 {
			t.Fatal("late result was not cached")
		}
		time.Sleep(metricEstimateLifetime)
		got, ok = c.metricEstimate(t.Context(), p)
		if !ok || got.entries != 2 {
			t.Fatal("expired estimate was not refreshed")
		}
	})
}
