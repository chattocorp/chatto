package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

const (
	// The durable name and its filter set form one schema-capability
	// generation. Adding a source event that older binaries cannot decode must
	// use a new consumer name so those binaries cannot acknowledge its work.
	configuredDIDConsumerName      = "chatto-configured-did-owners-v1"
	roleProtectionConsumerName     = "chatto-role-protection-notifications-v1"
	notificationWorkerConsumerName = "chatto-notification-materializer-v1"
	notificationWorkerAckWait      = time.Minute
	notificationWorkerHeartbeat    = 15 * time.Second
	notificationWorkerRetryDelay   = 10 * time.Second
	notificationWorkerAckTimeout   = 5 * time.Second
	// Notification lifecycle is causal: one shared in-flight delivery keeps a
	// later leave/retraction/removal behind the source it supersedes, including
	// when several Chatto replicas share the consumer.
	notificationWorkerMaxPending = 1
)

var errUnsupportedNotificationEvent = errors.New("unsupported notification event")

// NotificationMaterializer consumes existing domain facts and applies their
// notification effects. It makes each decision from current projected state,
// then stores self-contained durable output before it acknowledges EVT. EVT
// contains no notification-only planning events and RUNTIME_STATE contains no
// notification work queue.
type NotificationMaterializer struct {
	core                      *ChattoCore
	decisions                 events.ProjectionHandle[*NotificationDecisionProjection]
	assignConfiguredOwnerRole func(context.Context, string) error
	ready                     chan struct{}
	consumer                  jetstream.Consumer
	consumerInfoMu            sync.Mutex
	identityConsumer          jetstream.Consumer
	identityConsumerInfoMu    sync.Mutex
	protectionConsumer        jetstream.Consumer
	protectionConsumerInfoMu  sync.Mutex
	callConsumer              jetstream.Consumer
	callConsumerInfoMu        sync.Mutex
	invitationConsumer        jetstream.Consumer
	invitationConsumerInfoMu  sync.Mutex
}

func NewNotificationMaterializer(core *ChattoCore, decisions events.ProjectionHandle[*NotificationDecisionProjection]) *NotificationMaterializer {
	materializer := &NotificationMaterializer{
		core:      core,
		decisions: decisions,
		assignConfiguredOwnerRole: func(ctx context.Context, userID string) error {
			return core.AssignConfiguredOwnerRole(ctx, userID)
		},
		ready: make(chan struct{}),
	}
	return materializer
}

// Initialize creates the DeliverNew consumer before projectors start. This
// closes the gap in which a source fact could commit before durable work
// discovery exists.
func (m *NotificationMaterializer) Initialize(ctx context.Context) error {
	consumer, err := m.createConsumer(ctx)
	if err != nil {
		return err
	}
	m.consumer = consumer
	m.callConsumer, err = evtstream.CreateEffectConsumer(ctx, m.core.storage.serverEvtStream, evtstream.EffectConsumerConfig{
		Name: callNotificationConsumerName, Description: "Incoming call notifications", FilterSubjects: callNotificationSubjects(),
		AckWait: notificationWorkerAckWait, MaxAckPending: 1, DeliverPolicy: jetstream.DeliverNewPolicy,
	})
	if err != nil {
		return err
	}
	invitationConsumer, err := m.createInvitationConsumer(ctx)
	if err != nil {
		return err
	}
	m.invitationConsumer = invitationConsumer
	// Keep the existing materializer filter contract and its pending messages.
	m.protectionConsumer, err = evtstream.CreateEffectConsumer(ctx, m.core.storage.serverEvtStream, evtstream.EffectConsumerConfig{
		Name: roleProtectionConsumerName, Description: "Reconcile notification visibility after role protection changes",
		FilterSubjects: []string{roleProtectionSubject()}, AckWait: notificationWorkerAckWait, MaxAckPending: 1, DeliverPolicy: jetstream.DeliverNewPolicy,
	})
	if err != nil {
		return err
	}
	m.identityConsumer, err = evtstream.CreateEffectConsumer(ctx, m.core.storage.serverEvtStream, evtstream.EffectConsumerConfig{
		Name: configuredDIDConsumerName, Description: "Materialize configured DID owner roles",
		FilterSubjects: []string{evtstream.UserEventTypeFilter(evtstream.EventUserExternalIdentityLinked)}, AckWait: notificationWorkerAckWait, MaxAckPending: 1, DeliverPolicy: jetstream.DeliverNewPolicy,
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

	worker, err := evtstream.NewEffectWorker(m.consumer, m.processDelivery, evtstream.EffectWorkerOptions{
		MaxConcurrent:     notificationWorkerMaxPending,
		RetryDelay:        notificationWorkerRetryDelay,
		AckTimeout:        notificationWorkerAckTimeout,
		HeartbeatInterval: notificationWorkerHeartbeat,
		Logger:            m.core.logger.WithPrefix("NotificationWorker"),
	})
	if err != nil {
		return fmt.Errorf("configure notification worker: %w", err)
	}

	callWorker, err := evtstream.NewEffectWorker(m.callConsumer, m.processCallDelivery, evtstream.EffectWorkerOptions{
		MaxConcurrent: 1, RetryDelay: notificationWorkerRetryDelay, AckTimeout: notificationWorkerAckTimeout,
		HeartbeatInterval: notificationWorkerHeartbeat, Logger: m.core.logger.WithPrefix("CallNotificationWorker"),
	})
	if err != nil {
		return err
	}
	invitationWorker, err := evtstream.NewEffectWorker(m.invitationConsumer, m.processInvitationDelivery, evtstream.EffectWorkerOptions{
		MaxConcurrent: 1, RetryDelay: notificationWorkerRetryDelay, AckTimeout: notificationWorkerAckTimeout,
		HeartbeatInterval: notificationWorkerHeartbeat, Logger: m.core.logger.WithPrefix("InvitationNotificationWorker"),
	})
	if err != nil {
		return err
	}
	protectionWorker, err := evtstream.NewEffectWorker(m.protectionConsumer, m.processProtectionDelivery, evtstream.EffectWorkerOptions{
		MaxConcurrent: 1, RetryDelay: notificationWorkerRetryDelay, AckTimeout: notificationWorkerAckTimeout, HeartbeatInterval: notificationWorkerHeartbeat, Logger: m.core.logger.WithPrefix("RoleProtectionNotificationWorker"),
	})
	if err != nil {
		return err
	}
	identityWorker, err := evtstream.NewEffectWorker(m.identityConsumer, m.processDelivery, evtstream.EffectWorkerOptions{
		MaxConcurrent: 1, RetryDelay: notificationWorkerRetryDelay, AckTimeout: notificationWorkerAckTimeout, HeartbeatInterval: notificationWorkerHeartbeat, Logger: m.core.logger.WithPrefix("ConfiguredDIDOwnerWorker"),
	})
	if err != nil {
		return err
	}
	group, workerCtx := errgroup.WithContext(ctx)
	group.Go(func() error { return callWorker.Run(workerCtx) })
	group.Go(func() error { return identityWorker.Run(workerCtx) })
	group.Go(func() error { return protectionWorker.Run(workerCtx) })
	group.Go(func() error { return worker.Run(workerCtx) })
	group.Go(func() error { return invitationWorker.Run(workerCtx) })
	err = group.Wait()
	if err == nil && ctx.Err() == nil {
		return errors.New("notification worker stopped unexpectedly")
	}
	return err
}

// consumerInfo serializes nats.go's cached consumer metadata mutation. The
// materializer polls this from its lifecycle loop while request paths wait for
// read-your-writes, and the shared consumer handle is not safe for concurrent
// Info calls.
func (m *NotificationMaterializer) consumerInfo(ctx context.Context) (*jetstream.ConsumerInfo, error) {
	m.consumerInfoMu.Lock()
	defer m.consumerInfoMu.Unlock()
	return m.consumer.Info(ctx)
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

// WaitThrough waits until the shared durable consumer has acknowledged the
// triggering EVT sequence. Request paths use this only for read-your-writes;
// the worker remains the sole owner of occurrence creation and cleanup.
func (m *NotificationMaterializer) WaitThrough(ctx context.Context, streamSequence uint64) error {
	if m == nil || streamSequence == 0 {
		return nil
	}
	if err := m.WaitReady(ctx); err != nil {
		return err
	}
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		info, err := m.consumerInfo(ctx)
		if err != nil {
			return fmt.Errorf("read notification consumer progress: %w", err)
		}
		if info.AckFloor.Stream >= streamSequence ||
			(info.Delivered.Consumer == 0 && info.NumAckPending == 0 && info.Delivered.Stream >= streamSequence) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// WaitCurrent captures the latest EVT sequence relevant to the notification
// worker and waits until the durable consumer has acknowledged it. A fresh
// DeliverNew consumer reports its creation-time stream floor as delivered with
// consumer sequence zero; that boundary is intentionally considered current
// because Notifications 2.0 does not replay older facts.
func (m *NotificationMaterializer) WaitCurrent(ctx context.Context) error {
	if m == nil {
		return nil
	}
	if err := m.WaitReady(ctx); err != nil {
		return err
	}
	if err := m.waitEffectCurrent(ctx, []string{evtstream.UserEventTypeFilter(evtstream.EventUserExternalIdentityLinked)}, m.identityConsumer, &m.identityConsumerInfoMu); err != nil {
		return err
	}
	if err := m.waitMessageCurrent(ctx); err != nil {
		return err
	}
	if err := m.waitEffectCurrent(ctx, []string{roleProtectionSubject()}, m.protectionConsumer, &m.protectionConsumerInfoMu); err != nil {
		return err
	}
	if err := m.waitEffectCurrent(ctx, callNotificationSubjects(), m.callConsumer, &m.callConsumerInfoMu); err != nil {
		return err
	}
	if err := m.waitEffectCurrent(ctx, invitationNotificationSubjects(), m.invitationConsumer, &m.invitationConsumerInfoMu); err != nil {
		return err
	}
	return m.core.notificationOccurrences.projection.Projector().WaitForCurrent(ctx)
}

func (m *NotificationMaterializer) waitEffectCurrent(ctx context.Context, subjects []string, consumer jetstream.Consumer, mu *sync.Mutex) error {
	var boundary uint64
	for _, subject := range subjects {
		position, err := m.core.EventPublisher.LastSubjectPosition(ctx, subject)
		if err != nil {
			return err
		}
		boundary = max(boundary, position.Seq)
	}
	if boundary == 0 {
		return nil
	}
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		mu.Lock()
		info, err := consumer.Info(ctx)
		mu.Unlock()
		if err != nil {
			return err
		}
		if info.AckFloor.Stream >= boundary || (info.NumAckPending == 0 && info.Delivered.Stream >= boundary) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func roleProtectionSubject() string {
	return evtstream.RBACEventTypeFilter(evtstream.EventRBACRoleProtectionChanged)
}

// An earlier message may still be producing an occurrence on the original
// consumer. Finish that work before taking the cleanup snapshot.
func (m *NotificationMaterializer) processProtectionDelivery(ctx context.Context, delivery events.DurableDelivery) error {
	if err := m.waitMessageCurrent(ctx); err != nil {
		return err
	}
	if err := m.core.notificationOccurrences.projection.Projector().WaitForCurrent(ctx); err != nil {
		return err
	}
	return m.processDelivery(ctx, delivery)
}

func (m *NotificationMaterializer) waitMessageCurrent(ctx context.Context) error {
	var boundary uint64
	for _, filter := range notificationWorkerFilterSubjects() {
		position, err := m.core.EventPublisher.LastSubjectPosition(ctx, filter)
		if err != nil {
			return fmt.Errorf("capture current notification worker boundary for %s: %w", filter, err)
		}
		if position.Seq > boundary {
			boundary = position.Seq
		}
	}
	return m.WaitThrough(ctx, boundary)
}

func notificationWorkerFilterSubjects() []string {
	return []string{
		evtstream.RoomEventTypeFilter(evtstream.EventMessagePosted),
		evtstream.RoomEventTypeFilter(evtstream.EventReactionAdded),
		evtstream.RoomEventTypeFilter(evtstream.EventReactionRemoved),
		evtstream.RoomEventTypeFilter(evtstream.EventMessageRetracted),
		evtstream.RoomEventTypeFilter(evtstream.EventUserLeftRoom),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomMemberRemoved),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomMemberBanned),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomUniversalChanged),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomDeleted),
		evtstream.GroupEventTypeFilter(evtstream.EventRoomAddedToGroup),
		evtstream.GroupEventTypeFilter(evtstream.EventRoomRemovedFromGroup),
		evtstream.GroupEventTypeFilter(evtstream.EventRoomGroupDeleted),
		evtstream.UserEventTypeFilter(evtstream.EventUserAccountDeleted),
		evtstream.UserEventTypeFilter(evtstream.EventUserVerifiedEmailAdded),
		evtstream.RBACEventTypeFilter(evtstream.EventRBACRoleDeleted),
		evtstream.RBACEventTypeFilter(evtstream.EventRBACRoleAssigned),
		evtstream.RBACEventTypeFilter(evtstream.EventRBACRoleRevoked),
		evtstream.RBACEventTypeFilter(evtstream.EventRBACPermissionGranted),
		evtstream.RBACEventTypeFilter(evtstream.EventRBACPermissionDenied),
		evtstream.RBACEventTypeFilter(evtstream.EventRBACPermissionCleared),
	}
}

func (m *NotificationMaterializer) createConsumer(ctx context.Context) (jetstream.Consumer, error) {
	filterSubjects := notificationWorkerFilterSubjects()
	existing, err := m.core.storage.serverEvtStream.Consumer(ctx, notificationWorkerConsumerName)
	if err == nil {
		info, infoErr := existing.Info(ctx)
		if infoErr != nil {
			return nil, fmt.Errorf("read existing notification materializer consumer: %w", infoErr)
		}
		if !sameNotificationWorkerFilterSubjects(filterSubjects, info.Config.FilterSubjects) {
			return nil, fmt.Errorf("notification materializer filter contract changed without a new consumer generation")
		}
	} else if !errors.Is(err, jetstream.ErrConsumerNotFound) {
		return nil, fmt.Errorf("read notification materializer consumer: %w", err)
	}
	// Notification derivation starts with Notifications 2.0. DeliverNew
	// begins at the consumer's creation boundary and avoids manufacturing
	// occurrences for the server's pre-upgrade message history on rollout.
	consumer, err := evtstream.CreateEffectConsumer(ctx, m.core.storage.serverEvtStream, evtstream.EffectConsumerConfig{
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
	left = slices.Clone(left)
	right = slices.Clone(right)
	slices.Sort(left)
	slices.Sort(right)
	return slices.Equal(left, right)
}

func (m *NotificationMaterializer) processDelivery(ctx context.Context, delivery events.DurableDelivery) error {
	var event evtv1.Event
	if err := proto.Unmarshal(delivery.Data, &event); err != nil {
		m.core.logger.Error("Terminating malformed notification delivery", "error", err)
		return events.TerminateDelivery("invalid Chatto event envelope", err)
	}
	position := events.SubjectPosition(delivery.Subject, delivery.StreamSequence)
	// Every worker subject is also a logical Notification Decisions subject.
	// Wait until the local current-state projection includes this source fact;
	// it may include later facts too, which intentionally affect the decision.
	if err := m.decisions.Projector().WaitFor(ctx, position); err != nil {
		return fmt.Errorf("wait for notification decision projection: %w", err)
	}
	switch event.GetEvent().(type) {
	case *evtv1.Event_UserExternalIdentityLinked:
		if err := m.core.userModel.waitForUserAuth(ctx, position); err != nil {
			return err
		}
	case *evtv1.Event_UserAccountDeleted, *evtv1.Event_UserVerifiedEmailAdded:
		if err := m.core.userModel.waitForUsers(ctx, position); err != nil {
			return fmt.Errorf("wait for user projection: %w", err)
		}
	case *evtv1.Event_RbacRoleProtectionChanged, *evtv1.Event_RbacRoleDeleted,
		*evtv1.Event_RbacRoleAssigned,
		*evtv1.Event_RbacRoleRevoked,
		*evtv1.Event_RbacPermissionGranted,
		*evtv1.Event_RbacPermissionDenied,
		*evtv1.Event_RbacPermissionCleared:
		if err := m.core.rbacModel.waitFor(ctx, position); err != nil {
			return fmt.Errorf("wait for RBAC projection: %w", err)
		}
	case *evtv1.Event_RoomAddedToGroup, *evtv1.Event_RoomRemovedFromGroup, *evtv1.Event_RoomGroupDeleted:
		if err := m.core.roomModel.waitForGroupLayout(ctx, position); err != nil {
			return fmt.Errorf("wait for room group projection: %w", err)
		}
	default:
		if err := m.core.roomModel.waitForLiveEVTEvent(ctx, position, &event); err != nil {
			return fmt.Errorf("wait for room projections: %w", err)
		}
	}
	if err := m.materializeEvent(ctx, &event, delivery.StreamSequence); err != nil {
		return err
	}
	return nil
}

func (m *NotificationMaterializer) materializeEvent(ctx context.Context, event *evtv1.Event, streamSequence uint64) error {
	if event.GetImportContext() != nil {
		return nil
	}
	if event == nil {
		return nil
	}
	if event.GetEvent() == nil && len(event.ProtoReflect().GetUnknown()) > 0 {
		return errUnsupportedNotificationEvent
	}
	visibilityAt := time.Now().UTC()
	switch payload := event.GetEvent().(type) {
	case *evtv1.Event_MessagePosted:
		if streamSequence == 0 {
			return invalidArgument("notification materialization requires an EVT stream sequence")
		}
		return m.materializeMessage(ctx, event, streamSequence, visibilityAt)
	case *evtv1.Event_ReactionAdded:
		if streamSequence == 0 {
			return invalidArgument("notification materialization requires an EVT stream sequence")
		}
		return m.materializeReaction(ctx, event, payload.ReactionAdded, streamSequence, visibilityAt)
	case *evtv1.Event_ReactionRemoved:
		if streamSequence == 0 {
			return invalidArgument("notification materialization requires an EVT stream sequence")
		}
		return m.removeReaction(ctx, event, payload.ReactionRemoved, streamSequence)
	case *evtv1.Event_MessageRetracted:
		_, err := m.core.notificationOccurrences.RemoveTarget(ctx, payload.MessageRetracted.GetRoomId(), payload.MessageRetracted.GetEventId())
		if err == nil {
			m.publishBadgeAudienceInvalidations(ctx, payload.MessageRetracted.GetEventId(), event.GetActorId())
		}
		return err
	case *evtv1.Event_UserLeftRoom:
		if err := m.recordVisibilityBoundary(ctx, event.GetActorId(), payload.UserLeftRoom.GetRoomId(), streamSequence); err != nil {
			return err
		}
		_, err := m.core.notificationOccurrences.RemoveRoomForUser(ctx, event.GetActorId(), payload.UserLeftRoom.GetRoomId(), streamSequence)
		return err
	case *evtv1.Event_RoomMemberRemoved:
		if err := m.recordVisibilityBoundary(ctx, payload.RoomMemberRemoved.GetUserId(), payload.RoomMemberRemoved.GetRoomId(), streamSequence); err != nil {
			return err
		}
		_, err := m.core.notificationOccurrences.RemoveRoomForUser(ctx, payload.RoomMemberRemoved.GetUserId(), payload.RoomMemberRemoved.GetRoomId(), streamSequence)
		return err
	case *evtv1.Event_RoomMemberBanned:
		return m.reconcileOccurrenceVisibility(ctx, payload.RoomMemberBanned.GetUserId(), payload.RoomMemberBanned.GetRoomId(), streamSequence, visibilityAt)
	case *evtv1.Event_RoomUniversalChanged:
		return m.reconcileOccurrenceVisibility(ctx, "", payload.RoomUniversalChanged.GetRoomId(), streamSequence, visibilityAt)
	case *evtv1.Event_RoomAddedToGroup:
		return m.reconcileOccurrenceVisibility(ctx, "", payload.RoomAddedToGroup.GetRoomId(), streamSequence, visibilityAt)
	case *evtv1.Event_RoomRemovedFromGroup:
		return m.reconcileOccurrenceVisibility(ctx, "", payload.RoomRemovedFromGroup.GetRoomId(), streamSequence, visibilityAt)
	case *evtv1.Event_RoomGroupDeleted:
		return m.reconcileOccurrenceVisibility(ctx, "", "", streamSequence, visibilityAt)
	case *evtv1.Event_RoomDeleted:
		_, err := m.core.notificationOccurrences.RemoveRoom(ctx, payload.RoomDeleted.GetRoomId())
		return err
	case *evtv1.Event_UserAccountDeleted:
		userID := payload.UserAccountDeleted.GetUserId()
		if _, err := m.core.notificationOccurrences.PurgeUser(ctx, userID); err != nil {
			return err
		}
		if err := m.core.notificationOccurrences.purgeNotificationReadBoundaries(ctx, userID); err != nil {
			return err
		}
		return m.purgeVisibilityBoundaries(ctx, userID)
	case *evtv1.Event_UserExternalIdentityLinked:
		return m.materializeConfiguredOwner(ctx, payload.UserExternalIdentityLinked.GetUserId())
	case *evtv1.Event_UserVerifiedEmailAdded:
		return m.materializeConfiguredOwner(ctx, payload.UserVerifiedEmailAdded.GetUserId())
	case *evtv1.Event_RbacRoleAssigned:
		return m.reconcileOccurrenceVisibility(ctx, payload.RbacRoleAssigned.GetUserId(), "", streamSequence, visibilityAt)
	case *evtv1.Event_RbacRoleRevoked:
		return m.reconcileOccurrenceVisibility(ctx, payload.RbacRoleRevoked.GetUserId(), "", streamSequence, visibilityAt)
	case *evtv1.Event_RbacRoleProtectionChanged, *evtv1.Event_RbacRoleDeleted:
		return m.reconcileOccurrenceVisibility(ctx, "", "", streamSequence, visibilityAt)
	case *evtv1.Event_RbacPermissionGranted:
		return m.reconcilePermissionVisibility(ctx, payload.RbacPermissionGranted.GetPermission(), payload.RbacPermissionGranted.GetScope(), payload.RbacPermissionGranted.GetSubject(), streamSequence, visibilityAt)
	case *evtv1.Event_RbacPermissionDenied:
		return m.reconcilePermissionVisibility(ctx, payload.RbacPermissionDenied.GetPermission(), payload.RbacPermissionDenied.GetScope(), payload.RbacPermissionDenied.GetSubject(), streamSequence, visibilityAt)
	case *evtv1.Event_RbacPermissionCleared:
		return m.reconcilePermissionVisibility(ctx, payload.RbacPermissionCleared.GetPermission(), payload.RbacPermissionCleared.GetScope(), payload.RbacPermissionCleared.GetSubject(), streamSequence, visibilityAt)
	}
	return nil
}

// materializeConfiguredOwner keeps configured-owner authorization represented by
// the same durable RBAC fact used by current notification visibility. The
// source email or identity fact remains pending until this converges.
func (m *NotificationMaterializer) materializeConfiguredOwner(ctx context.Context, userID string) error {
	if userID == "" {
		return nil
	}
	configured, err := m.core.isConfiguredOwner(ctx, userID)
	if err != nil {
		return err
	}
	if configured && !m.core.rbacModel.hasRole(userID, RoleOwner) {
		return m.assignConfiguredOwnerRole(ctx, userID)
	}
	return nil
}

func (m *NotificationMaterializer) reconcilePermissionVisibility(
	ctx context.Context,
	permission string,
	scope *evtv1.RbacPermissionScope,
	subject *evtv1.RbacPermissionSubject,
	streamSequence uint64,
	visibilityAt time.Time,
) error {
	if !notificationVisibilityPermission(permission) {
		return nil
	}
	var userID, roomID string
	if subject.GetKind() == evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_USER {
		userID = subject.GetId()
	}
	if scope.GetKind() == evtv1.RbacPermissionScopeKind_RBAC_PERMISSION_SCOPE_KIND_ROOM {
		roomID = scope.GetId()
	}
	return m.reconcileOccurrenceVisibility(ctx, userID, roomID, streamSequence, visibilityAt)
}

// reconcileOccurrenceVisibility handles effective membership changes that do
// not emit an explicit leave event, such as disabling a universal room,
// moving it across permission scopes, or changing room.join or message.read
// RBAC. These facts are rare administrative operations. The materializer is
// the sole lifecycle writer. The NOTIFICATIONS projection supplies the
// complete candidate set. Selected occurrence removals and visibility
// boundaries are committed as idempotent lifecycle facts. Badge attention is
// computed from current visibility, so it only needs invalidation hints.
func (m *NotificationMaterializer) reconcileOccurrenceVisibility(ctx context.Context, userID, roomID string, streamSequence uint64, visibilityAt time.Time) error {
	entries := m.core.notificationOccurrences.projection.Projection().allOccurrences(m.core.notificationOccurrences.now().UTC())
	type recipientRoom struct {
		recipientID string
		roomID      string
	}
	type visibilityCandidates struct {
		occurrences []*notificationv1.NotificationOccurrence
	}
	candidatesByPair := make(map[recipientRoom]*visibilityCandidates)
	candidatesFor := func(pair recipientRoom) *visibilityCandidates {
		candidates := candidatesByPair[pair]
		if candidates == nil {
			candidates = &visibilityCandidates{}
			candidatesByPair[pair] = candidates
		}
		return candidates
	}
	for _, occurrence := range entries {
		if notificationSignalMessage(occurrence.GetSignal()) == nil && occurrence.GetSignal().GetIncomingCall() == nil {
			continue
		}
		targetRoomID := NotificationOccurrenceRoomID(occurrence)
		if (userID != "" && occurrence.GetRecipientId() != userID) || targetRoomID == "" || (roomID != "" && targetRoomID != roomID) ||
			(streamSequence != 0 && occurrence.GetSourceStreamSequence() >= streamSequence) {
			continue
		}
		pair := recipientRoom{recipientID: occurrence.GetRecipientId(), roomID: targetRoomID}
		candidates := candidatesFor(pair)
		candidates.occurrences = append(candidates.occurrences, occurrence)
	}
	m.publishVisibilityBadgeHints(ctx, userID, roomID, visibilityAt)
	if len(candidatesByPair) == 0 {
		return nil
	}
	type currentVisibility struct {
		call        bool
		broad       bool
		interaction bool
	}
	visibilityByPair := make(map[recipientRoom]currentVisibility, len(candidatesByPair))
	if err := m.decisions.Projection().withCurrent(visibilityAt, func(snapshot *notificationDecisionSnapshot) error {
		for pair := range candidatesByPair {
			visibilityByPair[pair] = currentVisibility{
				call:        snapshot.membershipExists(pair.recipientID, pair.roomID) && snapshot.roomPermissionAllowed(pair.recipientID, pair.roomID, snapshot.groups.Groups.GroupForRoom(pair.roomID), PermCallJoin),
				broad:       snapshot.notificationVisibilityExists(pair.recipientID, pair.roomID),
				interaction: snapshot.notificationInteractionVisibilityExists(pair.recipientID, pair.roomID),
			}
		}
		return nil
	}); err != nil {
		return fmt.Errorf("derive current notification visibility: %w", err)
	}

	toRemove := make([]*notificationv1.NotificationOccurrence, 0)
	for pair, candidates := range candidatesByPair {
		visibility := visibilityByPair[pair]
		broadVisibility := visibility.broad
		interactionVisibility := visibility.interaction
		if !broadVisibility && !interactionVisibility && slices.ContainsFunc(candidates.occurrences, func(o *notificationv1.NotificationOccurrence) bool {
			return notificationSignalMessage(o.GetSignal()) != nil
		}) {
			if err := m.recordVisibilityBoundary(ctx, pair.recipientID, pair.roomID, streamSequence); err != nil {
				return err
			}
		}
		for _, occurrence := range candidates.occurrences {
			if occurrence.GetSignal().GetIncomingCall() != nil {
				if !visibility.call {
					toRemove = append(toRemove, occurrence)
				}
				continue
			}
			if broadVisibility || (interactionVisibility && m.notificationTargetHasInteraction(pair.recipientID, pair.roomID, occurrence.GetSignal())) {
				continue
			}
			toRemove = append(toRemove, occurrence)
		}
	}
	if len(toRemove) > 0 {
		if _, err := m.core.notificationOccurrences.deleteOccurrences(ctx, toRemove); err != nil {
			return err
		}
	}
	return nil
}

// publishVisibilityBadgeHints hints the rooms whose Badge attention a
// visibility change can affect. A user-scoped change hints the user's rooms; a
// room-scoped change hints the room's current members. Hints go only to rooms
// that the user belongs to or can currently join, so they reveal no other
// rooms. Server-wide and room-group-wide changes send no hints; clients
// converge when they next read their rooms.
func (m *NotificationMaterializer) publishVisibilityBadgeHints(ctx context.Context, userID, roomID string, at time.Time) {
	var invalidations []notificationUnreadInvalidation
	_ = m.decisions.Projection().withCurrent(at, func(snapshot *notificationDecisionSnapshot) error {
		switch {
		case userID != "":
			for _, candidateRoom := range snapshot.badgeRoomsForUser(userID) {
				if roomID == "" || candidateRoom == roomID {
					invalidations = append(invalidations, notificationUnreadInvalidation{userID: userID, roomID: candidateRoom})
				}
			}
		case roomID != "":
			for _, member := range snapshot.roomMemberIDs(roomID) {
				invalidations = append(invalidations, notificationUnreadInvalidation{userID: member, roomID: roomID})
			}
		}
		return nil
	})
	m.core.publishNotificationUnreadInvalidations(ctx, invalidations)
}

func (m *NotificationMaterializer) notificationTargetHasInteraction(userID, roomID string, signal *notificationv1.NotificationSignal) bool {
	message := notificationSignalMessage(signal)
	if message == nil {
		return false
	}
	rootID, exists := m.core.roomModel.threadRootForMessage(roomID, message.GetEventId())
	return exists && m.core.roomModel.hasThreadInteraction(userID, roomID, rootID)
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
	if err == nil {
		authorID := messageAuthorID(target)
		visible := false
		_ = m.decisions.Projection().withCurrent(time.Now().UTC(), func(snapshot *notificationDecisionSnapshot) error {
			visible = snapshot.badgeRoomVisible(authorID, reaction.GetRoomId())
			return nil
		})
		if visible {
			m.core.NotifyNotificationUnreadStateChanged(ctx, authorID, event.GetActorId(), reaction.GetRoomId(), target.GetMessagePosted().GetInThread())
		}
	}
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
		decisions = buildMessageNotificationDecisions(snapshot, event, parentActorID)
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
		_, active := snapshot.activeUsers[recipientID]
		if recipientID == "" || !active || recipientID == event.GetActorId() || !snapshot.notificationVisibilityExists(recipientID, reaction.GetRoomId()) {
			return nil
		}
		reference := newNotificationMessageReference(reaction.GetRoomId(), reaction.GetMessageEventId())
		if threadRootEventID := target.GetMessagePosted().GetInThread(); threadRootEventID != "" {
			reference.ThreadRootEventId = &threadRootEventID
		}
		signal := &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_ReactionReceived{ReactionReceived: &notificationv1.ReactionReceived{Message: reference, Emoji: reaction.GetEmoji()}}}
		mode := snapshot.effectiveNotificationMode(recipientID, reaction.GetRoomId(), KindOfRoom(room), signal)
		if notificationModeProducesAttention(mode) {
			inputs = newNotificationOccurrenceInputs(event, []notificationRecipientDecision{{recipientID: recipientID, signal: signal, mode: mode}})
		}
		return nil
	}); err != nil {
		return fmt.Errorf("derive current reaction notification decision: %w", err)
	}
	for _, input := range inputs {
		if err := m.materializeInput(ctx, input, streamSequence); err != nil {
			return err
		}
	}
	return nil
}

func (m *NotificationMaterializer) materializeInput(ctx context.Context, input CreateNotificationOccurrenceInput, streamSequence uint64) error {
	return m.materializeInputs(ctx, []CreateNotificationOccurrenceInput{input}, streamSequence)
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
		afterBoundary, err := m.sourceAfterVisibilityBoundary(ctx, input.RecipientID, message.GetRoomId(), streamSequence)
		if err != nil {
			return err
		}
		if !afterBoundary {
			continue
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
