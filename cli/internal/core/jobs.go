package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/log"
	"github.com/nats-io/nats.go/jetstream"
	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/logbridge"
	jobv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/job/v1"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

// Persisted job queue resource contract (ADR-123). The JOBS stream holds the
// facts of each job on jobs.{type}.{id}.{fact}.
const (
	jobSubjectPrefix = "jobs"
	jobTypeWebhook   = "webhook"
	// JobTypeMedia is the job type of media processing. Standalone media
	// processes run its consumer.
	JobTypeMedia = "media"
	// JobSucceededRetention is how long succeeded jobs stay.
	JobSucceededRetention = 3 * 24 * time.Hour
)

var (
	// ErrJobNotRetryable means this job is active, successful, or expired, or
	// changed after the caller read it.
	ErrJobNotRetryable = errors.New("job cannot be retried")
	// ErrJobNotDeletable means this job is not failed, or changed after the
	// caller read it.
	ErrJobNotDeletable = errors.New("job cannot be deleted")
)

// JobsConsumerName returns the durable JOBS consumer of a job type with its
// own job pool.
func JobsConsumerName(kind string) string {
	return "chatto-jobs-" + strings.ReplaceAll(kind, "_", "-") + "-v1"
}

// cleanupJobsConsumerName is the durable JOBS consumer of the cleanup job
// pool: the job types of effectJobTypes. The name is a persisted resource
// contract (ADR-069).
const cleanupJobsConsumerName = "chatto-jobs-cleanup-v1"

// retiredCleanupJobConsumerNames are the JOBS consumers that each ran one
// cleanup job type before chatto-jobs-cleanup-v1 replaced them. Replicas
// delete them when the replacement is older than retiredConsumerGrace
// (ADR-123).
var retiredCleanupJobConsumerNames = []string{
	"chatto-jobs-asset-cleanup-v1",
	"chatto-jobs-branding-cleanup-v1",
	"chatto-jobs-call-key-cleanup-v1",
	"chatto-jobs-message-body-erasure-v1",
	"chatto-jobs-push-subscription-cleanup-v1",
	"chatto-jobs-runtime-credential-cleanup-v1",
	"chatto-jobs-user-key-shredding-v1",
}

// jobPool is one durable JOBS consumer and its worker pool. Each pool has its
// own consumer, so a slow pool cannot delay another one. The job types of one
// pool share its capacity.
type jobPool struct {
	// key names the pool in worker diagnostics.
	key string
	// consumer is the durable consumer name.
	consumer string
	// types are the job types that the pool runs.
	types []string
}

// jobPools lists the job pools. Job types with a deadline, a different
// policy, or heavy work have their own pool. The cleanup and key-deletion
// effects and notification updates are rare and share one pool: each separate
// consumer is a Raft group on every NATS server (ADR-123).
func jobPools() []jobPool {
	var pools []jobPool
	for _, kind := range []string{jobTypeEmail, jobTypeWebhook, JobTypeMedia, JobTypeLinkPreviewMedia, jobTypeNotificationAlertDelivery, jobTypeNeighborhoodRefresh} {
		pools = append(pools, jobPool{key: jobWorkerKey(kind), consumer: JobsConsumerName(kind), types: []string{kind}})
	}
	return append(pools, jobPool{key: "cleanup_jobs", consumer: cleanupJobsConsumerName, types: append(effectJobTypes(), jobTypeEmojiCheck, jobTypeDirectUploadCheck)})
}

// NewJobQueue binds Chatto's job queue contract to the JOBS stream.
// failedRetention is core.job_failed_retention: zero keeps failed jobs until an
// operator retries or deletes them. Every process that runs jobs must use the
// same value. onFailed may be nil.
func NewJobQueue(js jetstream.JetStream, stream jetstream.Stream, failedRetention time.Duration, logger *log.Logger, onFailed func(context.Context, jobqueue.Job)) (*jobqueue.Queue, error) {
	return jobqueue.New(js, stream, jobqueue.Options{
		SubjectPrefix: jobSubjectPrefix, SucceededRetention: JobSucceededRetention, FailedRetention: failedRetention,
		Logger: logbridge.Slog(logger), OnFailed: onFailed,
	})
}

// JobsConsumerConfig is the configuration of the JOBS consumer of a job type
// with its own job pool. Standalone media processes use it.
func JobsConsumerConfig(q *jobqueue.Queue, kind string) jetstream.ConsumerConfig {
	return jobPoolConsumerConfig(q, jobPool{consumer: JobsConsumerName(kind), types: []string{kind}})
}

// jobPoolConsumerConfig is the application-owned configuration of the JOBS
// consumer of one job pool. A job that waits for a retry holds an
// unacknowledged delivery, so pending acknowledgements have no limit; the
// worker pool bounds running jobs. The consumer starts at the start of JOBS:
// a finished job keeps only its outcome fact, so a new consumer receives
// exactly the unfinished jobs of its types.
//
// The acknowledgement wait is how long a job waits after a worker crash. It
// is two minutes, but one minute for notification alerts: an alert expires
// two minutes after its source, so a longer wait would always lose the alert.
func jobPoolConsumerConfig(q *jobqueue.Queue, pool jobPool) jetstream.ConsumerConfig {
	ackWait := 2 * time.Minute
	if slices.Contains(pool.types, jobTypeNotificationAlertDelivery) {
		ackWait = notificationAlertAckWait
	}
	return jetstream.ConsumerConfig{Name: pool.consumer, Durable: pool.consumer, Description: "Durable background jobs", FilterSubjects: q.FilterSubjects(pool.types...), AckPolicy: jetstream.AckExplicitPolicy, AckWait: ackWait, MaxAckPending: -1, MaxDeliver: -1, DeliverPolicy: jetstream.DeliverAllPolicy}
}

func (c *ChattoCore) initializeJobs(ctx context.Context) error {
	var err error
	c.jobs, err = NewJobQueue(c.js, c.storage.jobsStream, c.config.JobFailedRetention.Duration(), c.logger.WithPrefix("Jobs"), c.recordWebhookJobFailure)
	if err != nil {
		return err
	}
	c.jobConsumers = map[string]jetstream.Consumer{}
	for _, pool := range jobPools() {
		consumer, err := c.storage.jobsStream.CreateOrUpdateConsumer(ctx, jobPoolConsumerConfig(c.jobs, pool))
		if err != nil {
			return fmt.Errorf("create %s consumer: %w", pool.consumer, err)
		}
		for _, kind := range pool.types {
			c.jobConsumers[kind] = consumer
		}
	}
	// The effect handoff consumer hands processing-started facts to media jobs.
	c.mediaHandoff, err = jobqueue.NewHandoff(JobTypeMedia, []string{
		evtstream.AssetEventTypeFilter(evtstream.EventAssetProcessingStarted),
		evtstream.RoomEventTypeFilter(evtstream.EventAssetProcessingStarted),
	}, c.handOffMediaJob)
	return err
}

// recordWebhookJobFailure keeps the existing endpoint diagnostics in LOG. The
// failed job fact stays authoritative; a LOG failure is only logged.
func (c *ChattoCore) recordWebhookJobFailure(ctx context.Context, job jobqueue.Job) {
	if job.Type != jobTypeWebhook || c.botWebhooks == nil {
		return
	}
	payload := new(jobv1.WebhookJob)
	if proto.Unmarshal(job.Payload, payload) != nil {
		return
	}
	request := &botWebhookDelivery{DeliveryID: job.ID, BotUserID: payload.BotUserId, WebhookID: payload.WebhookId, SourceEventID: payload.SourceEventId}
	if err := c.botWebhooks.fail(ctx, request, job.Attempts, job.Failure, 0); err != nil {
		c.logger.Warn("Could not record webhook queue failure", "delivery_id", job.ID)
	}
}

// SetMediaJobHandler registers media processing before Run starts. The handler
// owns asset projection barriers and terminal outcomes. concurrency is the size
// of the media worker pool of this process.
func (c *ChattoCore) SetMediaJobHandler(handler func(context.Context, string, string) error, concurrency int) {
	c.mediaJobHandler = handler
	c.mediaJobConcurrency = max(1, concurrency)
}

func (c *ChattoCore) runJobs(ctx context.Context) error {
	if err := c.WaitForBoot(ctx); err != nil {
		return err
	}
	concurrency := c.config.JobConcurrency
	if concurrency <= 0 {
		concurrency = 8
	}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return c.jobs.Run(ctx) })
	work := func(kind string, handler jobqueue.Handler, concurrency int) {
		g.Go(func() error { return c.jobs.Work(ctx, c.jobConsumers[kind], handler, concurrency) })
	}
	work(jobTypeNeighborhoodRefresh, completeLeftoverNeighborhoodJob, 1)
	work(jobTypeWebhook, c.botWebhooks.performJob, concurrency)
	// One pool runs all cleanup job types, so its capacity is shared.
	work(jobTypeAssetCleanup, c.runCleanupJob, concurrency)
	// Alerts keep the pool size of the worker that they replace, so they meet
	// their delivery deadline.
	work(jobTypeNotificationAlertDelivery, c.effectJobs[jobTypeNotificationAlertDelivery].Handle, notificationAlertMaxPending)
	if c.mediaJobHandler != nil {
		c.RecoverUnmanifestedVideoAttachments(ctx)
		work(JobTypeMedia, MediaJobHandler(c.logger.WithPrefix("MediaJobs"), c.mediaJobHandler), c.mediaJobConcurrency)
	}
	if c.linkPreviewMediaJobHandler != nil {
		// One conversion at a time: link-preview GIFs are small, and the
		// attachment pool keeps the configured ffmpeg capacity.
		work(JobTypeLinkPreviewMedia, LinkPreviewMediaJobHandler(c.logger.WithPrefix("LinkPreviewMediaJobs"), c.linkPreviewMediaJobHandler), 1)
	}
	return g.Wait()
}

// completeLeftoverNeighborhoodJob completes a Neighborhood refresh job that an
// earlier version accepted. Reads now start discovery passes, so the job has
// no work left (ADR-106). #3955 removes this job pool.
func completeLeftoverNeighborhoodJob(context.Context, jobqueue.Job) error { return nil }

// runCleanupJob runs a job of the cleanup pool with the effect handler of its
// type. A newer replica can add a type to the shared consumer; a replica
// without its handler returns the job, so that a newer replica runs it.
func (c *ChattoCore) runCleanupJob(ctx context.Context, job jobqueue.Job) error {
	switch job.Type {
	case jobTypeEmojiCheck:
		return c.checkEmojiUpload(ctx, job.Payload)
	case jobTypeDirectUploadCheck:
		return c.assetUploadModel.checkDirectUpload(ctx, job.Payload)
	}
	effect := c.effectJobs[job.Type]
	if effect == nil {
		return fmt.Errorf("no handler for job type %s in this version", job.Type)
	}
	return effect.Handle(ctx, job)
}

// handOffMediaJob accepts one media job for a processing-started fact. The
// job carries the asset and message IDs, which standalone media processes
// decode, and its ID comes from the fact, so a repeated handoff accepts it once.
func (c *ChattoCore) handOffMediaJob(ctx context.Context, d events.DurableDelivery) error {
	event, err := decodeDurableCoreDelivery(d)
	if err != nil {
		return err
	}
	request := event.GetAssetProcessingStarted()
	if event.GetId() == "" || request == nil || request.GetAssetId() == "" || request.GetMessageEventId() == "" {
		return events.TerminateDelivery("invalid media request", errors.New("invalid media request"))
	}
	payload, err := proto.Marshal(&jobv1.MediaJob{AssetId: request.GetAssetId(), MessageEventId: request.GetMessageEventId()})
	if err != nil {
		return err
	}
	// Media retries until it has a terminal outcome, as the earlier media
	// worker did: missing tools or an object-store outage must not fail
	// attachments permanently. Unprocessable media records a terminal failure.
	return c.jobs.Enqueue(ctx, jobqueue.Spec{ID: jobqueue.ID(JobTypeMedia, event.GetId()), Type: JobTypeMedia, Payload: payload, MaxAttempts: jobqueue.UnlimitedAttempts, RetryDelay: 30 * time.Second})
}

// MediaJobHandler decodes a media job and runs process for its asset. Server
// replicas and standalone media processes share it. The queue stores only a
// failure category, so the handler logs the cause of each failed attempt.
func MediaJobHandler(logger *log.Logger, process func(ctx context.Context, assetID, messageID string) error) jobqueue.Handler {
	return func(ctx context.Context, job jobqueue.Job) error {
		request := new(jobv1.MediaJob)
		if err := proto.Unmarshal(job.Payload, request); err != nil || request.AssetId == "" || request.MessageEventId == "" {
			return &jobqueue.Failure{Category: "invalid_payload", Permanent: true}
		}
		err := process(ctx, request.AssetId, request.MessageEventId)
		if err != nil && ctx.Err() == nil {
			logger.Warn("Media processing attempt failed; the job retries", "job_id", job.ID, "asset_id", request.AssetId, "attempt", job.Attempts, "error", err)
		}
		return err
	}
}

// ListJobs returns payload-free jobs after the operation's gate.
// The page token is sealed and bound to the viewer; no broker position is public.
func (c *ChattoCore) ListJobs(ctx context.Context, actorID string, limit int, token string, status jobqueue.Status) ([]jobqueue.Job, string, error) {
	if err := c.requireServerPermission(ctx, actorID, PermServerManage); err != nil {
		return nil, "", err
	}
	if limit < 0 || limit > 200 {
		return nil, "", ErrInvalidArgument
	}
	if limit == 0 {
		limit = 50
	}
	// The sealed cursor binds the queue position to this viewer and filter.
	purpose := fmt.Sprintf("jobs-page:%d", status)
	cursor := ""
	if token != "" {
		data, err := c.OpenPublicCursor(purpose, actorID, token)
		if err != nil {
			return nil, "", ErrInvalidArgument
		}
		cursor = string(data)
	}
	jobs, next, err := c.jobs.List(ctx, jobqueue.ListOptions{Status: status, Limit: limit, Cursor: cursor})
	if err != nil {
		return nil, "", err
	}
	if next != "" {
		next, err = c.SealPublicCursor(purpose, actorID, []byte(next))
	}
	return jobs, next, err
}

// GetJob requires the same management permission as list and retry.
func (c *ChattoCore) GetJob(ctx context.Context, actorID, id string) (jobqueue.Job, error) {
	if err := c.requireServerPermission(ctx, actorID, PermServerManage); err != nil {
		return jobqueue.Job{}, err
	}
	job, err := c.jobs.Get(ctx, id)
	if errors.Is(err, jobqueue.ErrNotFound) {
		return jobqueue.Job{}, ErrNotFound
	}
	return job, err
}

// RetryJob starts one new attempt budget without changing the deadline or
// payload of the job. OCC on the facts of the job serializes concurrent
// operator requests.
func (c *ChattoCore) RetryJob(ctx context.Context, actorID, id, expectedVersion string) (jobqueue.Job, error) {
	if err := c.requireServerPermission(ctx, actorID, PermServerManage); err != nil {
		return jobqueue.Job{}, err
	}
	job, err := c.jobs.Retry(ctx, id, expectedVersion)
	if errors.Is(err, jobqueue.ErrNotFound) {
		return jobqueue.Job{}, ErrNotFound
	}
	if errors.Is(err, jobqueue.ErrNotRetryable) {
		return jobqueue.Job{}, ErrJobNotRetryable
	}
	if err != nil {
		return jobqueue.Job{}, fmt.Errorf("retry job: %w", err)
	}
	c.logger.Info("Operator retried a failed job", "job_id", id, "job_type", job.Type, "actor_id", actorID)
	return job, nil
}

// DeleteJob removes a failed job. Its work is abandoned. OCC on the facts of
// the job makes a concurrent retry and a delete exclusive.
func (c *ChattoCore) DeleteJob(ctx context.Context, actorID, id, expectedVersion string) error {
	if err := c.requireServerPermission(ctx, actorID, PermServerManage); err != nil {
		return err
	}
	// Read the type for the log before the job is gone.
	job, err := c.jobs.Get(ctx, id)
	if errors.Is(err, jobqueue.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("delete job: %w", err)
	}
	err = c.jobs.Delete(ctx, id, expectedVersion)
	if errors.Is(err, jobqueue.ErrNotFound) {
		return ErrNotFound
	}
	if errors.Is(err, jobqueue.ErrNotDeletable) {
		return ErrJobNotDeletable
	}
	if err != nil {
		return fmt.Errorf("delete job: %w", err)
	}
	// Delete abandons work, such as the deletion of account keys. Keep a record
	// of who did it; the deleted fact itself expires.
	c.logger.Info("Operator deleted a failed job", "job_id", id, "job_type", job.Type, "actor_id", actorID)
	return nil
}

// enqueueWebhookJob stores only references, never content or credentials.
func (c *ChattoCore) enqueueWebhookJob(ctx context.Context, r *botWebhookDelivery) error {
	payload, err := proto.Marshal(&jobv1.WebhookJob{BotUserId: r.BotUserID, WebhookId: r.WebhookID, SourceEventId: r.SourceEventID, RoomId: r.RoomID, ConfigurationSequence: r.ConfigurationSequence, Triggers: r.Triggers, OccurredAt: timestamppb.New(r.OccurredAt)})
	if err != nil {
		return err
	}
	return c.jobs.Enqueue(ctx, jobqueue.Spec{ID: r.DeliveryID, Type: jobTypeWebhook, Payload: payload, MaxAttempts: r.MaxAttempts, RetryDelay: r.RetryDelay, ExpiresAt: r.ExpiresAt})
}

func (m *botWebhookModel) performJob(ctx context.Context, job jobqueue.Job) error {
	payload := new(jobv1.WebhookJob)
	if err := proto.Unmarshal(job.Payload, payload); err != nil {
		return &jobqueue.Failure{Category: "invalid_payload", Permanent: true}
	}
	r := &botWebhookDelivery{DeliveryID: job.ID, BotUserID: payload.BotUserId, WebhookID: payload.WebhookId, SourceEventID: payload.SourceEventId, RoomID: payload.RoomId, ConfigurationSequence: payload.ConfigurationSequence, Triggers: payload.Triggers, OccurredAt: payload.OccurredAt.AsTime(), ExpiresAt: job.ExpiresAt, MaxAttempts: job.MaxAttempts, RetryDelay: job.RetryDelay}
	err := m.deliver(ctx, r)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	reason, status := "attempt_failed", 0
	if failure, ok := errors.AsType[*botWebhookAttemptFailure](err); ok {
		reason, status = failure.reason, failure.status
	}
	if !m.now().Before(r.ExpiresAt) {
		reason = "expired"
	}
	permanent := reason == "expired" || reason == "invalid_request"
	if permanent || job.Attempts >= job.MaxAttempts {
		// LOG is diagnostic only. The failed job fact is the durable outcome.
		// Record the failure here, with its HTTP status. The queue also calls
		// recordWebhookJobFailure for failures that it decides without this
		// handler, such as an expired job; LOG keeps the first record of a
		// delivery.
		if logErr := m.fail(ctx, r, job.Attempts, reason, status); logErr != nil {
			m.core.logger.Warn("Could not record outbound webhook failure", "delivery_id", job.ID)
		}
	}
	return &jobqueue.Failure{Category: reason, Permanent: permanent}
}

// ProcessMediaJob fences processing on current asset state and confirms a
// terminal outcome. A failed conversion is a terminal asset outcome; job success
// means the handler completed, not that the media conversion succeeded.
func (c *ChattoCore) ProcessMediaJob(ctx context.Context, assetID, messageID string, process func(context.Context, string, string) error) error {
	if err := c.assetModel.waitForAssetsCurrent(ctx); err != nil {
		return err
	}
	terminal := func() bool {
		state := c.GetAssetState(assetID)
		return state.Deleted || (state.VideoManifest != nil && (state.VideoManifest.Succeeded != nil || state.VideoManifest.Failed != nil))
	}
	if terminal() {
		return nil
	}
	err := process(ctx, assetID, messageID)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if terminal() {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("media processing has no terminal outcome")
}
