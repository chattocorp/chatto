// Package notificationstream adapts Chatto's bounded notification lifecycle
// envelope to the reusable Loom event-log and projection mechanics.
package notificationstream

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/charmbracelet/log"

	"github.com/chattocorp/chatto/cli/internal/logbridge"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"

	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/streamidentity"
	"github.com/chattocorp/chatto/pkg/events"
)

const (
	// FanoutDedupeWindow bounds source/recipient suppression at the broker.
	// It is independent of the alert deadline and can be tuned without a schema change.
	FanoutDedupeWindow = time.Minute

	StreamName           = natsresources.Notifications
	SignalledSubject     = "notifications.signalled"
	ReadSubject          = "notifications.read"
	RemovedSubject       = "notifications.removed"
	AlertResolvedSubject = "notifications.alert_resolved"

	// IdentityMetadataKey stores the NOTIFICATIONS stream incarnation. It is
	// independent of the EVT identity. Notification projection snapshots bind
	// to this identity and to the NOTIFICATIONS sequence.
	IdentityMetadataKey = "chatto.notifications.incarnation"
)

// identityScheme owns the NOTIFICATIONS stream's incarnation format: metadata
// key, versioned prefix, digest domain, and error labels.
var identityScheme = streamidentity.Identity{
	MetadataKey: IdentityMetadataKey,
	Prefix:      "notifications-incarnation-v1:",
	Domain:      "chatto/notifications-incarnation/v1",
	Label:       "NOTIFICATIONS stream",
}

// Subjects returns the complete, fixed subject set owned by NOTIFICATIONS.
// Returning a fresh slice keeps callers from mutating the stream contract.
func Subjects() []string {
	return []string{
		SignalledSubject,
		ReadSubject,
		RemovedSubject,
		AlertResolvedSubject,
	}
}

var (
	ErrInvalidEvent = errors.New("invalid notification event")
	ErrExpiredEvent = errors.New("notification event is already expired")
)

// Publisher validates and protobuf-encodes notification events while the
// shared event log owns de-duplication and JetStream publication. Lifecycle
// facts publish without an OCC guard.
type Publisher struct {
	log            *events.EncodedEventLog
	retentionGrace time.Duration
	now            func() time.Time
}

func NewPublisher(js jetstream.JetStream, stream jetstream.Stream, retentionGrace time.Duration, logger *log.Logger) *Publisher {
	return &Publisher{
		log:            events.NewEncodedEventLog(js, stream, logbridge.Slog(logger)),
		retentionGrace: retentionGrace,
		now:            time.Now,
	}
}

// AppendEventually publishes an immutable lifecycle event. A retry is safe
// because event IDs and state transitions are idempotent.
func (p *Publisher) AppendEventually(ctx context.Context, event *notificationv1.NotificationEvent) (events.StreamPosition, error) {
	results, err := p.AppendBatchEventuallyResults(ctx, []*notificationv1.NotificationEvent{event})
	if err != nil {
		return events.StreamPosition{}, err
	}
	return results[0].Position, nil
}

// AppendResult distinguishes a newly committed lifecycle fact from a
// JetStream de-duplication acknowledgement for the same logical event ID.
type AppendResult struct {
	Position  events.StreamPosition
	Committed bool
}

type preparedEvent struct {
	id             string
	data           []byte
	physicalExpiry time.Time
}

// AppendBatchEventuallyResults publishes lifecycle facts for one fixed
// subject and reports which facts were newly committed. A batch whose IDs are
// all new is atomic. If JetStream identifies a duplicate ID, the publisher
// retries each fact idempotently; a non-nil error can then accompany partial
// results that callers must wait for and account for before returning.
func (p *Publisher) AppendBatchEventuallyResults(ctx context.Context, notificationEvents []*notificationv1.NotificationEvent) ([]AppendResult, error) {
	if len(notificationEvents) == 0 {
		return nil, nil
	}
	subject := ""
	prepared := make([]preparedEvent, 0, len(notificationEvents))
	for i, event := range notificationEvents {
		eventSubject, err := subjectFor(event)
		if err != nil {
			return nil, fmt.Errorf("event %d: %w", i, err)
		}
		if subject == "" {
			subject = eventSubject
		} else if eventSubject != subject {
			return nil, fmt.Errorf("%w: batch events must share one lifecycle subject", ErrInvalidEvent)
		}
		if event.GetExpiresAt() == nil || !event.GetExpiresAt().IsValid() {
			return nil, fmt.Errorf("%w: expires_at is required", ErrInvalidEvent)
		}
		data, err := proto.Marshal(event)
		if err != nil {
			return nil, fmt.Errorf("marshal notification event %d: %w", i, err)
		}
		id := event.GetId()
		if signal := event.GetSignalled(); signal != nil {
			if signal.GetSourceEventId() == "" {
				return nil, fmt.Errorf("%w: source_event_id is required", ErrInvalidEvent)
			}
			// JetStream suppresses other reasons for this source and recipient.
			// Old binaries use reason-specific IDs and bypass this guard.
			id = fmt.Sprintf("notification-source:%q:%q", event.GetRecipientId(), signal.GetSourceEventId())
		}
		prepared = append(prepared, preparedEvent{
			id:             id,
			data:           data,
			physicalExpiry: event.GetExpiresAt().AsTime().UTC().Add(p.retentionGrace),
		})
	}
	result, err := p.publishPrepared(ctx, subject, prepared)
	// A competing replica may still be committing the same stable ID. Only
	// an acknowledgement supplies the sequence needed by the projection.
	const duplicateInProcess jetstream.ErrorCode = 10158
	for delay := 5 * time.Millisecond; delay <= 320*time.Millisecond; delay *= 2 {
		var apiErr *jetstream.APIError
		if !errors.As(err, &apiErr) || apiErr.ErrorCode != duplicateInProcess {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
		result, err = p.publishPrepared(ctx, subject, prepared)
	}
	if errors.Is(err, events.ErrDuplicateBatchMessageID) && len(notificationEvents) > 1 {
		return appendNotificationEventsIndividually(notificationEvents, func(event *notificationv1.NotificationEvent) (AppendResult, error) {
			single, appendErr := p.AppendBatchEventuallyResults(ctx, []*notificationv1.NotificationEvent{event})
			if appendErr != nil {
				return AppendResult{}, appendErr
			}
			return single[0], nil
		})
	}
	if err != nil {
		return nil, err
	}
	results := make([]AppendResult, len(result.Sequences))
	for i, sequence := range result.Sequences {
		results[i] = AppendResult{
			Position:  events.SubjectPosition(subject, sequence),
			Committed: result.Committed,
		}
	}
	return results, nil
}

// publishPrepared computes the remaining TTL at each publication attempt.
func (p *Publisher) publishPrepared(ctx context.Context, subject string, prepared []preparedEvent) (events.MutationResult, error) {
	// Lifecycle facts are complete before the write, and their permission does
	// not depend on stream state, so they need no OCC guard. A guard on the
	// shared lifecycle subject would serialize every recipient's writes.
	return p.log.ExecuteMutation(ctx, events.Unguarded(), func(context.Context, events.MutationAttempt) ([]events.EncodedMutationEntry, error) {
		now := p.now().UTC()
		entries := make([]events.EncodedMutationEntry, 0, len(prepared))
		for _, event := range prepared {
			ttl := event.physicalExpiry.Sub(now)
			if ttl <= 0 {
				return nil, ErrExpiredEvent
			}
			entries = append(entries, events.EncodedMutationEntry{
				Subject: subject,
				Record:  events.EncodedRecord{ID: event.id, Data: event.data, TTL: ttl},
			})
		}
		return entries, nil
	})
}

func appendNotificationEventsIndividually(
	notificationEvents []*notificationv1.NotificationEvent,
	appendOne func(*notificationv1.NotificationEvent) (AppendResult, error),
) ([]AppendResult, error) {
	results := make([]AppendResult, 0, len(notificationEvents))
	for _, event := range notificationEvents {
		result, err := appendOne(event)
		if err != nil {
			return results, err
		}
		results = append(results, result)
	}
	return results, nil
}

func subjectFor(event *notificationv1.NotificationEvent) (string, error) {
	if event == nil || event.GetId() == "" || event.GetRecipientId() == "" || event.GetNotificationId() == "" || event.GetOccurredAt() == nil {
		return "", fmt.Errorf("%w: id, recipient_id, notification_id, and occurred_at are required", ErrInvalidEvent)
	}
	switch event.GetEvent().(type) {
	case *notificationv1.NotificationEvent_Signalled:
		return SignalledSubject, nil
	case *notificationv1.NotificationEvent_Read:
		return ReadSubject, nil
	case *notificationv1.NotificationEvent_Removed:
		return RemovedSubject, nil
	case *notificationv1.NotificationEvent_AlertResolved:
		return AlertResolvedSubject, nil
	default:
		return "", fmt.Errorf("%w: event payload is unset or unsupported", ErrInvalidEvent)
	}
}

type ProjectionPointer[T any] interface {
	events.EventProjection[*notificationv1.NotificationEvent]
	*T
}

func NewProjectionHandle[T any, P ProjectionPointer[T]](
	js jetstream.JetStream,
	stream jetstream.Stream,
	projection P,
	opts events.ProjectorOptions,
) (events.ProjectionHandle[P], error) {
	return events.NewDecodedProjectionHandle(js, stream, projection, decodeEvent, opts)
}

func decodeEvent(data []byte) (events.DecodedEvent[*notificationv1.NotificationEvent], error) {
	var event notificationv1.NotificationEvent
	if err := proto.Unmarshal(data, &event); err != nil {
		return events.DecodedEvent[*notificationv1.NotificationEvent]{}, err
	}
	return events.DecodedEvent[*notificationv1.NotificationEvent]{Event: &event, ID: event.GetId()}, nil
}

// NewIdentity deterministically derives Chatto's identity for one NOTIFICATIONS
// stream incarnation. created is used only when initializing missing metadata.
func NewIdentity(created time.Time) (string, error) {
	return identityScheme.New(created)
}

// ValidIdentity reports whether identity has Chatto's versioned NOTIFICATIONS
// stream-incarnation format.
func ValidIdentity(identity string) bool {
	return identityScheme.Valid(identity)
}

// IdentityFromInfo resolves and validates Chatto's NOTIFICATIONS incarnation
// from one StreamInfo snapshot so callers can bind it to the same sequence
// bounds.
func IdentityFromInfo(info *jetstream.StreamInfo) (string, error) {
	return identityScheme.FromInfo(info)
}
