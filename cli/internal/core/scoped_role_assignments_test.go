// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

func scopedRoleEvent(id string, a scopedRoleAssignment, revoke bool) *evtv1.Event {
	event := a.event(revoke)
	event.Id = id
	return event
}

func TestScopedRolesReplayAndRevokeExactTarget(t *testing.T) {
	p := NewRBACProjection()
	group := RoleAssignmentTarget{GroupID: "G"}
	room := RoleAssignmentTarget{RoomID: "R"}
	thread := RoleAssignmentTarget{RoomID: "R", ThreadRootEventID: "root"}
	other := RoleAssignmentTarget{RoomID: "R2", ThreadRootEventID: "root"}
	sibling := RoleAssignmentTarget{RoomID: "R", ThreadRootEventID: "other"}
	provider := ProviderRoleSource{Issuer: "issuer"}
	history := []*evtv1.Event{
		{Id: "server", Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: "U", RoleName: "team", Reason: provider.reason()}}},
		{Id: "legacy", Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: "U", RoleName: "early"}}},
		scopedRoleEvent("group", scopedRoleAssignment{"U", "team", group}, false),
		scopedRoleEvent("room", scopedRoleAssignment{"U", "team", room}, false),
		scopedRoleEvent("thread", scopedRoleAssignment{"U", "team", thread}, false),
		scopedRoleEvent("dupe", scopedRoleAssignment{"U", "team", thread}, false),
		scopedRoleEvent("other", scopedRoleAssignment{"U", "team", other}, false),
		scopedRoleEvent("sibling", scopedRoleAssignment{"U", "team", sibling}, false),
		scopedRoleEvent("owner", scopedRoleAssignment{"U", RoleOwner, room}, false),
		scopedRoleEvent("peer", scopedRoleAssignment{"V", "team", thread}, false),
	}
	for i, e := range history {
		require.NoError(t, p.Apply(e, uint64(i+1)))
	}
	require.Equal(t, "evt.rbac.G.role_assigned", rbacSubjectForEvent(history[2]))
	require.Equal(t, "evt.rbac.R.role_assigned", rbacSubjectForEvent(history[4]))
	require.True(t, IsRBACEvent(history[4]))
	p.CompleteStartupReplay()
	data, err := p.Snapshot()
	require.NoError(t, err)
	restored := NewRBACProjection()
	require.NoError(t, restored.Restore(data))
	again, err := restored.Snapshot()
	require.NoError(t, err)
	require.Equal(t, data, again)
	for _, revoked := range []RoleAssignmentTarget{group, room} {
		isolated := NewRBACProjection()
		require.NoError(t, isolated.Restore(data))
		require.NoError(t, isolated.Apply(scopedRoleEvent("remove", scopedRoleAssignment{"U", "team", revoked}, true), 11))
		require.Equal(t, []string{"team"}, isolated.ProviderAssignments("U", "issuer"))
		for _, target := range []RoleAssignmentTarget{group, room, thread} {
			if revoked == target {
				require.NotContains(t, isolated.ScopedRoles("U", target), "team")
			} else {
				require.Contains(t, isolated.ScopedRoles("U", target), "team")
			}
		}
	}
	for _, r := range []*RBACProjection{p, restored} {
		require.False(t, r.HasRole("U", RoleOwner))
		require.Empty(t, r.GetRoleUsers(RoleOwner))
		require.Equal(t, []string{"early", "team"}, r.GetUserRoles("U"))
		require.Equal(t, []string{"U"}, r.GetRoleUsers("team"))
		require.Empty(t, r.ScopedRoles("U", RoleAssignmentTarget{}))
		require.Equal(t, []string{"team"}, r.ScopedRoles("U", thread))
		revoke := scopedRoleEvent("revoke", scopedRoleAssignment{"U", "team", thread}, true)
		require.Equal(t, "evt.rbac.R.role_revoked", rbacSubjectForEvent(revoke))
		require.True(t, IsRBACEvent(revoke))
		require.NoError(t, r.Apply(revoke, 11))
		require.Empty(t, r.ScopedRoles("U", thread))
		require.Equal(t, []string{"team"}, r.ScopedRoles("V", thread))
		for _, target := range []RoleAssignmentTarget{group, other, sibling} {
			require.Equal(t, []string{"team"}, r.ScopedRoles("U", target))
		}
		require.Equal(t, []string{"team"}, r.ProviderAssignments("U", "issuer"))
		require.NoError(t, r.Apply(&evtv1.Event{Event: &evtv1.Event_RbacRoleRevoked{RbacRoleRevoked: &evtv1.RbacRoleRevokedEvent{UserId: "U", RoleName: "team", Reason: provider.reason()}}}, 12))
		require.False(t, r.HasRole("U", "team"))
		require.Equal(t, []string{"owner", "team"}, r.ScopedRoles("U", room))
		require.NoError(t, r.Apply(&evtv1.Event{Event: &evtv1.Event_RbacRoleDeleted{RbacRoleDeleted: &evtv1.RbacRoleDeletedEvent{RoleName: "team"}}}, 13))
		require.NoError(t, r.Apply(&evtv1.Event{Event: &evtv1.Event_RbacRoleCreated{RbacRoleCreated: &evtv1.RbacRoleCreatedEvent{RoleName: "team"}}}, 14))
		require.Empty(t, r.ScopedRoles("V", thread))
		require.Equal(t, []string{"owner"}, r.ScopedRoles("U", room))
		require.NoError(t, r.Apply(&evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: "U"}}}, 15))
		require.Empty(t, r.ScopedRoles("U", room))
		require.Zero(t, r.scopedAssignments.Len())
	}
}

func TestScopedRoleSnapshotRejectsInvalidRows(t *testing.T) {
	key := &projectionv1.RBACLocalAssignmentSnapshot{UserId: "U", RoleName: RoleOwner, Target: roleTargetProto(RoleAssignmentTarget{RoomID: "R"})}
	p := NewRBACProjection()
	require.ErrorIs(t, p.Apply(scopedRoleEvent("assign", scopedRoleAssignment{}, false), 1), evtstream.ErrInvalidEvent)
	require.ErrorIs(t, p.Apply(scopedRoleEvent("revoke", scopedRoleAssignment{}, true), 2), evtstream.ErrInvalidEvent)
	require.Zero(t, p.replayGuard.highestSeq)
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: "U", RoleName: "server"}}}, 3))
	payload := func(rows ...*projectionv1.RBACLocalAssignmentSnapshot) []byte {
		data, err := proto.Marshal(&projectionv1.RBACProjectionSnapshot{ScopedAssignments: rows})
		require.NoError(t, err)
		return data
	}
	require.Error(t, p.Restore(payload(key, key)))
	require.ErrorIs(t, p.Restore(payload(&projectionv1.RBACLocalAssignmentSnapshot{UserId: "U", RoleName: "owner"})), evtstream.ErrInvalidEvent)
	require.True(t, p.HasRole("U", "server"))
	require.Zero(t, p.scopedAssignments.Len())
}

func TestScopedRoleNotificationCohortRestore(t *testing.T) {
	p := newDecisionTestView(nil)
	room := RoleAssignmentTarget{RoomID: "R1"}
	applyNotificationDecisionEvents(t, p, []*evtv1.Event{
		{Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: "R1", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL}}},
		{ActorId: "U1", Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: "R1"}}},
		{Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermMessageRead)}},
		{Event: &evtv1.Event_RbacPermissionDenied{RbacPermissionDenied: rbacRolePermissionDeniedEvent(ScopeServer, "", "muted", PermMessageRead)}},
		{Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: "U1", RoleName: "muted"}}},
		scopedRoleEvent("local", scopedRoleAssignment{"U2", "muted", room}, false),
	})
	parts, err := p.view.SnapshotComponents()
	require.NoError(t, err)
	restored := newDecisionTestView(nil)
	require.NoError(t, restored.view.RestoreComponents(parts))
	for _, view := range []*decisionTestView{p, restored} {
		require.NoError(t, view.withCurrent(time.Now(), func(s *notificationDecisionSnapshot) error {
			require.True(t, s.membershipExists("U1", "R1"))
			require.False(t, s.notificationReadAccess("U1", "R1", "").broad)
			require.Equal(t, []string{"muted"}, s.rbac.ScopedRoles("U2", room))
			require.Equal(t, DecisionDeny, s.rbac.GetDecision(ScopeServer, "", "muted", PermMessageRead))
			return nil
		}))
	}
}

func TestScopedRoleUpgradeAndLiveDelivery(t *testing.T) {
	// Generated with the v0.6.2 snapshot descriptor and EVT schema.
	require.NotEqual(t, "v2-8553996c8645fc49", NewRBACProjection().SnapshotContractID())
	const grant = "\x0a\x08assigned\xaa\x32\x0b\x0a\x02U1\x12\x05owner"
	const revoke = "\x0a\x07revoked\xb2\x32\x0b\x0a\x02U1\x12\x05owner"
	c, _ := newTestCore(t)
	ctx := testContext(t)
	_, err := c.js.Publish(ctx, "evt.rbac.server.role_assigned", []byte(grant))
	require.NoError(t, err)
	startCoreServices(t, c)
	p := c.rbacModel.rbac.Projection()
	require.True(t, p.HasRole("U1", RoleOwner))
	target := RoleAssignmentTarget{RoomID: "R1"}
	local := scopedRoleEvent("local", scopedRoleAssignment{"U1", RoleOwner, target}, false)
	data, err := proto.Marshal(local)
	require.NoError(t, err)
	_, err = c.js.Publish(ctx, rbacSubjectForEvent(local), data)
	require.NoError(t, err)
	_, err = c.js.Publish(ctx, "evt.rbac.server.role_revoked", []byte(revoke))
	require.NoError(t, err)
	require.NoError(t, c.WaitForProjectionsCurrent(ctx))
	require.False(t, p.HasRole("U1", RoleOwner))
	require.Equal(t, []string{RoleOwner}, p.ScopedRoles("U1", target))
}

func TestScopedRoleDeletionAfterRestore(t *testing.T) {
	group := RoleAssignmentTarget{GroupID: "G"}
	room := RoleAssignmentTarget{RoomID: "R"}
	thread := RoleAssignmentTarget{RoomID: "R", ThreadRootEventID: "root"}
	other := RoleAssignmentTarget{RoomID: "other", ThreadRootEventID: "root2"}
	live := NewRBACProjection()
	for i, target := range []RoleAssignmentTarget{group, room, thread, other} {
		a := scopedRoleAssignment{"U", RoleOwner, target}
		require.NoError(t, live.Apply(scopedRoleEvent(NewEventID(), a, false), uint64(i+1)))
	}
	data, err := live.Snapshot()
	require.NoError(t, err)
	restored := NewRBACProjection()
	require.NoError(t, restored.Restore(data))
	for _, p := range []*RBACProjection{live, restored} {
		require.NoError(t, p.Apply(&evtv1.Event{Id: "delete-room", Event: &evtv1.Event_RoomDeleted{RoomDeleted: &evtv1.RoomDeletedEvent{RoomId: "R"}}}, 5))
		require.Empty(t, p.ScopedRoles("U", room))
		require.Empty(t, p.ScopedRoles("U", thread))
		require.Equal(t, []string{RoleOwner}, p.ScopedRoles("U", group))
		require.NoError(t, p.Apply(&evtv1.Event{Id: "delete-group", Event: &evtv1.Event_RoomGroupDeleted{RoomGroupDeleted: &evtv1.RoomGroupDeletedEvent{GroupId: "G"}}}, 6))
		require.Empty(t, p.ScopedRoles("U", group))
		require.Equal(t, []string{RoleOwner}, p.ScopedRoles("U", other))
	}
}

func TestScopedRoleEventWireFormat(t *testing.T) {
	// Pin the complete EVT records, including the original assignment tags.
	for _, tc := range []struct {
		target RoleAssignmentTarget
		body   string
	}{
		{RoleAssignmentTarget{GroupID: "G1"}, "\x11\x0a\x02U1\x12\x05owner\x22\x04\x0a\x02G1"},
		{RoleAssignmentTarget{RoomID: "R1"}, "\x11\x0a\x02U1\x12\x05owner\x22\x04\x12\x02R1"},
		{RoleAssignmentTarget{RoomID: "R1", ThreadRootEventID: "E1"}, "\x17\x0a\x02U1\x12\x05owner\x22\x0a\x1a\x08\x0a\x02R1\x12\x02E1"},
	} {
		a := scopedRoleAssignment{"U1", RoleOwner, tc.target}
		grant, err := proto.Marshal(scopedRoleEvent("a", a, false))
		require.NoError(t, err)
		require.Equal(t, []byte("\x0a\x01a\xaa\x32"+tc.body), grant)
		revoke, err := proto.Marshal(scopedRoleEvent("a", a, true))
		require.NoError(t, err)
		require.Equal(t, []byte("\x0a\x01a\xb2\x32"+tc.body), revoke)
	}
}

func TestScopedRoleInvalidEventsFailBeforeAppendAndReplay(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	p := NewRBACProjection()
	room := roleTargetProto(RoleAssignmentTarget{RoomID: "R"})
	unknown := &evtv1.RbacRoleAssignmentTarget{}
	unknown.ProtoReflect().SetUnknown([]byte{0x22, 0})
	provider := ProviderRoleSource{Issuer: "issuer"}
	configured := &evtv1.RbacRoleChangeReason{Reason: &evtv1.RbacRoleChangeReason_ConfiguredOwner{ConfiguredOwner: &evtv1.RbacConfiguredOwnerReason{}}}
	for _, tc := range []struct {
		name, user, role string
		target           *evtv1.RbacRoleAssignmentTarget
		reason           *evtv1.RbacRoleChangeReason
	}{
		{"empty", "U", RoleOwner, &evtv1.RbacRoleAssignmentTarget{}, nil},
		{"unknown", "U", RoleOwner, unknown, nil},
		{"empty room", "U", RoleOwner, roleTargetProto(RoleAssignmentTarget{}), nil},
		{"server", "U", RoleOwner, roleTargetProto(RoleAssignmentTarget{GroupID: "server"}), nil},
		{"dm", "U", RoleOwner, roleTargetProto(RoleAssignmentTarget{RoomID: "dm"}), nil},
		{"wildcard", "U", RoleOwner, roleTargetProto(RoleAssignmentTarget{GroupID: "G.>"}), nil},
		{"no room", "U", RoleOwner, roleTargetProto(RoleAssignmentTarget{ThreadRootEventID: "E"}), nil},
		{"no root", "U", RoleOwner, &evtv1.RbacRoleAssignmentTarget{Target: &evtv1.RbacRoleAssignmentTarget_Thread{Thread: &evtv1.RbacThreadTarget{RoomId: "R"}}}, nil},
		{"no user", "", RoleOwner, room, nil},
		{"no role", "U", "", room, nil},
		{"everyone", "U", RoleEveryone, room, nil},
		{"provider", "U", RoleOwner, room, provider.reason()},
		{"configured", "U", RoleOwner, room, configured},
		{"empty reason", "U", RoleOwner, room, &evtv1.RbacRoleChangeReason{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, e := range []*evtv1.Event{
				{Id: NewEventID(), Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: tc.user, RoleName: tc.role, Target: tc.target, Reason: tc.reason}}},
				{Id: NewEventID(), Event: &evtv1.Event_RbacRoleRevoked{RbacRoleRevoked: &evtv1.RbacRoleRevokedEvent{UserId: tc.user, RoleName: tc.role, Target: tc.target, Reason: tc.reason}}},
			} {
				_, err := c.EventPublisher.AppendEventually(ctx, evtstream.RBACScopedAggregate("R").SubjectFor(e), e)
				require.ErrorIs(t, err, evtstream.ErrInvalidEvent)
				_, err = p.Prepare(e, 1)
				require.ErrorIs(t, err, evtstream.ErrInvalidEvent)
			}
		})
	}
	require.Zero(t, p.replayGuard.highestSeq)
}

func TestScopedRoleAuditTarget(t *testing.T) {
	a := scopedRoleAssignment{"U", RoleOwner, RoleAssignmentTarget{RoomID: "R", ThreadRootEventID: "E"}}
	payload, err := marshalEventLogPayloadJSON(scopedRoleEvent("a", a, false))
	require.NoError(t, err)
	require.JSONEq(t, `{"id":"a","rbacRoleAssigned":{"userId":"U","roleName":"owner","target":{"thread":{"roomId":"R","rootEventId":"E"}}}}`, string(payload))
}
