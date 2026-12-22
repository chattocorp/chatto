package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/notificationstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

const (
	// The durable name and its filter set form one schema-capability
	// generation. Adding a source event that older binaries cannot decode must
	// use a new consumer name so those binaries cannot acknowledge its work.
	// v4 replaces retiredNotificationConsumerNames.
	notificationWorkerConsumerName = "chatto-notification-materializer-v4"
	notificationWorkerAckWait      = time.Minute
	notificationWorkerHeartbeat    = 15 * time.Second
	notificationWorkerRetryDelay   = 10 * time.Second
	notificationWorkerAckTimeout   = 5 * time.Second
	// Notification lifecycle is causal: one shared in-flight delivery keeps a
	// later leave/retraction/removal behind the source it supersedes, including
	// when several Chatto replicas share the consumer. Requests and push
	// delivery must not wait for this consumer: one failing delivery holds up
	// all others. They check the current domain state instead.
	notificationWorkerMaxPending = 1
	// notificationWorkerMaxAttempts is the number of attempts of one delivery
	// after which the worker sets its fact aside as a job. With
	// notificationWorkerRetryDelay, a failing fact holds up later facts for
	// about 20 seconds, so their alerts still meet
	// notificationAlertDeliveryTTL.
	notificationWorkerMaxAttempts = 3
	// notificationWorkerStalledAttempts is the number of attempts of one
	// delivery after which the diagnostics report the worker as stalled. The
	// worker reaches it, after about five minutes, only when it cannot set a
	// failing fact aside.
	notificationWorkerStalledAttempts = 30
)

// retiredNotificationConsumerNames are the durable EVT consumers that
// chatto-notification-materializer-v4 replaced. Replicas delete them when they
// are unused (consumer_retirement.go, ADR-123).
var retiredNotificationConsumerNames = []string{
	"chatto-notification-materializer-v1",
	"chatto-notification-materializer-v2",
	"chatto-notification-materializer-v3",
	"chatto-call-notifications-v1",
	"chatto-invitation-notifications-v1",
	"chatto-role-protection-notifications-v1",
	"chatto-configured-did-owners-v1",
}

var errUnsupportedNotificationEvent = errors.New("unsupported notification event")

// NotificationMaterializer consumes existing domain facts and applies their
// notification effects. It makes each decision from current projected state,
// then stores self-contained durable output before it acknowledges EVT. EVT
// contains no notification-only planning events and RUNTIME_STATE contains no
// notification work queue.
type NotificationMaterializer struct {
	core      *ChattoCore
	decisions events.ProjectionHandle[*NotificationDecisionProjection]
	ready     chan struct{}
	consumer  jetstream.Consumer
	// setAside runs the facts that kept failing in the worker.
	setAside *jobqueue.Effect
	// retryDelay is notificationWorkerRetryDelay. Tests shorten it.
	retryDelay time.Duration
}

func NewNotificationMaterializer(core *ChattoCore, decisions events.ProjectionHandle[*NotificationDecisionProjection]) *NotificationMaterializer {
	return &NotificationMaterializer{
		core:       core,
		decisions:  decisions,
		ready:      make(chan struct{}),
		retryDelay: notificationWorkerRetryDelay,
	}
}

// Initialize creates the durable consumer before projectors start. This
// closes the gap in which a source fact could commit before durable work
// discovery exists.
func (m *NotificationMaterializer) Initialize(ctx context.Context) error {
	consumer, err := ensureNotificationConsumer(ctx, m.core.storage.serverEvtStream)
	if err != nil {
		return err
	}
	m.consumer = consumer
	// The attempts have no limit: a long outage must not lose notifications.
	m.setAside, err = m.core.newEffectJob(jobTypeNotificationUpdate, m.core.storage.serverEvtStream, m.runSetAside, jobqueue.EffectOptions{
		MaxAttempts: jobqueue.UnlimitedAttempts, RetryDelay: 30 * time.Second,
	})
	if err != nil {
		return err
	}
	close(m.ready)
	return nil
}

func (m *NotificationMaterializer) Run(ctx context.Context) error {
	if err := m.core.WaitForProjectionsCurrent(ctx); err != nil {
		return fmt.Errorf("wait for projections before notification worker: %w", err)
	}
	if err := m.core.notificationOccurrences.WaitReady(ctx); err != nil {
		return fmt.Errorf("wait for notification projection before worker: %w", err)
	}

	worker, err := evtstream.NewEffectWorker(m.consumer, m.processOrSetAside, evtstream.EffectWorkerOptions{
		MaxConcurrent:     notificationWorkerMaxPending,
		RetryDelay:        m.retryDelay,
		AckTimeout:        notificationWorkerAckTimeout,
		HeartbeatInterval: notificationWorkerHeartbeat,
		Logger:            m.core.logger.WithPrefix("NotificationWorker"),
	})
	if err != nil {
		return fmt.Errorf("configure notification worker: %w", err)
	}

	err = worker.Run(ctx)
	if err == nil && ctx.Err() == nil {
		return errors.New("notification worker stopped unexpectedly")
	}
	return err
}

// WaitReady waits until the durable consumer exists. Serving must not begin
// before this boundary: DeliverNew can recover only source facts committed
// after the consumer was created.
func (m *NotificationMaterializer) WaitReady(ctx context.Context) error {
	select {
	case <-m.ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// notificationWorkerFilterSubjects selects the facts that create or end
// notifications. Role, permission, room group, and universal room changes are
// not among them: they change who can see a stored notification, and each read
// and push checks that (VisibleOccurrences).
func notificationWorkerFilterSubjects() []string {
	return slices.Concat([]string{
		evtstream.RoomEventTypeFilter(evtstream.EventMessagePosted),
		evtstream.RoomEventTypeFilter(evtstream.EventReactionAdded),
		evtstream.RoomEventTypeFilter(evtstream.EventReactionRemoved),
		evtstream.RoomEventTypeFilter(evtstream.EventMessageRetracted),
		evtstream.RoomEventTypeFilter(evtstream.EventUserLeftRoom),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomMemberRemoved),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomDeleted),
		evtstream.UserEventTypeFilter(evtstream.EventUserAccountDeleted),
	}, callNotificationSubjects(), invitationNotificationSubjects())
}

// ensureNotificationConsumer returns the existing consumer, or creates it. A
// new consumer always starts with new facts, also on an upgrade: it does not
// take over facts that a retired consumer had not handled (ADR-076).
func ensureNotificationConsumer(ctx context.Context, stream jetstream.Stream) (jetstream.Consumer, error) {
	filterSubjects := notificationWorkerFilterSubjects()
	existing, err := stream.Consumer(ctx, notificationWorkerConsumerName)
	if err == nil {
		if !sameNotificationWorkerFilterSubjects(filterSubjects, existing.CachedInfo().Config.FilterSubjects) {
			return nil, fmt.Errorf("notification materializer filter contract changed without a new consumer generation")
		}
	} else if !errors.Is(err, jetstream.ErrConsumerNotFound) {
		return nil, fmt.Errorf("read notification materializer consumer: %w", err)
	}
	consumer, err := evtstream.CreateEffectConsumer(ctx, stream, evtstream.EffectConsumerConfig{
		Name:           notificationWorkerConsumerName,
		Description:    "Shared durable worker for Chatto notification materialization",
		FilterSubjects: filterSubjects,
		AckWait:        notificationWorkerAckWait,
		MaxAckPending:  notificationWorkerMaxPending,
		DeliverPolicy:  jetstream.DeliverNewPolicy,
	})
	if err != nil {
		return nil, fmt.Errorf("create notification materializer consumer: %w", err)
	}
	return consumer, nil
}

func sameNotificationWorkerFilterSubjects(left, right []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(left)), slices.Sorted(slices.Values(right)))
}

// processDelivery drops a source fact whose notification output is invalid.
// Every attempt would build the same output. Other errors retry.
func (m *NotificationMaterializer) processDelivery(ctx context.Context, delivery events.DurableDelivery) error {
	err := m.applyDelivery(ctx, delivery)
	if errors.Is(err, notificationstream.ErrInvalidEvent) {
		return events.TerminateDelivery("invalid notification", err)
	}
	return err
}

func (m *NotificationMaterializer) applyDelivery(ctx context.Context, delivery events.DurableDelivery) error {
	var event evtv1.Event
	if err := proto.Unmarshal(delivery.Data, &event); err != nil {
		m.core.logger.Error("Terminating malformed notification delivery", "error", err)
		return events.TerminateDelivery("invalid Chatto event envelope", err)
	}
	position := events.SubjectPosition(delivery.Subject, delivery.StreamSequence)
	var err error
	switch event.GetEvent().(type) {
	case nil:
		// An unsupported or empty fact needs no projection.
		return m.materializeEvent(ctx, &event, delivery.StreamSequence)
	case *evtv1.Event_VoiceCallStarted, *evtv1.Event_VoiceCallParticipantJoined, *evtv1.Event_VoiceCallEnded:
		return m.processCall(ctx, &event)
	case *evtv1.Event_RoomInvitationCreated, *evtv1.Event_RoomInvitationAccepted, *evtv1.Event_RoomInvitationDeclined:
		return m.processInvitation(ctx, &event, delivery.StreamSequence)
	case *evtv1.Event_UserAccountDeleted:
		err = m.core.userModel.waitForUsers(ctx, position)
	default:
		err = m.core.roomModel.waitForLiveEVTEvent(ctx, position, &event)
	}
	if err != nil {
		return fmt.Errorf("wait for source projections: %w", err)
	}
	// Every subject that reaches this point is also a logical Notification
	// Decisions subject. Wait until the local current-state projection includes
	// this source fact; it may include later facts too, which intentionally
	// affect the decision.
	if err := m.decisions.Projector().WaitFor(ctx, position); err != nil {
		return fmt.Errorf("wait for notification decision projection: %w", err)
	}
	return m.materializeEvent(ctx, &event, delivery.StreamSequence)
}

func (m *NotificationMaterializer) materializeEvent(ctx context.Context, event *evtv1.Event, streamSequence uint64) error {
	if event.GetImportContext() != nil {
		return nil
	}
	if event.GetEvent() == nil && len(event.ProtoReflect().GetUnknown()) > 0 {
		return errUnsupportedNotificationEvent
	}
	if streamSequence == 0 {
		return invalidArgument("notification materialization requires an EVT stream sequence")
	}
	evaluatedAt := time.Now().UTC()
	switch payload := event.GetEvent().(type) {
	case *evtv1.Event_MessagePosted:
		return m.materializeMessage(ctx, event, streamSequence, evaluatedAt)
	case *evtv1.Event_ReactionAdded:
		return m.materializeReaction(ctx, event, payload.ReactionAdded, streamSequence, evaluatedAt)
	case *evtv1.Event_ReactionRemoved:
		return m.removeReaction(ctx, event, payload.ReactionRemoved, streamSequence)
	case *evtv1.Event_MessageRetracted:
		_, err := m.core.notificationOccurrences.RemoveTarget(ctx, payload.MessageRetracted.GetRoomId(), payload.MessageRetracted.GetEventId())
		if err == nil {
			m.publishBadgeAudienceInvalidations(ctx, payload.MessageRetracted.GetEventId(), event.GetActorId())
		}
		return err
	case *evtv1.Event_UserLeftRoom, *evtv1.Event_RoomMemberRemoved:
		left, ok := RoomDepartureOf(event)
		if !ok {
			return nil
		}
		_, err := m.core.notificationOccurrences.RemoveRoomForUser(ctx, left.UserID, left.RoomID, streamSequence)
		return err
	case *evtv1.Event_RoomDeleted:
		_, err := m.core.notificationOccurrences.RemoveRoom(ctx, payload.RoomDeleted.GetRoomId())
		return err
	case *evtv1.Event_UserAccountDeleted:
		userID := payload.UserAccountDeleted.GetUserId()
		if _, err := m.core.notificationOccurrences.PurgeUser(ctx, userID); err != nil {
			return err
		}
		return m.core.notificationOccurrences.purgeNotificationReadBoundaries(ctx, userID)
	}
	return nil
}

func (m *NotificationMaterializer) removeReaction(ctx context.Context, event *evtv1.Event, reaction *evtv1.ReactionRemovedEvent, streamSequence uint64) error {
	room, err := m.core.FindRoomByID(ctx, reaction.GetRoomId())
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("resolve reaction-removal room: %w", err)
	}
	target, err := m.core.GetRoomEventByEventID(ctx, KindOfRoom(room), room.GetId(), reaction.GetMessageEventId())
	if err != nil {
		return fmt.Errorf("resolve reaction-removal target: %w", err)
	}
	if target == nil || messageAuthorID(target) == "" || messageAuthorID(target) == event.GetActorId() {
		return nil
	}
	_, err = m.core.notificationOccurrences.RemoveReaction(
		ctx,
		messageAuthorID(target),
		reaction.GetRoomId(),
		reaction.GetMessageEventId(),
		event.GetActorId(),
		reaction.GetEmoji(),
		streamSequence,
	)
	return err
}

// publishBadgeAudienceInvalidations hints the users whose Badge attention a
// retracted message ended: they had attention in its scope while the message
// counted as not retracted and have none now.
func (m *NotificationMaterializer) publishBadgeAudienceInvalidations(ctx context.Context, messageEventID, actorID string) {
	decisions := m.decisions.Projection()
	var roomID, threadRootEventID string
	var message eventHandle
	var userIDs []string
	_ = decisions.withCurrent(time.Now().UTC(), func(snapshot *notificationDecisionSnapshot) error {
		roomID, threadRootEventID, message, userIDs = snapshot.badgeAudience(messageEventID)
		return nil
	})
	queries := make([]badgeQuery, 0, len(userIDs))
	for _, userID := range userIDs {
		query, err := m.core.notificationOccurrences.badgeQueryFor(ctx, userID, roomID, threadRootEventID)
		if err != nil {
			return
		}
		queries = append(queries, query)
	}
	var invalidations []notificationUnreadInvalidation
	_ = decisions.withCurrent(time.Now().UTC(), func(snapshot *notificationDecisionSnapshot) error {
		for _, query := range queries {
			live := query
			live.unretracted = message
			if snapshot.hasBadgeAttention(live) && !snapshot.hasBadgeAttention(query) {
				invalidations = append(invalidations, notificationUnreadInvalidation{
					userID: query.userID, actorID: actorID, roomID: roomID, threadRootEventID: threadRootEventID,
				})
			}
		}
		return nil
	})
	m.core.publishNotificationUnreadInvalidations(ctx, invalidations)
}

func (m *NotificationMaterializer) materializeMessage(ctx context.Context, event *evtv1.Event, streamSequence uint64, evaluatedAt time.Time) error {
	if createdAt := event.GetCreatedAt(); createdAt != nil && !createdAt.AsTime().UTC().Add(notificationTTL).After(time.Now().UTC()) {
		return nil
	}
	message := event.GetMessagePosted()
	if message == nil || message.GetEchoOfEventId() != "" || message.GetHistoricalImport() {
		return nil
	}
	if _, retracted, known := m.core.roomModel.latestBodyReference(event.GetId()); known && retracted {
		return nil
	}
	room, err := m.core.FindRoomByID(ctx, message.GetRoomId())
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("resolve notification source room: %w", err)
	}
	var parentActorID string
	if parentEventID := message.GetInReplyTo(); parentEventID != "" {
		parent, err := m.core.GetRoomEventByEventID(ctx, KindOfRoom(room), room.GetId(), parentEventID)
		if err != nil {
			return fmt.Errorf("resolve notification reply target: %w", err)
		}
		parentActorID = messageAuthorID(parent)
	}
	var decisions []notificationRecipientDecision
	if err := m.decisions.Projection().withCurrent(evaluatedAt, func(snapshot *notificationDecisionSnapshot) error {
		decisions = buildMessageNotificationDecisions(snapshot, event, streamSequence, parentActorID)
		return nil
	}); err != nil {
		return fmt.Errorf("derive current message notification decisions: %w", err)
	}
	return m.materializeInputs(ctx, newNotificationOccurrenceInputs(event, decisions), streamSequence)
}

func (m *NotificationMaterializer) materializeReaction(ctx context.Context, event *evtv1.Event, reaction *evtv1.ReactionAddedEvent, streamSequence uint64, evaluatedAt time.Time) error {
	if reaction.GetHistoricalImport() {
		return nil
	}
	if createdAt := event.GetCreatedAt(); createdAt != nil && !createdAt.AsTime().UTC().Add(notificationTTL).After(time.Now().UTC()) {
		return nil
	}
	current := m.core.roomModel.reactionMutationSnapshot(reaction.GetRoomId(), reaction.GetMessageEventId(), reaction.GetEmoji(), event.GetActorId())
	if !current.Exists || current.SourceEventID != event.GetId() {
		return nil
	}
	// A late reaction can follow the cleanup of its retracted message.
	if _, retracted, known := m.core.roomModel.latestBodyReference(reaction.GetMessageEventId()); known && retracted {
		return nil
	}
	room, err := m.core.FindRoomByID(ctx, reaction.GetRoomId())
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("resolve reaction notification room: %w", err)
	}
	target, err := m.core.GetRoomEventByEventID(ctx, KindOfRoom(room), reaction.GetRoomId(), reaction.GetMessageEventId())
	if err != nil {
		return fmt.Errorf("resolve reaction notification target: %w", err)
	}
	if target == nil {
		return nil
	}
	var inputs []CreateNotificationOccurrenceInput
	if err := m.decisions.Projection().withCurrent(evaluatedAt, func(snapshot *notificationDecisionSnapshot) error {
		recipientID := messageAuthorID(target)
		if !snapshot.canNotifyReaction(recipientID, event.GetActorId(), reaction.GetRoomId(), streamSequence) {
			return nil
		}
		reference := newNotificationMessageReference(reaction.GetRoomId(), reaction.GetMessageEventId())
		if threadRootEventID := target.GetMessagePosted().GetInThread(); threadRootEventID != "" {
			reference.ThreadRootEventId = &threadRootEventID
		}
		signal := &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_ReactionReceived{ReactionReceived: &notificationv1.ReactionReceived{Message: reference, Emoji: reaction.GetEmoji()}}}
		mode := snapshot.effectiveNotificationMode(recipientID, reaction.GetRoomId(), KindOfRoom(room), signal)
		if notificationModeProducesOccurrence(mode) {
			inputs = newNotificationOccurrenceInputs(event, []notificationRecipientDecision{{recipientID: recipientID, signal: signal, mode: mode}})
		}
		return nil
	}); err != nil {
		return fmt.Errorf("derive current reaction notification decision: %w", err)
	}
	return m.materializeInputs(ctx, inputs, streamSequence)
}

func (m *NotificationMaterializer) materializeInputs(ctx context.Context, inputs []CreateNotificationOccurrenceInput, streamSequence uint64) error {
	eligible := make([]CreateNotificationOccurrenceInput, 0, len(inputs))
	for _, input := range inputs {
		message := notificationSignalMessage(input.Signal)
		if message == nil {
			continue
		}
		cutoff := m.core.roomModel.roomHistoryCutoff(message.GetRoomId(), input.RecipientID)
		if cutoff != 0 {
			rootID, ok := m.core.roomModel.threadRootForMessage(message.GetRoomId(), message.GetEventId())
			if !ok || !m.core.roomModel.threadStartedAfter(message.GetRoomId(), rootID, cutoff) {
				continue
			}
		}
		input.SourceStreamSequence = streamSequence
		eligible = append(eligible, input)
	}
	invalidations, err := m.badgeTransitions(ctx, eligible, streamSequence)
	if err != nil {
		return err
	}
	m.core.publishNotificationUnreadInvalidations(ctx, invalidations)
	if err := m.core.notificationOccurrences.CreateMany(ctx, eligible); err != nil {
		return fmt.Errorf("create notification occurrences: %w", err)
	}
	return nil
}

// badgeTransitions returns one invalidation for each Badge recipient scope
// that the source at streamSequence turns from read into unread. Badge state
// is computed, so the materializer stores nothing; it only decides which
// clients should re-read.
func (m *NotificationMaterializer) badgeTransitions(ctx context.Context, inputs []CreateNotificationOccurrenceInput, streamSequence uint64) ([]notificationUnreadInvalidation, error) {
	type scope struct {
		userID, roomID, threadRootEventID, actorID string
	}
	seen := make(map[scope]struct{})
	scopes := make([]scope, 0)
	for _, input := range inputs {
		if input.Mode != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE {
			continue
		}
		message := notificationSignalMessage(input.Signal)
		if message == nil {
			continue
		}
		key := scope{userID: input.RecipientID, roomID: message.GetRoomId(), threadRootEventID: message.GetThreadRootEventId()}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		key.actorID = input.ActorID
		scopes = append(scopes, key)
	}
	if len(scopes) == 0 {
		return nil, nil
	}
	queries := make([]badgeQuery, len(scopes))
	for i, scope := range scopes {
		query, err := m.core.notificationOccurrences.badgeQueryFor(ctx, scope.userID, scope.roomID, scope.threadRootEventID)
		if err != nil {
			return nil, err
		}
		queries[i] = query
	}
	var invalidations []notificationUnreadInvalidation
	err := m.decisions.Projection().withCurrent(time.Now().UTC(), func(snapshot *notificationDecisionSnapshot) error {
		for i, query := range queries {
			before := query
			before.before = streamSequence
			if snapshot.hasBadgeAttention(before) || !snapshot.hasBadgeAttention(query) {
				continue
			}
			scope := scopes[i]
			invalidations = append(invalidations, notificationUnreadInvalidation{
				userID: scope.userID, actorID: scope.actorID, roomID: scope.roomID, threadRootEventID: scope.threadRootEventID,
			})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("derive Badge transitions: %w", err)
	}
	return invalidations, nil
}

// waitForDecisions waits before follow changes publish an unread-state hint.
// The durable decision worker remains the only owner of decision persistence.
func (m *NotificationMaterializer) waitForDecisions(ctx context.Context) error {
	return m.decisions.Projector().WaitForCurrent(ctx)
}
