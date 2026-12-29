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

func scopedRoleEvent(id string, a RoleAssignmentMember, revoke bool) *evtv1.Event {
	event := a.event(revoke, nil)
	event.Id = id
	return event
}

func TestScopedRolesReplayAndRevokeExactTarget(t *testing.T) {
	p := NewRBACProjection()
	group := RoleAssignmentScope{GroupID: "G"}
	room := RoleAssignmentScope{RoomID: "R"}
	thread := RoleAssignmentScope{RoomID: "R", ThreadRootEventID: "root"}
	other := RoleAssignmentScope{RoomID: "R2", ThreadRootEventID: "root"}
	sibling := RoleAssignmentScope{RoomID: "R", ThreadRootEventID: "other"}
	provider := ProviderRoleSource{Issuer: "issuer"}
	history := []*evtv1.Event{
		{Id: "server", Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: "U", RoleName: "team", Reason: provider.reason()}}},
		{Id: "legacy", Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: "U", RoleName: "early"}}},
		scopedRoleEvent("group", assignmentMember("U", "team", group), false),
		scopedRoleEvent("room", assignmentMember("U", "team", room), false),
		scopedRoleEvent("thread", assignmentMember("U", "team", thread), false),
		scopedRoleEvent("dupe", assignmentMember("U", "team", thread), false),
		scopedRoleEvent("other", assignmentMember("U", "team", other), false),
		scopedRoleEvent("sibling", assignmentMember("U", "team", sibling), false),
		scopedRoleEvent("owner", assignmentMember("U", RoleOwner, room), false),
		scopedRoleEvent("peer", assignmentMember("V", "team", thread), false),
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
	for _, revoked := range []RoleAssignmentScope{group, room} {
		isolated := NewRBACProjection()
		require.NoError(t, isolated.Restore(data))
		require.NoError(t, isolated.Apply(scopedRoleEvent("remove", assignmentMember("U", "team", revoked), true), 11))
		require.Equal(t, []string{"team"}, isolated.ProviderAssignments("U", "issuer"))
		for _, target := range []RoleAssignmentScope{group, room, thread} {
			if revoked == target {
				require.NotContains(t, isolated.RolesAtScope("U", target), "team")
			} else {
				require.Contains(t, isolated.RolesAtScope("U", target), "team")
			}
		}
	}
	for _, r := range []*RBACProjection{p, restored} {
		require.False(t, r.HasRole("U", RoleOwner))
		require.Empty(t, r.GetRoleUsers(RoleOwner))
		require.Equal(t, []string{"early", "team"}, r.GetUserRoles("U"))
		require.Equal(t, []string{"U"}, r.GetRoleUsers("team"))
		require.Equal(t, r.GetUserRoles("U"), r.RolesAtScope("U", RoleAssignmentScope{}))
		require.Equal(t, []string{"team"}, r.RolesAtScope("U", thread))
		revoke := scopedRoleEvent("revoke", assignmentMember("U", "team", thread), true)
		require.Equal(t, "evt.rbac.R.role_revoked", rbacSubjectForEvent(revoke))
		require.True(t, IsRBACEvent(revoke))
		require.NoError(t, r.Apply(revoke, 11))
		require.Empty(t, r.RolesAtScope("U", thread))
		require.Equal(t, []string{"team"}, r.RolesAtScope("V", thread))
		for _, target := range []RoleAssignmentScope{group, other, sibling} {
			require.Equal(t, []string{"team"}, r.RolesAtScope("U", target))
		}
		require.Equal(t, []string{"team"}, r.ProviderAssignments("U", "issuer"))
		require.NoError(t, r.Apply(&evtv1.Event{Event: &evtv1.Event_RbacRoleRevoked{RbacRoleRevoked: &evtv1.RbacRoleRevokedEvent{UserId: "U", RoleName: "team", Reason: provider.reason()}}}, 12))
		require.False(t, r.HasRole("U", "team"))
		require.Equal(t, []string{"owner", "team"}, r.RolesAtScope("U", room))
		require.NoError(t, r.Apply(&evtv1.Event{Event: &evtv1.Event_RbacRoleDeleted{RbacRoleDeleted: &evtv1.RbacRoleDeletedEvent{RoleName: "team"}}}, 13))
		require.NoError(t, r.Apply(&evtv1.Event{Event: &evtv1.Event_RbacRoleCreated{RbacRoleCreated: &evtv1.RbacRoleCreatedEvent{RoleName: "team"}}}, 14))
		require.Empty(t, r.RolesAtScope("V", thread))
		require.Equal(t, []string{"owner"}, r.RolesAtScope("U", room))
		require.NoError(t, r.Apply(&evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: "U"}}}, 15))
		require.Empty(t, r.RolesAtScope("U", room))
		require.Equal(t, []string{"early"}, r.GetUserRoles("U"))
		require.NoError(t, r.Apply(&evtv1.Event{Event: &evtv1.Event_RbacRoleRevoked{RbacRoleRevoked: &evtv1.RbacRoleRevokedEvent{UserId: "U", RoleName: "early"}}}, 16))
		require.Zero(t, r.assignments.Len())
	}
}

func TestScopedRoleSnapshotRejectsInvalidRows(t *testing.T) {
	key := &projectionv1.RBACAssignmentSnapshot{UserId: "U", Assignment: storedAssignment(RoleAssignment{RoleName: RoleOwner, Scope: RoleAssignmentScope{RoomID: "R"}})}
	p := NewRBACProjection()
	require.ErrorIs(t, p.Apply(scopedRoleEvent("assign", assignmentMember("", "", RoleAssignmentScope{RoomID: "R"}), false), 1), evtstream.ErrInvalidEvent)
	require.ErrorIs(t, p.Apply(scopedRoleEvent("revoke", assignmentMember("", "", RoleAssignmentScope{RoomID: "R"}), true), 2), evtstream.ErrInvalidEvent)
	require.Zero(t, p.replayGuard.highestSeq)
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: "U", RoleName: "server"}}}, 3))
	payload := func(rows ...*projectionv1.RBACAssignmentSnapshot) []byte {
		data, err := proto.Marshal(&projectionv1.RBACProjectionSnapshot{Assignments: rows})
		require.NoError(t, err)
		return data
	}
	require.Error(t, p.Restore(payload(key, key)))
	key.ProviderIssuer = "issuer"
	require.ErrorIs(t, p.Restore(payload(key)), evtstream.ErrInvalidEvent)
	require.ErrorIs(t, p.Restore(payload(&projectionv1.RBACAssignmentSnapshot{UserId: "U", Assignment: &evtv1.RbacRoleAssignment{RoleName: "owner", Scope: &evtv1.RbacRoleAssignmentScope{}}})), evtstream.ErrInvalidEvent)
	require.True(t, p.HasRole("U", "server"))
	require.Equal(t, 1, p.assignments.Len())
}

func TestScopedRoleNotificationCohortRestore(t *testing.T) {
	p := newDecisionTestView(nil)
	room := RoleAssignmentScope{RoomID: "R1"}
	applyNotificationDecisionEvents(t, p, []*evtv1.Event{
		{Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: "R1", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL}}},
		{ActorId: "U1", Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: "R1"}}},
		{Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermMessageRead)}},
		{Event: &evtv1.Event_RbacPermissionDenied{RbacPermissionDenied: rbacRolePermissionDeniedEvent(ScopeServer, "", "muted", PermMessageRead)}},
		{Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: "U1", RoleName: "muted"}}},
		scopedRoleEvent("local", assignmentMember("U2", "muted", room), false),
	})
	parts, err := p.view.SnapshotComponents()
	require.NoError(t, err)
	restored := newDecisionTestView(nil)
	require.NoError(t, restored.view.RestoreComponents(parts))
	for _, view := range []*decisionTestView{p, restored} {
		require.NoError(t, view.withCurrent(time.Now(), func(s *notificationDecisionSnapshot) error {
			require.True(t, s.membershipExists("U1", "R1"))
			require.False(t, s.notificationReadAccess("U1", "R1", "").broad)
			require.Equal(t, []string{"muted"}, s.rbac.RolesAtScope("U2", room))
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
	target := RoleAssignmentScope{RoomID: "R1"}
	local := scopedRoleEvent("local", assignmentMember("U1", RoleOwner, target), false)
	data, err := proto.Marshal(local)
	require.NoError(t, err)
	_, err = c.js.Publish(ctx, rbacSubjectForEvent(local), data)
	require.NoError(t, err)
	_, err = c.js.Publish(ctx, "evt.rbac.server.role_revoked", []byte(revoke))
	require.NoError(t, err)
	require.NoError(t, c.WaitForProjectionsCurrent(ctx))
	require.False(t, p.HasRole("U1", RoleOwner))
	require.Equal(t, []string{RoleOwner}, p.RolesAtScope("U1", target))
}

func TestScopedRoleDeletionAfterRestore(t *testing.T) {
	group := RoleAssignmentScope{GroupID: "G"}
	room := RoleAssignmentScope{RoomID: "R"}
	thread := RoleAssignmentScope{RoomID: "R", ThreadRootEventID: "root"}
	other := RoleAssignmentScope{RoomID: "other", ThreadRootEventID: "root2"}
	live := NewRBACProjection()
	for i, target := range []RoleAssignmentScope{group, room, thread, other} {
		a := assignmentMember("U", RoleOwner, target)
		require.NoError(t, live.Apply(scopedRoleEvent(NewEventID(), a, false), uint64(i+1)))
	}
	data, err := live.Snapshot()
	require.NoError(t, err)
	restored := NewRBACProjection()
	require.NoError(t, restored.Restore(data))
	for _, p := range []*RBACProjection{live, restored} {
		require.NoError(t, p.Apply(&evtv1.Event{Id: "delete-room", Event: &evtv1.Event_RoomDeleted{RoomDeleted: &evtv1.RoomDeletedEvent{RoomId: "R"}}}, 5))
		require.Empty(t, p.RolesAtScope("U", room))
		require.Empty(t, p.RolesAtScope("U", thread))
		require.Equal(t, []string{RoleOwner}, p.RolesAtScope("U", group))
		require.NoError(t, p.Apply(&evtv1.Event{Id: "delete-group", Event: &evtv1.Event_RoomGroupDeleted{RoomGroupDeleted: &evtv1.RoomGroupDeletedEvent{GroupId: "G"}}}, 6))
		require.Empty(t, p.RolesAtScope("U", group))
		require.Equal(t, []string{RoleOwner}, p.RolesAtScope("U", other))
	}
}

func TestScopedRoleEventWireFormat(t *testing.T) {
	// Pin the complete EVT records, including the original assignment tags.
	for _, tc := range []struct {
		target RoleAssignmentScope
		body   string
	}{
		{RoleAssignmentScope{GroupID: "G1"}, "\x11\x0a\x02U1\x12\x05owner\x22\x04\x0a\x02G1"},
		{RoleAssignmentScope{RoomID: "R1"}, "\x11\x0a\x02U1\x12\x05owner\x22\x04\x12\x02R1"},
		{RoleAssignmentScope{RoomID: "R1", ThreadRootEventID: "E1"}, "\x17\x0a\x02U1\x12\x05owner\x22\x0a\x1a\x08\x0a\x02R1\x12\x02E1"},
	} {
		a := assignmentMember("U1", RoleOwner, tc.target)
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
	room := roleScopeProto(RoleAssignmentScope{RoomID: "R"})
	unknown := &evtv1.RbacRoleAssignmentScope{}
	unknown.ProtoReflect().SetUnknown([]byte{0x22, 0})
	provider := ProviderRoleSource{Issuer: "issuer"}
	configured := &evtv1.RbacRoleChangeReason{Reason: &evtv1.RbacRoleChangeReason_ConfiguredOwner{ConfiguredOwner: &evtv1.RbacConfiguredOwnerReason{}}}
	for _, tc := range []struct {
		name, user, role string
		target           *evtv1.RbacRoleAssignmentScope
		reason           *evtv1.RbacRoleChangeReason
	}{
		{"empty", "U", RoleOwner, &evtv1.RbacRoleAssignmentScope{}, nil},
		{"unknown", "U", RoleOwner, unknown, nil},
		{"empty room", "U", RoleOwner, &evtv1.RbacRoleAssignmentScope{Target: &evtv1.RbacRoleAssignmentScope_RoomId{}}, nil},
		{"server", "U", RoleOwner, roleScopeProto(RoleAssignmentScope{GroupID: "server"}), nil},
		{"dm", "U", RoleOwner, roleScopeProto(RoleAssignmentScope{RoomID: "dm"}), nil},
		{"wildcard", "U", RoleOwner, roleScopeProto(RoleAssignmentScope{GroupID: "G.>"}), nil},
		{"no room", "U", RoleOwner, roleScopeProto(RoleAssignmentScope{ThreadRootEventID: "E"}), nil},
		{"no root", "U", RoleOwner, &evtv1.RbacRoleAssignmentScope{Target: &evtv1.RbacRoleAssignmentScope_Thread{Thread: &evtv1.RbacThreadTarget{RoomId: "R"}}}, nil},
		{"no user", "", RoleOwner, room, nil},
		{"no role", "U", "", room, nil},
		{"everyone", "U", RoleEveryone, room, nil},
		{"provider", "U", RoleOwner, room, provider.reason()},
		{"configured", "U", RoleOwner, room, configured},
		{"empty reason", "U", RoleOwner, room, &evtv1.RbacRoleChangeReason{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, e := range []*evtv1.Event{
				{Id: NewEventID(), Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: tc.user, RoleName: tc.role, Scope: tc.target, Reason: tc.reason}}},
				{Id: NewEventID(), Event: &evtv1.Event_RbacRoleRevoked{RbacRoleRevoked: &evtv1.RbacRoleRevokedEvent{UserId: tc.user, RoleName: tc.role, Scope: tc.target, Reason: tc.reason}}},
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
	a := assignmentMember("U", RoleOwner, RoleAssignmentScope{RoomID: "R", ThreadRootEventID: "E"})
	payload, err := marshalEventLogPayloadJSON(scopedRoleEvent("a", a, false))
	require.NoError(t, err)
	require.JSONEq(t, `{"id":"a","rbacRoleAssigned":{"userId":"U","roleName":"owner","scope":{"thread":{"roomId":"R","rootEventId":"E"}}}}`, string(payload))
}
