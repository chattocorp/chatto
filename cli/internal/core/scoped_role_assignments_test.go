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
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/events"
)

func scopedRoleEvent(id string, a scopedRoleAssignment, revoke bool) *evtv1.Event {
	if revoke {
		return &evtv1.Event{Id: id, Event: &evtv1.Event_RbacScopedRoleRevoked{RbacScopedRoleRevoked: &evtv1.RbacScopedRoleRevokedEvent{Assignment: a.toProto()}}}
	}
	return &evtv1.Event{Id: id, Event: &evtv1.Event_RbacScopedRoleAssigned{RbacScopedRoleAssigned: &evtv1.RbacScopedRoleAssignedEvent{Assignment: a.toProto()}}}
}

func TestScopedRolesReplayAndRevokeExactTarget(t *testing.T) {
	p := NewRBACProjection()
	p.acceptScoped = true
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
	require.Equal(t, "evt.rbac.G.scoped_role_assigned", rbacSubjectForEvent(history[2]))
	require.Equal(t, "evt.rbac.R.scoped_role_assigned", rbacSubjectForEvent(history[4]))
	require.True(t, IsRBACEvent(history[4]))
	p.CompleteStartupReplay()
	data, err := p.Snapshot()
	require.NoError(t, err)
	restored := NewRBACProjection()
	restored.acceptScoped = true
	require.NoError(t, restored.Restore(data))
	again, err := restored.Snapshot()
	require.NoError(t, err)
	require.Equal(t, data, again)
	for _, r := range []*RBACProjection{p, restored} {
		require.False(t, r.HasRole("U", RoleOwner))
		require.Empty(t, r.GetRoleUsers(RoleOwner))
		require.Equal(t, []string{"early", "team"}, r.GetUserRoles("U"))
		require.Equal(t, []string{"U"}, r.GetRoleUsers("team"))
		require.Empty(t, r.ScopedRoles("U", RoleAssignmentTarget{}))
		require.Equal(t, []string{"team"}, r.ScopedRoles("U", thread))
		revoke := scopedRoleEvent("revoke", scopedRoleAssignment{"U", "team", thread}, true)
		require.Equal(t, "evt.rbac.R.scoped_role_revoked", rbacSubjectForEvent(revoke))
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

func TestScopedRoleSnapshotRejectsInvalidOrUnsupportedRows(t *testing.T) {
	key := scopedRoleAssignment{"U", "owner", RoleAssignmentTarget{RoomID: "R"}}
	p := NewRBACProjection()
	require.ErrorIs(t, p.Apply(scopedRoleEvent("assign", key, false), 1), ErrScopedRolesUnsupported)
	require.ErrorIs(t, p.Apply(scopedRoleEvent("revoke", key, true), 2), ErrScopedRolesUnsupported)
	require.Zero(t, p.replayGuard.highestSeq)
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: "U", RoleName: "server"}}}, 3))
	payload := func(rows ...*evtv1.RbacScopedRoleAssignment) []byte {
		data, err := proto.Marshal(&projectionv1.RBACProjectionSnapshot{ScopedAssignments: rows})
		require.NoError(t, err)
		return data
	}
	require.ErrorIs(t, p.Restore(payload(key.toProto())), ErrScopedRolesUnsupported)
	p.acceptScoped = true
	require.Error(t, p.Restore(payload(key.toProto(), key.toProto())))
	require.ErrorIs(t, p.Restore(payload(&evtv1.RbacScopedRoleAssignment{UserId: "U", RoleName: "owner"})), evtstream.ErrInvalidEvent)
	require.True(t, p.HasRole("U", "server"))
	require.Zero(t, p.scopedAssignments.Len())
}

func TestScopedRoleNotificationCohortRestore(t *testing.T) {
	p := newDecisionTestView(nil)
	p.rbac.acceptScoped = true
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
	require.ErrorIs(t, restored.view.RestoreComponents(parts), ErrScopedRolesUnsupported)
	restored.rbac.acceptScoped = true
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

func TestScopedRoleRecordsStopUnsupportedContentView(t *testing.T) {
	for _, record := range []string{testutil.ScopedOwnerRecord, testutil.ScopedDenialRecord} {
		data := []byte(record)
		c, _ := newTestCore(t)
		ctx := testContext(t)
		ack, err := c.js.Publish(ctx, "evt.rbac.R1.scoped_role_assigned", data)
		require.NoError(t, err)
		projector := c.contentView.projector
		require.ErrorIs(t, projector.Run(ctx), events.ErrProjectionFailed)
		require.Equal(t, ack.Sequence, projector.Status().FailedSeq)
		require.ErrorIs(t, c.contentView.Read(func(uint64) error { t.Fatal("served stale RBAC state"); return nil }), events.ErrProjectionFailed)
	}
}

func TestScopedRoleDeletionAfterRestore(t *testing.T) {
	group := RoleAssignmentTarget{GroupID: "G"}
	room := RoleAssignmentTarget{RoomID: "R"}
	thread := RoleAssignmentTarget{RoomID: "R", ThreadRootEventID: "root"}
	other := RoleAssignmentTarget{RoomID: "other", ThreadRootEventID: "root2"}
	live := NewRBACProjection()
	live.acceptScoped = true
	for i, target := range []RoleAssignmentTarget{group, room, thread, other} {
		a := scopedRoleAssignment{"U", RoleOwner, target}
		require.NoError(t, live.Apply(scopedRoleEvent(NewEventID(), a, false), uint64(i+1)))
	}
	data, err := live.Snapshot()
	require.NoError(t, err)
	restored := NewRBACProjection()
	restored.acceptScoped = true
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
