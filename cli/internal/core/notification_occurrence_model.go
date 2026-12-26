package core

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"

	"github.com/charmbracelet/log"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/notificationstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"github.com/chattocorp/chatto/pkg/events"
)

const (
	notificationPhysicalDeleteRetry = time.Minute
	notificationLifecycleBatchSize  = 100
	// notificationVisibilityChunkSize bounds how long one visibility check
	// holds the content-view barrier, which also blocks event application.
	notificationVisibilityChunkSize = 256
)

type CreateNotificationOccurrenceInput struct {
	RecipientID          string
	SourceEventID        string
	SourceCreated        time.Time
	ActorID              string
	Signal               *notificationv1.NotificationSignal
	Mode                 evtv1.NotificationDeliveryMode
	AttentionLevel       notificationv1.NotificationAttentionLevel
	SourceStreamSequence uint64
	InitiallyRead        bool
	SkipReadLookup       bool
}

// NotificationOccurrenceModel owns commands and reads over the bounded
// NOTIFICATIONS event log and its process-wide framework projection.
type NotificationOccurrenceModel struct {
	core       *ChattoCore
	projection events.ProjectionHandle[*NotificationProjection]
	publisher  *notificationstream.Publisher
	stream     jetstream.Stream
	kv         jetstream.KeyValue
	logger     *log.Logger
	now        func() time.Time

	cleanedMu sync.Mutex
	// cleaned retains successful secure-deletion results only through the
	// matching tombstone lifetime, avoiding repeated broker calls without
	// growing for the lifetime of the process.
	cleaned map[uint64]time.Time
}

func NewNotificationOccurrenceModel(
	core *ChattoCore,
	projection events.ProjectionHandle[*NotificationProjection],
	publisher *notificationstream.Publisher,
	stream jetstream.Stream,
	kv jetstream.KeyValue,
	logger *log.Logger,
) *NotificationOccurrenceModel {
	return &NotificationOccurrenceModel{
		core:       core,
		projection: projection,
		publisher:  publisher,
		stream:     stream,
		kv:         kv,
		logger:     logger,
		now:        time.Now,
		cleaned:    make(map[uint64]time.Time),
	}
}

func (c *ChattoCore) NotificationOccurrences() *NotificationOccurrenceModel {
	return c.notificationOccurrences
}

// WaitCurrent waits until this replica has applied all stored notifications.
// It does not wait for the notification worker, which can be behind EVT:
// VisibleOccurrences rejects targets whose cleanup is still queued.
func (m *NotificationOccurrenceModel) WaitCurrent(ctx context.Context) error {
	return m.projection.Projector().WaitForCurrent(ctx)
}

func (m *NotificationOccurrenceModel) WaitReady(ctx context.Context) error {
	if err := m.core.notificationBoundaries.waitReady(ctx); err != nil {
		return err
	}
	return m.projection.Projector().WaitForStartup(ctx)
}

func (m *NotificationOccurrenceModel) Resync(ctx context.Context) error {
	if err := m.core.notificationBoundaries.resync(ctx); err != nil {
		return err
	}
	return m.projection.Projector().WaitForCurrent(ctx)
}

func (m *NotificationOccurrenceModel) Run(ctx context.Context) error {
	if err := m.WaitReady(ctx); err != nil {
		return err
	}
	if _, err := m.reconcileCoveredUnread(ctx); err != nil && ctx.Err() == nil {
		m.logger.Warn("Notification read-boundary startup reconciliation will retry", "error", err)
		m.core.notificationBoundaries.requeueReadChanges(nil, true)
	}
	reconcileChangedBoundaries := func() {
		scopes, fullRepair := m.core.notificationBoundaries.takeReadChanges()
		if fullRepair || len(scopes) > 0 {
			if fullRepair {
				scopes = nil
			}
			if _, err := m.reconcileCoveredUnread(ctx, scopes...); err != nil && ctx.Err() == nil {
				m.logger.Warn("Notification read-boundary reconciliation will retry", "error", err)
				m.core.notificationBoundaries.requeueReadChanges(scopes, fullRepair)
			}
		}
	}
	runMaintenance := func() {
		now := m.now().UTC()
		expiredUsers := m.projection.Projection().pruneExpired(now)
		invalidations := make([]*notificationv1.NotificationOccurrence, 0, len(expiredUsers))
		for _, userID := range expiredUsers {
			invalidations = append(invalidations, &notificationv1.NotificationOccurrence{RecipientId: userID})
		}
		m.core.publishNotificationOccurrenceInvalidations(ctx, invalidations, false)
		m.cleanupDismissedSignals(ctx, now)
	}
	runMaintenance()
	ticker := time.NewTicker(notificationPhysicalDeleteRetry)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-m.core.notificationBoundaries.readChanges():
			reconcileChangedBoundaries()
		case <-ticker.C:
			reconcileChangedBoundaries()
			runMaintenance()
		}
	}
}

// reconcileCoveredUnread repairs the intentional two-store read handshake.
// A request records the durable RUNTIME_STATE boundary before it appends read
// lifecycle facts so late materialization cannot reintroduce covered work. If
// the process stops between those writes, every replica's startup/background
// pass idempotently completes the NOTIFICATIONS side of the handshake.
func (m *NotificationOccurrenceModel) reconcileCoveredUnread(ctx context.Context, scopes ...notificationReadBoundaryScope) (int, error) {
	type cachedBoundary struct {
		boundary notificationReadBoundary
		exists   bool
	}
	boundaries := make(map[notificationReadBoundaryScope]cachedBoundary, len(scopes))
	occurrences := make([]*notificationv1.NotificationOccurrence, 0)
	if scopes == nil {
		occurrences = m.projection.Projection().allOccurrences(m.now().UTC())
	} else {
		for _, scope := range scopes {
			occurrences = append(occurrences, m.projection.Projection().unreadScopeOccurrences(scope, m.now().UTC())...)
		}
	}
	matches := make([]*notificationv1.NotificationOccurrence, 0)
	for _, occurrence := range occurrences {
		if occurrence.GetRead() || occurrence.GetSourceStreamSequence() == 0 {
			continue
		}
		message := notificationSignalMessage(occurrence.GetSignal())
		if message == nil {
			continue
		}
		scope := notificationReadBoundaryScope{
			userID: occurrence.GetRecipientId(), roomID: message.GetRoomId(), threadRootEventID: message.GetThreadRootEventId(),
		}
		cached, ok := boundaries[scope]
		if !ok {
			boundary, exists, err := m.notificationReadBoundary(ctx, scope.userID, scope.roomID, scope.threadRootEventID)
			if err != nil {
				return 0, err
			}
			cached = cachedBoundary{boundary: boundary, exists: exists}
			boundaries[scope] = cached
		}
		if cached.exists && occurrenceCoveredByBoundary(occurrence, cached.boundary) {
			matches = append(matches, occurrence)
		}
	}
	return m.markReadOccurrences(ctx, matches)
}

func (m *NotificationOccurrenceModel) cleanupDismissedSignals(ctx context.Context, now time.Time) {
	m.cleanedMu.Lock()
	for sequence, expiresAt := range m.cleaned {
		if !expiresAt.After(now) {
			delete(m.cleaned, sequence)
		}
	}
	m.cleanedMu.Unlock()
	for notificationID, tombstone := range m.projection.Projection().pendingPhysicalDeletes(now) {
		m.cleanedMu.Lock()
		_, cleaned := m.cleaned[tombstone.signalSequence]
		m.cleanedMu.Unlock()
		if cleaned {
			continue
		}
		if err := secureDeleteStreamMessage(ctx, m.stream, tombstone.signalSequence); err != nil {
			m.logger.Warn("Notification signal physical deletion will retry", "notification_id", notificationID, "error", err)
			continue
		}
		m.cleanedMu.Lock()
		m.cleaned[tombstone.signalSequence] = tombstone.expiresAt.Add(notificationPhysicalCleanupGrace)
		m.cleanedMu.Unlock()
	}
}

func notificationOccurrenceID(recipientID, sourceEventID, signalKind string) string {
	digest := sha256.Sum256([]byte(recipientID + "\x00" + sourceEventID + "\x00" + signalKind))
	return "ntf_" + base64.RawURLEncoding.EncodeToString(digest[:20])
}

func notificationLifecycleEventID(operation, notificationID string) string {
	digest := sha256.Sum256([]byte("notification-lifecycle\x00" + operation + "\x00" + notificationID))
	return "nte_" + base64.RawURLEncoding.EncodeToString(digest[:20])
}

func newNotificationMessageReference(roomID, eventID string) *notificationv1.NotificationMessageReference {
	return &notificationv1.NotificationMessageReference{RoomId: roomID, EventId: eventID}
}

func notificationSignalMessage(signal *notificationv1.NotificationSignal) *notificationv1.NotificationMessageReference {
	if signal == nil {
		return nil
	}
	switch payload := signal.GetKind().(type) {
	case *notificationv1.NotificationSignal_DirectMessageReceived:
		return payload.DirectMessageReceived.GetMessage()
	case *notificationv1.NotificationSignal_DirectMentionReceived:
		return payload.DirectMentionReceived.GetMessage()
	case *notificationv1.NotificationSignal_ReplyReceived:
		return payload.ReplyReceived.GetMessage()
	case *notificationv1.NotificationSignal_RoleMentionReceived:
		return payload.RoleMentionReceived.GetMessage()
	case *notificationv1.NotificationSignal_HereMentionReceived:
		return payload.HereMentionReceived.GetMessage()
	case *notificationv1.NotificationSignal_AllMentionReceived:
		return payload.AllMentionReceived.GetMessage()
	case *notificationv1.NotificationSignal_FollowedThreadActivity:
		return payload.FollowedThreadActivity.GetMessage()
	case *notificationv1.NotificationSignal_FollowedRoomActivity:
		return payload.FollowedRoomActivity.GetMessage()
	case *notificationv1.NotificationSignal_ReactionReceived:
		return payload.ReactionReceived.GetMessage()
	case *notificationv1.NotificationSignal_RoomMessageReceived:
		return payload.RoomMessageReceived.GetMessage()
	default:
		return nil
	}
}

// NotificationOccurrenceMessageReference returns the exact message target for
// a signal understood by this server version.
func NotificationOccurrenceMessageReference(occurrence *notificationv1.NotificationOccurrence) *notificationv1.NotificationMessageReference {
	if occurrence == nil {
		return nil
	}
	return notificationSignalMessage(occurrence.GetSignal())
}

// NotificationOccurrenceRoomID returns the room destination for either message
// activity or an invitation, without inventing a message target.
func NotificationOccurrenceRoomID(occurrence *notificationv1.NotificationOccurrence) string {
	if occurrence == nil {
		return ""
	}
	if call := occurrence.GetSignal().GetIncomingCall(); call != nil {
		return call.GetRoomId()
	}
	if invitation := occurrence.GetSignal().GetRoomInvitationReceived(); invitation != nil {
		return invitation.GetRoomId()
	}
	return notificationSignalMessage(occurrence.GetSignal()).GetRoomId()
}

func notificationSignalIdentity(signal *notificationv1.NotificationSignal) string {
	if signal == nil {
		return ""
	}
	switch signal.GetKind().(type) {
	case *notificationv1.NotificationSignal_DirectMessageReceived:
		return "direct_message_received"
	case *notificationv1.NotificationSignal_DirectMentionReceived:
		return "direct_mention_received"
	case *notificationv1.NotificationSignal_ReplyReceived:
		return "reply_received"
	case *notificationv1.NotificationSignal_RoleMentionReceived:
		return "role_mention_received"
	case *notificationv1.NotificationSignal_HereMentionReceived:
		return "here_mention_received"
	case *notificationv1.NotificationSignal_AllMentionReceived:
		return "all_mention_received"
	case *notificationv1.NotificationSignal_FollowedThreadActivity:
		return "followed_thread_activity"
	case *notificationv1.NotificationSignal_FollowedRoomActivity:
		return "followed_room_activity"
	case *notificationv1.NotificationSignal_ReactionReceived:
		return "reaction_received"
	case *notificationv1.NotificationSignal_RoomMessageReceived:
		return "room_message_received"
	case *notificationv1.NotificationSignal_IncomingCall:
		return "incoming_call"
	case *notificationv1.NotificationSignal_RoomInvitationReceived:
		return "room_invitation_received"
	default:
		return ""
	}
}

func NotificationOccurrenceHasUnsupportedSignal(occurrence *notificationv1.NotificationOccurrence) bool {
	signal := occurrence.GetSignal()
	return signal != nil && signal.GetKind() == nil && len(signal.ProtoReflect().GetUnknown()) > 0
}

func NotificationAlertDeadline(occurrence *notificationv1.NotificationOccurrence) time.Time {
	if occurrence == nil {
		return time.Time{}
	}
	if deadline := occurrence.GetAlertExpiresAt(); deadline != nil && deadline.IsValid() {
		return deadline.AsTime().UTC()
	}
	return time.Time{}
}

func (m *NotificationOccurrenceModel) appendAndWait(ctx context.Context, event *notificationv1.NotificationEvent) error {
	position, err := m.publisher.AppendEventually(ctx, event)
	if errors.Is(err, notificationstream.ErrExpiredEvent) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return m.projection.Projector().WaitFor(ctx, position)
}

func (m *NotificationOccurrenceModel) Create(ctx context.Context, input CreateNotificationOccurrenceInput) (*notificationv1.NotificationOccurrence, bool, error) {
	results, err := m.createMany(ctx, []CreateNotificationOccurrenceInput{input})
	if err != nil {
		return nil, false, err
	}
	return results[0].occurrence, results[0].created, nil
}

type createNotificationOccurrenceResult struct {
	occurrence *notificationv1.NotificationOccurrence
	created    bool
}

type pendingNotificationCreate struct {
	occurrence    *notificationv1.NotificationOccurrence
	event         *notificationv1.NotificationEvent
	resultIndexes []int
	skipRead      bool
}

type preparedNotificationCreateInput struct {
	resultIndex    int
	input          CreateNotificationOccurrenceInput
	notificationID string
	expiresAt      time.Time
}

// CreateMany materializes one source fact's complete recipient fanout with
// bounded atomic writes, one projection wait, and one live invalidation per
// recipient. It is intentionally internal to the materializer.
func (m *NotificationOccurrenceModel) CreateMany(ctx context.Context, inputs []CreateNotificationOccurrenceInput) error {
	_, err := m.createMany(ctx, inputs)
	return err
}

func (m *NotificationOccurrenceModel) createMany(ctx context.Context, inputs []CreateNotificationOccurrenceInput) ([]createNotificationOccurrenceResult, error) {
	results := make([]createNotificationOccurrenceResult, len(inputs))
	active := false
	for _, input := range inputs {
		if err := validateNotificationCreateInput(input); err != nil {
			return nil, fmt.Errorf("%w: %w", notificationstream.ErrInvalidEvent, err)
		}
		active = active || notificationModeProducesOccurrence(input.Mode)
	}
	if !active {
		return results, nil
	}
	if err := m.projection.Projector().WaitForCurrent(ctx); err != nil {
		return nil, err
	}

	now := m.now().UTC()
	prepared := make([]preparedNotificationCreateInput, 0, len(inputs))
	refs := make([]notificationOccurrenceRef, 0, len(inputs))
	for i, input := range inputs {
		if !notificationModeProducesOccurrence(input.Mode) {
			continue
		}
		expiresAt := input.SourceCreated.UTC().Add(notificationTTL)
		if invitation := input.Signal.GetRoomInvitationReceived(); invitation != nil && invitation.GetExpiresAt().AsTime().Before(expiresAt) {
			expiresAt = invitation.GetExpiresAt().AsTime()
		}
		if !expiresAt.After(now) {
			continue
		}
		notificationID := notificationOccurrenceID(input.RecipientID, input.SourceEventID, notificationSignalIdentity(input.Signal))
		prepared = append(prepared, preparedNotificationCreateInput{
			resultIndex: i, input: input, notificationID: notificationID, expiresAt: expiresAt,
		})
		refs = append(refs, notificationOccurrenceRef{recipientID: input.RecipientID, notificationID: notificationID})
	}
	// Process push before in-app reasons so the source guard preserves push.
	// These are the only two modes that produce occurrences.
	slices.SortStableFunc(prepared, func(a, b preparedNotificationCreateInput) int {
		return int(b.input.Mode) - int(a.input.Mode)
	})
	initialStates := m.projection.Projection().occurrenceStates(refs, now)
	// A source notifies a recipient once. A retry must not add another cause of
	// a source that already notified: the broker guard for that covers only
	// FanoutDedupeWindow.
	type sourceRecipient struct{ sourceEventID, recipientID string }
	notified := make(map[sourceRecipient]bool)
	for _, candidate := range prepared {
		state := initialStates[notificationOccurrenceRef{recipientID: candidate.input.RecipientID, notificationID: candidate.notificationID}]
		if state.tombstoned || state.occurrence != nil {
			notified[sourceRecipient{candidate.input.SourceEventID, candidate.input.RecipientID}] = true
		}
	}
	pendingByID := make(map[string]*pendingNotificationCreate)
	pending := make([]*pendingNotificationCreate, 0, len(prepared))
	existingReadCandidates := make([]*notificationv1.NotificationOccurrence, 0)
	for _, candidate := range prepared {
		input := candidate.input
		ref := notificationOccurrenceRef{recipientID: input.RecipientID, notificationID: candidate.notificationID}
		state := initialStates[ref]
		if state.tombstoned {
			continue
		}
		if state.occurrence != nil {
			results[candidate.resultIndex].occurrence = state.occurrence
			if !input.SkipReadLookup && !state.occurrence.GetRead() {
				existingReadCandidates = append(existingReadCandidates, state.occurrence)
			}
			continue
		}
		if notified[sourceRecipient{input.SourceEventID, input.RecipientID}] {
			continue
		}
		if duplicate := pendingByID[candidate.notificationID]; duplicate != nil {
			duplicate.resultIndexes = append(duplicate.resultIndexes, candidate.resultIndex)
			duplicate.skipRead = duplicate.skipRead && input.SkipReadLookup
			continue
		}

		var alertExpiresAt *timestamppb.Timestamp
		if input.Mode == evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION {
			alertExpiresAt = timestamppb.New(input.SourceCreated.UTC().Add(notificationAlertDeliveryTTL))
		}
		occurrence := &notificationv1.NotificationOccurrence{
			Id:                   candidate.notificationID,
			RecipientId:          input.RecipientID,
			SourceEventId:        input.SourceEventID,
			SourceCreatedAt:      timestamppb.New(input.SourceCreated.UTC()),
			ActorId:              input.ActorID,
			Signal:               proto.Clone(input.Signal).(*notificationv1.NotificationSignal),
			Read:                 input.InitiallyRead,
			ExpiresAt:            timestamppb.New(candidate.expiresAt),
			SourceStreamSequence: input.SourceStreamSequence,
			AttentionLevel:       input.AttentionLevel,
			AlertExpiresAt:       alertExpiresAt,
		}
		if !input.SkipReadLookup && !occurrence.GetRead() {
			covered, err := m.occurrenceCoveredByReadBoundary(ctx, occurrence)
			if err != nil {
				return nil, err
			}
			if covered {
				occurrence.Read = true
			}
		}
		item := &pendingNotificationCreate{
			occurrence:    occurrence,
			resultIndexes: []int{candidate.resultIndex},
			skipRead:      input.SkipReadLookup,
		}
		item.event = newNotificationSignalledLifecycleEvent(now, occurrence)
		pendingByID[candidate.notificationID] = item
		pending = append(pending, item)
	}
	if len(pending) == 0 {
		if err := m.reconcileOccurrenceReadBoundaries(ctx, existingReadCandidates); err != nil {
			return nil, err
		}
		return results, nil
	}

	eventsToAppend := make([]*notificationv1.NotificationEvent, len(pending))
	for i, item := range pending {
		eventsToAppend[i] = item.event
	}
	committed, appendErr := m.appendEventsAndWait(ctx, eventsToAppend)
	if appendErr != nil && len(committed) == 0 {
		return nil, appendErr
	}
	pendingRefs := make([]notificationOccurrenceRef, 0, len(pending))
	for _, item := range pending {
		pendingRefs = append(pendingRefs, notificationOccurrenceRef{
			recipientID: item.occurrence.GetRecipientId(), notificationID: item.occurrence.GetId(),
		})
	}
	storedStates := m.projection.Projection().occurrenceStates(pendingRefs, m.now().UTC())
	wasCreated := make([]bool, len(pending))
	for i, item := range pending {
		ref := notificationOccurrenceRef{recipientID: item.occurrence.GetRecipientId(), notificationID: item.occurrence.GetId()}
		if storedStates[ref].occurrence == nil {
			continue
		}
		wasCreated[i] = i < len(committed) && committed[i]
	}

	readCandidates := existingReadCandidates
	for _, item := range pending {
		if item.skipRead {
			continue
		}
		ref := notificationOccurrenceRef{recipientID: item.occurrence.GetRecipientId(), notificationID: item.occurrence.GetId()}
		stored := storedStates[ref].occurrence
		if stored == nil {
			continue
		}
		if !stored.GetRead() {
			readCandidates = append(readCandidates, stored)
		}
	}
	if err := m.reconcileOccurrenceReadBoundaries(ctx, readCandidates); err != nil {
		return nil, err
	}
	created := make([]*notificationv1.NotificationOccurrence, 0, len(pending))
	for i, item := range pending {
		ref := notificationOccurrenceRef{recipientID: item.occurrence.GetRecipientId(), notificationID: item.occurrence.GetId()}
		stored := storedStates[ref].occurrence
		if stored == nil {
			continue
		}
		for _, resultIndex := range item.resultIndexes {
			results[resultIndex] = createNotificationOccurrenceResult{occurrence: stored, created: wasCreated[i]}
		}
		if wasCreated[i] {
			created = append(created, stored)
		}
	}
	m.core.publishNotificationOccurrenceInvalidations(ctx, created, true)
	if appendErr != nil {
		return nil, appendErr
	}
	return results, nil
}

// reconcileOccurrenceReadBoundaries closes both the normal post-append race
// and the redelivery case where a signal was committed before a materializer
// stopped. Existing unread occurrences must be checked too: a boundary repair
// can run before the signal reaches this replica's projection and will not be
// woken again merely because the materializer later retries the source fact.
func (m *NotificationOccurrenceModel) reconcileOccurrenceReadBoundaries(ctx context.Context, occurrences []*notificationv1.NotificationOccurrence) error {
	covered := make([]*notificationv1.NotificationOccurrence, 0, len(occurrences))
	for _, occurrence := range occurrences {
		if occurrence == nil || occurrence.GetRead() {
			continue
		}
		isCovered, err := m.occurrenceCoveredByReadBoundary(ctx, occurrence)
		if err != nil {
			return err
		}
		if isCovered {
			covered = append(covered, occurrence)
		}
	}
	if _, err := m.markReadOccurrences(ctx, covered); err != nil {
		return err
	}
	for _, occurrence := range covered {
		occurrence.Read = true
		if occurrence.GetAlertExpiresAt() != nil && occurrence.AlertDelivered == nil {
			occurrence.AlertDelivered = new(false)
		}
	}
	return nil
}

func validateNotificationCreateInput(input CreateNotificationOccurrenceInput) error {
	if strings.TrimSpace(input.RecipientID) == "" || strings.TrimSpace(input.SourceEventID) == "" || input.SourceCreated.IsZero() {
		return invalidArgument("recipient_id, source_event_id, and source_created_at are required")
	}
	message := notificationSignalMessage(input.Signal)
	invitation := input.Signal.GetRoomInvitationReceived()
	validInvitation := invitation != nil && invitation.GetRoomId() != "" && invitation.GetInvitationId() != "" && invitation.GetExpiresAt() != nil && invitation.GetExpiresAt().IsValid() && invitation.GetExpiresAt().AsTime().After(input.SourceCreated)
	call := input.Signal.GetIncomingCall()
	validCall := call.GetRoomId() != "" && call.GetCallId() != ""
	if !validCall && !validInvitation && (message == nil || message.GetRoomId() == "" || message.GetEventId() == "" || notificationSignalIdentity(input.Signal) == "") {
		return invalidArgument("a supported notification signal with a message, invitation, or call target is required")
	}
	if !notificationModeProducesOccurrence(input.Mode) {
		return nil
	}
	if input.AttentionLevel != notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_AMBIENT && input.AttentionLevel != notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT {
		return invalidArgument("a concrete notification attention level is required")
	}
	return nil
}

func newNotificationSignalledLifecycleEvent(now time.Time, occurrence *notificationv1.NotificationOccurrence) *notificationv1.NotificationEvent {
	return &notificationv1.NotificationEvent{
		Id:             notificationLifecycleEventID("signal", occurrence.GetId()),
		RecipientId:    occurrence.GetRecipientId(),
		NotificationId: occurrence.GetId(),
		OccurredAt:     timestamppb.New(now),
		ExpiresAt:      occurrence.GetExpiresAt(),
		Event: &notificationv1.NotificationEvent_Signalled{Signalled: &notificationv1.NotificationSignalled{
			SourceEventId:        occurrence.GetSourceEventId(),
			SourceCreatedAt:      occurrence.GetSourceCreatedAt(),
			ActorId:              occurrence.GetActorId(),
			Signal:               occurrence.GetSignal(),
			InitiallyRead:        occurrence.GetRead(),
			SourceStreamSequence: occurrence.GetSourceStreamSequence(),
			AttentionLevel:       occurrence.GetAttentionLevel(),
			AlertExpiresAt:       occurrence.GetAlertExpiresAt(),
		}},
	}
}

func (m *NotificationOccurrenceModel) Get(_ context.Context, userID, notificationID string) (*notificationv1.NotificationOccurrence, error) {
	occurrence, exists := m.projection.Projection().occurrence(userID, notificationID, m.now().UTC())
	if !exists {
		return nil, ErrNotFound
	}
	return occurrence, nil
}

func (m *NotificationOccurrenceModel) List(_ context.Context, userID string) ([]*notificationv1.NotificationOccurrence, error) {
	result := m.projection.Projection().userOccurrences(userID, m.now().UTC())
	sort.Slice(result, func(i, j int) bool {
		left, right := result[i], result[j]
		leftCreated, rightCreated := left.GetSourceCreatedAt().AsTime(), right.GetSourceCreatedAt().AsTime()
		if !leftCreated.Equal(rightCreated) {
			return leftCreated.After(rightCreated)
		}
		if left.GetSourceStreamSequence() != right.GetSourceStreamSequence() {
			return left.GetSourceStreamSequence() > right.GetSourceStreamSequence()
		}
		return left.GetId() > right.GetId()
	})
	return result, nil
}

func (m *NotificationOccurrenceModel) UnreadCount(ctx context.Context, userID string) (int, error) {
	occurrences, err := m.List(ctx, userID)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, occurrence := range occurrences {
		if !occurrence.GetRead() {
			count++
		}
	}
	return count, nil
}

func (m *NotificationOccurrenceModel) MarkRead(ctx context.Context, userID, notificationID string) (*notificationv1.NotificationOccurrence, error) {
	occurrence, err := m.Get(ctx, userID, notificationID)
	if err != nil {
		return nil, err
	}
	if occurrence.GetRead() {
		return occurrence, nil
	}
	if _, err := m.markReadOccurrences(ctx, []*notificationv1.NotificationOccurrence{occurrence}); err != nil {
		return nil, err
	}
	return m.Get(ctx, userID, notificationID)
}

func (m *NotificationOccurrenceModel) Delete(ctx context.Context, userID, notificationID string) (bool, error) {
	occurrence, err := m.Get(ctx, userID, notificationID)
	if errors.Is(err, ErrNotFound) {
		m.cleanupDismissedSignals(ctx, m.now().UTC())
		return false, nil
	}
	if err != nil {
		return false, err
	}
	deleted, err := m.deleteOccurrences(ctx, []*notificationv1.NotificationOccurrence{occurrence})
	return deleted == 1, err
}

func (m *NotificationOccurrenceModel) DeleteMany(ctx context.Context, userID string, notificationIDs []string) (int, error) {
	seen := make(map[string]struct{}, len(notificationIDs))
	refs := make([]notificationOccurrenceRef, 0, len(notificationIDs))
	for _, id := range notificationIDs {
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		refs = append(refs, notificationOccurrenceRef{recipientID: userID, notificationID: id})
	}
	states := m.projection.Projection().occurrenceStates(refs, m.now().UTC())
	occurrences := make([]*notificationv1.NotificationOccurrence, 0, len(refs))
	for _, ref := range refs {
		if occurrence := states[ref].occurrence; occurrence != nil {
			occurrences = append(occurrences, occurrence)
		}
	}
	return m.deleteOccurrences(ctx, occurrences)
}

// deleteOccurrences appends exact removal facts, waits once through the last
// committed position, emits one replacement invalidation per recipient, and
// performs one secure-delete sweep. This keeps bulk privacy cleanup linear in
// the number of occurrences instead of repeatedly rescanning all tombstones.
func (m *NotificationOccurrenceModel) deleteOccurrences(ctx context.Context, occurrences []*notificationv1.NotificationOccurrence) (int, error) {
	now := m.now().UTC()
	seen := make(map[string]struct{}, len(occurrences))
	unique := make([]*notificationv1.NotificationOccurrence, 0, len(occurrences))
	eventsToAppend := make([]*notificationv1.NotificationEvent, 0, len(occurrences))
	for _, occurrence := range occurrences {
		if occurrence == nil || occurrence.GetRecipientId() == "" || occurrence.GetId() == "" {
			continue
		}
		key := occurrence.GetRecipientId() + "\x00" + occurrence.GetId()
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		unique = append(unique, occurrence)
		eventsToAppend = append(eventsToAppend, &notificationv1.NotificationEvent{
			Id:             notificationLifecycleEventID("remove", occurrence.GetId()),
			RecipientId:    occurrence.GetRecipientId(),
			NotificationId: occurrence.GetId(),
			OccurredAt:     timestamppb.New(now),
			ExpiresAt:      occurrence.GetExpiresAt(),
			Event: &notificationv1.NotificationEvent_Removed{Removed: &notificationv1.NotificationRemoved{
				SignalStreamSequence: occurrence.GetNotificationStreamSequence(),
			}},
		})
	}
	committed, err := m.appendEventsAndWait(ctx, eventsToAppend)
	changed := committedOccurrences(unique, committed)
	m.publishNotificationInvalidations(ctx, changed)
	m.cleanupDismissedSignals(ctx, now)
	return len(changed), err
}

func (m *NotificationOccurrenceModel) markReadOccurrences(ctx context.Context, occurrences []*notificationv1.NotificationOccurrence) (int, error) {
	now := m.now().UTC()
	unique := make([]*notificationv1.NotificationOccurrence, 0, len(occurrences))
	seen := make(map[string]struct{}, len(occurrences))
	eventsToAppend := make([]*notificationv1.NotificationEvent, 0, len(occurrences))
	for _, occurrence := range occurrences {
		if occurrence == nil || occurrence.GetRead() || occurrence.GetRecipientId() == "" || occurrence.GetId() == "" {
			continue
		}
		key := occurrence.GetRecipientId() + "\x00" + occurrence.GetId()
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		unique = append(unique, occurrence)
		eventsToAppend = append(eventsToAppend, &notificationv1.NotificationEvent{
			Id:             notificationLifecycleEventID("read", occurrence.GetId()),
			RecipientId:    occurrence.GetRecipientId(),
			NotificationId: occurrence.GetId(),
			OccurredAt:     timestamppb.New(now),
			ExpiresAt:      occurrence.GetExpiresAt(),
			Event:          &notificationv1.NotificationEvent_Read{Read: &notificationv1.NotificationRead{}},
		})
	}
	committed, err := m.appendEventsAndWait(ctx, eventsToAppend)
	changed := committedOccurrences(unique, committed)
	m.publishNotificationInvalidations(ctx, changed)
	return len(changed), err
}

func committedOccurrences(occurrences []*notificationv1.NotificationOccurrence, committed []bool) []*notificationv1.NotificationOccurrence {
	changed := make([]*notificationv1.NotificationOccurrence, 0, len(committed))
	for i, wasCommitted := range committed {
		if wasCommitted && i < len(occurrences) {
			changed = append(changed, occurrences[i])
		}
	}
	return changed
}

func (m *NotificationOccurrenceModel) appendEventsAndWait(ctx context.Context, lifecycleEvents []*notificationv1.NotificationEvent) ([]bool, error) {
	committed := make([]bool, 0, len(lifecycleEvents))
	var lastPosition events.StreamPosition
	var appendErr error
	for start := 0; start < len(lifecycleEvents); start += notificationLifecycleBatchSize {
		end := min(start+notificationLifecycleBatchSize, len(lifecycleEvents))
		results, err := m.publisher.AppendBatchEventuallyResults(ctx, lifecycleEvents[start:end])
		for _, result := range results {
			committed = append(committed, result.Committed)
			if result.Position.Seq > lastPosition.Seq {
				lastPosition = result.Position
			}
		}
		if err != nil {
			appendErr = err
			break
		}
	}
	if !lastPosition.IsZero() {
		if err := m.projection.Projector().WaitFor(ctx, lastPosition); err != nil {
			return committed, err
		}
	}
	return committed, appendErr
}

func (m *NotificationOccurrenceModel) publishNotificationInvalidations(ctx context.Context, occurrences []*notificationv1.NotificationOccurrence) {
	byRecipient := make(map[string]*notificationv1.NotificationOccurrence)
	for _, occurrence := range occurrences {
		if occurrence != nil && occurrence.GetRecipientId() != "" {
			byRecipient[occurrence.GetRecipientId()] = occurrence
		}
	}
	invalidations := make([]*notificationv1.NotificationOccurrence, 0, len(byRecipient))
	for _, occurrence := range byRecipient {
		invalidations = append(invalidations, occurrence)
	}
	m.core.publishNotificationOccurrenceInvalidations(ctx, invalidations, false)
}

// MarkCoveredRead reports whether the caller should refresh unread state.
// A shared boundary also covers the room timeline. A retry must still repair
// unread occurrences even when a wider scope already covers the message.
func (m *NotificationOccurrenceModel) MarkCoveredRead(ctx context.Context, userID, roomID, threadRootEventID, targetEventID string) (bool, error) {
	entry, ok := m.core.roomModel.timelineEntry(targetEventID)
	if !ok || (roomID != allRoomsScope && entry.RoomID != roomID) {
		return false, ErrNotFound
	}
	boundary, _, err := m.notificationReadBoundary(ctx, userID, roomID, threadRootEventID)
	if err != nil {
		return false, err
	}

	// Snapshot before advancing the boundary. The background repair can win
	// the race to append read facts, but this request must still send the hint.
	occurrences := m.projection.Projection().unreadScopeOccurrences(notificationReadBoundaryScope{
		userID: userID, roomID: roomID, threadRootEventID: threadRootEventID,
	}, m.now().UTC())
	changed := entry.StreamSeq > boundary.targetSequence
	if changed {
		// A room may already have a cursor from joining, with no badge to clear.
		if threadRootEventID == "" {
			changed, err = m.HasNotificationUnread(ctx, userID, roomID, "")
			if err != nil {
				return false, err
			}
		}
		boundary, err = m.recordNotificationReadBoundary(ctx, userID, roomID, threadRootEventID, entry.StreamSeq)
		if err != nil {
			return false, err
		}
	}
	matches := occurrences[:0]
	for _, occurrence := range occurrences {
		if occurrenceCoveredByBoundary(occurrence, boundary) {
			matches = append(matches, occurrence)
		}
	}
	if len(matches) == 0 {
		return changed, nil
	}
	// Even a partial append can change the unread state.
	_, err = m.markReadOccurrences(ctx, matches)
	return true, err
}

// VisibleOccurrences returns occurrences whose message or pending invitation
// targets recipientID can currently access, in input order. It waits once for the
// current authorization inputs and then checks the occurrences in chunks, each
// under one content-view barrier. This is the only check of access to a stored
// notification: the notification API hides occurrences that it omits, and
// alert delivery skips them. They stay stored and show again with the access.
func (m *NotificationOccurrenceModel) VisibleOccurrences(ctx context.Context, recipientID string, occurrences []*notificationv1.NotificationOccurrence) ([]*notificationv1.NotificationOccurrence, error) {
	if len(occurrences) == 0 {
		return nil, nil
	}
	userFilter := evtstream.UserAggregate(recipientID).AllEventsFilter()
	if slices.ContainsFunc(occurrences, func(occurrence *notificationv1.NotificationOccurrence) bool {
		return occurrence.GetSignal().GetRoomInvitationReceived() != nil
	}) {
		// Invitation authority depends on both the recipient and the sender.
		userFilter = evtstream.UserSubjectFilter()
	}
	userPosition, err := m.core.EventPublisher.LastSubjectPosition(ctx, userFilter)
	if err != nil {
		return nil, fmt.Errorf("capture notification recipient boundary: %w", err)
	}
	roomPosition, err := m.core.EventPublisher.LastSubjectPosition(ctx, evtstream.RoomSubjectFilter())
	if err != nil {
		return nil, fmt.Errorf("capture notification rooms boundary: %w", err)
	}
	groupPosition, err := m.core.EventPublisher.LastSubjectPosition(ctx, evtstream.GroupSubjectFilter())
	if err != nil {
		return nil, fmt.Errorf("capture notification room-group boundary: %w", err)
	}
	rbacPosition, err := m.core.EventPublisher.LastSubjectPosition(ctx, evtstream.RBACSubjectFilter())
	if err != nil {
		return nil, fmt.Errorf("capture notification RBAC boundary: %w", err)
	}
	if !userPosition.IsZero() {
		if err := m.core.userModel.waitForUsers(ctx, userPosition); err != nil {
			return nil, fmt.Errorf("wait for notification recipient boundary: %w", err)
		}
	}
	if !roomPosition.IsZero() {
		if err := waitForPositionAll(ctx, roomPosition,
			waitForProjection("notification room directory", m.core.roomModel.directory.Projector()),
			waitForProjection("notification calls", m.core.callModel.callState.Projector()),
			waitForProjection("notification invitations", m.core.roomInvitations.projection.Projector()),
			waitForProjection("notification room timeline", m.core.roomModel.timeline.Projector()),
			waitForProjection("notification reactions", m.core.roomModel.reactions.Projector()),
		); err != nil {
			return nil, fmt.Errorf("wait for notification rooms visibility boundary: %w", err)
		}
	}
	if err := m.core.roomModel.waitForGroupLayout(ctx, groupPosition); err != nil {
		return nil, fmt.Errorf("wait for notification room-group visibility boundary: %w", err)
	}
	if err := m.core.rbacModel.waitFor(ctx, rbacPosition); err != nil {
		return nil, fmt.Errorf("wait for notification RBAC visibility boundary: %w", err)
	}
	if _, err := m.core.GetUser(ctx, recipientID); errors.Is(err, ErrNotFound) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	visible := make([]*notificationv1.NotificationOccurrence, 0, len(occurrences))
	for chunk := range slices.Chunk(occurrences, notificationVisibilityChunkSize) {
		// Threads, the timeline, and authorization state are components of one
		// content view, so a barrier sees thread relationships for every
		// timeline entry that it sees. One barrier per chunk also avoids two
		// barriers per occurrence, which serialize with event application.
		err := m.core.ReadServerContentView(ctx, func(readCtx context.Context, _ uint64) error {
			// Room-level results hold only for this barrier.
			rooms := make(map[string]notificationRoomVisibility)
			for _, occurrence := range chunk {
				allowed, err := m.targetVisibleFromCurrentProjections(readCtx, recipientID, occurrence, rooms)
				if err != nil {
					return err
				}
				if allowed {
					visible = append(visible, occurrence)
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	// Read durable joins outside the content-view barrier. A queued push
	// uses this same visibility check immediately before provider delivery.
	unanswered := visible[:0]
	for _, occurrence := range visible {
		if call := occurrence.GetSignal().GetIncomingCall(); call != nil {
			candidates := map[string]bool{recipientID: true}
			if err := m.core.excludeAnsweredCallRecipients(ctx, call.GetRoomId(), call.GetCallId(), occurrence.GetSourceStreamSequence(), candidates); err != nil {
				return nil, err
			}
			if !candidates[recipientID] {
				continue
			}
		}
		unanswered = append(unanswered, occurrence)
	}
	return unanswered, nil
}

// notificationRoomVisibility is the part of a message-target check that
// depends only on the recipient and the room. One value is valid only under
// the content-view barrier that computed it.
type notificationRoomVisibility struct {
	// room is nil when the room does not exist.
	room   *readmodel.Room
	member bool
	access roomMessageReadAccess
	err    error
}

// roomVisibility resolves the room, the recipient's membership, and the
// room-level read access once for each room in rooms. A room ID with no entry
// is computed and stored. The order and the early exits match a check of one
// occurrence, so a cached result gives the same answer and the same error.
// Time-limited access, such as privileged mode or a temporary ban, is read
// once for each room and barrier. The result is the access at the start of the
// barrier, as for a request that the server read some microseconds earlier.
func (m *NotificationOccurrenceModel) roomVisibility(ctx context.Context, recipientID, roomID string, rooms map[string]notificationRoomVisibility) notificationRoomVisibility {
	if result, ok := rooms[roomID]; ok {
		return result
	}
	var result notificationRoomVisibility
	room, err := m.core.FindRoomByID(ctx, roomID)
	switch {
	case errors.Is(err, ErrNotFound):
	case err != nil:
		result.err = err
	default:
		result.room = room
		result.member, result.err = m.core.RoomMembershipExists(ctx, KindOfRoom(room), recipientID, roomID)
		if result.err == nil && result.member {
			result.access, result.err = m.core.authorization.roomMessageReadAccess(ctx, recipientID, KindOfRoom(room), roomID)
		}
	}
	rooms[roomID] = result
	return result
}

// targetVisibleFromCurrentProjections checks one occurrence against in-memory
// projections only. The caller must confirm that the recipient exists and hold
// the content-view barrier. rooms caches room-level results for that barrier.
func (m *NotificationOccurrenceModel) targetVisibleFromCurrentProjections(ctx context.Context, recipientID string, occurrence *notificationv1.NotificationOccurrence, rooms map[string]notificationRoomVisibility) (bool, error) {
	if occurrence == nil || occurrence.GetRecipientId() != recipientID {
		return false, nil
	}
	if invitation := occurrence.GetSignal().GetRoomInvitationReceived(); invitation != nil {
		return m.invitationVisible(ctx, recipientID, invitation)
	}
	if call := occurrence.GetSignal().GetIncomingCall(); call != nil {
		return m.callVisible(ctx, recipientID, call)
	}
	message := notificationSignalMessage(occurrence.GetSignal())
	if message == nil || message.GetRoomId() == "" {
		return false, nil
	}
	timeline := m.core.roomModel.timeline.Projection()
	// Never infer a thread from reply attribution or a notification hint.
	// Older occurrences can lack the thread ID.
	handle, ok := timeline.eventIDs.Lookup(message.GetEventId())
	if !ok {
		return false, nil
	}
	post, ok := timeline.notificationPost(handle)
	if !ok || post.roomID != message.GetRoomId() {
		return false, nil
	}
	target := m.roomVisibility(ctx, recipientID, message.GetRoomId(), rooms)
	if target.err != nil {
		return false, target.err
	}
	if target.room == nil || !target.member {
		return false, nil
	}
	room := target.room
	access := target.access
	if post.thread != 0 && room.GroupId != "" {
		root := timeline.eventIDs.Resolve(post.thread)
		t := permissionTarget{kind: KindOfRoom(room), roomID: room.Id, groupID: room.GroupId, threadRootEventID: root}
		check := func(permission Permission) bool {
			state, _ := m.core.PermResolver().resolveTargetDetail(ctx, recipientID, t, permission)
			return state == DecisionAllow
		}
		access.broad = check(PermMessageRead)
		access.interactions = !access.broad && check(PermMessageReadInteractions)
	}
	if !m.core.authorization.canReadMessageWithAccess(access, recipientID, room.GetId(), message.GetEventId()) {
		return false, nil
	}
	messageVisible := func(eventID string) bool {
		if roomID, ok := timeline.EventRoomID(eventID); !ok || roomID != room.GetId() {
			return false
		}
		_, retracted, known := timeline.LatestBodyReference(eventID)
		return known && !retracted
	}
	if !messageVisible(message.GetEventId()) || (message.GetThreadRootEventId() != "" && !messageVisible(message.GetThreadRootEventId())) {
		return false, nil
	}
	if reaction := occurrence.GetSignal().GetReactionReceived(); reaction != nil {
		snapshot := m.core.roomModel.reactionMutationSnapshot(message.GetEventId(), reaction.GetEmoji(), occurrence.GetActorId())
		return snapshot.Exists && snapshot.SourceEventID == occurrence.GetSourceEventId(), nil
	}
	return true, nil
}

func (m *NotificationOccurrenceModel) RemoveTarget(ctx context.Context, roomID, eventID string) (int, error) {
	return m.removeMatching(ctx, func(occurrence *notificationv1.NotificationOccurrence) bool {
		message := notificationSignalMessage(occurrence.GetSignal())
		return message != nil && message.GetRoomId() == roomID && (message.GetEventId() == eventID || message.GetThreadRootEventId() == eventID)
	})
}

func (m *NotificationOccurrenceModel) RemoveReaction(ctx context.Context, recipientID, roomID, messageEventID, actorID, emoji string, removedAtSequence uint64) (int, error) {
	return m.removeForRecipient(ctx, recipientID, func(occurrence *notificationv1.NotificationOccurrence) bool {
		message := notificationSignalMessage(occurrence.GetSignal())
		reaction := occurrence.GetSignal().GetReactionReceived()
		return message != nil && reaction != nil && occurrence.GetActorId() == actorID && reaction.GetEmoji() == emoji &&
			message.GetRoomId() == roomID && message.GetEventId() == messageEventID && occurrence.GetSourceStreamSequence() < removedAtSequence
	})
}

func (m *NotificationOccurrenceModel) RemoveRoomForUser(ctx context.Context, userID, roomID string, removedThroughSequence uint64) (int, error) {
	return m.removeForRecipient(ctx, userID, func(occurrence *notificationv1.NotificationOccurrence) bool {
		return NotificationOccurrenceRoomID(occurrence) == roomID &&
			(removedThroughSequence == 0 || occurrence.GetSourceStreamSequence() < removedThroughSequence)
	})
}

func (m *NotificationOccurrenceModel) RemoveRoom(ctx context.Context, roomID string) (int, error) {
	return m.removeMatching(ctx, func(occurrence *notificationv1.NotificationOccurrence) bool {
		return NotificationOccurrenceRoomID(occurrence) == roomID
	})
}

func (m *NotificationOccurrenceModel) PurgeUser(ctx context.Context, userID string) (int, error) {
	return m.removeForRecipient(ctx, userID, func(*notificationv1.NotificationOccurrence) bool { return true })
}

// removeForRecipient removes the matching occurrences of one recipient. Like
// removeMatching, it first waits for all stored notifications: another replica
// can have created an occurrence that this one has not applied yet, and nothing
// repeats the removal after the worker acknowledges its fact.
func (m *NotificationOccurrenceModel) removeForRecipient(ctx context.Context, recipientID string, match func(*notificationv1.NotificationOccurrence) bool) (int, error) {
	if err := m.WaitCurrent(ctx); err != nil {
		return 0, err
	}
	occurrences, err := m.List(ctx, recipientID)
	if err != nil {
		return 0, err
	}
	return m.deleteOccurrences(ctx, matchingOccurrences(occurrences, match))
}

// removeMatching removes the matching occurrences of all recipients.
func (m *NotificationOccurrenceModel) removeMatching(ctx context.Context, match func(*notificationv1.NotificationOccurrence) bool) (int, error) {
	if err := m.WaitCurrent(ctx); err != nil {
		return 0, err
	}
	occurrences := m.projection.Projection().allOccurrences(m.now().UTC())
	return m.deleteOccurrences(ctx, matchingOccurrences(occurrences, match))
}

func matchingOccurrences(occurrences []*notificationv1.NotificationOccurrence, match func(*notificationv1.NotificationOccurrence) bool) []*notificationv1.NotificationOccurrence {
	return slices.DeleteFunc(occurrences, func(occurrence *notificationv1.NotificationOccurrence) bool { return !match(occurrence) })
}

// alertDeliveryCurrent reports whether expected is still stored with a pending
// alert, after this replica has applied all stored notifications.
func (m *NotificationOccurrenceModel) alertDeliveryCurrent(ctx context.Context, expected *notificationv1.NotificationOccurrence) (bool, error) {
	if err := m.projection.Projector().WaitForCurrent(ctx); err != nil {
		return false, err
	}
	current, err := m.Get(ctx, expected.GetRecipientId(), expected.GetId())
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return current.GetSourceEventId() == expected.GetSourceEventId() && NotificationAlertPending(current), nil
}

// NotificationAlertPending reports whether an occurrence still has unresolved
// interruptive delivery work.
func NotificationAlertPending(occurrence *notificationv1.NotificationOccurrence) bool {
	return occurrence != nil && occurrence.GetAlertExpiresAt() != nil && !occurrence.GetRead() && occurrence.AlertDelivered == nil
}

func (m *NotificationOccurrenceModel) completeAlertDelivery(ctx context.Context, occurrence *notificationv1.NotificationOccurrence, delivered bool) error {
	if occurrence == nil {
		return nil
	}
	current, err := m.Get(ctx, occurrence.GetRecipientId(), occurrence.GetId())
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil || !NotificationAlertPending(current) {
		return err
	}
	now := m.now().UTC()
	event := &notificationv1.NotificationEvent{
		Id:             notificationLifecycleEventID("alert-resolved", occurrence.GetId()),
		RecipientId:    occurrence.GetRecipientId(),
		NotificationId: occurrence.GetId(),
		OccurredAt:     timestamppb.New(now),
		ExpiresAt:      occurrence.GetExpiresAt(),
		Event: &notificationv1.NotificationEvent_AlertResolved{AlertResolved: &notificationv1.NotificationAlertResolved{
			Delivered: delivered,
		}},
	}
	return m.appendAndWait(ctx, event)
}
