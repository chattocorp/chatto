package pictures

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/chattocorp/chatto/authling/internal/evtstream"
	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/jobs"
	"github.com/nats-io/nats.go/jetstream"
)

// CleanupJobType is the persisted job type that deletes a picture object
// after the event that made it unused commits.
const CleanupJobType = "profile_picture_cleanup"

// cleanupConsumerName is the durable event consumer that hands picture
// cleanups to the job queue.
const cleanupConsumerName = "authling-profile-picture-cleanup"

// Cleanup deletes the objects of replaced, removed, and erased pictures. The
// source event records the location, so a job needs no projection. Each
// picture ID is used once, so an object that a job deletes never becomes
// current again.
type Cleanup struct {
	objects *Objects
	effect  *jobs.Effect
	source  *jobs.EffectSource
}

// ConfigureCleanup creates the durable event consumer and binds the cleanup
// effect to queue. Register Effect().Handle with the queue's worker for
// CleanupJobType, and start Run.
func ConfigureCleanup(ctx context.Context, stream jetstream.Stream, queue *jobs.Queue, objects *Objects, logger *slog.Logger) (*Cleanup, error) {
	c := &Cleanup{objects: objects}
	consumer, err := stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Name: cleanupConsumerName, Durable: cleanupConsumerName, Description: "Authling profile picture cleanup",
		FilterSubject: evtstream.AccountSubjectFilter, AckPolicy: jetstream.AckExplicitPolicy, AckWait: time.Minute, MaxAckPending: 1,
	})
	if err != nil {
		return nil, fmt.Errorf("ensure profile picture cleanup consumer: %w", err)
	}
	c.effect, err = jobs.NewEffect(queue, CleanupJobType, stream, c.process, jobs.EffectOptions{
		// An object that stays after its event is an unused copy of a picture.
		// Keep trying with a capped backoff until the deletion succeeds.
		MaxAttempts: jobs.UnlimitedAttempts,
		RetryDelay:  time.Second,
		Accept:      acceptCleanup,
		Logger:      logger,
	})
	if err != nil {
		return nil, err
	}
	c.source, err = jobs.NewEffectSource(consumer, []*jobs.Effect{c.effect}, jobs.EffectSourceOptions{Concurrency: 1, Logger: logger})
	if err != nil {
		return nil, err
	}
	return c, nil
}

// Effect returns the cleanup job effect.
func (c *Cleanup) Effect() *jobs.Effect { return c.effect }

// Run hands cleanup events to the job queue until cancellation.
func (c *Cleanup) Run(ctx context.Context) error { return c.source.Run(ctx) }

// unusedLocation returns the location of the object that an event makes
// unused, or nil when the event leaves no unused object.
func unusedLocation(event *corev1.Event) *corev1.ProfilePictureLocation {
	if set := event.GetProfilePictureSet(); set != nil && set.GetReplacedPictureId() != "" {
		return set.GetReplacedLocation()
	}
	if removed := event.GetProfilePictureRemoved(); removed != nil {
		return removed.GetLocation()
	}
	if erased := event.GetAccountErasureRequested(); erased != nil && erased.GetProfilePictureId() != "" {
		return erased.GetProfilePictureLocation()
	}
	return nil
}

func acceptCleanup(d events.DurableDelivery) (bool, error) {
	decoded, err := evtstream.Decode(d.Data)
	if err != nil {
		return false, err
	}
	return unusedLocation(decoded.Event) != nil, nil
}

func (c *Cleanup) process(ctx context.Context, d events.DurableDelivery) error {
	decoded, err := evtstream.Decode(d.Data)
	if err != nil {
		return err
	}
	location := unusedLocation(decoded.Event)
	if location == nil {
		return nil
	}
	return c.objects.Delete(ctx, location)
}
