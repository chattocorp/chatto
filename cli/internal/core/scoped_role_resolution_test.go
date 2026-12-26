// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// Drive the same content view for authorization and notification reads.
// Only this isolated projection accepts local assignment events.
type scopedResolverFixture struct {
	*decisionTestView
	*AuthorizationModel
	t   *testing.T
	seq uint64
}

func newScopedResolverFixture(t *testing.T) *scopedResolverFixture {
	t.Helper()
	v := newDecisionTestView(nil)
	v.rbac.acceptScoped = true
	rooms := newTestRoomModel(t, v.rooms, nil, v.groups, nil, v.timeline, nil, v.threads, nil, nil, nil)
	users := newTestUserModel(t, nil, NewUserProjection(nil, nil), nil, nil, nil, nil, nil)
	rbac := newTestRBACModel(t, v.rbac, nil)
	r := NewPermissionResolver(rooms, users, rbac, nil)
	f := &scopedResolverFixture{decisionTestView: v, AuthorizationModel: newAuthorizationModel(rooms, users, rbac, r, nil, nil, nil), t: t}
	for _, group := range []string{"G1", "G2"} {
		f.apply(&evtv1.Event{Event: &evtv1.Event_RoomGroupCreated{RoomGroupCreated: &evtv1.RoomGroupCreatedEvent{GroupId: group}}})
	}
	for _, room := range []string{"general", "announcements"} {
		f.apply(roomCreatedEvent(room, room, "", evtv1.RoomKind_ROOM_KIND_CHANNEL))
		f.move(room, "G1")
	}
	return f
}

func (f *scopedResolverFixture) apply(event *evtv1.Event) {
	f.t.Helper()
	f.seq++
	require.NoError(f.t, f.Apply(event, f.seq))
}

func (f *scopedResolverFixture) move(room, group string) {
	f.t.Helper()
	f.apply(&evtv1.Event{Event: &evtv1.Event_RoomAddedToGroup{RoomAddedToGroup: &evtv1.RoomAddedToGroupEvent{RoomId: room, GroupId: group}}})
}

func (f *scopedResolverFixture) assign(user, role string, target RoleAssignmentTarget) {
	f.t.Helper()
	f.apply(scopedRoleEvent("", scopedRoleAssignment{user, role, target}, false))
}

func (f *scopedResolverFixture) allow(scope PermissionScope, id, subject string, perm Permission) {
	f.t.Helper()
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacPermissionGrantedEvent(scope, id, rbacPermissionSubjectKindForID(subject), subject, perm)}})
}

func (f *scopedResolverFixture) deny(scope PermissionScope, id, subject string, perm Permission) {
	f.t.Helper()
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionDenied{RbacPermissionDenied: rbacPermissionDeniedEvent(scope, id, rbacPermissionSubjectKindForID(subject), subject, perm)}})
}

func (f *scopedResolverFixture) check(ctx context.Context, user, room string, perm Permission, want DecisionKind) PermissionExplanation {
	f.t.Helper()
	got, err := f.resolver.Resolve(ctx, user, KindChannel, room, perm)
	require.NoError(f.t, err)
	require.Equal(f.t, want, got, "%s in %s for %s", perm, room, user)
	exp, err := f.resolver.ExplainRoomPermission(ctx, user, KindChannel, room, perm)
	require.NoError(f.t, err)
	require.Equal(f.t, got, exp.State)
	return exp
}

func TestScopedRolesEngineering(t *testing.T) {
	f := newScopedResolverFixture(t)
	ctx := t.Context()
	provider := ProviderRoleSource{Issuer: "issuer"}
	for _, user := range []string{"UAlice", "UBob"} {
		f.apply(&evtv1.Event{Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: user, RoleName: "engineering", Reason: provider.reason()}}})
	}
	f.assign("UAlice", "publisher", RoleAssignmentTarget{RoomID: "announcements"})
	f.allow(ScopeServer, "", RoleEveryone, PermMessagePost)
	for _, perm := range []Permission{PermRoomList, PermRoomJoin} {
		f.deny(ScopeGroup, "G1", RoleEveryone, perm)
		f.allow(ScopeGroup, "G1", "engineering", perm)
	}
	f.allow(ScopeGroup, "G1", "engineering", PermMessagePost)
	f.deny(ScopeRoom, "announcements", RoleEveryone, PermMessagePost)
	f.allow(ScopeRoom, "announcements", "publisher", PermMessagePost)

	for _, user := range []string{"UAlice", "UBob"} {
		for _, room := range []string{"general", "announcements"} {
			f.check(ctx, user, room, PermRoomList, DecisionAllow)
			f.check(ctx, user, room, PermRoomJoin, DecisionAllow)
		}
		f.check(ctx, user, "general", PermMessagePost, DecisionAllow)
	}
	f.check(ctx, "UBob", "announcements", PermMessagePost, DecisionDeny)
	exp := f.check(ctx, "UAlice", "announcements", PermMessagePost, DecisionAllow)
	require.Equal(t, "publisher", exp.DecidedByRole)
	require.Equal(t, LevelRoom, exp.DecidedAt)
	require.Equal(t, []string{"engineering"}, f.decisionTestView.rbac.GetUserRoles("UAlice"))

	// Same role at three targets still has just one vote.
	f.assign("UAlice", "engineering", RoleAssignmentTarget{RoomID: "announcements"})
	f.assign("UAlice", "engineering", RoleAssignmentTarget{GroupID: "G1"})
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionCleared{RbacPermissionCleared: rbacPermissionClearedEvent(ScopeRoom, "announcements", rbacRoleSubject, "publisher", PermMessagePost)}})
	f.allow(ScopeServer, "", "publisher", PermMessagePost)
	exp = f.check(ctx, "UAlice", "announcements", PermMessagePost, DecisionDeny)
	require.Len(t, exp.Trace, 3)
	require.Contains(t, exp.Trace, TraceEntry{LevelServer, "publisher", DecisionAllow, ObjectIdAny})
	require.Equal(t, RoleEveryone, exp.DecidedByRole)
}

func TestScopedRolesOwnerIsolationAndMove(t *testing.T) {
	f := newScopedResolverFixture(t)
	ctx := t.Context()
	f.assign("Uroom", RoleOwner, RoleAssignmentTarget{RoomID: "general"})
	f.assign("Ugroup", RoleOwner, RoleAssignmentTarget{GroupID: "G1"})
	f.assign("Uthread", RoleOwner, RoleAssignmentTarget{RoomID: "general", ThreadRootEventID: "root"})
	for _, user := range []string{"Uroom", "Ugroup", "Uthread"} {
		f.deny(ScopeServer, "", user, PermMessagePost)
		f.check(ctx, user, "general", PermServerManage, DecisionNone)
		f.check(withPrivilegedModeEvaluation(ctx, user, true, RoleOwner), user, "general", PermMessagePost, DecisionDeny)
		allowed, err := f.CanAdminSystemView(ctx, user)
		require.NoError(t, err)
		require.False(t, allowed)
		allowed, err = f.CanManageRoomGroup(ctx, user, "G1")
		require.NoError(t, err)
		require.Equal(t, user == "Ugroup", allowed)
		allowed, err = f.CanManageRoomGroup(ctx, user, "G2")
		require.NoError(t, err)
		require.False(t, allowed)
	}
	// Even a thread-related permission checked at the room has no thread target.
	room, err := f.resolver.target(ctx, KindChannel, "general", "")
	require.NoError(t, err)
	require.Empty(t, room.threadRootEventID)
	f.check(ctx, "Uthread", "general", PermMessagePostInThread, DecisionNone)
	f.check(ctx, "Uthread", "general", PermMessagePost, DecisionDeny)
	f.check(ctx, "Uroom", "announcements", PermMessagePost, DecisionDeny)
	exp := f.check(ctx, "Uroom", "general", PermMessagePost, DecisionAllow)
	require.Equal(t, []TraceEntry{{LevelRoom, RoleOwner, DecisionAllow, "general"}}, exp.Trace)
	exp = f.check(ctx, "Ugroup", "general", PermMessagePost, DecisionAllow)
	require.Equal(t, []TraceEntry{{LevelGroup, RoleOwner, DecisionAllow, "G1"}}, exp.Trace)
	f.move("general", "G2")
	f.check(ctx, "Uroom", "general", PermMessagePost, DecisionAllow)
	f.check(ctx, "Ugroup", "general", PermMessagePost, DecisionDeny)
	f.check(ctx, "Ugroup", "announcements", PermMessagePost, DecisionAllow)
	f.allow(ScopeServer, "", RoleEveryone, PermRoomJoin)
	_, err = f.resolver.Resolve(ctx, "Uroom", KindChannel, "missing", PermRoomJoin)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = f.resolver.ExplainRoomPermission(ctx, "Uroom", KindChannel, "missing", PermRoomJoin)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = f.resolver.ResolveGroup(ctx, "Uroom", KindChannel, "missing", PermRoomJoin)
	require.ErrorIs(t, err, ErrRoomGroupNotFound)
}

func TestScopedRolesIgnoreDMsAndConversations(t *testing.T) {
	f := newScopedResolverFixture(t)
	conversation := roomCreatedEvent("conversation", "", "", evtv1.RoomKind_ROOM_KIND_CHANNEL)
	conversation.GetRoomCreated().Private = true
	f.apply(conversation)
	f.apply(roomCreatedEvent("Rdm", "", "", evtv1.RoomKind_ROOM_KIND_DM))
	f.allow(ScopeServer, "", RoleEveryone, PermMessagePost)
	f.deny(ScopeServer, "", "muted", PermMessagePost)
	for _, room := range []string{"conversation", "Rdm"} {
		f.assign("Uowner", RoleOwner, RoleAssignmentTarget{RoomID: room})
		f.assign("Uuser", "muted", RoleAssignmentTarget{RoomID: room})
		kind := KindChannel
		if room == "Rdm" {
			kind = KindDM
		}
		got, err := f.resolver.Resolve(t.Context(), "Uowner", kind, room, PermMessageManage)
		require.NoError(t, err)
		require.Equal(t, DecisionNone, got)
		got, err = f.resolver.Resolve(t.Context(), "Uuser", kind, room, PermMessagePost)
		require.NoError(t, err)
		require.Equal(t, DecisionAllow, got)
	}
}

func TestScopedRolesProtectedAssignmentsAndNotifications(t *testing.T) {
	f := newScopedResolverFixture(t)
	ctx := withPrivilegedModeEvaluation(t.Context(), "U1", true, "staff", RoleOwner)
	room := RoleAssignmentTarget{RoomID: "general"}
	f.apply(joinEvent("general", "U1"))
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacRoleCreated{RbacRoleCreated: &evtv1.RbacRoleCreatedEvent{RoleName: "staff", RequiresShieldMode: true}}})
	f.allow(ScopeServer, "", "staff", PermMessageRead)
	f.assign("U1", "staff", room)
	f.assign("U1", "staff", RoleAssignmentTarget{GroupID: "G1"})
	f.assign("U1", RoleOwner, room)
	visible := func(want bool) {
		t.Helper()
		require.NoError(t, f.withCurrent(time.Now(), func(s *notificationDecisionSnapshot) error {
			require.Equal(t, want, s.notificationReadAccess("U1", "general", "").broad)
			return nil
		}))
	}
	legacy := authctx.WithCredential(t.Context(), authctx.RuntimeCredential{
		Kind: authctx.RuntimeCredentialKindBearerToken, UserID: "U1", Handle: "fixture",
		PrivilegedSelection: readmodel.PrivilegedSelection{Roles: []string{RoleOwner, "staff"}}, PrivilegedModeExpiresAt: time.Now().Add(time.Minute),
	})
	f.check(legacy, "U1", "general", PermMessageRead, DecisionDeny)
	exp := f.check(ctx, "U1", "general", PermMessageRead, DecisionDeny)
	require.Equal(t, "@privileged-mode", exp.DecidedByRole)
	visible(false)
	f.apply(scopedRoleEvent("", scopedRoleAssignment{"U1", RoleOwner, room}, true))
	f.check(t.Context(), "U1", "general", PermMessageReadInteractions, DecisionAllow)
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: "U1", RoleName: "staff"}}})
	exp = f.check(ctx, "U1", "general", PermMessageRead, DecisionAllow)
	require.Len(t, exp.Trace, 1)
	visible(false)

	f.assign("U1", "reader", RoleAssignmentTarget{GroupID: "G1"})
	f.allow(ScopeServer, "", "reader", PermMessageRead)
	visible(true)
	f.deny(ScopeGroup, "G1", "staff", PermMessageRead)
	f.allow(ScopeRoom, "general", "staff", PermMessageRead)
	// The inactive room allow cannot mask the same role's group denial.
	inactive := withPrivilegedModeEvaluation(ctx, "U1", false)
	f.check(inactive, "U1", "general", PermMessageRead, DecisionDeny)
	visible(false)
	f.check(ctx, "U1", "general", PermMessageRead, DecisionAllow)
	f.move("general", "G2")
	visible(false)
	f.allow(ScopeServer, "", RoleEveryone, PermMessageRead)
	visible(true)
	f.assign("U1", "muted", room)
	f.deny(ScopeServer, "", "muted", PermMessageRead)
	visible(false)
	f.check(ctx, "U1", "general", PermMessageRead, DecisionDeny)
}

func TestScopedRolesBotCeiling(t *testing.T) {
	f := newScopedResolverFixture(t)
	users, key := newEncryptedUserProjection(t, "Ubot")
	addHydratableTestUser(t, users, key.key, "Uowner")
	bot := accountCreated(t, key, "created", "Ubot", "helper", "Helper")
	bot.GetUserAccountCreated().IsBot = true
	bot.GetUserAccountCreated().BotOwnerUserId = "Uowner"
	require.NoError(t, users.Apply(userEvent("created", time.Now(), bot), 2))
	f.resolver.users = newTestUserModel(t, nil, users, nil, nil, nil, nil, nil)
	ctx := withPrivilegedModeEvaluation(t.Context(), "Uowner", false)
	f.assign("Uowner", RoleOwner, RoleAssignmentTarget{RoomID: "general"})
	f.assign("Ubot", RoleOwner, RoleAssignmentTarget{RoomID: "announcements"})
	f.deny(ScopeServer, "", "Uowner", PermMessageManage)
	f.check(ctx, "Uowner", "general", PermMessageManage, DecisionDeny)
	f.check(ctx, "Ubot", "general", PermMessageManage, DecisionDeny)
	f.allow(ScopeServer, "", "Ubot", PermMessageManage)
	exp := f.check(ctx, "Ubot", "general", PermMessageManage, DecisionAllow)
	require.Contains(t, exp.Trace, TraceEntry{LevelRoom, RoleOwner, DecisionAllow, "general"})
	exp = f.check(ctx, "Ubot", "announcements", PermMessageManage, DecisionDeny)
	require.Equal(t, "@bot-owner-ceiling", exp.DecidedByRole)
	f.apply(scopedRoleEvent("", scopedRoleAssignment{"Uowner", RoleOwner, RoleAssignmentTarget{RoomID: "general"}}, true))
	f.check(ctx, "Ubot", "general", PermMessageManage, DecisionDeny)
}

func TestScopedRolesOwnerMembershipHistoryAndSuspension(t *testing.T) {
	f := newScopedResolverFixture(t)
	ctx := t.Context()
	private := roomCreatedEvent("private", "private", "", evtv1.RoomKind_ROOM_KIND_CHANNEL)
	private.GetRoomCreated().Private = true
	f.apply(private)
	f.move("private", "G1")
	f.assign("U1", RoleOwner, RoleAssignmentTarget{GroupID: "G1"})
	f.check(ctx, "U1", "private", PermMessageRead, DecisionAllow)
	_, _, err := f.requireRoomMessageReader(ctx, "U1", "private")
	require.ErrorIs(t, err, ErrNotRoomMember)
	post := func(id string) {
		f.apply(&evtv1.Event{Id: id, ActorId: "U2", Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{AuthorId: "U2", RoomId: "private"}}})
	}
	post("before")
	join := joinEvent("private", "U1")
	join.GetUserJoinedRoom().HistoryCutoffSeq = f.seq
	f.apply(join)
	post("after")
	for _, id := range []string{"before", "after"} {
		allowed, err := f.CanReadMessage(ctx, "U1", KindChannel, "private", id)
		require.NoError(t, err)
		require.Equal(t, id == "after", allowed)
	}

	f.apply(joinEvent("general", "U1"))
	f.apply(&evtv1.Event{Event: &evtv1.Event_RoomMemberBanned{RoomMemberBanned: &evtv1.RoomMemberBannedEvent{RoomId: "general", UserId: "U1", Reason: "timeout"}}})
	_, _, err = f.requireRoomMessageReader(ctx, "U1", "general")
	require.ErrorIs(t, err, ErrNotRoomMember)
	allowed, err := f.CanJoinRoomAt(ctx, "U1", KindChannel, "general")
	require.NoError(t, err)
	require.False(t, allowed)
	f.check(ctx, "U1", "general", PermRoomMemberRemove, DecisionAllow)
	commands := RoomCommandModel{rooms: f.resolver.rooms, users: f.resolver.users, permissions: f.resolver}
	require.ErrorIs(t, commands.LiftSuspension(ctx, RoomUnbanInput{ActorID: "U1", UserID: "U1", RoomID: "general", Reason: "restore"}), ErrPermissionDenied)
}

func TestRoleAssignmentIgnoresDeletedPermissionTargets(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	actor := mustCreateUser(t, ctx, c, SystemActorID, "assigner", "Assigner", "password")
	member := mustCreateUser(t, ctx, c, SystemActorID, "member", "Member", "password")
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, actor.Id, PermRoleAssign))
	for _, scope := range []PermissionScope{ScopeRoom, ScopeGroup} {
		t.Run(string(scope), func(t *testing.T) {
			role := "helper-" + string(scope)
			_, err := c.CreateServerRole(ctx, SystemActorID, role, "Helper", "")
			require.NoError(t, err)
			group := mustCreateRoomGroup(t, ctx, c, SystemActorID, "Group "+string(scope), "")
			var deleteTarget func() error
			if scope == ScopeGroup {
				require.NoError(t, c.GrantGroupPermission(ctx, SystemActorID, group.Id, role, PermMessageManage))
				deleteTarget = func() error { return c.roomLayout.DeleteRoomGroup(ctx, SystemActorID, group.Id) }
			} else {
				room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, group.Id, "temporary", "")
				require.NoError(t, c.GrantRoomPermission(ctx, SystemActorID, room.Id, role, PermMessageManage))
				deleteTarget = func() error { return c.RoomCommands().DeleteRoom(ctx, SystemActorID, KindChannel, room.Id) }
			}
			require.ErrorIs(t, c.AssignServerRole(ctx, actor.Id, member.Id, role), ErrPermissionDenied)
			require.NoError(t, deleteTarget())
			assignments, err := c.GetUserRoleAssignments(ctx, actor.Id, member.Id)
			require.NoError(t, err)
			require.Contains(t, assignments.AssignableRoleNames, role)
			require.Contains(t, assignments.RevocableRoleNames, role)
			require.NoError(t, c.AssignServerRole(ctx, actor.Id, member.Id, role))
			require.NoError(t, c.RevokeServerRole(ctx, actor.Id, member.Id, role))
		})
	}
}

func TestBotCannotLiftOwnersRoomSuspension(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	owner := mustCreateUser(t, ctx, c, SystemActorID, "bot-owner", "Owner", "password")
	other := mustCreateUser(t, ctx, c, SystemActorID, "other", "Other", "password")
	require.NoError(t, c.AssignOwnerRole(ctx, owner.Id))
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, other.Id, PermRoomMemberRemove))
	bot, err := c.CreateBot(ctx, owner.Id, "helper", "Helper")
	require.NoError(t, err)
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, bot.User.Id, PermRoomMemberRemove))
	room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, "", "moderated", "")
	_, err = c.JoinRoom(ctx, owner.Id, KindChannel, owner.Id, room.Id)
	require.NoError(t, err)
	commands := c.RoomCommands()
	require.NoError(t, commands.RemoveUser(ctx, RoomRemoveUserInput{ActorID: other.Id, RoomID: room.Id, UserID: owner.Id, Reason: "pause", Suspension: true}))
	lift := RoomUnbanInput{ActorID: bot.User.Id, UserID: owner.Id, RoomID: room.Id, Reason: "resume"}
	require.ErrorIs(t, commands.LiftSuspension(ctx, lift), ErrPermissionDenied)
	require.True(t, c.roomModel.isRoomBanActive(room.Id, owner.Id, time.Now()))
	lift.ActorID = other.Id
	require.NoError(t, commands.LiftSuspension(ctx, lift))
	require.False(t, c.roomModel.isRoomBanActive(room.Id, owner.Id, time.Now()))
}
