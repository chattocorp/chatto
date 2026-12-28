package core

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	pubsubv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	realtimev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/realtime/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

const (
	// liveEVTProjectionWaitTimeout bounds the causal barrier between JetStream's
	// raw EVT republish and realtime delivery. In the normal case the local
	// projectors have already advanced and WaitFor returns immediately; the
	// timeout covers replica lag or a stuck projector without wedging a
	// subscription goroutine forever.
	liveEVTProjectionWaitTimeout = 2 * time.Second

	// MyEventsHeartbeatInterval controls the synthetic heartbeat cadence used by
	// StreamMyEvents and advertised by the realtime WebSocket protocol.
	MyEventsHeartbeatInterval = 15 * time.Second
)

// MyEventsModel owns the server-side myEvents live stream machinery.
//
// ChattoCore remains the public facade, while this model keeps live root
// filtering, projection readiness, shared per-user room visibility, and
// per-session delivery together.
type MyEventsModel struct {
	core              *ChattoCore
	hub               *MyEventsHub
	activeStreams     atomic.Int64
	deliveredEvents   atomic.Uint64
	slowDisconnects   atomic.Uint64
	presenceRefreshes atomic.Uint64
	presenceFailures  atomic.Uint64
}

func NewMyEventsModel(core *ChattoCore) *MyEventsModel {
	model := &MyEventsModel{core: core}
	model.hub = NewMyEventsHub(model)
	return model
}

// Run starts the process-wide live-event ingress and blocks until ctx ends.
func (s *MyEventsModel) Run(ctx context.Context) error {
	return s.hub.Run(ctx)
}

// StreamMyEventsOptions controls process-local behavior for a myEvents stream.
type StreamMyEventsOptions struct {
	// TouchPresence preserves the legacy behavior where opening myEvents marks
	// the user online and refreshes the current presence value. New clients that
	// refresh presence through ConnectRPC set this to false.
	TouchPresence bool
}

// MyEventsMetrics is a process-local snapshot of the realtime event stream.
type MyEventsMetrics struct {
	ActiveStreams     int64
	DeliveredEvents   uint64
	SlowDisconnects   uint64
	PresenceRefreshes uint64
	PresenceFailures  uint64
}

// MyEventsMetrics returns process-local live-event stream counters.
func (c *ChattoCore) MyEventsMetrics() MyEventsMetrics {
	if c.myEventsModel == nil {
		return MyEventsMetrics{}
	}
	return c.myEventsModel.Metrics()
}

// Metrics returns process-local live-event stream counters.
func (s *MyEventsModel) Metrics() MyEventsMetrics {
	return MyEventsMetrics{
		ActiveStreams:     s.activeStreams.Load(),
		DeliveredEvents:   s.deliveredEvents.Load(),
		SlowDisconnects:   s.slowDisconnects.Load(),
		PresenceRefreshes: s.presenceRefreshes.Load(),
		PresenceFailures:  s.presenceFailures.Load(),
	}
}

// StreamMyEvents creates a unified stream of every event on this deployment
// that is relevant to a specific user.
//
// The process-wide MyEventsHub receives two internal NATS Core subject roots:
// live.sync.> carries PubSubEvent messages and live.evt.> is the
// raw singleton republish of committed EVT facts. EVT delivery is not UI-safe by
// itself: the hub waits for the relevant local projection(s) to reach the
// republished stream sequence, then applies each user's authorization before
// forwarding the event through the realtime API.
//
// Authorization:
//   - Room events (live.sync.room.> and deliverable live.evt.room.>) are
//     delivered only for rooms where the user is a member. Message-bearing
//     durable facts and typing indicators also require applicable message-read
//     authority. The membership set is
//     pre-loaded across both kinds (channel + dm) and updated as
//     join/leave/room-deleted events arrive.
//   - User-scoped PubSub subjects are delivered only to their target user.
//     Room-scoped PubSub subjects must match their typing payload and room.
//   - Presence updates from the per-process PresenceHub are deployment-wide;
//     the hub dedups status flapping.
//
// The subscription also tracks presence liveness: subscribing implies the user
// is online, and a ticker refreshes the KV TTL while the connection lives. A
// synthetic Heartbeat is emitted every 15s so clients can detect a dead
// subscription on an otherwise-healthy WebSocket.
//
// The returned channel closes when the context is cancelled or when a
// SessionTerminatedEvent is delivered to the user.
func (c *ChattoCore) StreamMyEvents(ctx context.Context, userID string) (<-chan EventEnvelope, error) {
	return c.StreamMyEventsWithOptions(ctx, userID, StreamMyEventsOptions{TouchPresence: true})
}

// StreamMyEventsWithOptions creates a myEvents stream with explicit compatibility options.
func (c *ChattoCore) StreamMyEventsWithOptions(ctx context.Context, userID string, options StreamMyEventsOptions) (<-chan EventEnvelope, error) {
	return c.myEventsModel.StreamMyEvents(ctx, userID, options)
}

func (s *MyEventsModel) StreamMyEvents(ctx context.Context, userID string, options StreamMyEventsOptions) (<-chan EventEnvelope, error) {
	c := s.core

	hubSub, err := s.hub.Subscribe(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to subscribe to myEvents hub: %w", err)
	}

	presenceSub, err := c.presenceModel.Subscribe(ctx)
	if err != nil {
		s.hub.Unsubscribe(hubSub)
		return nil, fmt.Errorf("failed to subscribe to presence hub: %w", err)
	}

	eventChan := make(chan EventEnvelope)

	s.activeStreams.Add(1)
	go func() {
		c.logger.Debug("Server event stream started", "user_id", userID)

		var presenceTicker *time.Ticker
		var presenceTickerC <-chan time.Time
		if options.TouchPresence {
			// Legacy behavior: subscribing implies the user is online; refresh on
			// a ticker so the KV TTL doesn't expire while the connection is open.
			if err := c.SetPresence(ctx, userID, PresenceStatusOnline); err != nil {
				c.logger.Warn("Failed to set initial presence", "error", err, "user_id", userID)
			}
			presenceTicker = time.NewTicker(PresenceRefreshInterval)
			presenceTickerC = presenceTicker.C
		}
		if presenceTicker != nil {
			defer presenceTicker.Stop()
		}

		heartbeatTicker := time.NewTicker(MyEventsHeartbeatInterval)
		defer heartbeatTicker.Stop()

		defer func() {
			s.activeStreams.Add(-1)
			c.logger.Debug("Server event stream closed", "user_id", userID)
			s.hub.Unsubscribe(hubSub)
			c.presenceModel.Unsubscribe(presenceSub)
			close(eventChan)
		}()

		send := func(event EventEnvelope) bool {
			select {
			case <-ctx.Done():
				return false
			case <-hubSub.Done:
				return false
			case <-presenceSub.Done:
				return false
			case eventChan <- event:
				s.deliveredEvents.Add(1)
				return true
			}
		}

		for {
			select {
			case <-ctx.Done():
				return
			case <-hubSub.Done:
				return

			case <-presenceTickerC:
				if err := c.refreshPresence(ctx, userID); err != nil {
					s.presenceFailures.Add(1)
					c.logger.Warn("Failed to refresh presence", "error", err, "user_id", userID)
				} else {
					s.presenceRefreshes.Add(1)
				}

			case <-heartbeatTicker.C:
				if !send(NewHeartbeatEventEnvelope(NewEventID(), timestamppb.Now())) {
					return
				}

			case delivery, ok := <-hubSub.C:
				if !ok {
					return
				}
				select {
				case <-hubSub.Done:
					return
				default:
				}
				s.hub.consume(hubSub, delivery)
				event := delivery.event
				if !send(event) {
					return
				}
				// Session termination tears down the subscription. The frontend
				// handles logout on receipt; closing the channel ensures the server
				// tears down too.
				if EventSessionTerminated(event) != nil {
					c.logger.Info("Session terminated - closing event stream", "user_id", userID)
					return
				}

			case update, ok := <-presenceSub.C:
				if !ok {
					if presenceSub.Lagged() {
						s.slowDisconnects.Add(1)
					}
					return
				}
				if presenceSub.Lagged() {
					s.slowDisconnects.Add(1)
					return
				}
				// Discard an obsolete queued transition after a newer private choice.
				current, err := c.presenceModel.hub.GetUserPresences(ctx, []string{update.UserID})
				if err != nil {
					return
				}
				if current[update.UserID] != update.Status {
					continue
				}
				pubsub := newPubSubEvent(update.UserID, &pubsubv1.PubSubEvent{
					Event: &pubsubv1.PubSubEvent_PresenceChanged{
						PresenceChanged: &realtimev1.PresenceChangedEvent{Status: publicPresenceStatus(update.Status)},
					},
				})
				if !send(NewPubSubEventEnvelope(pubsub)) {
					return
				}
			case <-presenceSub.Done:
				if presenceSub.Lagged() {
					s.slowDisconnects.Add(1)
				}
				return
			}
		}
	}()

	return eventChan, nil
}

func publicPresenceStatus(status string) apiv1.PresenceStatus {
	switch status {
	case PresenceStatusOffline:
		return apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE
	case PresenceStatusAway:
		return apiv1.PresenceStatus_PRESENCE_STATUS_AWAY
	case PresenceStatusDoNotDisturb:
		return apiv1.PresenceStatus_PRESENCE_STATUS_DO_NOT_DISTURB
	default:
		return apiv1.PresenceStatus_PRESENCE_STATUS_ONLINE
	}
}

// populateMemberRoomsCache (re)builds one user's room visibility set in place.
// The cache contains every channel room the user is an explicit or effective
// member of, plus every DM room they participate in.
func (s *MyEventsModel) populateMemberRoomsCache(ctx context.Context, userID string, memberRooms map[string]struct{}) error {
	for k := range memberRooms {
		delete(memberRooms, k)
	}

	// Explicit channel memberships. Membership alone qualifies: a user who has
	// joined the room receives its live events regardless of whether they could
	// re-join today.
	channelRooms, err := s.core.ListMemberRooms(ctx, KindChannel, userID, MemberRoomListOptions{})
	if err != nil {
		return fmt.Errorf("failed to list channel member rooms: %w", err)
	}
	for _, room := range channelRooms {
		memberRooms[room.Id] = struct{}{}
	}

	dmRooms, err := s.core.ListMemberRooms(ctx, KindDM, userID, MemberRoomListOptions{})
	if err != nil {
		return fmt.Errorf("failed to list DM member rooms: %w", err)
	}
	for _, room := range dmRooms {
		memberRooms[room.Id] = struct{}{}
	}

	return nil
}

// pubSubDelivery holds the recipient-independent scope of one live sync event.
// Room deliveries include typing and shared GenUI changes.
type pubSubDelivery struct {
	event        *pubsubv1.PubSubEvent
	kind         RoomKind
	roomID       string
	targetUserID string
}

// preparePubSubEvent checks that the subject and payload agree. It does not
// depend on the recipient.
func (s *MyEventsModel) preparePubSubEvent(msg *nats.Msg, event *pubsubv1.PubSubEvent) (pubSubDelivery, bool) {
	if event == nil || event.Event == nil {
		s.core.logger.Warn("Dropping live sync event without payload", "subject", msg.Subject)
		return pubSubDelivery{}, false
	}
	kind, roomID, targetUserID, ok := pubSubSubjectPayloadScope(msg.Subject, event)
	if !ok {
		s.core.logger.Warn("Dropping live sync event with mismatched subject and payload", "subject", msg.Subject)
		return pubSubDelivery{}, false
	}
	return pubSubDelivery{event: event, kind: kind, roomID: roomID, targetUserID: targetUserID}, true
}

// typingSenderVisible applies the sender's private visibility choice. It reads
// the authoritative record, so callers must not hold MyEventsHub.mu.
func (s *MyEventsModel) typingSenderVisible(ctx context.Context, senderID string) bool {
	allowed, err := s.core.MayPublishTyping(ctx, senderID)
	return err == nil && allowed
}

// prepareUIChange checks the producer once, before taking the fan-out lock.
// For a personal notice, keep roomID empty so routing stays user-scoped.
func (s *MyEventsModel) prepareUIChange(ctx context.Context, d *pubSubDelivery) bool {
	if click := d.event.GetMessageUiInteractionRequested(); click != nil {
		author, kind, err := s.core.interactionParties(ctx, d.event.ActorId, click.RoomId, click.MessageEventId)
		if err != nil || author != d.targetUserID {
			return false
		}
		d.kind = kind
		return true
	}
	change := d.event.GetMessageUiChanged()
	if change == nil {
		return true
	}
	// A first publication can race the original post on another replica.
	// Only catch up on a cache miss, never for ordinary view refreshes.
	if change.GetAttached() {
		if _, ok := s.core.roomModel.timelineEntry(change.MessageEventId); !ok {
			if err := s.core.roomModel.waitForContentCurrent(ctx); err != nil {
				return false
			}
		}
	}
	// Presence changes are room-wide. A moderator may remove another
	// account's UI. Recipient visibility is checked below for every notice.
	entry, kind, err := s.core.uiSource(ctx, d.event.ActorId, change.RoomId, change.MessageEventId)
	if err != nil || entry.EventID != change.MessageEventId {
		return false
	}
	if d.roomID != "" && d.kind != kind {
		return false
	}
	d.kind = kind
	if change.Attached != nil && !change.GetAttached() {
		return d.roomID != ""
	}
	return timelineEntryMessageAuthorID(entry) == d.event.ActorId && s.core.requireUIPublisher(ctx, d.event.ActorId, kind, change.RoomId) == nil
}

// filterPreparedPubSubEvent applies the recipient-specific delivery rules. For
// room (typing) events, the caller must already have checked
// typingSenderVisible.
func (s *MyEventsModel) filterPreparedPubSubEvent(ctx context.Context, userID string, memberRooms map[string]struct{}, delivery pubSubDelivery) (EventEnvelope, bool) {
	event := delivery.event
	if click := event.GetMessageUiInteractionRequested(); click != nil {
		if userID != delivery.targetUserID {
			return nil, false
		}
		if _, ok := memberRooms[click.RoomId]; !ok {
			return nil, false
		}
		if allowed, err := s.core.CanReadMessage(ctx, userID, delivery.kind, click.RoomId, click.MessageEventId); err != nil || !allowed {
			return nil, false
		}
		if s.core.requireUIPublisher(ctx, userID, delivery.kind, click.RoomId) != nil {
			return nil, false
		}
		return NewPubSubEventEnvelope(event), true
	}
	if change := event.GetMessageUiChanged(); change != nil {
		if delivery.targetUserID != "" && delivery.targetUserID != userID {
			return nil, false
		}
		if _, ok := memberRooms[change.RoomId]; !ok {
			return nil, false
		}
		if allowed, err := s.core.CanReadMessage(ctx, userID, delivery.kind, change.RoomId, change.MessageEventId); err != nil || !allowed {
			return nil, false
		}
		return NewPubSubEventEnvelope(event), true
	}
	if delivery.roomID == "" {
		if delivery.targetUserID != userID {
			return nil, false
		}
		return NewPubSubEventEnvelope(event), true
	}
	// Skip own typing events; the sender doesn't need to see them.
	if event.ActorId == userID {
		return nil, false
	}
	if _, isMember := memberRooms[delivery.roomID]; !isMember {
		return nil, false
	}
	var canRead bool
	var err error
	if threadRootID := event.GetUserTyping().GetThreadRootEventId(); threadRootID != "" {
		canRead, err = s.core.CanReadThreadMessages(ctx, userID, delivery.kind, delivery.roomID, threadRootID)
	} else {
		canRead, err = s.core.CanReadMessages(ctx, userID, delivery.kind, delivery.roomID)
	}
	if err != nil || !canRead {
		return nil, false
	}
	return NewPubSubEventEnvelope(event), true
}

func liveEVTMsgSeq(msg *nats.Msg) uint64 {
	if msg == nil {
		return 0
	}
	seq, err := strconv.ParseUint(msg.Header.Get(nats.JSSequence), 10, 64)
	if err != nil {
		return 0
	}
	return seq
}

// filterReadyEVTRoomSubjectEvent reports whether one user can receive a live
// room fact. It can change memberRooms for membership facts. It does not
// create an envelope: the hub creates one envelope for each fact and gives it
// to every user that passes, so per-event work on the envelope is shared.
func (s *MyEventsModel) filterReadyEVTRoomSubjectEvent(ctx context.Context, userID string, memberRooms map[string]struct{}, roomID string, event *evtv1.Event, seq uint64) bool {
	if roomID == "" || event == nil || !isDeliverableLiveEVTRoomEvent(event) || seq == 0 {
		return false
	}

	_, isMember := memberRooms[roomID]
	if sender, recipient, invitation := roomInvitationParticipants(event); invitation {
		if !s.core.roomInvitations.invitationsEnabled(ctx, roomID) {
			return false
		}
		return sender == userID || recipient == userID || (isMember && s.core.roomInvitations.requireInviteeListAccess(ctx, userID, roomID) == nil)
	}
	switch e := event.Event.(type) {
	case *evtv1.Event_RoomCreated:
		if e.RoomCreated.GetUniversal() {
			if isEffective, err := s.core.RoomMembershipExists(ctx, KindChannel, userID, roomID); err == nil && isEffective {
				memberRooms[roomID] = struct{}{}
				isMember = true
			}
		}
	case *evtv1.Event_RoomUniversalChanged:
		isEffective, err := s.core.RoomMembershipExists(ctx, KindChannel, userID, roomID)
		if err == nil && isEffective {
			memberRooms[roomID] = struct{}{}
			isMember = true
		} else if err == nil {
			wasMember := isMember
			delete(memberRooms, roomID)
			isMember = wasMember
		}
	case *evtv1.Event_UserJoinedRoom:
		joinedUserID := event.ActorId
		if joinedUserID == userID {
			memberRooms[roomID] = struct{}{}
			isMember = true
		}
	case *evtv1.Event_UserLeftRoom:
		leftUserID := event.ActorId
		if leftUserID == userID {
			delete(memberRooms, roomID)
		}
	case *evtv1.Event_RoomMemberBanned:
		if e.RoomMemberBanned.GetUserId() == userID {
			delete(memberRooms, roomID)
		}
	case *evtv1.Event_RoomMemberUnbanned:
		if e.RoomMemberUnbanned.GetUserId() == userID {
			if isEffective, err := s.core.RoomMembershipExists(ctx, KindChannel, userID, roomID); err == nil && isEffective {
				memberRooms[roomID] = struct{}{}
				isMember = true
			}
		}
	case *evtv1.Event_RoomMemberAdded:
		if e.RoomMemberAdded.GetUserId() == userID {
			memberRooms[roomID] = struct{}{}
			isMember = true
		}
	case *evtv1.Event_RoomMemberRemoved:
		if e.RoomMemberRemoved.GetUserId() == userID {
			delete(memberRooms, roomID)
		}
	case *evtv1.Event_RoomDeleted:
		delete(memberRooms, roomID)
	}
	if followed := event.GetThreadFollowed(); followed != nil && followed.GetUserId() != userID {
		return false
	}
	if unfollowed := event.GetThreadUnfollowed(); unfollowed != nil && unfollowed.GetUserId() != userID {
		return false
	}
	if !isMember {
		return false
	}
	if protectedRoomID, protected := s.core.MessageReadProtectedEventRoomID(event); protected {
		kind, err := s.core.FindRoomKind(ctx, protectedRoomID)
		if err != nil {
			return false
		}
		canRead, err := s.core.CanReadMessageEvent(ctx, userID, kind, protectedRoomID, event)
		if err != nil || !canRead {
			return false
		}
	}
	return true
}

// filterReadyEVTAssetSubjectEvent reports whether one user can receive a live
// asset fact. Like filterReadyEVTRoomSubjectEvent, it does not create an
// envelope.
func (s *MyEventsModel) filterReadyEVTAssetSubjectEvent(ctx context.Context, userID string, memberRooms map[string]struct{}, roomID string, event *evtv1.Event, seq uint64) bool {
	if roomID == "" || event == nil || !isDeliverableLiveEVTAssetEvent(event) || seq == 0 {
		return false
	}
	if _, isMember := memberRooms[roomID]; !isMember {
		return false
	}
	kind, err := s.core.FindRoomKind(ctx, roomID)
	if err != nil {
		return false
	}
	canRead, err := s.core.CanReadMessageEvent(ctx, userID, kind, roomID, event)
	if err != nil || !canRead {
		return false
	}
	return true
}

func (s *MyEventsModel) waitForLiveEVTRoomEvent(ctx context.Context, subject string, event *evtv1.Event, seq uint64) error {
	pos := events.SubjectPosition(subject, seq)
	if err := s.core.roomModel.waitForLiveEVTEvent(ctx, pos, event); err != nil {
		return err
	}

	if eventNeedsCallStateProjection(event) {
		if err := s.core.callModel.waitFor(ctx, pos); err != nil {
			return err
		}
	}

	if isAssetLifecycleEvent(event) {
		if err := s.core.assetModel.waitForAssets(ctx, pos); err != nil {
			return err
		}
	}
	return s.waitForLiveMessageAuthorization(ctx, event)
}

func (s *MyEventsModel) waitForLiveEVTAssetEvent(ctx context.Context, subject string, event *evtv1.Event, seq uint64) error {
	if err := s.core.assetModel.waitForAssets(ctx, events.SubjectPosition(subject, seq)); err != nil {
		return err
	}
	return s.waitForLiveMessageAuthorization(ctx, event)
}

func (s *MyEventsModel) waitForLiveMessageAuthorization(ctx context.Context, event *evtv1.Event) error {
	roomID, protected := s.core.MessageReadProtectedEventRoomID(event)
	if !protected {
		return nil
	}
	messageEventID, hasSource := s.core.MessageEventSourceMessageID(roomID, event)
	if !hasSource {
		return nil
	}
	entry, ok := s.core.roomModel.timelineEntry(messageEventID)
	if !ok || entry == nil || entry.RoomID != roomID || entry.StreamSeq == 0 {
		return fmt.Errorf("message authorization source %q is not projected", messageEventID)
	}
	position := events.SubjectPosition(evtstream.RoomAggregate(roomID).Subject(entry.EventType), entry.StreamSeq)
	if err := s.core.roomModel.waitForThreads(ctx, position); err != nil {
		return fmt.Errorf("wait for message authorization source %q: %w", messageEventID, err)
	}
	return nil
}

func (s *MyEventsModel) waitForLiveEVTUserEvent(ctx context.Context, subject string, seq uint64) error {
	return s.core.userModel.waitForUsers(ctx, events.SubjectPosition(subject, seq))
}

func pubSubSubjectPayloadScope(subject string, event *pubsubv1.PubSubEvent) (RoomKind, string, string, bool) {
	parts := strings.Split(subject, ".")
	if event == nil || event.GetEvent() == nil || len(parts) < 3 || parts[0] != "live" || parts[1] != "sync" {
		return "", "", "", false
	}
	switch parts[2] {
	case "user":
		if len(parts) != 5 || parts[3] == "" || strings.ContainsAny(parts[3], ".*>") {
			return "", "", "", false
		}
		var eventType string
		switch event.GetEvent().(type) {
		case *pubsubv1.PubSubEvent_MessageUiInteractionRequested:
			eventType = "message_ui_interaction"
		case *pubsubv1.PubSubEvent_MessageUiChanged:
			eventType = "message_ui"
		case *pubsubv1.PubSubEvent_ViewerPresencePreferenceChanged:
			eventType = "presence_preference"
		case *pubsubv1.PubSubEvent_NotificationOccurrencesChanged:
			eventType = "notification_v2"
		case *pubsubv1.PubSubEvent_NotificationUnreadStateChanged:
			eventType = "notification_unread"
		case *pubsubv1.PubSubEvent_RoomReadStateChanged:
			eventType = "room_read"
		case *pubsubv1.PubSubEvent_ThreadViewerStateChanged:
			eventType = "thread_viewer_state"
		case *pubsubv1.PubSubEvent_SessionTerminated:
			eventType = "session_terminated"
		default:
			return "", "", "", false
		}
		return "", "", parts[3], parts[4] == eventType
	case "room":
		if len(parts) != 6 || parts[4] == "" || strings.ContainsAny(parts[4], ".*>") {
			return "", "", "", false
		}
		kind := RoomKind(parts[3])
		if kind != KindChannel && kind != KindDM {
			return "", "", "", false
		}
		if change := event.GetMessageUiChanged(); change != nil {
			return kind, parts[4], "", parts[5] == "message_ui" && change.RoomId == parts[4]
		}
		if parts[5] != "user_typing" {
			return "", "", "", false
		}
		typing := event.GetUserTyping()
		if typing == nil || typing.GetRoomId() != parts[4] {
			return "", "", "", false
		}
		return kind, parts[4], "", true
	default:
		return "", "", "", false
	}
}
