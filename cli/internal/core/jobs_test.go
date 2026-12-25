package core

import (
	"strings"

	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

func TestMediaSourceEnqueuesCurrentAndLegacyEvents(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	processed := make(chan string, 4)
	c.SetMediaJobHandler(func(_ context.Context, assetID, messageID string) error {
		processed <- assetID + ":" + messageID
		return nil
	}, 1)
	startCoreServices(t, c)
	for i, subject := range []string{"evt.asset.asset-current.asset_processing_started", "evt.room.room-legacy.asset_processing_started"} {
		id := []string{"current", "legacy"}[i]
		event := &evtv1.Event{Id: id, CreatedAt: timestamppb.Now(), Event: &evtv1.Event_AssetProcessingStarted{AssetProcessingStarted: &evtv1.AssetProcessingStartedEvent{AssetId: "asset-" + id, MessageEventId: "message-" + id}}}
		data, err := proto.Marshal(event)
		require.NoError(t, err)
		_, err = c.js.Publish(ctx, subject, data)
		require.NoError(t, err)
		select {
		case result := <-processed:
			require.Equal(t, "asset-"+id+":message-"+id, result)
		case <-time.After(3 * time.Second):
			t.Fatal("media work was not dispatched")
		}
		var job jobqueue.Job
		require.Eventually(t, func() bool {
			job, err = c.jobs.Get(ctx, jobqueue.ID("media", id))
			return err == nil && job.Status == jobqueue.Succeeded
		}, time.Second, time.Millisecond)
		// The effect handoff consumer delivers the processing-started facts.
		consumer, err := c.storage.serverEvtStream.Consumer(ctx, effectHandoffConsumerName)
		require.NoError(t, err)
		info, err := consumer.Info(ctx)
		require.NoError(t, err)
		require.Subset(t, info.Config.FilterSubjects, []string{evtstream.AssetEventTypeFilter(evtstream.EventAssetProcessingStarted), evtstream.RoomEventTypeFilter(evtstream.EventAssetProcessingStarted)})
	}
	require.Len(t, jobsOfType(t, ctx, c, JobTypeMedia), 2)
}

// Job completion follows the asset lifecycle, rather than merely trusting a
// nil processor return. A terminal failed conversion is completed work.
func TestMediaJobRequiresTerminalAssetOutcome(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	calls := 0
	err := c.ProcessMediaJob(ctx, "asset-terminal", "message", func(context.Context, string, string) error { calls++; return nil })
	require.ErrorContains(t, err, "no terminal outcome")
	require.Equal(t, 1, calls)
	err = c.ProcessMediaJob(ctx, "asset-terminal", "message", func(ctx context.Context, _, _ string) error {
		calls++
		event := &evtv1.Event{Id: "terminal-failure", CreatedAt: timestamppb.Now(), Event: &evtv1.Event_AssetProcessingFailed{AssetProcessingFailed: &evtv1.AssetProcessingFailedEvent{AssetId: "asset-terminal"}}}
		data, err := proto.Marshal(event)
		if err != nil {
			return err
		}
		if _, err = c.js.Publish(ctx, "evt.room.room.asset_processing_failed", data); err != nil {
			return err
		}
		if err = c.assetModel.waitForAssetsCurrent(ctx); err != nil {
			return err
		}
		return errors.New("conversion failed after outcome persistence")
	})
	require.NoError(t, err)
	require.Equal(t, 2, calls)
	require.NoError(t, c.ProcessMediaJob(ctx, "asset-terminal", "message", func(context.Context, string, string) error {
		t.Error("terminal asset must not be processed again")
		return nil
	}))
}

// Each job pool has its own consumer, so a backlog or slow work of one pool
// cannot hold the capacity of another. The cleanup job types share one pool.
func TestEachJobPoolHasItsOwnConsumer(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	require.Len(t, c.jobConsumers, len(jobTypes()))
	names := map[string]bool{}
	for _, pool := range jobPools() {
		var filters []string
		for _, kind := range pool.types {
			filters = append(filters, "jobs."+kind+".*.queued", "jobs."+kind+".*.retried")
		}
		for _, kind := range pool.types {
			info, err := c.jobConsumers[kind].Info(ctx)
			require.NoError(t, err)
			require.Equal(t, pool.consumer, info.Config.Durable)
			require.Equal(t, filters, info.Config.FilterSubjects)
			// A job that waits for a retry holds a delivery; that must not
			// block other jobs of the pool.
			require.Equal(t, -1, info.Config.MaxAckPending)
			require.Equal(t, -1, info.Config.MaxDeliver)
			// An alert expires two minutes after its source. Its job must
			// return from a crashed worker before that.
			wantAckWait := 2 * time.Minute
			if kind == jobTypeNotificationAlertDelivery {
				wantAckWait = time.Minute
			}
			require.Equal(t, wantAckWait, info.Config.AckWait)
		}
		names[pool.consumer] = true
	}
	require.Len(t, names, len(jobPools()))
	require.Equal(t, append(effectJobTypes(), jobTypeEmojiCheck, jobTypeDirectUploadCheck), testJobPool(t, cleanupJobsConsumerName).types)
	require.Equal(t, "chatto-jobs-media-v1", JobsConsumerName(JobTypeMedia))
}

// A job pool consumer created after jobs were accepted receives the
// unfinished jobs of its types. The migration from the retired cleanup job
// consumers depends on it.
func TestNewCleanupJobConsumerReceivesUnfinishedJobs(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	stream := c.storage.jobsStream
	require.NoError(t, stream.DeleteConsumer(ctx, cleanupJobsConsumerName))
	for _, kind := range []string{jobTypeAssetCleanup, jobTypeUserKeyShredding} {
		require.NoError(t, c.jobs.Enqueue(ctx, jobqueue.Spec{ID: "waiting-" + strings.ReplaceAll(kind, "_", "-"), Type: kind, Payload: []byte("ref"), MaxAttempts: 1, RetryDelay: time.Second}))
	}
	consumer, err := stream.CreateOrUpdateConsumer(ctx, jobPoolConsumerConfig(c.jobs, testJobPool(t, cleanupJobsConsumerName)))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		info, err := consumer.Info(ctx)
		return err == nil && info.NumPending == 2
	}, 3*time.Second, 10*time.Millisecond)
}
