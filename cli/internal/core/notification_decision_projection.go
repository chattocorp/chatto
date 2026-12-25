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
			rooms:   c.roomModel.directory.Projection(),
			groups:  c.roomModel.groupLayout.Projection(),
			rbac:    c.rbacModel.rbac.Projection(),
			config:  c.configModel.config.Projection(),
			badges:  m.decisions.Projection().badges,
			threads: m.decisions.Projection().threads,
			calls:   c.callModel.callState.Projection(),
			at:      at,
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
	rooms   *RoomDirectoryProjection
	groups  *RoomGroupLayoutProjection
	rbac    *RBACProjection
	config  *ConfigProjection
	threads *ThreadProjection
	calls   *CallStateProjection
	badges  *notificationBadgeSources
	at      time.Time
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

// notificationVisibilityExists is the current content boundary for
// notification output. Membership and message.read are both required.
func (s *notificationDecisionSnapshot) notificationVisibilityExists(userID, roomID string) bool {
	if !s.membershipExists(userID, roomID) {
		return false
	}
	_, exists := s.roomKind(roomID)
	if !exists {
		return false
	}
	return s.roomPermissionAllowed(userID, roomID, s.groups.Groups.GroupForRoom(roomID), PermMessageRead)
}

// notificationVisibilityExistsForSignal also accepts interaction-scoped read
// access for a direct mention. The source message establishes that interaction
// relationship, so the recipient can read the target when materialization runs.
func (s *notificationDecisionSnapshot) notificationVisibilityExistsForSignal(userID, roomID string, signal *notificationv1.NotificationSignal) bool {
	if s.notificationVisibilityExists(userID, roomID) {
		return true
	}
	if signal.GetDirectMentionReceived() == nil || !s.membershipExists(userID, roomID) {
		return false
	}
	_, exists := s.roomKind(roomID)
	if !exists {
		return false
	}
	return s.roomPermissionAllowed(userID, roomID, s.groups.Groups.GroupForRoom(roomID), PermMessageReadInteractions)
}

// notificationInteractionVisibilityExists reports whether interaction-scoped
// message reads can keep an exact notification target currently visible. The
// caller must still verify the target's thread relationship.
func (s *notificationDecisionSnapshot) notificationInteractionVisibilityExists(userID, roomID string) bool {
	if !s.membershipExists(userID, roomID) {
		return false
	}
	_, exists := s.roomKind(roomID)
	if !exists {
		return false
	}
	return s.roomPermissionAllowed(userID, roomID, s.groups.Groups.GroupForRoom(roomID), PermMessageReadInteractions)
}

// roomPermissionAllowed resolves notification visibility without the
// effective-owner override. Notification delivery is not bound to one session,
// so it uses the unprivileged view that owners have outside privileged mode.
func (s *notificationDecisionSnapshot) roomPermissionAllowed(userID, roomID, groupID string, permission Permission) bool {
	scopes := make([]permissionScopeTarget, 0, 3)
	kind, _ := s.roomKind(roomID)
	if kind == KindDM && PermissionAppliesAtScope(permission, ScopeDM) {
		scopes = append(scopes, permissionScopeTarget{scope: ScopeDM, level: LevelDM})
	} else if PermissionAppliesAtScope(permission, ScopeRoom) {
		scopes = append(scopes, permissionScopeTarget{scope: ScopeRoom, level: LevelRoom, id: roomID})
	}
	if kind == KindChannel && groupID != "" && PermissionAppliesAtScope(permission, ScopeGroup) {
		scopes = append(scopes, permissionScopeTarget{scope: ScopeGroup, level: LevelGroup, id: groupID})
	}
	if PermissionAppliesAtScope(permission, ScopeServer) {
		scopes = append(scopes, permissionScopeTarget{scope: ScopeServer, level: LevelServer})
	}

	nearest := func(subject string, allows bool) TraceEntry {
		entry, _ := nearestSubjectDecision(scopes, subject, allows, func(target permissionScopeTarget) DecisionKind {
			return s.rbac.GetDecision(target.scope, target.id, subject, permission)
		})
		return entry
	}
	var decisions applicablePermissionDecisions
	for _, subject := range append([]string{userID}, s.rbac.GetUserRoles(userID)...) {
		if entry := nearest(subject, subject == userID || !s.rbac.RoleRequiresShieldMode(subject)); entry.Decision != "" {
			decisions.named = append(decisions.named, entry)
		}
	}
	if entry := nearest(RoleEveryone, true); entry.Decision != "" {
		decisions.everyone = &entry
	}
	decision, _, _ := resolveApplicablePermissionDecisions(decisions)
	return decision == DecisionAllow
}
