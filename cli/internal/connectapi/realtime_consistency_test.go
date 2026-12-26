package connectapi

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	realtimev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/realtime/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestRealtimeConsistencyInterceptorValidatesViewerBoundCursor(t *testing.T) {
	env := newConnectAPITestEnv(t)
	plan, err := env.core.PlanRealtimeReplay(env.ctx, env.viewer.Id, "", nil)
	if err != nil {
		t.Fatalf("PlanRealtimeReplay: %v", err)
	}

	request := connect.NewRequest(&apiv1.GetViewerRequest{})
	request.Header().Set(RealtimeMinimumCursorHeader, plan.BoundaryCursor)
	called := false
	wrapped := env.api.realtimeConsistencyInterceptor().WrapUnary(
		func(context.Context, connect.AnyRequest) (connect.AnyResponse, error) {
			called = true
			return connect.NewResponse(&apiv1.GetViewerResponse{}), nil
		},
	)
	if _, err := wrapped(withCaller(env.ctx, env.viewer), request); err != nil {
		t.Fatalf("valid minimum cursor: %v", err)
	}
	if !called {
		t.Fatal("valid minimum cursor did not invoke handler")
	}

	other, err := env.core.CreateUser(env.ctx, env.viewer.Id, "cursor-other", "Cursor Other", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	called = false
	if _, err := wrapped(withCaller(env.ctx, other), request); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("foreign cursor code = %v, want invalid_argument", errorCode(err))
	}
	if called {
		t.Fatal("foreign cursor invoked handler")
	}
}

func TestRealtimeConsistencyInterceptorDoesNotRunHandlerOnLagTimeout(t *testing.T) {
	env := newConnectAPITestEnv(t)
	plan, err := env.core.PlanRealtimeReplay(env.ctx, env.viewer.Id, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	replica, err := core.NewChattoCore(env.ctx, env.nc, config.CoreConfig{
		SecretKey: "test-core-secret",
		Assets:    config.AssetsConfig{SigningSecret: "test-signing-secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	api := &API{core: replica}
	request := connect.NewRequest(&apiv1.GetViewerRequest{})
	request.Header().Set(RealtimeMinimumCursorHeader, plan.BoundaryCursor)
	wrapped := api.realtimeConsistencyInterceptor().WrapUnary(
		func(context.Context, connect.AnyRequest) (connect.AnyResponse, error) {
			t.Error("handler ran before the cold replica reached the requested boundary")
			return connect.NewResponse(&apiv1.GetViewerResponse{}), nil
		},
	)
	ctx, cancel := context.WithTimeout(withCaller(env.ctx, env.viewer), 25*time.Millisecond)
	defer cancel()
	if _, err := wrapped(ctx, request); errorCode(err) != connect.CodeDeadlineExceeded {
		t.Fatalf("lag timeout code = %v, want deadline_exceeded", errorCode(err))
	}
	canceled, cancelNow := context.WithCancel(withCaller(env.ctx, env.viewer))
	cancelNow()
	if _, err := wrapped(canceled, request); errorCode(err) != connect.CodeCanceled {
		t.Fatalf("cancellation code = %v, want canceled", errorCode(err))
	}
}

func TestRealtimeReadTagRequiresStableResponse(t *testing.T) {
	now := time.Now()
	deadline := now.Add(core.RealtimeCheckpointLifetime)
	check := func(response any, want bool) {
		t.Helper()
		if reusableResponse(response, now) != want {
			t.Errorf("%T eligibility, want %t", response, want)
		}
	}
	check(&apiv1.GetViewerResponse{}, true)
	check(&apiv1.GetViewerResponse{User: &apiv1.ViewerUser{Actions: &apiv1.AccountActions{ChangeUsername: &apiv1.UsernameChangeAvailability{AvailableAt: timestamppb.New(deadline)}}}}, false)
	check(&apiv1.GetViewerResponse{ViewerState: &apiv1.ServerViewerState{HasUnreadRooms: true}}, false)
	check(&apiv1.GetViewerResponse{PrivilegedMode: &apiv1.PrivilegedModeState{Active: true}}, false)
	check(&apiv1.ListNotificationOccurrencesResponse{NextExpiryAt: timestamppb.New(deadline)}, false)
	check(&apiv1.ListNotificationOccurrencesResponse{NextExpiryAt: timestamppb.New(deadline.Add(time.Second))}, true)
	check(&apiv1.ListRoomsResponse{Rooms: []*apiv1.RoomWithViewerState{{ViewerState: &apiv1.RoomViewerState{SlowModeNextPostAt: timestamppb.New(deadline)}}}}, false)
	check(&apiv1.ListRoomGroupsResponse{Groups: []*apiv1.RoomGroup{{Items: []*apiv1.RoomGroupItem{{Item: &apiv1.RoomGroupItem_Room{Room: &apiv1.RoomWithViewerState{ViewerState: &apiv1.RoomViewerState{Invitation: &apiv1.RoomInvitation{}}}}}}}}}, false)
	check(&apiv1.GetMotdResponse{}, false)
}

// Compare complete responses, including nested fields and repeated entries.
// A server can grant reuse only for the same viewer, authority and API instance.
func TestRealtimeCheckpointMatchesFreshCatchUp(t *testing.T) {
	env := newConnectAPITestEnv(t)
	env.createJoinedRoom("checkpoint")
	ctx := withBearerCredential(env.ctx, env.viewer, "session")
	user := env.viewer.Id
	plan, err := env.core.PlanRealtimeReplay(ctx, user, "", nil)
	require.NoError(t, err)
	caught := &realtimev1.RealtimeCaughtUp{Cursor: plan.BoundaryCursor}
	env.api.ValidateRealtimeState(ctx, user, plan.BoundarySequence, "", caught)
	require.NotNil(t, caught.StateCheckpoint)
	proof := caught.StateCheckpoint
	read := func() []proto.Message {
		t.Helper()
		profile, err := env.serverState.GetServerProfile(ctx, connect.NewRequest(&apiv1.GetServerProfileRequest{}))
		require.NoError(t, err)
		runtime, err := env.serverState.GetRuntimeConfig(ctx, connect.NewRequest(&apiv1.GetRuntimeConfigRequest{}))
		require.NoError(t, err)
		viewer, err := env.viewerService.GetViewer(ctx, connect.NewRequest(&apiv1.GetViewerRequest{}))
		require.NoError(t, err)
		rooms, err := env.directory.ListRooms(ctx, connect.NewRequest(&apiv1.ListRoomsRequest{}))
		require.NoError(t, err)
		groups, err := env.directory.ListRoomGroups(ctx, connect.NewRequest(&apiv1.ListRoomGroupsRequest{}))
		require.NoError(t, err)
		notifications, err := env.notifications.ListNotificationOccurrences(ctx, connect.NewRequest(&apiv1.ListNotificationOccurrencesRequest{}))
		require.NoError(t, err)
		return []proto.Message{profile.Msg, runtime.Msg, viewer.Msg, rooms.Msg, groups.Msg, notifications.Msg}
	}
	baseline := read()
	for _, response := range baseline {
		if !reusableResponse(response, time.Now()) {
			t.Fatalf("unexpectedly untagged %T", response)
		}
	}
	request := connect.NewRequest(&apiv1.GetServerProfileRequest{})
	request.Header().Set(RealtimeMinimumCursorHeader, plan.BoundaryCursor)
	tag := func(api *API, ctx context.Context) string {
		wrapped := api.realtimeConsistencyInterceptor().WrapUnary(func(ctx context.Context, _ connect.AnyRequest) (connect.AnyResponse, error) {
			return env.serverState.GetServerProfile(ctx, request)
		})
		response, err := wrapped(ctx, request)
		require.NoError(t, err)
		return response.Header().Get(RealtimeReadTagHeader)
	}
	require.True(t, tag(env.api, ctx) == proof.ReadTag && proof.ReadTag != "")
	require.False(t, tag(New(env.core, env.api.config, "test"), ctx) == proof.ReadTag)
	require.False(t, tag(env.api, withBearerCredential(env.ctx, env.viewer, "different")) == proof.ReadTag)
	resumed, err := env.core.PlanRealtimeReplay(ctx, user, plan.BoundaryCursor, nil)
	require.NoError(t, err)
	require.True(t, resumed.Unchanged)
	result := &realtimev1.RealtimeCaughtUp{Cursor: resumed.BoundaryCursor, Recovery: realtimev1.RealtimeRecovery_REALTIME_RECOVERY_RESUMED}
	env.api.ValidateRealtimeState(ctx, user, resumed.BoundarySequence, proof.Token, result)
	require.True(t, result.StateCurrent)
	for i, fresh := range read() {
		if !proto.Equal(baseline[i], fresh) {
			t.Errorf("validated %T changed on fresh read", fresh)
		}
	}
}

// Keep FDR-045's change-source inventory in sync with all six tagged reads.
// A new nested field can introduce a deadline or another data source without
// changing the top-level response. Review that dependency before accepting it.
func TestRealtimeReadCoverage(t *testing.T) {
	for _, r := range []struct {
		response proto.Message
		reviewed string
	}{
		{&apiv1.GetServerProfileResponse{}, "b3fcc57601ad44f4cf332be3"},
		{&apiv1.GetRuntimeConfigResponse{}, "c6be33f3cb210931baf0a885"},
		{&apiv1.GetViewerResponse{}, "3924ca9e88e397b8b1cde7f2"},
		{&apiv1.ListRoomsResponse{}, "7b24829cd786f16b5dfab72e"},
		{&apiv1.ListRoomGroupsResponse{}, "26f276e64a5bb681a54c6ec4"},
		{&apiv1.ListNotificationOccurrencesResponse{}, "5d6bafa2aa4779c4bc9421ad"},
	} {
		root := r.response.ProtoReflect().Descriptor()
		seen := map[protoreflect.FullName]bool{}
		fields := []string{}
		var visit func(protoreflect.MessageDescriptor)
		visit = func(m protoreflect.MessageDescriptor) {
			if seen[m.FullName()] {
				return
			}
			seen[m.FullName()] = true
			for i := 0; i < m.Fields().Len(); i++ {
				f := m.Fields().Get(i)
				fields = append(fields, fmt.Sprintf("%s %d %s %s", f.FullName(), f.Number(), f.Kind(), f.Cardinality()))
				if child := f.Message(); child != nil {
					visit(child)
				}
			}
		}
		visit(root)
		slices.Sort(fields)
		digest := sha256.Sum256([]byte(strings.Join(fields, "\n")))
		if got := fmt.Sprintf("%x", digest[:12]); got != r.reviewed {
			t.Errorf("%s: check changed fields against FDR-045 before accepting %s", root.Name(), got)
		}
	}
}
