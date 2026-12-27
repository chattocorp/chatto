package http_server

import (
	"testing"

	"github.com/chattocorp/chatto/cli/internal/core"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

func TestRealtimeRoleEventsDoNotExposePrivatePermissionDecisions(t *testing.T) {
	source := &evtv1.Event{Event: &evtv1.Event_RbacPermissionDenied{RbacPermissionDenied: &evtv1.RbacPermissionDeniedEvent{
		Permission: "message.read",
		Scope:      &evtv1.RbacPermissionScope{Kind: evtv1.RbacPermissionScopeKind_RBAC_PERMISSION_SCOPE_KIND_ROOM, Id: "private-room"},
		Subject:    &evtv1.RbacPermissionSubject{Kind: evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_USER, Id: "alice"},
	}}}
	original := proto.Clone(source)
	if got := projectRealtimeEvent("bob", source); got != nil {
		t.Fatalf("another user's direct decision was disclosed: %v", got)
	}
	if got := projectRealtimeEvent("alice", source); got.GetViewerPermissionsChanged() == nil {
		t.Fatalf("missing own permission event: %v", got)
	}
	if !proto.Equal(source, original) {
		t.Fatal("mapping changed stored fact")
	}
	source.GetRbacPermissionDenied().Subject = &evtv1.RbacPermissionSubject{Kind: evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_ROLE, Id: "helper"}
	got := projectRealtimeEvent("bob", source)
	if got.GetRolePermissionsChanged().GetRoleName() != "helper" {
		t.Fatalf("missing role subject: %v", got)
	}
	if got.GetRolePermissionsChanged().ProtoReflect().Descriptor().Fields().Len() != 1 {
		t.Fatal("role event exposes private decision fields")
	}
}

func TestRealtimeAssignmentEventsRemainVisibleToOtherViewers(t *testing.T) {
	source := &evtv1.Event{Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: "alice", RoleName: "helper"}}}
	for _, viewer := range []string{"alice", "bob"} {
		got := projectRealtimeEvent(viewer, source)
		if got.GetRoleAssigned().GetUserId() != "alice" || got.GetRoleAssigned().GetRoleName() != "helper" {
			t.Fatalf("missing member-list update for %s: %v", viewer, got)
		}
	}
}

func TestRealtimeBotReceivesOwnerPermissionBoundaryWithoutPrivateDetails(t *testing.T) {
	env := setupWebSocketTestServer(t)
	owner, err := env.core.CreateUser(env.ctx, core.SystemActorID, "bot-owner-events", "Owner", "password123")
	if err != nil {
		t.Fatal(err)
	}
	allowBotCreation(t, env.ctx, env.core, owner.Id)
	bot, err := env.core.CreateBot(env.ctx, owner.Id, "event_bot", "Event Bot")
	if err != nil {
		t.Fatal(err)
	}
	source := &evtv1.Event{Event: &evtv1.Event_RbacPermissionDenied{RbacPermissionDenied: &evtv1.RbacPermissionDeniedEvent{
		Subject: &evtv1.RbacPermissionSubject{Kind: evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_USER, Id: owner.Id},
	}}}
	got, err := env.httpServer.projectViewerRealtimeEvent(env.ctx, bot.User.Id, source)
	if err != nil {
		t.Fatal(err)
	}
	if got.GetViewerPermissionsChanged() == nil {
		t.Fatalf("missing bot owner boundary: %v", got)
	}
	source = &evtv1.Event{Event: &evtv1.Event_RbacRoleDisplayNameChanged{RbacRoleDisplayNameChanged: &evtv1.RbacRoleDisplayNameChangedEvent{RoleName: "helper", DisplayName: "New"}}}
	got, err = env.httpServer.projectViewerRealtimeEvent(env.ctx, bot.User.Id, source)
	if err != nil {
		t.Fatal(err)
	}
	if got.GetRoleUpdated() == nil {
		t.Fatalf("cosmetic update unnecessarily resets bot: %v", got)
	}
}

func TestScopedRoleRealtimePrivacyAndLegacyDecoding(t *testing.T) {
	env := setupWebSocketTestServer(t)
	owner, err := env.core.CreateUser(env.ctx, core.SystemActorID, "scoped-owner", "Owner", "password123")
	require.NoError(t, err)
	allowBotCreation(t, env.ctx, env.core, owner.Id)
	bot, err := env.core.CreateBot(env.ctx, owner.Id, "scoped_bot", "Scoped Bot")
	require.NoError(t, err)
	assignment := &evtv1.RbacScopedRoleAssignment{UserId: owner.Id, RoleName: "helper", Target: &evtv1.RbacRoleAssignmentTarget{Target: &evtv1.RbacRoleAssignmentTarget_Thread{Thread: &evtv1.RbacThreadTarget{RoomId: "private-room", RootEventId: "private-root"}}}}
	for i, source := range []*evtv1.Event{
		{Id: "assign", ActorId: "manager", Event: &evtv1.Event_RbacScopedRoleAssigned{RbacScopedRoleAssigned: &evtv1.RbacScopedRoleAssignedEvent{Assignment: assignment}}},
		{Id: "revoke", ActorId: "manager", Event: &evtv1.Event_RbacScopedRoleRevoked{RbacScopedRoleRevoked: &evtv1.RbacScopedRoleRevokedEvent{Assignment: assignment}}},
	} {
		original := proto.Clone(source)
		envelope := core.NewEVTEventEnvelopeWithDeliverySeq(source, 42)
		got, err := env.httpServer.publicRealtimeEvent(env.ctx, owner.Id, envelope)
		require.NoError(t, err)
		require.NotEmpty(t, got.GetCursor())
		require.Nil(t, got.ActorId)
		change := got.GetViewerPermissionsChanged()
		require.NotNil(t, change)
		require.Equal(t, i == 0, change.GetLocalRoleAssigned() != nil)
		require.Equal(t, i == 1, change.GetLocalRoleRevoked() != nil)
		// A protocol 4 client with an empty ViewerPermissionsChangedEvent
		// still sees field 67 after discarding all nested fields.
		wire, err := proto.Marshal(got)
		require.NoError(t, err)
		for _, private := range []string{"private-room", "private-root", "manager", "helper", owner.Id} {
			require.NotContains(t, string(wire), private)
		}
		seen := false
		for len(wire) != 0 {
			number, value, n := protowire.ConsumeField(wire)
			require.Positive(t, n)
			switch number {
			case 1, 2, 4: // id, created_at, cursor
			case 67:
				require.False(t, seen)
				seen = true
				require.Equal(t, protowire.BytesType, value)
				_, _, header := protowire.ConsumeTag(wire)
				payload, size := protowire.ConsumeBytes(wire[header:])
				require.Positive(t, size)
				require.NoError(t, proto.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(payload, &emptypb.Empty{}))
			default:
				t.Fatalf("unexpected field %d in private frame", number)
			}
			wire = wire[n:]
		}
		require.True(t, seen)
		_, err = env.httpServer.publicRealtimeEvent(env.ctx, "other", envelope)
		require.ErrorIs(t, err, errRealtimeEventOmitted)
		boundary, err := env.httpServer.publicRealtimeEvent(env.ctx, bot.User.Id, envelope)
		require.NoError(t, err)
		require.NotNil(t, boundary.GetViewerPermissionsChanged())
		require.Nil(t, boundary.GetViewerPermissionsChanged().GetChange())
		require.Nil(t, boundary.ActorId)
		require.True(t, proto.Equal(source, original))
	}
}
