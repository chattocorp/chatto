package video

import (
	"context"
	"errors"
	"fmt"

	"github.com/nats-io/nats.go/jetstream"
	"golang.org/x/sync/errgroup"

	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
	"github.com/chattocorp/chatto/cli/internal/runtimeunit"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

const runtimeUnitName = "asset-processing"

// Unit runs durable video derivative workers either inside chatto run or as a
// standalone process. It runs media jobs from JOBS; the main server
// performs the durable EVT-to-JOBS handoff.
type Unit struct{}

func (Unit) Name() string { return runtimeUnitName }

func (Unit) Run(ctx context.Context, env runtimeunit.Env) error {
	runtime, err := core.NewAssetProcessingRuntime(ctx, env.NC, env.JS, env.Config.Core, env.Logger)
	if err != nil {
		return err
	}
	processor, err := NewService(runtime.Core(), env.Config.AssetProcessing, env.Logger)
	if err != nil {
		return err
	}

	// A failure in either the projection or a worker stops the whole unit.
	// Only the parent's cancellation means a requested shutdown.
	g, groupCtx := errgroup.WithContext(ctx)
	g.Go(func() error {
		if err := runtime.Run(groupCtx); err != nil {
			return fmt.Errorf("asset projection: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		if err := runtime.WaitForStartup(groupCtx); err != nil {
			return fmt.Errorf("start asset projection: %w", err)
		}

		// One compatibility pass closes the old message-commit -> local-schedule
		// crash gap. Current writers commit Started atomically with the message.
		runtime.Core().RecoverUnmanifestedVideoAttachments(groupCtx)

		queue, consumer, linkPreviewConsumer, err := openJobs(groupCtx, env)
		if err != nil {
			return err
		}
		// Standalone readiness probes match this message after projection replay and
		// the connection to the media job consumer have succeeded.
		env.Logger.Info("Asset-processing worker started",
			"consumer", consumer.CachedInfo().Name,
			"max_concurrent_jobs", env.Config.AssetProcessing.MaxConcurrentJobsOrDefault())

		process := func(ctx context.Context, assetID, messageID string) error {
			return runtime.Core().ProcessMediaJob(ctx, assetID, messageID, processor.ProcessAsset)
		}
		convert := func(ctx context.Context, assetID string) error {
			return runtime.Core().ProcessLinkPreviewMediaJob(ctx, assetID, processor.ConvertLinkPreviewGIF)
		}
		g.Go(func() error {
			return queue.Work(groupCtx, consumer, core.MediaJobHandler(env.Logger, process), env.Config.AssetProcessing.MaxConcurrentJobsOrDefault())
		})
		g.Go(func() error {
			return queue.Work(groupCtx, linkPreviewConsumer, core.LinkPreviewMediaJobHandler(env.Logger, convert), 1)
		})
		return nil
	})
	if err := g.Wait(); err != nil && !errors.Is(err, ctx.Err()) {
		return err
	}
	env.Logger.Info("Asset-processing worker stopped")
	return nil
}

var _ runtimeunit.Unit = Unit{}

// openJobs binds the application-owned job stream and the consumers of the
// ffmpeg job types. A standalone unit runs only these jobs.
func openJobs(ctx context.Context, env runtimeunit.Env) (*jobqueue.Queue, jetstream.Consumer, jetstream.Consumer, error) {
	stream, err := env.JS.Stream(ctx, natsresources.Jobs)
	if err != nil {
		return nil, nil, nil, err
	}
	queue, err := core.NewJobQueue(env.JS, stream, env.Config.Core.JobFailedRetention.Duration(), env.Logger, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	media, err := stream.CreateOrUpdateConsumer(ctx, core.JobsConsumerConfig(queue, core.JobTypeMedia))
	if err != nil {
		return nil, nil, nil, err
	}
	linkPreviewMedia, err := stream.CreateOrUpdateConsumer(ctx, core.JobsConsumerConfig(queue, core.JobTypeLinkPreviewMedia))
	if err != nil {
		return nil, nil, nil, err
	}
	return queue, media, linkPreviewMedia, nil
}
