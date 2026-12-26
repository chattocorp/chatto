package core

import (
	"context"
	"fmt"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

// v9 stores only notification sources in the content-view cohort.
var notificationDecisionSnapshotContractID = snapshotContractID("v9", &projectionv1.NotificationDecisionProjectionSnapshot{})

// NotificationSourceProjection owns visibility boundaries and Badge sources.
// Threads supplies reply order and follow state under the same view barrier.
type NotificationSourceProjection struct {
	mu       sync.RWMutex
	threads  *ThreadProjection
	timeline *RoomTimelineProjection
	badges   *notificationBadgeSources
}

func newNotificationSourceProjection(threads *ThreadProjection, timeline *RoomTimelineProjection) *NotificationSourceProjection {
	if threads.eventIDs != timeline.eventIDs {
		panic("notification sources require shared event IDs")
	}
	return &NotificationSourceProjection{threads: threads, timeline: timeline, badges: newNotificationBadgeSources(timeline)}
}

func (*NotificationSourceProjection) Subjects() []string {
	return []string{
		evtstream.RoomEventTypeFilter(evtstream.EventRoomCreated),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomUniversalChanged),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomDeleted),
		evtstream.RoomEventTypeFilter(evtstream.EventUserJoinedRoom),
		evtstream.RoomEventTypeFilter(evtstream.EventUserLeftRoom),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomMemberBanned),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomMemberRemoved),
		evtstream.RoomEventTypeFilter(evtstream.EventMessagePosted),
		evtstream.UserEventTypeFilter(evtstream.EventUserAccountCreated),
		evtstream.UserEventTypeFilter(evtstream.EventUserAccountDeleted),
	}
}

func (p *NotificationSourceProjection) Apply(event *evtv1.Event, seq uint64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	root := event.GetMessagePosted().GetInThread()
	firstReply := root != "" && p.threads.firstPostedReply(root, event.GetId())
	p.badges.apply(event, seq, firstReply)
	return nil
}

func (*NotificationSourceProjection) SnapshotContractID() string {
	return notificationDecisionSnapshotContractID
}

func (p *NotificationSourceProjection) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	snapshot := &projectionv1.NotificationDecisionProjectionSnapshot{BadgeSources: p.badges.snapshot()}
	return proto.MarshalOptions{Deterministic: true}.Marshal(snapshot)
}

func (p *NotificationSourceProjection) Restore(data []byte) error {
	snapshot := &projectionv1.NotificationDecisionProjectionSnapshot{}
	if len(data) > 0 {
		if err := proto.Unmarshal(data, snapshot); err != nil {
			return fmt.Errorf("unmarshal notification decision snapshot: %w", err)
		}
	}
	// A restore that fails after this point leaves only extra IDs in the
	// append-only event ID table.
	badges, err := restoreNotificationBadgeSources(snapshot.GetBadgeSources(), p.timeline)
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.badges = badges
	p.mu.Unlock()
	return nil
}

// A notificationRead borrows the current generation for one callback.
type notificationRead func(func(*notificationDecisionSnapshot)) error

func (m *NotificationMaterializer) readAt(ctx context.Context, at time.Time) notificationRead {
	return func(decide func(*notificationDecisionSnapshot)) error {
		return m.withCurrent(ctx, at, func(s *notificationDecisionSnapshot) error {
			decide(s)
			return nil
		})
	}
}

const notificationBatchSize = 250

// Each batch can see a newer generation. Decide all causes for one recipient
// together and publish nothing until every read succeeds.
func (read notificationRead) batches(count int, decide func(*notificationDecisionSnapshot, int, int)) error {
	for start := 0; start < count; start += notificationBatchSize {
		if err := read(func(s *notificationDecisionSnapshot) {
			decide(s, start, min(start+notificationBatchSize, count))
		}); err != nil {
			return err
		}
	}
	return nil
}

// withCurrent borrows one content generation. The callback must not retain
// the snapshot, wait for a projector or perform external I/O.
func (m *NotificationMaterializer) withCurrent(ctx context.Context, at time.Time, evaluate func(*notificationDecisionSnapshot) error) error {
	c := m.core
	return c.contentView.ReadContext(ctx, func(context.Context, uint64) error {
		return evaluate(&notificationDecisionSnapshot{
			rooms:    c.roomModel.directory.Projection(),
			groups:   c.roomModel.groupLayout.Projection(),
			rbac:     c.rbacModel.rbac.Projection(),
			resolver: c.PermResolver(),
			config:   c.configModel.config.Projection(),
			badges:   m.decisions.Projection().badges,
			threads:  m.decisions.Projection().threads,
			calls:    c.callModel.callState.Projection(),
			at:       at,
		})
	})
}

func (p *NotificationSourceProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	// Count retained list entries, including each post only once.
	var badgeMessages int64
	for _, room := range p.badges.rooms {
		badgeMessages += int64(len(room.roots))
		for _, replies := range room.replies {
			badgeMessages += int64(len(replies))
		}
	}
	badgeBytes := p.badges.estimatedBytes()
	return badgeMessages, badgeBytes, []ProjectionAdminMetric{{Name: "badge_sources", Value: badgeMessages, Bytes: badgeBytes}}
}

func notificationDeliveryModeFieldCount(modes *evtv1.NotificationDeliveryModes) int64 {
	if modes == nil {
		return 0
	}
	var count int64
	modes.ProtoReflect().Range(func(protoreflect.FieldDescriptor, protoreflect.Value) bool {
		count++
		return true
	})
	return count
}

type notificationDecisionSnapshot struct {
	rooms    *RoomDirectoryProjection
	groups   *RoomGroupLayoutProjection
	rbac     *RBACProjection
	resolver *PermissionResolver
	config   *ConfigProjection
	threads  *ThreadProjection
	calls    *CallStateProjection
	badges   *notificationBadgeSources
	at       time.Time
}

func (s *notificationDecisionSnapshot) activeUser(userID string) bool {
	user, known := s.badges.ids.Lookup(userID)
	_, active := s.badges.accountSince[user]
	return known && active
}

func (s *notificationDecisionSnapshot) roomKind(roomID string) (RoomKind, bool) {
	room, exists := s.rooms.Catalog.Get(roomID)
	if !exists {
		return KindChannel, false
	}
	return KindOfRoom(room), true
}

// rootMessagesAreDirect reports whether root messages in the room are direct
// messages for notification policy. This applies to DMs and to conversations:
// private channel rooms without a room group (ADR-134). The catalog does not
// hold the group, so the check reads the room-group layout.
func (s *notificationDecisionSnapshot) rootMessagesAreDirect(roomID string) bool {
	room, exists := s.rooms.Catalog.Get(roomID)
	if !exists {
		return false
	}
	if KindOfRoom(room) == KindDM {
		return true
	}
	return room.Private && s.groups.Groups.GroupForRoom(roomID) == ""
}

// roomCandidates copies IDs only. A later explicit join or switch to universal
// access cannot qualify for an older source. In an already universal room,
// join permission can return, so include every account and check it later.
func (s *notificationDecisionSnapshot) roomCandidates(roomID string) []string {
	ids := s.rooms.Membership.Members(roomID)
	if room, exists := s.rooms.Catalog.Get(roomID); exists && room.GetKind() == evtv1.RoomKind_ROOM_KIND_CHANNEL && room.GetUniversal() {
		for user := range s.badges.accountSince {
			ids = append(ids, s.badges.ids.Resolve(user))
		}
	}
	return ids
}

func (s *notificationDecisionSnapshot) effectiveNotificationMode(userID, roomID string, roomKind RoomKind, signal *notificationv1.NotificationSignal) evtv1.NotificationDeliveryMode {
	s.config.RLock()
	defer s.config.RUnlock()
	if user := s.config.users[userID]; user != nil {
		if mode := notificationModeForSignal(user.roomModesByRoom[roomID], roomKind, signal); mode != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED {
			return mode
		}
		if groupID := s.groups.Groups.GroupForRoom(roomID); groupID != "" {
			if mode := notificationModeForSignal(user.roomGroupModesByGroup[groupID], roomKind, signal); mode != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED {
				return mode
			}
		}
		if mode := notificationModeForSignal(user.serverModes, roomKind, signal); mode != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED {
			return mode
		}
	}
	return notificationModeForSignal(defaultNotificationDeliveryModes, roomKind, signal)
}

// defaultNotificationDeliveryModes holds the product defaults. It is read-only;
// resolving them once keeps per-source Badge evaluation from allocating them.
var defaultNotificationDeliveryModes = effectiveNotificationDeliveryModes(nil, nil)

func (s *notificationDecisionSnapshot) membershipExists(userID, roomID string) bool {
	if s.rooms.Membership.IsMember(roomID, userID) {
		return true
	}
	room, exists := s.rooms.Catalog.Get(roomID)
	if !exists || room.GetKind() != evtv1.RoomKind_ROOM_KIND_CHANNEL || !room.GetUniversal() {
		return false
	}
	if s.rooms.Bans.IsActive(roomID, userID, s.at) {
		return false
	}
	return s.roomJoinAllowed(userID, roomID, s.groups.Groups.GroupForRoom(roomID))
}

func (s *notificationDecisionSnapshot) roomJoinAllowed(userID, roomID, groupID string) bool {
	return s.roomPermissionAllowed(userID, roomID, groupID, PermRoomJoin)
}

// A thread assignment can grant or deny access independently of room
// access. Only a direct mention can use the interaction it creates.
func (s *notificationDecisionSnapshot) notificationReadAccess(userID, roomID, thread string) roomMessageReadAccess {
	if !s.membershipExists(userID, roomID) {
		return roomMessageReadAccess{}
	}
	kind, ok := s.roomKind(roomID)
	if !ok {
		return roomMessageReadAccess{}
	}
	target := permissionTarget{kind: kind, roomID: roomID, groupID: s.groups.Groups.GroupForRoom(roomID), threadRootEventID: thread}
	if s.permissionAllowed(userID, target, PermMessageRead) {
		return roomMessageReadAccess{broad: true}
	}
	return roomMessageReadAccess{interactions: s.permissionAllowed(userID, target, PermMessageReadInteractions)}
}

func (s *notificationDecisionSnapshot) roomPermissionAllowed(userID, roomID, groupID string, permission Permission) bool {
	kind, exists := s.roomKind(roomID)
	if !exists {
		return false
	}
	return s.permissionAllowed(userID, permissionTarget{kind: kind, roomID: roomID, groupID: groupID}, permission)
}

// A bot's owner sets its permission ceiling. Isolated notification
// projections that have no account model contain human recipients only.
func (s *notificationDecisionSnapshot) botOwner(userID string) (string, bool) {
	if s.resolver == nil {
		return "", false
	}
	bot, owner, _ := s.resolver.users.isBotAndOwner(userID)
	return owner, bot
}

// Notification delivery is independent of the recipient's active sessions.
// Keep protected denials and ignore grants that need activation.
func (s *notificationDecisionSnapshot) permissionAllowed(userID string, target permissionTarget, permission Permission) bool {
	if owner, bot := s.botOwner(userID); bot {
		return s.resolver.resolveBot(context.Background(), userID, owner, target, permission, nil) == DecisionAllow
	}
	if s.resolver != nil && s.resolver.users.deactivated(userID) {
		return false
	}
	subjects := s.rbac.coveringSubjects(userID, target, permission, nil)
	return s.rbac.resolveSubjects(subjects, target, permission).state == DecisionAllow
}
