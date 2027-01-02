package core

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/fieldmaskpb"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestNotificationDeliveryModesPatchSetClearAndValidation(t *testing.T) {
	current := &evtv1.NotificationDeliveryModes{
		Reactions:     evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION.Enum(),
		FollowedRooms: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION.Enum(),
	}
	patch := &evtv1.NotificationDeliveryModes{DirectMessages: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF.Enum()}
	got, err := applyNotificationDeliveryModesPatch(current, patch, &fieldmaskpb.FieldMask{Paths: []string{"direct_messages", "reactions"}})
	if err != nil {
		t.Fatalf("apply patch: %v", err)
	}
	if got.GetDirectMessages() != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF || got.Reactions != nil || got.GetFollowedRooms() != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION {
		t.Fatalf("patched modes = %+v, want direct messages Off, reactions cleared, followed rooms preserved", got)
	}
	if current.DirectMessages != nil || current.Reactions == nil {
		t.Fatalf("patch mutated source modes: %+v", current)
	}
	_, err = applyNotificationDeliveryModesPatch(current,
		&evtv1.NotificationDeliveryModes{Reactions: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE.Enum()},
		&fieldmaskpb.FieldMask{Paths: []string{"reactions"}},
	)
	if err == nil {
		t.Fatal("accepted a reaction dot")
	}
	legacy := &evtv1.NotificationDeliveryModes{Reactions: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE.Enum()}
	if storedNotificationModes(legacy).GetReactions() != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF {
		t.Fatal("legacy reaction dot must map to off")
	}

	invalidMode := evtv1.NotificationDeliveryMode(99)
	for _, test := range []struct {
		name  string
		patch *evtv1.NotificationDeliveryModes
		mask  *fieldmaskpb.FieldMask
	}{
		{name: "missing mask", mask: nil},
		{name: "empty mask", mask: &fieldmaskpb.FieldMask{}},
		{name: "unknown field", mask: &fieldmaskpb.FieldMask{Paths: []string{"unknown"}}},
		{name: "nested field", mask: &fieldmaskpb.FieldMask{Paths: []string{"reactions.value"}}},
		{name: "unspecified value", patch: &evtv1.NotificationDeliveryModes{Reactions: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED.Enum()}, mask: &fieldmaskpb.FieldMask{Paths: []string{"reactions"}}},
		{name: "unknown enum value", patch: &evtv1.NotificationDeliveryModes{Reactions: &invalidMode}, mask: &fieldmaskpb.FieldMask{Paths: []string{"reactions"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := applyNotificationDeliveryModesPatch(current, test.patch, test.mask); !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("apply patch error = %v, want ErrInvalidArgument", err)
			}
		})
	}
}

func TestEffectiveNotificationDeliveryModesPopulatesEveryBuiltInField(t *testing.T) {
	got := effectiveNotificationDeliveryModes(nil, nil)
	if got.DirectMessages == nil || got.RoomMessages == nil || got.DirectMentions == nil || got.Replies == nil || got.RoleMentions == nil || got.HereMentions == nil || got.AllMentions == nil || got.FollowedThreads == nil || got.FollowedRooms == nil || got.Reactions == nil {
		t.Fatalf("effective defaults are incomplete: %+v", got)
	}
	if got.GetDirectMessages() != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION || got.GetRoomMessages() != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE || got.GetFollowedThreads() != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION || got.GetFollowedRooms() != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF || got.GetReactions() != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION {
		t.Fatalf("effective defaults = %+v", got)
	}
}

func TestConcurrentNotificationPolicyPatchesDoNotLoseUnrelatedFields(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chattoCore.CreateUser(ctx, SystemActorID, "policy-occ-user", "Policy OCC User", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	var ready sync.WaitGroup
	ready.Add(2)
	update := func(patch *evtv1.NotificationDeliveryModes, path string) {
		defer ready.Done()
		<-start
		_, err := chattoCore.NotificationPolicy().UpdateNotificationPolicy(ctx, user.Id, "", patch, &fieldmaskpb.FieldMask{Paths: []string{path}})
		errs <- err
	}
	go update(&evtv1.NotificationDeliveryModes{DirectMessages: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF.Enum()}, "direct_messages")
	go update(&evtv1.NotificationDeliveryModes{Reactions: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION.Enum()}, "reactions")
	close(start)
	ready.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent policy update: %v", err)
		}
	}
	policy, err := chattoCore.NotificationPolicy().GetNotificationPolicy(ctx, user.Id, "")
	if err != nil {
		t.Fatalf("GetNotificationPolicy: %v", err)
	}
	if policy.Overrides.GetDirectMessages() != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF || policy.Overrides.GetReactions() != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION {
		t.Fatalf("concurrent policy overrides = %+v, want both fields", policy.Overrides)
	}
}

func TestNotificationPolicyReadsWaitForSharedContent(t *testing.T) {
	ns, nc := testutil.StartNATS(t)
	writer := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	user := mustCreateUser(t, ctx, writer, SystemActorID, "reader", "Reader", "")
	group := mustCreateRoomGroup(t, ctx, writer, SystemActorID, "Group", "")
	scopes := []NotificationPolicyScope{
		{Kind: NotificationPolicyScopeServer},
		{Kind: NotificationPolicyScopeRoomGroup, ID: group.Id},
	}
	for _, name := range []string{"first", "second"} {
		room := mustCreateRoom(t, ctx, writer, SystemActorID, KindChannel, group.Id, name, "")
		_, err := writer.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
		require.NoError(t, err)
		scopes = append(scopes, NotificationPolicyScope{Kind: NotificationPolicyScopeRoom, ID: room.Id})
	}
	reader, err := NewChattoCore(ctx, nc, testCoreConfig())
	require.NoError(t, err)
	projector := reader.contentView.projector
	testutil.StartService(t, "content view", projector.Run, projector.WaitForStartup)
	model := reader.NotificationPolicy()
	before := nc.Stats().OutMsgs
	_, err = model.GetNotificationPolicy(ctx, user.Id, "")
	require.NoError(t, err)
	require.Equal(t, uint64(1), nc.Stats().OutMsgs-before, "server policy")
	before = nc.Stats().OutMsgs
	policies, err := model.BatchGetNotificationPolicies(ctx, user.Id, scopes)
	require.NoError(t, err)
	require.Len(t, policies, len(scopes))
	require.Equal(t, uint64(1), nc.Stats().OutMsgs-before, "mixed batch")

	// A read must not return the old policy while this replica is behind.
	release := holdProjector(t, projector)
	push := evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION
	_, err = writer.NotificationPolicy().SetServerNotificationMode(ctx, user.Id, notificationTestSignalReaction, push)
	require.NoError(t, err)
	bounded, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	_, err = model.GetNotificationPolicy(bounded, user.Id, "")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	release()
	policy, err := model.GetNotificationPolicy(ctx, user.Id, "")
	require.NoError(t, err)
	assertNotificationPolicyIntensity(t, policy, notificationTestSignalReaction, push,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED, push)

	// Hold the membership change until the update has asked for both the
	// config sequence and the content position. Exercise the update directly
	// so the preliminary Badge read cannot hide a missing wait.
	release = holdProjector(t, projector)
	left := scopes[2]
	require.NoError(t, writer.LeaveRoom(ctx, user.Id, KindChannel, user.Id, left.ID))
	before = nc.Stats().OutMsgs
	result := make(chan error, 1)
	go func() {
		_, err := model.updateScopedNotificationPolicy(ctx, user.Id, left,
			&evtv1.NotificationDeliveryModes{Reactions: push.Enum()},
			&fieldmaskpb.FieldMask{Paths: []string{"reactions"}})
		result <- err
	}()
	require.Eventually(t, func() bool { return nc.Stats().OutMsgs-before >= 2 }, 5*time.Second, time.Millisecond)
	release()
	select {
	case err := <-result:
		require.ErrorIs(t, err, ErrPermissionDenied)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	policies, err = model.BatchGetNotificationPolicies(ctx, user.Id, scopes)
	require.NoError(t, err)
	require.Len(t, policies, 3)
	require.Equal(t, scopes[3], policies[2].Scope)
}

func TestScopedNotificationPolicyUpdateRequiresCurrentScopeAccess(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chattoCore.CreateUser(ctx, SystemActorID, "policy-access-user", "Policy Access User", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	other, err := chattoCore.CreateUser(ctx, SystemActorID, "policy-access-other", "Policy Access Other", "password")
	if err != nil {
		t.Fatalf("CreateUser other: %v", err)
	}
	room, err := chattoCore.CreateRoom(ctx, other.Id, KindChannel, "", "policy-access-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	patch := &evtv1.NotificationDeliveryModes{Reactions: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF.Enum()}
	mask := &fieldmaskpb.FieldMask{Paths: []string{"reactions"}}

	if _, err := chattoCore.NotificationPolicy().UpdateScopedNotificationPolicy(ctx, user.Id,
		NotificationPolicyScope{Kind: NotificationPolicyScopeRoom, ID: room.Id}, patch, mask,
	); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("room policy update error = %v, want ErrPermissionDenied", err)
	}
	if _, err := chattoCore.NotificationPolicy().UpdateScopedNotificationPolicy(ctx, user.Id,
		NotificationPolicyScope{Kind: NotificationPolicyScopeRoomGroup, ID: "missing-group"}, patch, mask,
	); !errors.Is(err, ErrRoomGroupNotFound) {
		t.Fatalf("room-group policy update error = %v, want ErrRoomGroupNotFound", err)
	}
}

func TestNotificationPolicyInheritanceByCause(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chattoCore.CreateUser(ctx, SystemActorID, "policy-user", "Policy User", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	room, err := chattoCore.CreateRoom(ctx, user.Id, KindChannel, "", "policy-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := chattoCore.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom: %v", err)
	}
	preferences := chattoCore.NotificationPolicy()

	policy, err := preferences.GetNotificationPolicy(ctx, user.Id, room.Id)
	if err != nil {
		t.Fatalf("GetNotificationPolicy: %v", err)
	}
	if _, err := preferences.SetServerNotificationMode(ctx, user.Id,
		notificationTestSignalKind("unsupported"),
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION,
	); err == nil {
		t.Fatal("SetServerNotificationMode accepted reserved notification policy kind 10")
	}
	assertNotificationPolicyIntensity(t, policy, notificationTestSignalFollowedRoom,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF,
	)
	assertNotificationPolicyIntensity(t, policy, notificationTestSignalDirectMention,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION,
	)

	policy, err = preferences.SetServerNotificationMode(ctx, user.Id,
		notificationTestSignalFollowedRoom,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION,
	)
	if err != nil {
		t.Fatalf("SetServerNotificationMode: %v", err)
	}
	assertNotificationPolicyIntensity(t, policy, notificationTestSignalFollowedRoom,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION,
	)

	policy, err = preferences.SetRoomNotificationMode(ctx, user.Id, room.Id,
		notificationTestSignalFollowedRoom,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
	)
	if err != nil {
		t.Fatalf("SetRoomNotificationMode: %v", err)
	}
	assertNotificationPolicyIntensity(t, policy, notificationTestSignalFollowedRoom,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
	)

	policy, err = preferences.SetRoomNotificationMode(ctx, user.Id, room.Id,
		notificationTestSignalFollowedRoom,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED,
	)
	if err != nil {
		t.Fatalf("clear room notification mode: %v", err)
	}
	assertNotificationPolicyIntensity(t, policy, notificationTestSignalFollowedRoom,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION,
	)
}

func TestNotificationPolicyInheritsThroughRoomGroupAndFollowsRoomMoves(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chattoCore.CreateUser(ctx, SystemActorID, "group-policy-user", "Group Policy User", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	groupA, err := chattoCore.roomLayout.CreateRoomGroup(ctx, SystemActorID, "Group A", "")
	if err != nil {
		t.Fatalf("CreateRoomGroup A: %v", err)
	}
	groupB, err := chattoCore.roomLayout.CreateRoomGroup(ctx, SystemActorID, "Group B", "")
	if err != nil {
		t.Fatalf("CreateRoomGroup B: %v", err)
	}
	room, err := chattoCore.CreateRoom(ctx, SystemActorID, KindChannel, groupA.Id, "group-policy-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := chattoCore.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom: %v", err)
	}
	model := chattoCore.NotificationPolicy()
	path := &fieldmaskpb.FieldMask{Paths: []string{"reactions"}}
	update := func(scope NotificationPolicyScope, mode evtv1.NotificationDeliveryMode) *NotificationPolicy {
		t.Helper()
		patch := &evtv1.NotificationDeliveryModes{}
		if mode != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED {
			patch.Reactions = mode.Enum()
		}
		policy, updateErr := model.UpdateScopedNotificationPolicy(ctx, user.Id, scope, patch, path)
		if updateErr != nil {
			t.Fatalf("UpdateScopedNotificationPolicy(%+v, %v): %v", scope, mode, updateErr)
		}
		return policy
	}
	serverScope := NotificationPolicyScope{Kind: NotificationPolicyScopeServer}
	groupAScope := NotificationPolicyScope{Kind: NotificationPolicyScopeRoomGroup, ID: groupA.Id}
	groupBScope := NotificationPolicyScope{Kind: NotificationPolicyScopeRoomGroup, ID: groupB.Id}
	roomScope := NotificationPolicyScope{Kind: NotificationPolicyScopeRoom, ID: room.Id}

	update(serverScope, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF)
	update(groupAScope, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION)
	update(groupBScope, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION)
	policy := update(roomScope, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF)
	if got := policy.Effective.GetReactions(); got != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF {
		t.Fatalf("room override effective mode = %v, want OFF", got)
	}
	policy = update(roomScope, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED)
	if got := policy.Effective.GetReactions(); got != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION {
		t.Fatalf("group A inherited mode = %v, want PUSH_NOTIFICATION", got)
	}

	if err := chattoCore.roomLayout.MoveRoomToGroup(ctx, SystemActorID, room.Id, groupB.Id); err != nil {
		t.Fatalf("MoveRoomToGroup: %v", err)
	}
	policy, err = model.GetScopedNotificationPolicy(ctx, user.Id, roomScope)
	if err != nil {
		t.Fatalf("GetScopedNotificationPolicy after move: %v", err)
	}
	if got := policy.Effective.GetReactions(); got != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION {
		t.Fatalf("group B inherited mode after move = %v, want IN_APP_NOTIFICATION", got)
	}

	update(groupBScope, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED)
	policy, err = model.GetScopedNotificationPolicy(ctx, user.Id, roomScope)
	if err != nil {
		t.Fatalf("GetScopedNotificationPolicy after group clear: %v", err)
	}
	if got := policy.Effective.GetReactions(); got != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF {
		t.Fatalf("server inherited mode = %v, want OFF", got)
	}
	update(serverScope, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED)
	policy, err = model.GetScopedNotificationPolicy(ctx, user.Id, roomScope)
	if err != nil {
		t.Fatalf("GetScopedNotificationPolicy after server clear: %v", err)
	}
	if got := policy.Effective.GetReactions(); got != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION {
		t.Fatalf("product-default mode = %v, want IN_APP_NOTIFICATION", got)
	}
}

func TestDeletedRoomGroupNotificationPolicyBecomesInert(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chattoCore.CreateUser(ctx, SystemActorID, "deleted-group-policy-user", "Deleted Group Policy User", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	group, err := chattoCore.roomLayout.CreateRoomGroup(ctx, SystemActorID, "Temporary", "")
	if err != nil {
		t.Fatalf("CreateRoomGroup: %v", err)
	}
	scope := NotificationPolicyScope{Kind: NotificationPolicyScopeRoomGroup, ID: group.Id}
	if _, err := chattoCore.NotificationPolicy().UpdateScopedNotificationPolicy(ctx, user.Id, scope,
		&evtv1.NotificationDeliveryModes{Reactions: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION.Enum()},
		&fieldmaskpb.FieldMask{Paths: []string{"reactions"}},
	); err != nil {
		t.Fatalf("UpdateScopedNotificationPolicy: %v", err)
	}
	if err := chattoCore.roomLayout.DeleteRoomGroup(ctx, SystemActorID, group.Id); err != nil {
		t.Fatalf("DeleteRoomGroup: %v", err)
	}
	if _, err := chattoCore.NotificationPolicy().GetScopedNotificationPolicy(ctx, user.Id, scope); !errors.Is(err, ErrRoomGroupNotFound) {
		t.Fatalf("GetScopedNotificationPolicy deleted group error = %v, want ErrRoomGroupNotFound", err)
	}
	if got := chattoCore.configModel.notificationRoomGroupModes(user.Id, group.Id).GetReactions(); got != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION {
		t.Fatalf("retained inert group preference = %v, want PUSH_NOTIFICATION", got)
	}
}

func TestDirectMessageNotificationPolicySkipsRoomGroupTier(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chattoCore.CreateUser(ctx, SystemActorID, "dm-policy-user", "DM Policy User", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	peer, err := chattoCore.CreateUser(ctx, SystemActorID, "dm-policy-peer", "DM Policy Peer", "password")
	if err != nil {
		t.Fatalf("CreateUser peer: %v", err)
	}
	dm, _, err := chattoCore.FindOrCreateDM(ctx, user.Id, []string{peer.Id})
	if err != nil {
		t.Fatalf("FindOrCreateDM: %v", err)
	}
	group, err := chattoCore.roomLayout.CreateRoomGroup(ctx, SystemActorID, "Unrelated Group", "")
	if err != nil {
		t.Fatalf("CreateRoomGroup: %v", err)
	}
	model := chattoCore.NotificationPolicy()
	if _, err := model.UpdateScopedNotificationPolicy(ctx, user.Id,
		NotificationPolicyScope{Kind: NotificationPolicyScopeServer},
		&evtv1.NotificationDeliveryModes{DirectMessages: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF.Enum()},
		&fieldmaskpb.FieldMask{Paths: []string{"direct_messages"}},
	); err != nil {
		t.Fatalf("update server policy: %v", err)
	}
	if _, err := model.UpdateScopedNotificationPolicy(ctx, user.Id,
		NotificationPolicyScope{Kind: NotificationPolicyScopeRoomGroup, ID: group.Id},
		&evtv1.NotificationDeliveryModes{DirectMessages: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION.Enum()},
		&fieldmaskpb.FieldMask{Paths: []string{"direct_messages"}},
	); err != nil {
		t.Fatalf("update group policy: %v", err)
	}
	policy, err := model.GetScopedNotificationPolicy(ctx, user.Id, NotificationPolicyScope{Kind: NotificationPolicyScopeRoom, ID: dm.Id})
	if err != nil {
		t.Fatalf("GetScopedNotificationPolicy DM: %v", err)
	}
	if got := policy.Effective.GetDirectMessages(); got != evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF {
		t.Fatalf("DM effective direct-message mode = %v, want server OFF", got)
	}
}

func assertNotificationPolicyIntensity(
	t *testing.T,
	policy *NotificationPolicy,
	category notificationTestSignalKind,
	server, room, effective evtv1.NotificationDeliveryMode,
) {
	t.Helper()
	if policy == nil {
		t.Fatal("notification policy is nil")
	}
	wantOverride := server
	if policy.RoomID != "" {
		wantOverride = room
	}
	actualOverride := notificationModeForSignal(policy.Overrides, KindChannel, testNotificationSignal(category, "room", "event"))
	actualEffective := notificationModeForSignal(policy.Effective, KindChannel, testNotificationSignal(category, "room", "event"))
	if actualOverride != wantOverride || actualEffective != effective {
		t.Fatalf("preference %v = (%v, %v), want (%v, %v)", category, actualOverride, actualEffective, wantOverride, effective)
	}
}
