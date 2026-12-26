package core

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

func TestChattoCore_DeleteUser(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create a user
	user, err := core.CreateUser(ctx, "system", "deletetest", "Delete Test", "password123")
	if err != nil {
		t.Fatalf("Failed to create user: %v", err)
	}

	// Verify user exists
	_, err = core.GetUser(ctx, user.Id)
	if err != nil {
		t.Fatalf("Failed to get user after creation: %v", err)
	}

	// Delete the user (self-deletion)
	err = core.DeleteUser(ctx, user.Id, user.Id)
	if err != nil {
		t.Fatalf("Failed to delete user: %v", err)
	}

	// Verify user no longer exists
	_, err = core.GetUser(ctx, user.Id)
	if err == nil {
		t.Error("Expected error when getting deleted user")
	}

	// Verify login index is removed (can't retrieve by login)
	_, err = core.GetUserByLogin(ctx, "deletetest")
	if err == nil {
		t.Error("Expected error when getting deleted user by login")
	}

	// Verify password no longer works
	_, err = core.VerifyPassword(ctx, "deletetest", "password123")
	if err == nil {
		t.Error("Expected error when verifying password for deleted user")
	}
}

// TestChattoCore_CanDeleteUser tests the authorization check function.
// Note: Core.DeleteUser no longer checks authorization - that's the API layer's responsibility.
// This test verifies the CanDeleteUser helper that the API layer uses.
func TestChattoCore_CanDeleteUser(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create two users
	user1, err := core.CreateUser(ctx, "system", "user1", "User One", "password123")
	if err != nil {
		t.Fatalf("Failed to create user1: %v", err)
	}

	user2, err := core.CreateUser(ctx, "system", "user2", "User Two", "password123")
	if err != nil {
		t.Fatalf("Failed to create user2: %v", err)
	}

	// user1 can delete themselves
	canDelete, err := core.CanDeleteUser(ctx, user1.Id, user1.Id)
	if err != nil {
		t.Fatalf("CanDeleteUser failed: %v", err)
	}
	if !canDelete {
		t.Error("user1 should be able to delete themselves")
	}

	// user1 cannot delete user2 (no admin permission)
	canDelete, err = core.CanDeleteUser(ctx, user1.Id, user2.Id)
	if err != nil {
		t.Fatalf("CanDeleteUser failed: %v", err)
	}
	if canDelete {
		t.Error("user1 should NOT be able to delete user2 without permission")
	}

	// user2 can still be retrieved (we only tested authorization, not deletion)
	_, err = core.GetUser(ctx, user2.Id)
	if err != nil {
		t.Fatalf("user2 should still exist: %v", err)
	}
}

func TestChattoCore_DeleteUser_PurgesUser(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, "system", "deleteduser", "Deleted User", "password123")
	if err != nil {
		t.Fatalf("Failed to create user: %v", err)
	}

	if err := core.DeleteUser(ctx, user.Id, user.Id); err != nil {
		t.Fatalf("Failed to delete user: %v", err)
	}

	if _, err := core.GetUser(ctx, user.Id); err == nil {
		t.Error("Expected user record to be gone after deletion")
	}
}

func TestChattoCore_DeleteUser_WithVerifiedEmail(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create a user
	user, err := core.CreateUser(ctx, "system", "emailtest", "Email Test", "password123")
	if err != nil {
		t.Fatalf("Failed to create user: %v", err)
	}

	// Add a verified email directly
	err = core.AddVerifiedEmailDirect(ctx, user.Id, "test@example.com")
	if err != nil {
		t.Fatalf("Failed to add verified email: %v", err)
	}

	// Verify email is claimed
	isClaimed, err := core.IsEmailClaimed(ctx, "test@example.com")
	if err != nil {
		t.Fatalf("Failed to check email claim: %v", err)
	}
	if !isClaimed {
		t.Error("Expected email to be claimed")
	}

	// Delete the user
	err = core.DeleteUser(ctx, user.Id, user.Id)
	if err != nil {
		t.Fatalf("Failed to delete user: %v", err)
	}

	// Verify email is no longer claimed (index entry deleted)
	isClaimed, err = core.IsEmailClaimed(ctx, "test@example.com")
	if err != nil {
		t.Fatalf("Failed to check email claim after deletion: %v", err)
	}
	if isClaimed {
		t.Error("Expected email to no longer be claimed after user deletion")
	}
}

func TestChattoCore_DeleteUser_WithMessageBodies(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create two users
	user1, err := core.CreateUser(ctx, "system", "msgauthor", "Msg Author", "password123")
	if err != nil {
		t.Fatalf("Failed to create user1: %v", err)
	}
	user2, err := core.CreateUser(ctx, "system", "otheruser", "Other User", "password123")
	if err != nil {
		t.Fatalf("Failed to create user2: %v", err)
	}

	// Create a room
	room, err := core.CreateRoom(ctx, user1.Id, KindChannel, "", "General", "General discussion")
	if err != nil {
		t.Fatalf("Failed to create room: %v", err)
	}

	// Both users join the room
	_, err = core.JoinRoom(ctx, user1.Id, KindChannel, user1.Id, room.Id)
	if err != nil {
		t.Fatalf("Failed to join room (user1): %v", err)
	}
	_, err = core.JoinRoom(ctx, user2.Id, KindChannel, user2.Id, room.Id)
	if err != nil {
		t.Fatalf("Failed to join room (user2): %v", err)
	}

	// User 1 posts two messages
	event1, err := core.PostMessage(ctx, KindChannel, room.Id, user1.Id, "Message 1 from user1", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post message 1: %v", err)
	}
	msg1ID := event1.Id

	event2, err := core.PostMessage(ctx, KindChannel, room.Id, user1.Id, "Message 2 from user1", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post message 2: %v", err)
	}
	msg2ID := event2.Id

	// User 2 posts one message
	event3, err := core.PostMessage(ctx, KindChannel, room.Id, user2.Id, "Message from user2", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post message 3: %v", err)
	}
	msg3ID := event3.Id

	// Verify all message bodies exist
	_, err = core.GetMessageBody(ctx, msg1ID)
	if err != nil {
		t.Fatalf("Expected message 1 to exist: %v", err)
	}
	_, err = core.GetMessageBody(ctx, msg2ID)
	if err != nil {
		t.Fatalf("Expected message 2 to exist: %v", err)
	}
	_, err = core.GetMessageBody(ctx, msg3ID)
	if err != nil {
		t.Fatalf("Expected message 3 to exist: %v", err)
	}

	// Delete user 1
	err = core.DeleteUser(ctx, user1.Id, user1.Id)
	if err != nil {
		t.Fatalf("Failed to delete user1: %v", err)
	}

	// Verify user 1's message bodies are deleted (GetMessageBody returns empty string for missing bodies)
	body1, err := core.GetMessageBody(ctx, msg1ID)
	if err != nil {
		t.Fatalf("Unexpected error getting message 1: %v", err)
	}
	if body1 != "" {
		t.Errorf("Expected message 1 body to be empty after user deletion, got: %s", body1)
	}

	body2, err := core.GetMessageBody(ctx, msg2ID)
	if err != nil {
		t.Fatalf("Unexpected error getting message 2: %v", err)
	}
	if body2 != "" {
		t.Errorf("Expected message 2 body to be empty after user deletion, got: %s", body2)
	}

	// Verify user 2's message body still exists
	body3, err := core.GetMessageBody(ctx, msg3ID)
	if err != nil {
		t.Fatalf("Failed to get message 3: %v", err)
	}
	if body3 == "" {
		t.Error("Expected message 3 body to still exist after user1 deletion")
	}
}

func TestChattoCore_DeleteUser_RoomMembershipIntegrity(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create two users
	user1, err := core.CreateUser(ctx, "system", "deleteuser1", "Delete User 1", "password123")
	if err != nil {
		t.Fatalf("Failed to create user1: %v", err)
	}
	user2, err := core.CreateUser(ctx, "system", "remaininguser", "Remaining User", "password123")
	if err != nil {
		t.Fatalf("Failed to create user2: %v", err)
	}

	// Create a space

	// Create a room
	room, err := core.CreateRoom(ctx, user1.Id, KindChannel, "", "General", "General discussion")
	if err != nil {
		t.Fatalf("Failed to create room: %v", err)
	}

	// Both users join the room
	_, err = core.JoinRoom(ctx, user1.Id, KindChannel, user1.Id, room.Id)
	if err != nil {
		t.Fatalf("Failed to join room (user1): %v", err)
	}
	_, err = core.JoinRoom(ctx, user2.Id, KindChannel, user2.Id, room.Id)
	if err != nil {
		t.Fatalf("Failed to join room (user2): %v", err)
	}

	// Verify both users are room members
	members, err := core.GetRoomMembersList(ctx, KindChannel, room.Id)
	if err != nil {
		t.Fatalf("Failed to get room members before deletion: %v", err)
	}
	if len(members) != 2 {
		t.Errorf("Expected 2 room members before deletion, got %d", len(members))
	}

	// Delete user 1
	err = core.DeleteUser(ctx, user1.Id, user1.Id)
	if err != nil {
		t.Fatalf("Failed to delete user1: %v", err)
	}

	// CRITICAL: Verify user 2 is still a room member
	members, err = core.GetRoomMembersList(ctx, KindChannel, room.Id)
	if err != nil {
		t.Fatalf("Failed to get room members after deletion: %v", err)
	}
	if len(members) != 1 {
		t.Errorf("Expected 1 room member after deletion, got %d", len(members))
	}

	// Verify the remaining member is user 2
	if len(members) > 0 && members[0].UserId != user2.Id {
		t.Errorf("Expected remaining member to be user2 (%s), got %s", user2.Id, members[0].UserId)
	}

	// Verify user 2 can still check their own membership
	isMember, err := core.RoomMembershipExists(ctx, KindChannel, user2.Id, room.Id)
	if err != nil {
		t.Fatalf("Failed to check room membership for user2: %v", err)
	}
	if !isMember {
		t.Error("Expected user2 to still be a room member")
	}

	// Verify a new user can join and be listed
	user3, err := core.CreateUser(ctx, "system", "newuser", "New User", "password123")
	if err != nil {
		t.Fatalf("Failed to create user3: %v", err)
	}
	_, err = core.JoinRoom(ctx, user3.Id, KindChannel, user3.Id, room.Id)
	if err != nil {
		t.Fatalf("Failed to join room (user3): %v", err)
	}

	// Verify all expected members are listed
	members, err = core.GetRoomMembersList(ctx, KindChannel, room.Id)
	if err != nil {
		t.Fatalf("Failed to get room members after new user joins: %v", err)
	}
	if len(members) != 2 {
		t.Errorf("Expected 2 room members after new user joins, got %d", len(members))
	}
}

func TestChattoCore_DeleteUser_KeepsDMMembership(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	remaining, err := core.CreateUser(ctx, "system", "dmremaining", "DM Remaining", "password123")
	if err != nil {
		t.Fatalf("CreateUser remaining: %v", err)
	}
	deleted, err := core.CreateUser(ctx, "system", "dmdeleted", "DM Deleted", "password123")
	if err != nil {
		t.Fatalf("CreateUser deleted: %v", err)
	}
	dm, _, err := core.FindOrCreateDM(ctx, remaining.Id, []string{deleted.Id})
	if err != nil {
		t.Fatalf("FindOrCreateDM: %v", err)
	}
	if err := core.DeleteUser(ctx, deleted.Id, deleted.Id); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}

	// DM membership is fixed at creation, so the deleted account stays a
	// participant and the DM does not turn into a self-DM.
	ids, err := core.roomMemberships.ListRoomMemberIDsForList(ctx, remaining.Id, dm.Id)
	if err != nil {
		t.Fatalf("ListRoomMemberIDsForList: %v", err)
	}
	if len(ids) != 2 {
		t.Fatalf("DM member IDs after deletion = %v, want both participants", ids)
	}
	isMember, err := core.RoomMembershipExists(ctx, KindDM, deleted.Id, dm.Id)
	if err != nil {
		t.Fatalf("RoomMembershipExists: %v", err)
	}
	if !isMember {
		t.Fatal("deleted account should stay a DM participant")
	}
}

// A profile fact can commit after the account ended, if its writer checked the
// account before. It must not bring personal data back.
func TestUserProjectionIgnoresProfileFactsAfterAccountEnd(t *testing.T) {
	encrypted := func() *evtv1.EncryptedUserString {
		return &evtv1.EncryptedUserString{EncryptedValue: []byte("late"), Nonce: []byte("nonce")}
	}
	ends := map[string]*evtv1.Event{
		"deleted":             {Id: "end", Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: "U1"}}},
		"shredding requested": {Id: "end", Event: &evtv1.Event_UserKeyShreddingRequested{UserKeyShreddingRequested: &evtv1.UserKeyShreddingRequestedEvent{UserId: "U1"}}},
		"shredded":            {Id: "end", Event: &evtv1.Event_UserKeyShredded{UserKeyShredded: &evtv1.UserKeyShreddedEvent{UserId: "U1"}}},
	}
	facts := map[string]func(p *UserProjection){
		"login": func(p *UserProjection) {
			p.applyLoginChangedWithLogin("late", &evtv1.UserLoginChangedEvent{UserId: "U1", EncryptedLogin: encrypted()}, timestamppb.Now(), "late")
		},
		"display name": func(p *UserProjection) {
			p.applyDisplayNameChanged("late", &evtv1.UserDisplayNameChangedEvent{UserId: "U1", EncryptedDisplayName: encrypted()})
		},
		"bio": func(p *UserProjection) {
			p.applyBioChanged("late", &evtv1.UserBioChangedEvent{UserId: "U1", EncryptedBio: encrypted()})
		},
		"legacy avatar": func(p *UserProjection) {
			p.applyAvatarSet(&evtv1.UserAvatarSetEvent{UserId: "U1", Avatar: &evtv1.DeprecatedAsset{Asset: &evtv1.DeprecatedAsset_Nats{Nats: &evtv1.NATSAsset{Key: "late"}}}})
		},
		"avatar": func(p *UserProjection) {
			p.applyAssetCreated(&evtv1.AssetCreatedEvent{UserId: "U1", Asset: &evtv1.AssetRecord{Id: "late"}})
		},
		"verified email": func(p *UserProjection) {
			p.applyVerifiedEmailAddedWithEmail("late", &evtv1.UserVerifiedEmailAddedEvent{UserId: "U1", EncryptedEmail: encrypted()}, timestamppb.Now(), "late@example.test")
		},
		"preferences": func(p *UserProjection) {
			p.applyServerPreferencesChanged(&evtv1.UserServerPreferencesChangedEvent{UserId: "U1", Preferences: &evtv1.ServerUserPreferences{Timezone: new("Europe/Berlin")}})
		},
		"login cooldown": func(p *UserProjection) {
			p.applyLoginCooldownStarted(&evtv1.UserLoginCooldownStartedEvent{UserId: "U1"}, timestamppb.Now())
		},
		"custom status": func(p *UserProjection) {
			p.applyCustomStatusSet(&evtv1.UserCustomStatusSetEvent{UserId: "U1", Status: &evtv1.CustomUserStatus{Text: "late"}})
		},
	}
	for endName, end := range ends {
		for factName, apply := range facts {
			t.Run(endName+"/"+factName, func(t *testing.T) {
				p := newUserProjectionWithDEKResolver(nil)
				require.NoError(t, p.Apply(end, 1))
				before, err := p.Snapshot()
				require.NoError(t, err)

				apply(p)

				after, err := p.Snapshot()
				require.NoError(t, err)
				require.Equal(t, before, after)
				require.False(t, p.IsPublicAvatarAsset("late"))
				require.False(t, p.LoginExists("late"))
				require.False(t, p.EmailClaimed("late@example.test"))
				require.NoError(t, newUserProjectionWithDEKResolver(nil).Restore(after))
			})
		}
	}
}

func TestAppendUserProfileEventRejectsDeletedAccount(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := core.CreateUser(ctx, SystemActorID, "late-profile", "Late Profile", "password123")
	require.NoError(t, err)
	status := func() *evtv1.Event {
		return newEvent(user.Id, &evtv1.Event{Event: &evtv1.Event_UserCustomStatusSet{UserCustomStatusSet: &evtv1.UserCustomStatusSetEvent{
			UserId: user.Id, Status: &evtv1.CustomUserStatus{Emoji: "🌿", Text: "late"},
		}}})
	}
	filter := evtstream.UserAggregate(user.Id).AllEventsFilter()
	require.NoError(t, core.appendUserProfileEvent(ctx, user.Id, status()))
	require.NoError(t, core.DeleteUser(ctx, user.Id, user.Id))
	before, err := core.EventPublisher.LastSubjectSeq(ctx, filter)
	require.NoError(t, err)

	require.ErrorIs(t, core.appendUserProfileEvent(ctx, user.Id, status()), ErrNotFound)

	after, err := core.EventPublisher.LastSubjectSeq(ctx, filter)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestDeletedAccountKeepsNoLateSettings(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := core.CreateUser(ctx, SystemActorID, "late-settings", "Late Settings", "password123")
	require.NoError(t, err)
	input := UserSettingsInput{Timezone: new("Europe/Berlin")}
	settings, err := core.UpdateUserSettings(ctx, user.Id, input)
	require.NoError(t, err)
	require.Equal(t, "Europe/Berlin", settings.GetTimezone())
	require.NoError(t, core.DeleteUser(ctx, user.Id, user.Id))

	// The writer passed its access check before the deletion.
	_, err = core.UpdateUserSettings(ctx, user.Id, input)
	require.NoError(t, err)

	settings, err = core.GetUserSettings(ctx, user.Id)
	require.NoError(t, err)
	require.Nil(t, settings)
}

func TestDeleteUserForgetsRoomSuspension(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	moderator, err := core.CreateUser(ctx, SystemActorID, "suspending", "Suspending", "password123")
	require.NoError(t, err)
	user, err := core.CreateUser(ctx, SystemActorID, "suspended", "Suspended", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, moderator.Id, KindChannel, "", "suspension-room", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	_, err = core.roomMemberships.BanMember(ctx, moderator.Id, KindChannel, room.Id, user.Id, "private reason", nil)
	require.NoError(t, err)
	bans, err := core.roomMemberships.ListActiveRoomBans(ctx, nil)
	require.NoError(t, err)
	require.Len(t, bans, 1)

	require.NoError(t, core.DeleteUser(ctx, user.Id, user.Id))

	bans, err = core.roomMemberships.ListActiveRoomBans(ctx, nil)
	require.NoError(t, err)
	require.Empty(t, bans)
}

func TestDeletionCleanupRetry(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	c := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	u := mustCreateUser(t, ctx, c, SystemActorID, "cleanup-user", "Cleanup User", "password")
	room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, "", "cleanup-room", "")
	_, err := c.JoinRoom(ctx, u.Id, KindChannel, u.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, c.AssignServerRole(ctx, SystemActorID, u.Id, RoleAdmin))

	stopped, cancel := context.WithCancel(ctx)
	cancel()
	require.Error(t, c.deleteUserRoomMembershipsOfKind(stopped, u.Id, KindChannel))
	require.True(t, c.roomModel.hasExplicitRoomMembership(room.Id, u.Id))

	other := startReplica(t, ns, testCoreConfig())
	before, err := c.EventPublisher.LastStreamSeq(ctx)
	require.NoError(t, err)
	cleanup := func(replica *ChattoCore) error {
		return errors.Join(
			replica.deleteUserRoomMembershipsOfKind(ctx, u.Id, KindChannel),
			replica.RevokeAllUserRoles(ctx, SystemActorID, u.Id),
		)
	}
	done := make(chan error, 1)
	go func() { done <- cleanup(other) }()
	first := cleanup(c)
	require.NoError(t, <-done)
	require.NoError(t, first)
	require.NoError(t, cleanup(c))
	require.False(t, c.roomModel.hasExplicitRoomMembership(room.Id, u.Id))
	require.Empty(t, c.rbacModel.userRoles(u.Id))

	facts, _, err := c.EventPublisher.SubjectEventsWithSubjectsAfter(ctx, evtstream.EventSubjectFilter(), before)
	require.NoError(t, err)
	var leaves, revocations int
	for _, fact := range facts {
		if fact.Event.GetUserLeftRoom().GetRoomId() == room.Id {
			leaves++
		}
		if fact.Event.GetRbacRoleRevoked().GetUserId() == u.Id {
			revocations++
		}
	}
	require.Equal(t, 1, leaves)
	require.Equal(t, 1, revocations)
}

func TestDeletionCleanupKeepsDMAndLeavesCallOnce(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	u := mustCreateUser(t, ctx, c, SystemActorID, "cleanup-dm", "DM User", "password")
	peer := mustCreateUser(t, ctx, c, SystemActorID, "cleanup-peer", "DM Peer", "password")
	dm, _, err := c.FindOrCreateDM(ctx, peer.Id, []string{u.Id})
	require.NoError(t, err)
	tail := func() uint64 {
		seq, err := c.EventPublisher.LastSubjectSeq(ctx, evtstream.RoomAggregate(dm.Id).AllEventsFilter())
		require.NoError(t, err)
		return seq
	}
	before := tail()
	require.NoError(t, c.deleteUserRoomMembershipsOfKind(ctx, u.Id, KindDM))
	require.Equal(t, before, tail())
	require.NoError(t, c.RecordCallParticipantJoined(ctx, dm.Id, u.Id, evtv1.CallParticipantEventSource_CALL_PARTICIPANT_EVENT_SOURCE_USER))
	require.NoError(t, c.DeleteUser(ctx, u.Id, u.Id))
	participants, _ := c.GetCallParticipants(dm.Id)
	require.Empty(t, participants)
	after := tail()
	require.NoError(t, c.deleteUserRoomMembershipsOfKind(ctx, u.Id, KindDM))
	require.Equal(t, after, tail())
	require.True(t, c.roomModel.hasExplicitRoomMembership(dm.Id, u.Id))
}
