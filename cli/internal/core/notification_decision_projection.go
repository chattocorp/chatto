package core

import (
	"fmt"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
	"sort"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// v6: reactions no longer populate the Badge source index.
// v7 ends notification and badge membership on standalone removals.
// v8 honors invitation cutoffs recorded on restricted joins.
var notificationDecisionSnapshotContractID = snapshotContractID("v8", &projectionv1.NotificationDecisionProjectionSnapshot{})

// NotificationDecisionProjection keeps the compact current state needed to
// derive notification recipients and policy while enforcing persistent
// privacy boundaries.
type NotificationDecisionProjection struct {
	mu sync.RWMutex

	rooms  *RoomDirectoryProjection
	groups *RoomGroupLayoutProjection
	rbac   *RBACProjection
	config *ConfigProjection

	activeUsers map[string]struct{}
	// eventIDs is the event ID table that badges use, or nil for a private
	// table. It does not change after construction.
	eventIDs *eventIDTable
	// badges indexes the sources of computed Badge attention, thread follow
	// states, and thread reply counts.
	badges *notificationBadgeSources
}

// newNotificationDecisionProjection returns an empty projection that interns
// event IDs in eventIDs. Production passes the process's shared table, so a
// message ID that the ServerContentView already holds costs nothing more here.
// A nil table gives the projection a private table.
func newNotificationDecisionProjection(eventIDs *eventIDTable) *NotificationDecisionProjection {
	return &NotificationDecisionProjection{
		rooms:       NewRoomDirectoryProjection(),
		groups:      NewRoomGroupLayoutProjection(),
		rbac:        NewRBACProjection(),
		config:      NewConfigProjection(),
		activeUsers: make(map[string]struct{}),
		eventIDs:    eventIDs,
		badges:      newNotificationBadgeSources(eventIDs),
	}
}

func (*NotificationDecisionProjection) Subjects() []string {
	return notificationDecisionProjectionSubjects()
}

// ReplaySubjects uses one physical EVT filter. This projection's logical
// contract spans several sparse aggregate families; one broad scan avoids the
// JetStream multi-filter cost while Projector still rejects unrelated subjects
// before decoding or applying them.
func (*NotificationDecisionProjection) ReplaySubjects() []string {
	return []string{evtstream.EventSubjectFilter()}
}

func notificationDecisionProjectionSubjects() []string {
	return []string{
		evtstream.RoomEventTypeFilter(evtstream.EventRoomCreated),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomUniversalChanged),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomDeleted),
		evtstream.RoomEventTypeFilter(evtstream.EventUserJoinedRoom),
		evtstream.RoomEventTypeFilter(evtstream.EventUserLeftRoom),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomMemberBanned),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomMemberUnbanned),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomMemberRemoved),
		evtstream.RoomEventTypeFilter(evtstream.EventMessagePosted),
		evtstream.RoomEventTypeFilter(evtstream.EventReactionAdded),
		evtstream.RoomEventTypeFilter(evtstream.EventReactionRemoved),
		evtstream.RoomEventTypeFilter(evtstream.EventMessageRetracted),
		evtstream.RoomEventTypeFilter(evtstream.EventThreadFollowed),
		evtstream.RoomEventTypeFilter(evtstream.EventThreadUnfollowed),
		evtstream.GroupEventTypeFilter(evtstream.EventRoomGroupCreated),
		evtstream.GroupEventTypeFilter(evtstream.EventRoomGroupDeleted),
		evtstream.GroupEventTypeFilter(evtstream.EventRoomAddedToGroup),
		evtstream.GroupEventTypeFilter(evtstream.EventRoomRemovedFromGroup),
		evtstream.RBACSubjectFilter(),
		evtstream.ConfigSubjectFilter(),
		evtstream.UserEventTypeFilter(evtstream.EventUserAccountCreated),
		evtstream.UserEventTypeFilter(evtstream.EventUserAccountDeleted),
		evtstream.UserEventTypeFilter(evtstream.EventUserVerifiedEmailAdded),
		evtstream.UserEventTypeFilter(evtstream.EventUserExternalIdentityLinked),
	}
}

func (p *NotificationDecisionProjection) Apply(event *evtv1.Event, seq uint64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.rooms.Apply(event, seq); err != nil {
		return err
	}
	if err := p.groups.Apply(event, seq); err != nil {
		return err
	}
	if err := p.rbac.Apply(event, seq); err != nil {
		return err
	}
	if err := applyNotificationDecisionState(p.config, p.activeUsers, event, seq); err != nil {
		return err
	}
	p.badges.apply(event, seq)
	return nil
}

func notificationVisibilityPermission(permission string) bool {
	return permission == string(PermCallJoin) || permission == string(PermRoomJoin) || permission == string(PermMessageRead) || permission == string(PermMessageReadInteractions)
}

func (*NotificationDecisionProjection) SnapshotContractID() string {
	return notificationDecisionSnapshotContractID
}

func (p *NotificationDecisionProjection) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return encodeNotificationDecisionState(p.rooms, p.groups, p.rbac, p.config, p.activeUsers, p.badges)
}

func (p *NotificationDecisionProjection) Restore(data []byte) error {
	snapshot := &projectionv1.NotificationDecisionProjectionSnapshot{}
	if len(data) > 0 {
		if err := proto.Unmarshal(data, snapshot); err != nil {
			return fmt.Errorf("unmarshal notification decision snapshot: %w", err)
		}
	}
	rooms, groups, rbac, config, activeUsers, err := decodeNotificationDecisionState(snapshot)
	if err != nil {
		return err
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
	p.rooms, p.groups, p.rbac, p.config = rooms, groups, rbac, config
	p.activeUsers = activeUsers
	p.badges = badges
	p.mu.Unlock()
	return nil
}

func (p *NotificationDecisionProjection) CompleteStartupReplay() {
	p.mu.Lock()
	p.rbac.CompleteStartupReplay()
	p.mu.Unlock()
}

// withCurrent evaluates one notification decision against a consistent view
// of current projected state. The callback must not retain the snapshot or do
// external I/O because projection application is paused while it runs.
func (p *NotificationDecisionProjection) withCurrent(at time.Time, evaluate func(*notificationDecisionSnapshot) error) error {
	if evaluate == nil {
		return fmt.Errorf("notification decision evaluator is nil")
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return evaluate(&notificationDecisionSnapshot{
		rooms: p.rooms, groups: p.groups, rbac: p.rbac, config: p.config,
		activeUsers: p.activeUsers, badges: p.badges, at: at,
	})
}

func applyNotificationDecisionState(
	config *ConfigProjection,
	activeUsers map[string]struct{},
	event *evtv1.Event,
	seq uint64,
) error {
	if event == nil {
		return nil
	}
	switch payload := event.GetEvent().(type) {
	case *evtv1.Event_UserNotificationPolicyChanged,
		*evtv1.Event_UserRoomGroupNotificationPolicyChanged:
		if err := config.Apply(event, seq); err != nil {
			return err
		}
	case *evtv1.Event_UserAccountCreated:
		if userID := payload.UserAccountCreated.GetUserId(); userID != "" {
			activeUsers[userID] = struct{}{}
		}
	case *evtv1.Event_UserAccountDeleted:
		if err := config.Apply(event, seq); err != nil {
			return err
		}
		delete(activeUsers, payload.UserAccountDeleted.GetUserId())
	}
	return nil
}

func encodeNotificationDecisionState(
	rooms *RoomDirectoryProjection,
	groups *RoomGroupLayoutProjection,
	rbac *RBACProjection,
	config *ConfigProjection,
	activeUsers map[string]struct{},
	badges *notificationBadgeSources,
) ([]byte, error) {
	roomData, err := rooms.Snapshot()
	if err != nil {
		return nil, fmt.Errorf("snapshot room visibility: %w", err)
	}
	groupData, err := groups.Snapshot()
	if err != nil {
		return nil, fmt.Errorf("snapshot room-group visibility: %w", err)
	}
	rbacData, err := rbac.Snapshot()
	if err != nil {
		return nil, fmt.Errorf("snapshot RBAC visibility: %w", err)
	}
	configData, err := config.Snapshot()
	if err != nil {
		return nil, fmt.Errorf("snapshot notification policy: %w", err)
	}
	snapshot := &projectionv1.NotificationDecisionProjectionSnapshot{
		RoomDirectory:   &projectionv1.RoomDirectoryProjectionSnapshot{},
		RoomGroupLayout: &projectionv1.RoomGroupLayoutProjectionSnapshot{},
		Rbac:            &projectionv1.RBACProjectionSnapshot{},
		Config:          &projectionv1.ConfigProjectionSnapshot{},
	}
	if err := proto.Unmarshal(roomData, snapshot.RoomDirectory); err != nil {
		return nil, fmt.Errorf("decode room visibility snapshot: %w", err)
	}
	if err := proto.Unmarshal(groupData, snapshot.RoomGroupLayout); err != nil {
		return nil, fmt.Errorf("decode room-group visibility snapshot: %w", err)
	}
	if err := proto.Unmarshal(rbacData, snapshot.Rbac); err != nil {
		return nil, fmt.Errorf("decode RBAC visibility snapshot: %w", err)
	}
	if err := proto.Unmarshal(configData, snapshot.Config); err != nil {
		return nil, fmt.Errorf("decode notification policy snapshot: %w", err)
	}
	for userID := range activeUsers {
		snapshot.ActiveUserIds = append(snapshot.ActiveUserIds, userID)
	}
	sort.Strings(snapshot.ActiveUserIds)
	snapshot.ThreadFollows, snapshot.Threads = badges.threadStateSnapshot()
	snapshot.BadgeSources = badges.snapshot()
	return proto.MarshalOptions{Deterministic: true}.Marshal(snapshot)
}

func decodeNotificationDecisionState(snapshot *projectionv1.NotificationDecisionProjectionSnapshot) (*RoomDirectoryProjection, *RoomGroupLayoutProjection, *RBACProjection, *ConfigProjection, map[string]struct{}, error) {
	rooms := NewRoomDirectoryProjection()
	groups := NewRoomGroupLayoutProjection()
	rbac := NewRBACProjection()
	config := NewConfigProjection()
	marshalRestore := func(value proto.Message, restore func([]byte) error) error {
		payload, err := proto.MarshalOptions{Deterministic: true}.Marshal(value)
		if err != nil {
			return err
		}
		return restore(payload)
	}
	if err := marshalRestore(snapshot.GetRoomDirectory(), rooms.Restore); err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("restore room visibility: %w", err)
	}
	if err := marshalRestore(snapshot.GetRoomGroupLayout(), groups.Restore); err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("restore room-group visibility: %w", err)
	}
	if err := marshalRestore(snapshot.GetRbac(), rbac.Restore); err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("restore RBAC visibility: %w", err)
	}
	if err := marshalRestore(snapshot.GetConfig(), config.Restore); err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("restore notification policy: %w", err)
	}
	activeUsers := make(map[string]struct{}, len(snapshot.GetActiveUserIds()))
	for _, userID := range snapshot.GetActiveUserIds() {
		if userID == "" {
			return nil, nil, nil, nil, nil, fmt.Errorf("notification decision snapshot has empty active user ID")
		}
		activeUsers[userID] = struct{}{}
	}
	return rooms, groups, rbac, config, activeUsers, nil
}

func (p *NotificationDecisionProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	roomEntries, roomBytes, roomMetrics := p.rooms.adminProjectionEstimate()
	groupEntries, groupBytes, groupMetrics := p.groups.adminProjectionEstimate()
	rbacEntries, rbacBytes, rbacMetrics := p.rbac.adminProjectionEstimate()
	metrics := append(roomMetrics, groupMetrics...)
	metrics = append(metrics, rbacMetrics...)
	policyEntries := notificationPolicyEntryCount(p.config)
	decisionEntries := int64(len(p.activeUsers)) + policyEntries
	var badgeMessages int64
	for _, record := range p.badges.messages {
		if record != (badgeMessage{}) {
			badgeMessages++
		}
	}
	badgeBytes := p.badges.estimatedBytes()
	metrics = append(metrics,
		ProjectionAdminMetric{Name: "decision_state", Value: decisionEntries, Bytes: decisionEntries * projectionMapEntryOverhead},
		ProjectionAdminMetric{Name: "badge_sources", Value: badgeMessages, Bytes: badgeBytes},
	)
	return roomEntries + groupEntries + rbacEntries + decisionEntries + badgeMessages, roomBytes + groupBytes + rbacBytes + decisionEntries*projectionMapEntryOverhead + badgeBytes, metrics
}

func notificationPolicyEntryCount(config *ConfigProjection) int64 {
	var entries int64
	config.RLock()
	defer config.RUnlock()
	for _, user := range config.users {
		entries += notificationDeliveryModeFieldCount(user.serverModes)
		for _, group := range user.roomGroupModesByGroup {
			entries += notificationDeliveryModeFieldCount(group)
		}
		for _, room := range user.roomModesByRoom {
			entries += notificationDeliveryModeFieldCount(room)
		}
	}
	return entries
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
	rooms       *RoomDirectoryProjection
	groups      *RoomGroupLayoutProjection
	rbac        *RBACProjection
	config      *ConfigProjection
	activeUsers map[string]struct{}
	badges      *notificationBadgeSources
	at          time.Time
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
		for userID := range s.activeUsers {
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
