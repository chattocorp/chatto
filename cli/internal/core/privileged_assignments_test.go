// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"encoding/json"
	"fmt"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"google.golang.org/protobuf/proto"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
)

// Seed a single assignment directly in the projection.
func seedPrivilegedAssignment(c *ChattoCore, userID, role string, target RoleAssignmentScope) func() {
	p := c.rbacModel.rbac.Projection()
	a := assignmentMember(userID, role, target)
	p.Lock()
	p.assignments.Insert(rbacAssignment{RoleAssignmentMember: a})
	p.Unlock()
	return func() {
		p.Lock()
		defer p.Unlock()
		p.assignments.Delete(a)
	}
}

func localOwnerSelection(t RoleAssignmentScope) readmodel.PrivilegedSelection {
	return readmodel.PrivilegedSelection{{RoleName: RoleOwner, Scope: t}}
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
	target := RoleAssignmentScope{RoomID: room.Id}
	parent := RoleAssignmentScope{GroupID: group.Id}
	thread := RoleAssignmentScope{RoomID: room.Id, ThreadRootEventID: "root"}
	revoke := seedPrivilegedAssignment(c, id, RoleOwner, target)
	seedPrivilegedAssignment(c, id, RoleOwner, parent)
	seedPrivilegedAssignment(c, id, RoleOwner, thread)
	require.Equal(t, []string{RoleOwner}, c.ProtectedRoles(id))
	require.Len(t, c.ProtectedAssignments(id), 4)

	cookie, _, err := c.CreateCookieSession(ctx, id, "password_login")
	require.NoError(t, err)
	bearer, err := c.CreateBearerSessionWithSource(ctx, id, "password_login")
	require.NoError(t, err)
	local := localOwnerSelection(target)
	invalid := localOwnerSelection(RoleAssignmentScope{RoomID: other.Id})
	invalid = append(invalid, RoleAssignment{RoleName: RoleOwner})
	_, err = c.SetCookiePrivilegedMode(ctx, cookie, ActivateSelectedPrivilegedRoles, invalid)
	require.ErrorIs(t, err, ErrPermissionDenied)
	record, err := c.ValidateCookieCredential(ctx, cookie)
	require.NoError(t, err)
	require.Nil(t, record.PrivilegedModeExpiresAt)
	active, err := c.SetCookiePrivilegedMode(ctx, cookie, ActivateSelectedPrivilegedRoles, local)
	require.NoError(t, err)
	retried, err := c.SetCookiePrivilegedMode(ctx, cookie, ActivateSelectedPrivilegedRoles, local)
	require.NoError(t, err)
	require.True(t, active.ExpiresAt.Equal(retried.ExpiresAt))
	for _, action := range []PrivilegedModeAction{ActivateAllPrivilegedRoles, ActivateSelectedPrivilegedRoles} {
		_, err = c.SetCookiePrivilegedMode(ctx, cookie, action, readmodel.ServerSelection(RoleOwner))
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
	require.False(t, privilegedAssignmentAllows(cookieCtx, id, RoleAssignment{RoleName: RoleOwner, Scope: parent}))
	require.False(t, privilegedAssignmentAllows(cookieCtx, id, RoleAssignment{RoleName: RoleOwner, Scope: thread}))
	require.False(t, privilegedRoleAllows(cookieCtx, id, RoleOwner))
	check(authctx.WithCredential(ctx, authctx.RuntimeCredential{Kind: authctx.RuntimeCredentialKindBearerToken, UserID: id, Handle: "expired", PrivilegedSelection: local, PrivilegedModeExpiresAt: time.Now().Add(-time.Second)}), false, false, false)
	log, err := c.ListEventLog(ctx, id, EventLogQuery{Filter: EventLogFilter{EventType: "PrivilegedModeActivatedEvent", ActorID: id}})
	require.NoError(t, err)
	require.Len(t, log.Entries, 1)
	var event evtv1.Event
	require.NoError(t, protojson.Unmarshal([]byte(log.Entries[0].PayloadJSON), &event))
	audit := event.GetPrivilegedModeActivated()
	require.Empty(t, audit.RoleNames)
	require.Equal(t, local, storedPrivilegedSelection(audit.RoleNames, audit.Assignments))

	requested := localOwnerSelection(parent)
	requested = append(requested, localOwnerSelection(thread)[0], requested[0])
	_, err = c.SetBearerPrivilegedMode(ctx, bearer.AccessToken, ActivateSelectedPrivilegedRoles, requested)
	require.NoError(t, err)
	refreshed, err := c.RefreshBearerSession(ctx, bearer.RefreshToken, testRefreshRequestIDA, "")
	require.NoError(t, err)
	validated, err := c.ValidatePublicBearerCredential(ctx, refreshed.AccessToken)
	require.NoError(t, err)
	require.Equal(t, requested.Normalized(), validated.PrivilegedSelection)
	bearerCtx := authctx.WithCredential(ctx, authctx.RuntimeCredential{Kind: authctx.RuntimeCredentialKindBearerToken, UserID: id, Handle: refreshed.AccessToken, PrivilegedSelection: validated.PrivilegedSelection, PrivilegedModeExpiresAt: validated.PrivilegedModeExpiresAt})
	check(bearerCtx, false, true, true)
	require.True(t, privilegedAssignmentAllows(bearerCtx, id, RoleAssignment{RoleName: RoleOwner, Scope: thread}))
	require.False(t, privilegedAssignmentAllows(bearerCtx, id, RoleAssignment{RoleName: RoleOwner, Scope: RoleAssignmentScope{RoomID: room.Id, ThreadRootEventID: "sibling"}}))
	check(cookieCtx, false, true, false)
	revoke()
	check(cookieCtx, false, false, false)
	check(bearerCtx, false, true, true)
	_, err = c.SetCookiePrivilegedMode(ctx, cookie, ActivateSelectedPrivilegedRoles, local)
	require.ErrorIs(t, err, ErrPermissionDenied)
	_, err = c.SetCookiePrivilegedMode(ctx, cookie, DeactivatePrivilegedMode, readmodel.PrivilegedSelection{})
	require.NoError(t, err)
	server, err := c.SetCookiePrivilegedMode(ctx, cookie, ActivateAllPrivilegedRoles, readmodel.PrivilegedSelection{})
	require.NoError(t, err)
	require.Equal(t, readmodel.ServerSelection(RoleOwner), server.PrivilegedSelection)
	serverCtx := withPrivilegedSelection(ctx, id, true, server.PrivilegedSelection)
	check(serverCtx, true, true, true)
	require.False(t, privilegedAssignmentAllows(serverCtx, id, RoleAssignment{RoleName: RoleOwner, Scope: parent}))
}

func TestPrivilegedAssignmentsLegacyAndInvalidRecords(t *testing.T) {
	var session RenewableSession
	require.NoError(t, json.Unmarshal([]byte(`{"privileged_roles":["owner"]}`), &session))
	require.True(t, session.PrivilegedSelection.Allows(RoleAssignment{RoleName: RoleOwner}))
	require.False(t, session.PrivilegedSelection.Allows(RoleAssignment{RoleName: RoleOwner, Scope: RoleAssignmentScope{RoomID: "r"}}))
	now := time.Now()
	record := AuthTokenData{Kind: AuthTokenKindFirstPartySession, Presentation: AuthTokenPresentationCookie, UserID: "u", CreatedAt: now, ExpiresAt: now.Add(time.Hour), PrivilegedSelection: localOwnerSelection(RoleAssignmentScope{RoomID: "r"})}
	data, err := json.Marshal(record)
	require.NoError(t, err)
	_, err = decodeCookieSessionValue(data, now)
	require.NoError(t, err)
	for _, target := range []RoleAssignmentScope{{GroupID: "g", RoomID: "r"}, {GroupID: "g", ThreadRootEventID: "e"}, {ThreadRootEventID: "e"}, {RoomID: "*"}} {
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
	for _, target := range []RoleAssignmentScope{{GroupID: group.Id}, {RoomID: room.Id}} {
		seedPrivilegedAssignment(c, user.Id, RoleModerator, target)
	}
	local := c.ProtectedAssignments(user.Id)
	require.Len(t, local, 2)
	for _, a := range local {
		selected := withPrivilegedSelection(ctx, user.Id, true, readmodel.PrivilegedSelection{a})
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
		target := RoleAssignmentScope{RoomID: room}
		seedPrivilegedAssignment(c, user.Id, RoleOwner, target)
		selection := localOwnerSelection(target)
		if room == "a" {
			selection = append(readmodel.ServerSelection(RoleOwner), selection...)
		}
		go func() {
			<-start
			_, err := c.SetCookiePrivilegedMode(ctx, cookie, ActivateSelectedPrivilegedRoles, selection)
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

func TestPrivilegedSelectionStorageCompatibility(t *testing.T) {
	// Frozen 0.6 wire fields: server names are field 4 in both messages.
	legacy := []byte("\x22\x05owner")
	var call runtimestatev1.CallRoleSelection
	var audit evtv1.PrivilegedModeActivatedEvent
	require.NoError(t, proto.Unmarshal(legacy, &call))
	require.NoError(t, proto.Unmarshal(legacy, &audit))
	server := readmodel.ServerSelection(RoleOwner)
	require.Equal(t, server, storedPrivilegedSelection(call.Roles, call.Assignments))
	require.Equal(t, server, storedPrivilegedSelection(audit.RoleNames, audit.Assignments))
	for _, input := range []string{
		`{"privileged_roles":["owner"]}`,
		`{"privileged_assignments":[{"role_name":"owner"}]}`,
		`{"privileged_assignments":[{"role_name":"owner","scope":null}]}`,
	} {
		var cookie AuthTokenData
		var session RenewableSession
		require.NoError(t, json.Unmarshal([]byte(input), &cookie))
		require.NoError(t, json.Unmarshal([]byte(input), &session))
		require.Equal(t, server, cookie.PrivilegedSelection)
		require.Equal(t, server, session.PrivilegedSelection)
	}
	for _, input := range []string{
		`{"privileged_assignments":[{"role_name":"owner","scope":{}}]}`,
		`{"privileged_assignments":[{"role_name":"owner","scpoe":{"room_id":"r"}}]}`,
		`{"privileged_assignments":[{"role_name":"owner","scope":{"future":"r"}}]}`,
		`{"privileged_assignments":[{"role_name":"owner","scope":{"room_id":"r","thread_root_event_id":""}}]}`,
		`{"privileged_assignments":[{"role_name":"owner","scope":{"group_id":"g","room_id":"r"}}]}`,
		`{"privileged_roles":["owner"],"privileged_assignments":[{"role_name":"owner","scope":{"room_id":"r"}}]}`,
	} {
		require.Error(t, json.Unmarshal([]byte(input), &AuthTokenData{}))
		require.Error(t, json.Unmarshal([]byte(input), &RenewableSession{}))
	}
	future := &evtv1.RbacRoleAssignmentScope{}
	future.ProtoReflect().SetUnknown([]byte{0x20, 1})
	for _, scope := range []*evtv1.RbacRoleAssignmentScope{{}, future} {
		require.Empty(t, storedPrivilegedSelection(nil, []*evtv1.RbacRoleAssignment{{RoleName: "staff"}, {RoleName: RoleOwner, Scope: scope}}))
	}
	require.Empty(t, storedPrivilegedSelection(call.Roles, storedAssignments(server)))
	var names []string
	for i := range MaxPrivilegedAssignments + 1 {
		names = append(names, fmt.Sprintf("name%d", i))
	}
	require.Len(t, storedPrivilegedSelection(names, nil), len(names))
	require.Len(t, storedPrivilegedSelection(nil, storedAssignments(readmodel.ServerSelection(names...))), len(names))
}

func TestPrivilegedSelectionLegacyCookieRenewal(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	handle, _, err := f.CreateCookieSession(ctx, f.owner, "password_login")
	require.NoError(t, err)
	key := f.authTokenKey(handle)
	now, deadline := seedLegacySelection(t, f, key)
	cookie, changed, err := f.RenewCookieSession(ctx, handle, now)
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, f.owner, cookie.UserId)
	require.True(t, deadline.Equal(cookie.PrivilegedModeExpiresAt.AsTime()))
	require.Empty(t, cookie.PrivilegedRoles)
	require.Equal(t, readmodel.ServerSelection(RoleOwner), CookiePrivilegedSelection(cookie))
	requireRewrittenSelection(t, f, key)
}

func TestPrivilegedSelectionLegacyBearerRefresh(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	bearer, err := f.CreateBearerSessionWithSource(ctx, f.owner, "password_login")
	require.NoError(t, err)
	sessionID, _, ok := f.parseRefreshToken(bearer.RefreshToken)
	require.True(t, ok)
	key := f.renewableSessionKey(sessionID)
	_, deadline := seedLegacySelection(t, f, key)
	refreshed, err := f.RefreshBearerSession(ctx, bearer.RefreshToken, testRefreshRequestIDA, "")
	require.NoError(t, err)
	credential, err := f.ValidatePublicBearerCredential(ctx, refreshed.AccessToken)
	require.NoError(t, err)
	require.Equal(t, f.owner, credential.UserID)
	require.True(t, deadline.Equal(credential.PrivilegedModeExpiresAt))
	require.Equal(t, readmodel.ServerSelection(RoleOwner), credential.PrivilegedSelection)
	requireRewrittenSelection(t, f, key)
}

func seedLegacySelection(t *testing.T, f *localRoleFixture, key string) (time.Time, time.Time) {
	t.Helper()
	ctx := f.ctx
	kv := f.storage.runtimeStateKV
	entry, err := kv.Get(ctx, key)
	require.NoError(t, err)
	now := time.Now()
	deadline := now.Add(time.Minute)
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(entry.Value(), &fields))
	fields["privileged_roles"] = json.RawMessage(`["owner"]`)
	fields["selected_roles_expire_at"], err = json.Marshal(deadline)
	require.NoError(t, err)
	fields["expires_at"], err = json.Marshal(now.Add(2 * time.Minute))
	require.NoError(t, err)
	encoded, err := json.Marshal(fields)
	require.NoError(t, err)
	_, err = kv.Update(ctx, key, encoded, entry.Revision())
	require.NoError(t, err)
	return now, deadline
}

func requireRewrittenSelection(t *testing.T, f *localRoleFixture, key string) {
	t.Helper()
	entry, err := f.storage.runtimeStateKV.Get(f.ctx, key)
	require.NoError(t, err)
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(entry.Value(), &fields))
	require.NotContains(t, fields, "privileged_roles")
	require.JSONEq(t, `[{"role_name":"owner"}]`, string(fields["privileged_assignments"]))
}

func TestPrivilegedMixedAssignmentRoundTrip(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	seedPrivilegedAssignment(f.ChattoCore, f.owner, RoleOwner, f.room)
	selection := append(readmodel.ServerSelection(RoleOwner), localOwnerSelection(f.room)...)
	reversed := readmodel.PrivilegedSelection{selection[1], selection[0], selection[1]}
	require.Equal(t, selection.Key(), reversed.Key())
	require.True(t, selection.Equal(reversed))
	cookie, _, err := f.CreateCookieSession(ctx, f.owner, "password_login")
	require.NoError(t, err)
	active, err := f.SetCookiePrivilegedMode(ctx, cookie, ActivateSelectedPrivilegedRoles, reversed)
	require.NoError(t, err)
	record, err := f.ValidateCookieCredential(ctx, cookie)
	require.NoError(t, err)
	require.Empty(t, record.PrivilegedRoles)
	require.Equal(t, selection, CookiePrivilegedSelection(record))
	log, err := f.ListEventLog(ctx, f.owner, EventLogQuery{Filter: EventLogFilter{EventType: "PrivilegedModeActivatedEvent", ActorID: f.owner}})
	require.NoError(t, err)
	require.Len(t, log.Entries, 1)
	var e evtv1.Event
	require.NoError(t, protojson.Unmarshal([]byte(log.Entries[0].PayloadJSON), &e))
	audit := e.GetPrivilegedModeActivated()
	require.Empty(t, audit.RoleNames)
	require.Equal(t, selection, storedPrivilegedSelection(nil, audit.Assignments))
	bearer, err := f.CreateBearerSessionWithSource(ctx, f.owner, "password_login")
	require.NoError(t, err)
	_, err = f.SetBearerPrivilegedMode(ctx, bearer.AccessToken, ActivateSelectedPrivilegedRoles, selection)
	require.NoError(t, err)
	refreshed, err := f.RefreshBearerSession(ctx, bearer.RefreshToken, testRefreshRequestIDA, "")
	require.NoError(t, err)
	credential, err := f.ValidatePublicBearerCredential(ctx, refreshed.AccessToken)
	require.NoError(t, err)
	require.Equal(t, selection, credential.PrivilegedSelection)
	issued := authctx.WithCredential(ctx, authctx.RuntimeCredential{UserID: f.owner, Kind: authctx.RuntimeCredentialKindCookieSession, Handle: cookie, PrivilegedSelection: selection, PrivilegedModeExpiresAt: active.ExpiresAt})
	ref, err := f.StoreCallRoleSelection(issued, "room", "identity", f.owner, time.Now())
	require.NoError(t, err)
	entry, err := f.storage.runtimeStateKV.Get(ctx, callSelectionKey(ref))
	require.NoError(t, err)
	var call runtimestatev1.CallRoleSelection
	require.NoError(t, proto.Unmarshal(entry.Value(), &call))
	require.Empty(t, call.Roles)
	got, err := f.callRoles(ctx, ref, "room", "identity", f.owner)
	require.NoError(t, err)
	require.Equal(t, selection, got)
}
