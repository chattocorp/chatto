// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
)

// Seed the projection without enabling local assignment writes on this server.
func seedPrivilegedAssignment(c *ChattoCore, userID, role string, target RoleAssignmentTarget) func() {
	p := c.rbacModel.rbac.Projection()
	a := scopedRoleAssignment{userID, role, target}
	p.Lock()
	p.scopedAssignments.Insert(a)
	p.Unlock()
	return func() {
		p.Lock()
		defer p.Unlock()
		p.scopedAssignments.Delete(a)
	}
}

func localOwnerSelection(t RoleAssignmentTarget) readmodel.PrivilegedSelection {
	return readmodel.PrivilegedSelection{LocalAssignments: []readmodel.LocalRoleAssignment{{RoleName: RoleOwner, Target: t}}}
}

func TestPrivilegedAssignmentsSessionIsolation(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := c.CreateUser(ctx, SystemActorID, "scope-owner", "Owner", "password123")
	require.NoError(t, err)
	id := user.Id
	require.NoError(t, c.AssignOwnerRole(ctx, id))
	group, err := c.roomLayout.CreateRoomGroup(ctx, SystemActorID, "Local", "")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, group.Id, "selected", "")
	require.NoError(t, err)
	other, err := c.CreateRoom(ctx, SystemActorID, KindChannel, group.Id, "other", "")
	require.NoError(t, err)
	for _, r := range []string{room.Id, other.Id} {
		require.NoError(t, c.DenyRoomPermission(ctx, SystemActorID, r, RoleEveryone, PermMessageRead))
	}
	target := RoleAssignmentTarget{RoomID: room.Id}
	parent := RoleAssignmentTarget{GroupID: group.Id}
	thread := RoleAssignmentTarget{RoomID: room.Id, ThreadRootEventID: "root"}
	revoke := seedPrivilegedAssignment(c, id, RoleOwner, target)
	seedPrivilegedAssignment(c, id, RoleOwner, parent)
	seedPrivilegedAssignment(c, id, RoleOwner, thread)
	require.Equal(t, []string{RoleOwner}, c.ProtectedRoles(id))
	require.Len(t, c.ProtectedAssignments(id).LocalAssignments, 3)

	cookie, _, err := c.CreateCookieSession(ctx, id, "password_login")
	require.NoError(t, err)
	bearer, err := c.CreateBearerSessionWithSource(ctx, id, "password_login")
	require.NoError(t, err)
	local := localOwnerSelection(target)
	invalid := localOwnerSelection(RoleAssignmentTarget{RoomID: other.Id})
	invalid.Roles = []string{RoleOwner}
	_, err = c.SetCookiePrivilegedMode(ctx, cookie, ActivatePrivilegedAssignments, invalid)
	require.ErrorIs(t, err, ErrPermissionDenied)
	record, err := c.ValidateCookieCredential(ctx, cookie)
	require.NoError(t, err)
	require.Nil(t, record.PrivilegedModeExpiresAt)
	active, err := c.SetCookiePrivilegedMode(ctx, cookie, ActivatePrivilegedAssignments, local)
	require.NoError(t, err)
	retried, err := c.SetCookiePrivilegedMode(ctx, cookie, ActivatePrivilegedAssignments, local)
	require.NoError(t, err)
	require.True(t, active.ExpiresAt.Equal(retried.ExpiresAt))
	for _, action := range []PrivilegedModeAction{ActivateAllPrivilegedRoles, ActivateSelectedPrivilegedRoles, ActivatePrivilegedAssignments} {
		_, err = c.SetCookiePrivilegedMode(ctx, cookie, action, readmodel.PrivilegedSelection{Roles: []string{RoleOwner}})
		require.ErrorIs(t, err, ErrInvalidArgument)
	}
	record, err = c.ValidateCookieCredential(ctx, cookie)
	require.NoError(t, err)
	require.Equal(t, local, CookiePrivilegedSelection(record))
	require.True(t, active.ExpiresAt.Equal(record.PrivilegedModeExpiresAt.AsTime()))
	cookieCtx := authctx.WithCredential(ctx, authctx.RuntimeCredential{Kind: authctx.RuntimeCredentialKindCookieSession, UserID: id, Handle: cookie, PrivilegedSelection: CookiePrivilegedSelection(record), PrivilegedModeExpiresAt: active.ExpiresAt})
	check := func(session context.Context, server, first, second bool) {
		t.Helper()
		ok, err := c.HasServerPermission(session, id, PermServerManage)
		require.NoError(t, err)
		require.Equal(t, server, ok)
		for r, want := range map[string]bool{room.Id: first, other.Id: second} {
			ok, err = c.CanReadMessages(session, id, KindChannel, r)
			require.NoError(t, err)
			require.Equal(t, want, ok)
		}
	}
	check(cookieCtx, false, true, false)
	require.False(t, privilegedAssignmentAllows(cookieCtx, id, RoleOwner, parent))
	require.False(t, privilegedAssignmentAllows(cookieCtx, id, RoleOwner, thread))
	require.False(t, privilegedRoleAllows(cookieCtx, id, RoleOwner))
	check(authctx.WithCredential(ctx, authctx.RuntimeCredential{Kind: authctx.RuntimeCredentialKindBearerToken, UserID: id, Handle: "expired", PrivilegedSelection: local, PrivilegedModeExpiresAt: time.Now().Add(-time.Second)}), false, false, false)
	log, err := c.ListEventLog(ctx, id, EventLogQuery{Filter: EventLogFilter{EventType: "PrivilegedModeActivatedEvent", ActorID: id}})
	require.NoError(t, err)
	require.Len(t, log.Entries, 1)
	var event evtv1.Event
	require.NoError(t, protojson.Unmarshal([]byte(log.Entries[0].PayloadJSON), &event))
	audit := event.GetPrivilegedModeActivated()
	require.Empty(t, audit.RoleNames)
	require.Equal(t, local, storedPrivilegedSelection(audit.RoleNames, audit.LocalAssignments))

	requested := localOwnerSelection(parent)
	requested.LocalAssignments = append(requested.LocalAssignments, localOwnerSelection(thread).LocalAssignments[0], requested.LocalAssignments[0])
	_, err = c.SetBearerPrivilegedMode(ctx, bearer.AccessToken, ActivatePrivilegedAssignments, requested)
	require.NoError(t, err)
	refreshed, err := c.RefreshBearerSession(ctx, bearer.RefreshToken, testRefreshRequestIDA, "")
	require.NoError(t, err)
	validated, err := c.ValidatePublicBearerCredential(ctx, refreshed.AccessToken)
	require.NoError(t, err)
	require.Equal(t, requested.Normalized(), validated.PrivilegedSelection)
	bearerCtx := authctx.WithCredential(ctx, authctx.RuntimeCredential{Kind: authctx.RuntimeCredentialKindBearerToken, UserID: id, Handle: refreshed.AccessToken, PrivilegedSelection: validated.PrivilegedSelection, PrivilegedModeExpiresAt: validated.PrivilegedModeExpiresAt})
	check(bearerCtx, false, true, true)
	require.True(t, privilegedAssignmentAllows(bearerCtx, id, RoleOwner, thread))
	require.False(t, privilegedAssignmentAllows(bearerCtx, id, RoleOwner, RoleAssignmentTarget{RoomID: room.Id, ThreadRootEventID: "sibling"}))
	check(cookieCtx, false, true, false)
	revoke()
	check(cookieCtx, false, false, false)
	check(bearerCtx, false, true, true)
	_, err = c.SetCookiePrivilegedMode(ctx, cookie, ActivatePrivilegedAssignments, local)
	require.ErrorIs(t, err, ErrPermissionDenied)
	_, err = c.SetCookiePrivilegedMode(ctx, cookie, DeactivatePrivilegedMode, readmodel.PrivilegedSelection{})
	require.NoError(t, err)
	server, err := c.SetCookiePrivilegedMode(ctx, cookie, ActivateAllPrivilegedRoles, readmodel.PrivilegedSelection{})
	require.NoError(t, err)
	require.Empty(t, server.LocalAssignments)
	serverCtx := withPrivilegedSelection(ctx, id, true, server.PrivilegedSelection)
	check(serverCtx, true, true, true)
	require.False(t, privilegedAssignmentAllows(serverCtx, id, RoleOwner, parent))
}

func TestPrivilegedAssignmentsLegacyAndInvalidRecords(t *testing.T) {
	var session RenewableSession
	require.NoError(t, json.Unmarshal([]byte(`{"privileged_roles":["owner"]}`), &session))
	require.True(t, session.PrivilegedSelection.Allows(RoleOwner, RoleAssignmentTarget{}))
	require.False(t, session.PrivilegedSelection.Allows(RoleOwner, RoleAssignmentTarget{RoomID: "r"}))
	now := time.Now()
	record := AuthTokenData{Kind: AuthTokenKindFirstPartySession, Presentation: AuthTokenPresentationCookie, UserID: "u", CreatedAt: now, ExpiresAt: now.Add(time.Hour), PrivilegedSelection: localOwnerSelection(RoleAssignmentTarget{RoomID: "r"})}
	data, err := json.Marshal(record)
	require.NoError(t, err)
	_, err = decodeCookieSessionValue(data, now)
	require.NoError(t, err)
	for _, target := range []RoleAssignmentTarget{{}, {GroupID: "g", RoomID: "r"}, {GroupID: "g", ThreadRootEventID: "e"}, {ThreadRootEventID: "e"}, {RoomID: "*"}} {
		record.PrivilegedSelection = localOwnerSelection(target)
		data, err := json.Marshal(record)
		require.NoError(t, err)
		_, err = decodeCookieSessionValue(data, time.Now())
		require.ErrorIs(t, err, ErrCookieSessionNotFound)
	}
}

func TestPrivilegedAssignmentGrantsAndDenials(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := c.CreateUser(ctx, SystemActorID, "scope-moderator", "Moderator", "password123")
	require.NoError(t, err)
	group, err := c.roomLayout.CreateRoomGroup(ctx, SystemActorID, "Moderation", "")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, group.Id, "moderation", "")
	require.NoError(t, err)
	require.NoError(t, c.GrantServerPermission(ctx, SystemActorID, RoleModerator, PermRoomMemberRemove))
	require.NoError(t, c.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleModerator, PermMessageRead))
	for _, target := range []RoleAssignmentTarget{{GroupID: group.Id}, {RoomID: room.Id}} {
		seedPrivilegedAssignment(c, user.Id, RoleModerator, target)
	}
	local := c.ProtectedAssignments(user.Id).LocalAssignments
	require.Len(t, local, 2)
	for _, a := range local {
		selected := withPrivilegedSelection(ctx, user.Id, true, readmodel.PrivilegedSelection{LocalAssignments: []readmodel.LocalRoleAssignment{a}})
		decision, err := c.PermResolver().Resolve(selected, user.Id, KindChannel, room.Id, PermRoomMemberRemove)
		require.NoError(t, err)
		require.Equal(t, DecisionAllow, decision)
	}
	inactive := withPrivilegedModeEvaluation(ctx, user.Id, false)
	decision, err := c.PermResolver().Resolve(inactive, user.Id, KindChannel, room.Id, PermMessageRead)
	require.NoError(t, err)
	require.Equal(t, DecisionDeny, decision)
	_, err = c.nextActivation(user.Id, ActivateAllPrivilegedRoles, readmodel.PrivilegedSelection{}, readmodel.PrivilegedSelection{}, time.Time{}, time.Now().Add(time.Hour), time.Now())
	require.ErrorIs(t, err, ErrPrivilegedModeUnavailable)
}

func TestPrivilegedAssignmentsCompetingActivations(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := c.CreateUser(ctx, SystemActorID, "concurrent-owner", "Owner", "password123")
	require.NoError(t, err)
	require.NoError(t, c.AssignOwnerRole(ctx, user.Id))
	cookie, _, err := c.CreateCookieSession(ctx, user.Id, "password_login")
	require.NoError(t, err)

	type attempt struct {
		selection readmodel.PrivilegedSelection
		err       error
	}
	results := make(chan attempt, 2)
	start := make(chan struct{})
	for _, room := range []string{"a", "b"} {
		target := RoleAssignmentTarget{RoomID: room}
		seedPrivilegedAssignment(c, user.Id, RoleOwner, target)
		selection := localOwnerSelection(target)
		if room == "a" {
			selection.Roles = []string{RoleOwner}
		}
		go func() {
			<-start
			_, err := c.SetCookiePrivilegedMode(ctx, cookie, ActivatePrivilegedAssignments, selection)
			results <- attempt{selection, err}
		}()
	}
	close(start)
	winner, loser := <-results, <-results
	if winner.err != nil {
		winner, loser = loser, winner
	}
	require.NoError(t, winner.err)
	require.ErrorIs(t, loser.err, ErrInvalidArgument)
	record, err := c.ValidateCookieCredential(ctx, cookie)
	require.NoError(t, err)
	require.Equal(t, winner.selection, CookiePrivilegedSelection(record))
	log, err := c.ListEventLog(ctx, user.Id, EventLogQuery{Filter: EventLogFilter{EventType: "PrivilegedModeActivatedEvent", ActorID: user.Id}})
	require.NoError(t, err)
	require.Len(t, log.Entries, 1)
}
