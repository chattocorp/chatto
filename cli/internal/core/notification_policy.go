package core

import (
	"context"
	"errors"
	"fmt"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// NotificationPolicyScopeKind identifies one supported notification-policy
// inheritance tier.
type NotificationPolicyScopeKind int

const (
	NotificationPolicyScopeServer NotificationPolicyScopeKind = iota
	NotificationPolicyScopeRoomGroup
	NotificationPolicyScopeRoom
)

// NotificationPolicyScope identifies one server, room-group, or room policy.
type NotificationPolicyScope struct {
	Kind NotificationPolicyScopeKind
	ID   string
}

// NotificationPolicy is the complete explicit and effective policy at one
// server, room-group, or room scope.
type NotificationPolicy struct {
	Scope NotificationPolicyScope
	// RoomID remains populated for the legacy server/room API adapter.
	RoomID    string
	Overrides *evtv1.NotificationDeliveryModes
	Effective *evtv1.NotificationDeliveryModes
}

const maxNotificationPolicyBatchSize = 100

// NotificationPolicyModel owns authenticated Notifications 2.0 policy reads
// and writes. Legacy notification-level events are replay-decodable only and
// are deliberately not consulted here.
type NotificationPolicyModel struct {
	core *ChattoCore
}

// NotificationPolicy returns the operation-level Notifications 2.0 policy model.
func (c *ChattoCore) NotificationPolicy() *NotificationPolicyModel {
	return c.notificationPolicy
}

func cloneNotificationDeliveryModes(modes *evtv1.NotificationDeliveryModes) *evtv1.NotificationDeliveryModes {
	if modes == nil {
		return &evtv1.NotificationDeliveryModes{}
	}
	return proto.Clone(modes).(*evtv1.NotificationDeliveryModes)
}

// A legacy reaction dot did not create an occurrence. Preserve that choice
// without opting the user into in-app alerts or push delivery.
func storedNotificationModes(modes *evtv1.NotificationDeliveryModes) *evtv1.NotificationDeliveryModes {
	result := cloneNotificationDeliveryModes(modes)
	if result.GetReactions() == evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE {
		result.Reactions = evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF.Enum()
	}
	return result
}

func notificationDeliveryModesEmpty(modes *evtv1.NotificationDeliveryModes) bool {
	if modes == nil {
		return true
	}
	if len(modes.ProtoReflect().GetUnknown()) > 0 {
		return false
	}
	empty := true
	modes.ProtoReflect().Range(func(protoreflect.FieldDescriptor, protoreflect.Value) bool {
		empty = false
		return false
	})
	return empty
}

func validNotificationMode(field protoreflect.Name, mode evtv1.NotificationDeliveryMode) bool {
	if mode == evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE && (field == "direct_calls" || field == "room_calls" || field == "reactions") {
		return false
	}
	switch mode {
	case evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE:
		return true
	default:
		return false
	}
}

// notificationModeProducesAttention accepts every concrete mode that makes
// activity visible to the recipient. Unknown future values fail closed during
// version skew.
func notificationModeProducesAttention(mode evtv1.NotificationDeliveryMode) bool {
	return mode == evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE ||
		notificationModeProducesOccurrence(mode)
}

// notificationModeProducesOccurrence accepts only modes this binary knows how
// to materialize. Unknown future enum values fail closed during version skew
// instead of entering the durable worker's retry loop.
func notificationModeProducesOccurrence(mode evtv1.NotificationDeliveryMode) bool {
	switch mode {
	case evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION:
		return true
	default:
		return false
	}
}

func validateNotificationDeliveryModes(modes *evtv1.NotificationDeliveryModes) error {
	if modes == nil {
		return nil
	}
	var validationErr error
	modes.ProtoReflect().Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		if field.Kind() != protoreflect.EnumKind || !validNotificationMode(field.Name(), evtv1.NotificationDeliveryMode(value.Enum())) {
			validationErr = invalidArgument(fmt.Sprintf("invalid notification delivery mode for %s", field.Name()))
			return false
		}
		return true
	})
	return validationErr
}

func applyNotificationDeliveryModesPatch(current, patch *evtv1.NotificationDeliveryModes, mask *fieldmaskpb.FieldMask) (*evtv1.NotificationDeliveryModes, error) {
	if mask == nil || len(mask.GetPaths()) == 0 {
		return nil, invalidArgument("notification policy update mask must select at least one field")
	}
	result := cloneNotificationDeliveryModes(current)
	patchMessage := cloneNotificationDeliveryModes(patch).ProtoReflect()
	resultMessage := result.ProtoReflect()
	fields := resultMessage.Descriptor().Fields()
	seen := make(map[string]struct{}, len(mask.GetPaths()))
	for _, path := range mask.GetPaths() {
		if path == "" || strings.Contains(path, ".") {
			return nil, invalidArgument(fmt.Sprintf("unsupported notification policy field %q", path))
		}
		if _, duplicate := seen[path]; duplicate {
			continue
		}
		seen[path] = struct{}{}
		field := fields.ByName(protoreflect.Name(path))
		if field == nil || field.Kind() != protoreflect.EnumKind || !field.HasPresence() {
			return nil, invalidArgument(fmt.Sprintf("unsupported notification policy field %q", path))
		}
		if patchMessage.Has(field) {
			mode := evtv1.NotificationDeliveryMode(patchMessage.Get(field).Enum())
			if !validNotificationMode(field.Name(), mode) {
				return nil, invalidArgument(fmt.Sprintf("invalid notification delivery mode for %s", path))
			}
			resultMessage.Set(field, patchMessage.Get(field))
		} else {
			resultMessage.Clear(field)
		}
	}
	return result, nil
}

func (cm *ConfigModel) notificationServerModes(userID string) *evtv1.NotificationDeliveryModes {
	if cm == nil || cm.config.Projection() == nil {
		return &evtv1.NotificationDeliveryModes{}
	}
	cm.config.Projection().RLock()
	defer cm.config.Projection().RUnlock()
	u := cm.config.Projection().users[userID]
	if u == nil {
		return &evtv1.NotificationDeliveryModes{}
	}
	return storedNotificationModes(u.serverModes)
}

func (cm *ConfigModel) notificationRoomModes(userID, roomID string) *evtv1.NotificationDeliveryModes {
	if cm == nil || cm.config.Projection() == nil {
		return &evtv1.NotificationDeliveryModes{}
	}
	cm.config.Projection().RLock()
	defer cm.config.Projection().RUnlock()
	u := cm.config.Projection().users[userID]
	if u == nil {
		return &evtv1.NotificationDeliveryModes{}
	}
	return storedNotificationModes(u.roomModesByRoom[roomID])
}

func (cm *ConfigModel) notificationRoomGroupModes(userID, groupID string) *evtv1.NotificationDeliveryModes {
	if cm == nil || cm.config.Projection() == nil {
		return &evtv1.NotificationDeliveryModes{}
	}
	cm.config.Projection().RLock()
	defer cm.config.Projection().RUnlock()
	u := cm.config.Projection().users[userID]
	if u == nil {
		return &evtv1.NotificationDeliveryModes{}
	}
	return storedNotificationModes(u.roomGroupModesByGroup[groupID])
}

func resolvedNotificationMode(room, group, server *evtv1.NotificationDeliveryMode, fallback evtv1.NotificationDeliveryMode) evtv1.NotificationDeliveryMode {
	if room != nil {
		return *room
	}
	if group != nil {
		return *group
	}
	if server != nil {
		return *server
	}
	return fallback
}

func effectiveNotificationDeliveryModesAtScope(server, group, room *evtv1.NotificationDeliveryModes) *evtv1.NotificationDeliveryModes {
	server = cloneNotificationDeliveryModes(server)
	group = cloneNotificationDeliveryModes(group)
	room = cloneNotificationDeliveryModes(room)
	return &evtv1.NotificationDeliveryModes{
		DirectMessages:  resolvedNotificationMode(room.DirectMessages, group.DirectMessages, server.DirectMessages, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION).Enum(),
		DirectMentions:  resolvedNotificationMode(room.DirectMentions, group.DirectMentions, server.DirectMentions, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION).Enum(),
		Replies:         resolvedNotificationMode(room.Replies, group.Replies, server.Replies, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION).Enum(),
		RoleMentions:    resolvedNotificationMode(room.RoleMentions, group.RoleMentions, server.RoleMentions, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION).Enum(),
		HereMentions:    resolvedNotificationMode(room.HereMentions, group.HereMentions, server.HereMentions, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION).Enum(),
		AllMentions:     resolvedNotificationMode(room.AllMentions, group.AllMentions, server.AllMentions, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION).Enum(),
		FollowedThreads: resolvedNotificationMode(room.FollowedThreads, group.FollowedThreads, server.FollowedThreads, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION).Enum(),
		FollowedRooms:   resolvedNotificationMode(room.FollowedRooms, group.FollowedRooms, server.FollowedRooms, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF).Enum(),
		Reactions:       resolvedNotificationMode(room.Reactions, group.Reactions, server.Reactions, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION).Enum(),
		DirectCalls:     resolvedNotificationMode(room.DirectCalls, group.DirectCalls, server.DirectCalls, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION).Enum(),
		RoomCalls:       resolvedNotificationMode(room.RoomCalls, group.RoomCalls, server.RoomCalls, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF).Enum(),
		RoomInvitations: resolvedNotificationMode(room.RoomInvitations, group.RoomInvitations, server.RoomInvitations, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION).Enum(),
		RoomMessages:    resolvedNotificationMode(room.RoomMessages, group.RoomMessages, server.RoomMessages, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE).Enum(),
	}
}

func effectiveNotificationDeliveryModes(server, room *evtv1.NotificationDeliveryModes) *evtv1.NotificationDeliveryModes {
	return effectiveNotificationDeliveryModesAtScope(server, nil, room)
}

func notificationModeForSignal(modes *evtv1.NotificationDeliveryModes, roomKind RoomKind, signal *notificationv1.NotificationSignal) evtv1.NotificationDeliveryMode {
	if modes == nil || signal == nil {
		return evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED
	}
	switch signal.GetKind().(type) {
	case *notificationv1.NotificationSignal_DirectMessageReceived:
		return modes.GetDirectMessages()
	case *notificationv1.NotificationSignal_DirectMentionReceived:
		return modes.GetDirectMentions()
	case *notificationv1.NotificationSignal_ReplyReceived:
		return modes.GetReplies()
	case *notificationv1.NotificationSignal_RoleMentionReceived:
		return modes.GetRoleMentions()
	case *notificationv1.NotificationSignal_HereMentionReceived:
		return modes.GetHereMentions()
	case *notificationv1.NotificationSignal_AllMentionReceived:
		return modes.GetAllMentions()
	case *notificationv1.NotificationSignal_FollowedThreadActivity:
		return modes.GetFollowedThreads()
	case *notificationv1.NotificationSignal_FollowedRoomActivity:
		return modes.GetFollowedRooms()
	case *notificationv1.NotificationSignal_ReactionReceived:
		if modes.GetReactions() == evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE {
			return evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF
		}
		return modes.GetReactions()
	case *notificationv1.NotificationSignal_RoomMessageReceived:
		return modes.GetRoomMessages()
	case *notificationv1.NotificationSignal_IncomingCall:
		if roomKind == KindDM {
			return modes.GetDirectCalls()
		}
		return modes.GetRoomCalls()
	case *notificationv1.NotificationSignal_RoomInvitationReceived:
		return modes.GetRoomInvitations()
	default:
		return evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED
	}
}

// GetEffectiveNotificationModeForSignal resolves room, current room-group,
// server, and product-default policy for the rich signal variant.
func (c *ChattoCore) GetEffectiveNotificationModeForSignal(userID, roomID string, signal *notificationv1.NotificationSignal) evtv1.NotificationDeliveryMode {
	var kind RoomKind
	if signal.GetIncomingCall() != nil {
		room, ok := c.roomModel.room(roomID)
		if !ok {
			return evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF
		}
		kind = KindOfRoom(room)
	}
	groupID := c.roomModel.roomGroupForRoom(roomID)
	return notificationModeForSignal(effectiveNotificationDeliveryModesAtScope(
		c.configModel.notificationServerModes(userID),
		c.configModel.notificationRoomGroupModes(userID, groupID),
		c.configModel.notificationRoomModes(userID, roomID),
	), kind, signal)
}

// waitForCurrentNotificationPolicy makes policy reads observe every fact
// committed before this attempt captured the config boundary.
func (c *ChattoCore) waitForCurrentNotificationPolicy(ctx context.Context) error {
	position, err := c.EventPublisher.LastSubjectPosition(ctx, evtstream.ConfigSubjectFilter())
	if err != nil {
		return fmt.Errorf("capture notification policy boundary: %w", err)
	}
	if !position.IsZero() {
		if err := c.configModel.waitFor(ctx, position); err != nil {
			return fmt.Errorf("wait for notification policy boundary: %w", err)
		}
	}
	groupPosition, err := c.EventPublisher.LastSubjectPosition(ctx, evtstream.GroupSubjectFilter())
	if err != nil {
		return fmt.Errorf("capture notification policy room-group boundary: %w", err)
	}
	if err := c.roomModel.waitForGroupLayout(ctx, groupPosition); err != nil {
		return fmt.Errorf("wait for notification policy room-group boundary: %w", err)
	}
	return nil
}

// GetNotificationPolicy preserves the legacy server/room operation model.
func (s *NotificationPolicyModel) GetNotificationPolicy(ctx context.Context, actorID, roomID string) (*NotificationPolicy, error) {
	scope := NotificationPolicyScope{Kind: NotificationPolicyScopeServer}
	if roomID != "" {
		scope = NotificationPolicyScope{Kind: NotificationPolicyScopeRoom, ID: roomID}
	}
	return s.GetScopedNotificationPolicy(ctx, actorID, scope)
}

// GetScopedNotificationPolicy returns explicit and effective modes for one
// server, room-group, or room scope.
func (s *NotificationPolicyModel) GetScopedNotificationPolicy(ctx context.Context, actorID string, scope NotificationPolicyScope) (*NotificationPolicy, error) {
	if err := requireAuthenticatedActor(actorID); err != nil {
		return nil, err
	}
	if err := validateNotificationPolicyScope(scope); err != nil {
		return nil, err
	}
	if err := s.core.waitForCurrentNotificationPolicy(ctx); err != nil {
		return nil, err
	}
	return s.getScopedNotificationPolicyCurrent(ctx, actorID, scope)
}

// getScopedNotificationPolicyCurrent resolves one validated scope after the
// caller has crossed the shared configuration and room-group read boundary.
func (s *NotificationPolicyModel) getScopedNotificationPolicyCurrent(ctx context.Context, actorID string, scope NotificationPolicyScope) (*NotificationPolicy, error) {
	server := s.core.configModel.notificationServerModes(actorID)
	group := &evtv1.NotificationDeliveryModes{}
	room := &evtv1.NotificationDeliveryModes{}
	overrides := server

	switch scope.Kind {
	case NotificationPolicyScopeServer:
	case NotificationPolicyScopeRoomGroup:
		if err := s.checkRoomGroupAccess(ctx, scope.ID); err != nil {
			return nil, err
		}
		group = s.core.configModel.notificationRoomGroupModes(actorID, scope.ID)
		overrides = group
	case NotificationPolicyScopeRoom:
		if err := s.checkRoomAccess(ctx, actorID, scope.ID); err != nil {
			return nil, err
		}
		groupID := s.core.roomModel.roomGroupForRoom(scope.ID)
		group = s.core.configModel.notificationRoomGroupModes(actorID, groupID)
		room = s.core.configModel.notificationRoomModes(actorID, scope.ID)
		overrides = room
	}

	return &NotificationPolicy{
		Scope: scope, RoomID: roomIDForNotificationPolicyScope(scope), Overrides: overrides,
		Effective: effectiveNotificationDeliveryModesAtScope(server, group, room),
	}, nil
}

// BatchGetNotificationPolicies returns visible policies in de-duplicated,
// first-seen scope order. Missing and inaccessible resource scopes are omitted.
func (s *NotificationPolicyModel) BatchGetNotificationPolicies(ctx context.Context, actorID string, scopes []NotificationPolicyScope) ([]*NotificationPolicy, error) {
	if err := requireAuthenticatedActor(actorID); err != nil {
		return nil, err
	}
	if len(scopes) == 0 || len(scopes) > maxNotificationPolicyBatchSize {
		return nil, invalidArgument("notification policy batch must contain between 1 and 100 scopes")
	}
	for _, scope := range scopes {
		if err := validateNotificationPolicyScope(scope); err != nil {
			return nil, err
		}
	}
	if err := s.core.waitForCurrentNotificationPolicy(ctx); err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(scopes))
	policies := make([]*NotificationPolicy, 0, len(scopes))
	for _, scope := range scopes {
		key := notificationPolicyScopeKey(scope)
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		policy, err := s.getScopedNotificationPolicyCurrent(ctx, actorID, scope)
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrRoomGroupNotFound) || errors.Is(err, ErrPermissionDenied) {
			continue
		}
		if err != nil {
			return nil, err
		}
		policies = append(policies, policy)
	}
	return policies, nil
}

// UpdateNotificationPolicy preserves the legacy server/room operation model.
func (s *NotificationPolicyModel) UpdateNotificationPolicy(ctx context.Context, actorID, roomID string, patch *evtv1.NotificationDeliveryModes, mask *fieldmaskpb.FieldMask) (*NotificationPolicy, error) {
	scope := NotificationPolicyScope{Kind: NotificationPolicyScopeServer}
	if roomID != "" {
		scope = NotificationPolicyScope{Kind: NotificationPolicyScopeRoom, ID: roomID}
	}
	return s.UpdateScopedNotificationPolicy(ctx, actorID, scope, patch, mask)
}

// UpdateScopedNotificationPolicy sparsely sets or clears overrides. The
// complete resulting scope is committed as one OCC-protected domain fact.
// Badge attention follows the current policy, so the actor's rooms whose Badge
// state changed receive an invalidation.
func (s *NotificationPolicyModel) UpdateScopedNotificationPolicy(ctx context.Context, actorID string, scope NotificationPolicyScope, patch *evtv1.NotificationDeliveryModes, mask *fieldmaskpb.FieldMask) (*NotificationPolicy, error) {
	var policy *NotificationPolicy
	err := s.core.withBadgeRoomHints(ctx, actorID, scope, func() error {
		var err error
		policy, err = s.updateScopedNotificationPolicy(ctx, actorID, scope, patch, mask)
		return err
	})
	return policy, err
}

func (s *NotificationPolicyModel) updateScopedNotificationPolicy(ctx context.Context, actorID string, scope NotificationPolicyScope, patch *evtv1.NotificationDeliveryModes, mask *fieldmaskpb.FieldMask) (*NotificationPolicy, error) {
	if err := requireAuthenticatedActor(actorID); err != nil {
		return nil, err
	}
	if err := validateNotificationPolicyScope(scope); err != nil {
		return nil, err
	}
	if err := validateNotificationDeliveryModes(patch); err != nil {
		return nil, err
	}
	if _, err := applyNotificationDeliveryModesPatch(nil, patch, mask); err != nil {
		return nil, err
	}
	if scope.Kind == NotificationPolicyScopeServer {
		err := s.core.configModel.updateSubject(ctx, actorID, func(_ evtstream.Aggregate, _ string, _ uint64) ([]*evtv1.Event, error) {
			current := s.core.configModel.notificationServerModes(actorID)
			next, err := applyNotificationDeliveryModesPatch(current, patch, mask)
			if err != nil {
				return nil, err
			}
			if proto.Equal(current, next) {
				return nil, nil
			}
			return []*evtv1.Event{newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_UserNotificationPolicyChanged{
				UserNotificationPolicyChanged: &evtv1.UserNotificationPolicyChangedEvent{UserId: actorID, Overrides: next},
			}})}, nil
		})
		if err != nil {
			return nil, fmt.Errorf("update server notification policy: %w", err)
		}
		return s.GetScopedNotificationPolicy(ctx, actorID, scope)
	}

	err := s.core.configModel.updateSubject(ctx, actorID, func(_ evtstream.Aggregate, _ string, _ uint64) ([]*evtv1.Event, error) {
		if err := s.checkScopedResourceAccess(ctx, actorID, scope); err != nil {
			return nil, err
		}
		current := s.notificationModesForScope(actorID, scope)
		next, err := applyNotificationDeliveryModesPatch(current, patch, mask)
		if err != nil {
			return nil, err
		}
		if proto.Equal(current, next) {
			return nil, nil
		}
		return []*evtv1.Event{scopedNotificationPolicyChangedEvent(actorID, scope, next)}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("update scoped notification policy: %w", err)
	}
	return s.GetScopedNotificationPolicy(ctx, actorID, scope)
}

func validateNotificationPolicyScope(scope NotificationPolicyScope) error {
	switch scope.Kind {
	case NotificationPolicyScopeServer:
		if scope.ID != "" {
			return invalidArgument("server notification policy scope must not include an ID")
		}
	case NotificationPolicyScopeRoomGroup, NotificationPolicyScopeRoom:
		if scope.ID == "" {
			return invalidArgument("notification policy resource scope requires an ID")
		}
	default:
		return invalidArgument("unsupported notification policy scope")
	}
	return nil
}

func notificationPolicyScopeKey(scope NotificationPolicyScope) string {
	return fmt.Sprintf("%d:%s", scope.Kind, scope.ID)
}

func roomIDForNotificationPolicyScope(scope NotificationPolicyScope) string {
	if scope.Kind == NotificationPolicyScopeRoom {
		return scope.ID
	}
	return ""
}

func (s *NotificationPolicyModel) notificationModesForScope(actorID string, scope NotificationPolicyScope) *evtv1.NotificationDeliveryModes {
	if scope.Kind == NotificationPolicyScopeRoomGroup {
		return s.core.configModel.notificationRoomGroupModes(actorID, scope.ID)
	}
	return s.core.configModel.notificationRoomModes(actorID, scope.ID)
}

func scopedNotificationPolicyChangedEvent(actorID string, scope NotificationPolicyScope, overrides *evtv1.NotificationDeliveryModes) *evtv1.Event {
	if scope.Kind == NotificationPolicyScopeRoomGroup {
		return newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_UserRoomGroupNotificationPolicyChanged{
			UserRoomGroupNotificationPolicyChanged: &evtv1.UserRoomGroupNotificationPolicyChangedEvent{
				UserId: actorID, RoomGroupId: scope.ID, Overrides: overrides,
			},
		}})
	}
	roomID := scope.ID
	return newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_UserNotificationPolicyChanged{
		UserNotificationPolicyChanged: &evtv1.UserNotificationPolicyChangedEvent{
			UserId: actorID, RoomId: &roomID, Overrides: overrides,
		},
	}})
}

func (s *NotificationPolicyModel) checkScopedResourceAccess(ctx context.Context, actorID string, scope NotificationPolicyScope) error {
	if scope.Kind == NotificationPolicyScopeRoomGroup {
		return s.checkRoomGroupAccess(ctx, scope.ID)
	}
	return s.checkRoomAccess(ctx, actorID, scope.ID)
}

// checkRoomGroupAccess waits for the group aggregate and confirms current
// existence. Policy changes use request-time scope validation because they can
// change only the authenticated user's preferences; a preference that races a
// group deletion is harmless and becomes inert.
func (s *NotificationPolicyModel) checkRoomGroupAccess(ctx context.Context, groupID string) error {
	position, err := s.core.EventPublisher.LastSubjectPosition(ctx, evtstream.GroupAggregate(groupID).AllEventsFilter())
	if err != nil {
		return fmt.Errorf("capture notification policy room-group boundary: %w", err)
	}
	if err := s.core.roomModel.waitForGroupLayout(ctx, position); err != nil {
		return fmt.Errorf("wait for notification policy room-group boundary: %w", err)
	}
	if _, err := s.core.GetRoomGroup(ctx, groupID); err != nil {
		return err
	}
	return nil
}

// checkRoomAccess waits for current room and invitation projections, then
// requires membership or a pending invitation for the authenticated user.
// Request-time access is sufficient because changes affect only their preferences.
func (s *NotificationPolicyModel) checkRoomAccess(ctx context.Context, actorID, roomID string) error {
	roomPosition, err := s.core.EventPublisher.LastSubjectPosition(ctx, evtstream.RoomAggregate(roomID).AllEventsFilter())
	if err != nil {
		return fmt.Errorf("capture notification policy room boundary: %w", err)
	}
	groupPosition, err := s.core.EventPublisher.LastSubjectPosition(ctx, evtstream.GroupSubjectFilter())
	if err != nil {
		return fmt.Errorf("capture notification policy group boundary: %w", err)
	}
	rbacPosition, err := s.core.EventPublisher.LastSubjectPosition(ctx, evtstream.RBACSubjectFilter())
	if err != nil {
		return fmt.Errorf("capture notification policy RBAC boundary: %w", err)
	}
	userPosition, err := s.core.EventPublisher.LastSubjectPosition(ctx, evtstream.UserAggregate(actorID).AllEventsFilter())
	if err != nil {
		return fmt.Errorf("capture notification policy user boundary: %w", err)
	}
	if err := s.core.roomModel.waitForDirectory(ctx, roomPosition); err != nil {
		return fmt.Errorf("wait for notification policy room boundary: %w", err)
	}
	if err := s.core.roomModel.waitForGroupLayout(ctx, groupPosition); err != nil {
		return fmt.Errorf("wait for notification policy group boundary: %w", err)
	}
	if err := s.core.rbacModel.waitFor(ctx, rbacPosition); err != nil {
		return fmt.Errorf("wait for notification policy RBAC boundary: %w", err)
	}
	if err := s.core.userModel.waitForUsers(ctx, userPosition); err != nil {
		return fmt.Errorf("wait for notification policy user boundary: %w", err)
	}
	if err := s.core.roomInvitations.projection.Projector().WaitFor(ctx, roomPosition); err != nil {
		return err
	}
	if _, pending := s.core.roomInvitations.projection.Projection().pending(roomID, actorID, time.Now()); pending && s.core.roomInvitations.invitationsEnabled(ctx, roomID) {
		if _, err := s.core.GetUser(ctx, actorID); err != nil {
			return err
		}
		return nil
	}
	if err := s.requireRoomMember(ctx, actorID, roomID); err != nil {
		return err
	}
	return nil
}

func (s *NotificationPolicyModel) requireRoomMember(ctx context.Context, actorID, roomID string) error {
	room, err := s.core.FindRoomByID(ctx, roomID)
	if err != nil {
		return err
	}
	isMember, err := s.core.RoomMembershipExists(ctx, KindOfRoom(room), actorID, roomID)
	if err != nil {
		return err
	}
	if !isMember {
		return ErrPermissionDenied
	}
	return nil
}
