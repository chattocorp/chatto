package core

import (
	"context"
	"errors"
	"testing"

	"golang.org/x/sync/errgroup"

	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

// runWithEffectJobs runs one effect source with the job view, the cleanup job
// pool, and the notification alert pool. It lets tests drive a model without a
// booted core.
func runWithEffectJobs(ctx context.Context, c *ChattoCore, source func(context.Context) error) error {
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return source(ctx) })
	g.Go(func() error { return c.jobs.Run(ctx) })
	g.Go(func() error { return c.jobs.Work(ctx, c.jobConsumers[jobTypeAssetCleanup], c.runCleanupJob, 4) })
	alerts := c.effectJobs[jobTypeNotificationAlertDelivery]
	g.Go(func() error {
		return c.jobs.Work(ctx, c.jobConsumers[jobTypeNotificationAlertDelivery], alerts.Handle, 4)
	})
	return g.Wait()
}

// testJobPool returns the job pool with the consumer name.
func testJobPool(t testing.TB, consumer string) jobPool {
	t.Helper()
	for _, pool := range jobPools() {
		if pool.consumer == consumer {
			return pool
		}
	}
	t.Fatalf("no job pool with consumer %s", consumer)
	return jobPool{}
}

// A job of a type without a handler in this version returns to the consumer
// for a newer replica; it does not fail.
func TestCleanupJobWithoutHandlerReturnsForANewerReplica(t *testing.T) {
	c, _ := newTestCore(t)
	err := c.runCleanupJob(testContext(t), jobqueue.Job{ID: "j", Type: "future_cleanup"})
	if err == nil || errors.As(err, new(*jobqueue.Failure)) {
		t.Fatalf("runCleanupJob = %v, want a plain retryable error", err)
	}
}

// jobsOfType lists the jobs of one job type.
func jobsOfType(t testing.TB, ctx context.Context, c *ChattoCore, kind string) []jobqueue.Job {
	t.Helper()
	all, _, err := c.jobs.List(ctx, jobqueue.ListOptions{Limit: 200})
	if err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	var out []jobqueue.Job
	for _, job := range all {
		if job.Type == kind {
			out = append(out, job)
		}
	}
	return out
}

func TestEffectJobsCoverEveryRegisteredType(t *testing.T) {
	core, _ := newTestCore(t)
	for _, kind := range append(effectJobTypes(), jobTypeNotificationAlertDelivery) {
		effect := core.effectJobs[kind]
		if effect == nil || effect.Type() != kind {
			t.Errorf("effect job %q is not registered", kind)
		}
	}
	if len(core.effectJobs) != len(effectJobTypes())+1 {
		t.Errorf("registered %d effect jobs, want %d", len(core.effectJobs), len(effectJobTypes())+1)
	}
}
