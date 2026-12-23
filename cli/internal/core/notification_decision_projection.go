package core

import (
	"context"
	"fmt"
	"sort"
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

// NotificationSourceProjection owns the visibility boundaries, Badge sources
// and thread state used by notification decisions in ServerContentView.
type NotificationSourceProjection struct {
	mu sync.RWMutex
	// eventIDs is the event ID table that badges use, or nil for a private
	// table. It does not change after construction.
	eventIDs *eventIDTable
	// badges indexes the sources of computed Badge attention, thread follow
	// states, and thread reply counts.
	badges *notificationBadgeSources
}

func newNotificationSourceProjection(eventIDs *eventIDTable) *NotificationSourceProjection {
	return &NotificationSourceProjection{eventIDs: eventIDs, badges: newNotificationBadgeSources(eventIDs)}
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
		evtstream.RoomEventTypeFilter(evtstream.EventMessageRetracted),
		evtstream.RoomEventTypeFilter(evtstream.EventThreadFollowed),
		evtstream.RoomEventTypeFilter(evtstream.EventThreadUnfollowed),
		evtstream.UserEventTypeFilter(evtstream.EventUserAccountCreated),
		evtstream.UserEventTypeFilter(evtstream.EventUserAccountDeleted),
	}
}

func (p *NotificationSourceProjection) Apply(event *evtv1.Event, seq uint64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.badges.apply(event, seq)
	return nil
}

func (*NotificationSourceProjection) SnapshotContractID() string {
	return notificationDecisionSnapshotContractID
}

func (p *NotificationSourceProjection) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	snapshot := &projectionv1.NotificationDecisionProjectionSnapshot{BadgeSources: p.badges.snapshot()}
	snapshot.ThreadFollows, snapshot.Threads = p.badges.threadStateSnapshot()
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
	badges, err := restoreNotificationBadgeSources(snapshot.GetBadgeSources(), p.eventIDs)
	if err != nil {
		return err
	}
	if err := badges.restoreThreadState(snapshot.GetThreadFollows(), snapshot.GetThreads()); err != nil {
		return err
	}
	p.mu.Lock()
	p.badges = badges
	p.mu.Unlock()
	return nil
}

// withCurrent borrows one content generation. The callback must not retain
// the snapshot, wait for a projector or perform external I/O.
func (m *NotificationMaterializer) withCurrent(ctx context.Context, at time.Time, evaluate func(*notificationDecisionSnapshot) error) error {
	c := m.core
	return c.contentView.ReadContext(ctx, func(context.Context, uint64) error {
		return evaluate(&notificationDecisionSnapshot{
			rooms:  c.roomModel.directory.Projection(),
			groups: c.roomModel.groupLayout.Projection(),
			rbac:   c.rbacModel.rbac.Projection(),
			config: c.configModel.config.Projection(),
			badges: m.decisions.Projection().badges,
			at:     at,
		})
	})
}

func (p *NotificationSourceProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	var badgeMessages int64
	for _, record := range p.badges.messages {
		if record != (badgeMessage{}) {
			badgeMessages++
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
	rooms  *RoomDirectoryProjection
	groups *RoomGroupLayoutProjection
	rbac   *RBACProjection
	config *ConfigProjection
	badges *notificationBadgeSources
	at     time.Time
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

func (s *notificationDecisionSnapshot) roomMemberIDs(roomID string) []string {
	seen := make(map[string]struct{})
	for _, userID := range s.rooms.Membership.Members(roomID) {
		seen[userID] = struct{}{}
	}
	room, exists := s.rooms.Catalog.Get(roomID)
	if exists && room.GetKind() == evtv1.RoomKind_ROOM_KIND_CHANNEL && room.GetUniversal() {
		for user := range s.badges.accountSince {
			userID := s.badges.ids.Resolve(user)
			if s.membershipExists(userID, roomID) {
				seen[userID] = struct{}{}
			}
		}
	}
	result := make([]string, 0, len(seen))
	for userID := range seen {
		result = append(result, userID)
	}
	sort.Strings(result)
	return result
}

func (s *notificationDecisionSnapshot) threadFollowerIDs(roomID, threadRootEventID string) []string {
	return s.badges.followerIDs(roomID, threadRootEventID)
}

// followedThreadRecipientIDs returns the users for whom a thread reply is
// followed-thread activity.
func (s *notificationDecisionSnapshot) followedThreadRecipientIDs(messageEventID string) []string {
	return s.badges.followedThreadRecipientIDs(messageEventID)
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
