package core

import (
	"testing"
	"testing/synctest"
	"time"
)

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

func TestProjectionEstimatorSharesOneWalkAcrossDiagnostics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		calls := 0
		e := &projectionEstimator{estimate: func() (int64, int64, []ProjectionAdminMetric) {
			calls++
			<-release
			return int64(calls), 100, nil
		}}

		start := time.Now()
		if _, ok := e.read(t.Context(), metricEstimateLifetime); ok || time.Since(start) != projectionEstimateTimeout {
			t.Fatal("blocked scrape did not time out at the estimate deadline")
		}
		start = time.Now()
		if _, ok := e.read(t.Context(), 0); ok || time.Since(start) != 0 {
			t.Fatal("admin request waited for a second walk")
		}
		close(release)
		synctest.Wait()

		check := func(maxAge time.Duration, want int64) {
			t.Helper()
			got, ok := e.read(t.Context(), maxAge)
			if !ok || got.entries != want || got.bytes != 100 {
				t.Fatalf("estimate with max age %s = %#v, available %v, want walk %d", maxAge, got, ok, want)
			}
		}
		check(metricEstimateLifetime, 1) // The late result filled the cache.
		check(0, 2)                      // Admin requests always ask for a fresh value.
		check(metricEstimateLifetime, 1)
		time.Sleep(metricEstimateLifetime)
		check(metricEstimateLifetime, 3)
	})
}
