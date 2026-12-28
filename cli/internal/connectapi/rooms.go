package connectapi

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type roomService struct {
	api *API
}

const (
	defaultRoomSuspensionListLimit = 50
	maxRoomSuspensionListLimit     = 100
)

func (s *roomService) CreateRoom(ctx context.Context, req *connect.Request[apiv1.CreateRoomRequest]) (*connect.Response[apiv1.CreateRoomResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}

	threadingMode, err := coreRoomThreadingMode(req.Msg.GetThreadingMode(), true)
	if err != nil {
		return nil, err
	}
	room, err := s.api.core.RoomCommands().CreateRoom(ctx, core.RoomCreateInput{
		ActorID:       targetActorID(caller),
		GroupID:       req.Msg.GroupId,
		Name:          req.Msg.Name,
		Description:   req.Msg.Description,
		Universal:     req.Msg.Universal,
		Private:       req.Msg.Private,
		ThreadingMode: threadingMode,
		Format:        evtv1.RoomFormat(req.Msg.GetFormat()),
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.CreateRoomResponse{Room: apiRoom(room)}), nil
}

func (s *roomService) UpdateRoom(ctx context.Context, req *connect.Request[apiv1.UpdateRoomRequest]) (*connect.Response[apiv1.UpdateRoomResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	req.Msg, err = normalizeUpdateMask(req.Msg)
	if err != nil {
		return nil, err
	}

	var threadingMode *evtv1.RoomThreadingMode
	if req.Msg.ThreadingMode != nil {
		value, conversionErr := coreRoomThreadingMode(*req.Msg.ThreadingMode, false)
		if conversionErr != nil {
			return nil, conversionErr
		}
		threadingMode = &value
	}
	var format *evtv1.RoomFormat
	if req.Msg.Format != nil {
		format = new(evtv1.RoomFormat(*req.Msg.Format))
	}
	room, err := s.api.core.RoomCommands().UpdateRoom(ctx, core.RoomUpdateInput{
		ActorID:               caller.UserID,
		RoomID:                req.Msg.RoomId,
		Name:                  req.Msg.Name,
		Description:           req.Msg.Description,
		Universal:             req.Msg.Universal,
		SlowModeSeconds:       req.Msg.SlowModeSeconds,
		ThreadSlowModeSeconds: req.Msg.ThreadSlowModeSeconds,
		ThreadingMode:         threadingMode,
		DefaultRoom:           req.Msg.DefaultRoom,
		ShowMembershipEvents:  req.Msg.ShowMembershipEvents,
		Format:                format,
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.UpdateRoomResponse{Room: apiRoom(room)}), nil
}

func (s *roomService) ArchiveRoom(ctx context.Context, req *connect.Request[apiv1.ArchiveRoomRequest]) (*connect.Response[apiv1.ArchiveRoomResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	room, err := s.api.core.RoomCommands().ArchiveRoom(ctx, core.RoomIDInput{
		ActorID: caller.UserID,
		RoomID:  req.Msg.RoomId,
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.ArchiveRoomResponse{Room: apiRoom(room)}), nil
}

func (s *roomService) UnarchiveRoom(ctx context.Context, req *connect.Request[apiv1.UnarchiveRoomRequest]) (*connect.Response[apiv1.UnarchiveRoomResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	room, err := s.api.core.RoomCommands().UnarchiveRoom(ctx, core.RoomIDInput{
		ActorID: caller.UserID,
		RoomID:  req.Msg.RoomId,
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.UnarchiveRoomResponse{Room: apiRoom(room)}), nil
}

func (s *roomService) JoinRoom(ctx context.Context, req *connect.Request[apiv1.JoinRoomRequest]) (*connect.Response[apiv1.JoinRoomResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	room, err := s.api.core.RoomCommands().JoinRoom(ctx, core.RoomIDInput{
		ActorID: caller.UserID,
		RoomID:  req.Msg.RoomId,
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.JoinRoomResponse{Room: apiRoom(room)}), nil
}

func (s *roomService) JoinRoomGroup(ctx context.Context, req *connect.Request[apiv1.JoinRoomGroupRequest]) (*connect.Response[apiv1.JoinRoomGroupResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	joined, err := s.api.core.RoomCommands().JoinGroup(ctx, caller.UserID, req.Msg.GetGroupId())
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&apiv1.JoinRoomGroupResponse{JoinedRoomIds: joined}), nil
}

func (s *roomService) StartDM(ctx context.Context, req *connect.Request[apiv1.StartDMRequest]) (*connect.Response[apiv1.StartDMResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	room, _, err := s.api.core.RoomCommands().StartDM(ctx, core.RoomStartDMInput{
		ActorID:        caller.UserID,
		ParticipantIDs: req.Msg.ParticipantIds,
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.StartDMResponse{Room: apiRoom(room)}), nil
}

func (s *roomService) LeaveRoom(ctx context.Context, req *connect.Request[apiv1.LeaveRoomRequest]) (*connect.Response[apiv1.LeaveRoomResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.api.core.RoomCommands().LeaveRoom(ctx, core.RoomIDInput{
		ActorID: caller.UserID,
		RoomID:  req.Msg.RoomId,
	}); err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.LeaveRoomResponse{}), nil
}

func (s *roomService) AddMember(ctx context.Context, req *connect.Request[apiv1.AddMemberRequest]) (*connect.Response[apiv1.AddMemberResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	membership, err := s.api.core.RoomCommands().AddMember(ctx, core.RoomUserInput{
		ActorID:        targetActorID(caller),
		RoomID:         req.Msg.RoomId,
		UserID:         req.Msg.UserId,
		IncludeHistory: req.Msg.GetIncludeHistory(),
	})
	if err != nil {
		return nil, err
	}

	user, err := s.api.core.GetUser(ctx, membership.GetUserId())
	if err != nil {
		return nil, err
	}
	member, err := directoryMember(ctx, s.api, user, nil)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.AddMemberResponse{Member: member}), nil
}

func (s *roomService) RemoveMember(ctx context.Context, req *connect.Request[apiv1.RemoveMemberRequest]) (*connect.Response[apiv1.RemoveMemberResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	removed, err := s.api.core.RoomCommands().RemoveMember(ctx, core.RoomUserInput{
		ActorID: caller.UserID,
		RoomID:  req.Msg.RoomId,
		UserID:  req.Msg.UserId,
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.RemoveMemberResponse{Removed: removed}), nil
}

func (s *roomService) ListSuspensions(ctx context.Context, req *connect.Request[apiv1.ListSuspensionsRequest]) (*connect.Response[apiv1.ListSuspensionsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	var roomID *string
	if req.Msg.GetRoomId() != "" {
		value := req.Msg.GetRoomId()
		roomID = &value
	}
	bans, err := s.api.core.RoomCommands().ListActiveRoomSuspensions(ctx, core.RoomBanListInput{
		ActorID: caller.UserID,
		RoomID:  roomID,
	})
	if err != nil {
		return nil, err
	}

	limit, offset := apiPagination(req.Msg.GetPage(), defaultRoomSuspensionListLimit, maxRoomSuspensionListLimit)
	page, totalCount, hasMore := apiSlicePage(bans, limit, offset)

	out := make([]*apiv1.RoomSuspension, 0, len(page))
	for _, ban := range page {
		apiBan, err := s.apiRoomSuspension(ctx, ban)
		if err != nil {
			return nil, err
		}
		out = append(out, apiBan)
	}
	return connect.NewResponse(&apiv1.ListSuspensionsResponse{
		Suspensions: out,
		Page:        apiPageInfo(totalCount, hasMore),
	}), nil
}

func (s *roomService) RefreshTypingIndicator(ctx context.Context, req *connect.Request[apiv1.RefreshTypingIndicatorRequest]) (*connect.Response[apiv1.RefreshTypingIndicatorResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	var threadRootEventID *string
	if req.Msg.ThreadRootEventId != "" {
		threadRootEventID = &req.Msg.ThreadRootEventId
	}
	if err := s.api.core.Messages().SendTypingIndicator(ctx, core.TypingIndicatorInput{
		ActorID:           caller.UserID,
		RoomID:            req.Msg.RoomId,
		ThreadRootEventID: threadRootEventID,
	}); err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.RefreshTypingIndicatorResponse{}), nil
}

func (s *roomService) RemoveUser(ctx context.Context, req *connect.Request[apiv1.RemoveUserRequest]) (*connect.Response[apiv1.RemoveUserResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	var expiresAt *time.Time
	suspension := false
	switch selected := req.Msg.GetSuspension().(type) {
	case *apiv1.RemoveUserRequest_SuspensionExpiresAt:
		if selected.SuspensionExpiresAt == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("suspension expiry is required"))
		}
		t := selected.SuspensionExpiresAt.AsTime()
		expiresAt = &t
		suspension = true
	case *apiv1.RemoveUserRequest_SuspendIndefinitely:
		if !selected.SuspendIndefinitely {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("suspend_indefinitely must be true"))
		}
		suspension = true
	}

	if err := s.api.core.RoomCommands().RemoveUser(ctx, core.RoomRemoveUserInput{
		ActorID:    caller.UserID,
		RoomID:     req.Msg.RoomId,
		UserID:     req.Msg.UserId,
		Reason:     req.Msg.Reason,
		Suspension: suspension,
		ExpiresAt:  expiresAt,
	}); err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.RemoveUserResponse{}), nil
}

func (s *roomService) LiftSuspension(ctx context.Context, req *connect.Request[apiv1.LiftSuspensionRequest]) (*connect.Response[apiv1.LiftSuspensionResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.api.core.RoomCommands().LiftSuspension(ctx, core.RoomUnbanInput{
		ActorID: caller.UserID,
		RoomID:  req.Msg.RoomId,
		UserID:  req.Msg.UserId,
		Reason:  req.Msg.Reason,
	}); err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.LiftSuspensionResponse{}), nil
}

func (s *roomService) apiRoomSuspension(ctx context.Context, ban core.RoomBan) (*apiv1.RoomSuspension, error) {
	var expiresAt *timestamppb.Timestamp
	if ban.ExpiresAt != nil {
		expiresAt = timestamppb.New(*ban.ExpiresAt)
	}
	out := &apiv1.RoomSuspension{
		Id:          ban.EventID,
		RoomId:      ban.RoomID,
		UserId:      ban.UserID,
		ModeratorId: ban.ModeratorID,
		Reason:      ban.Reason,
		CreatedAt:   timestamppb.New(ban.CreatedAt),
		ExpiresAt:   expiresAt,
	}

	room, err := s.api.core.GetRoom(ctx, core.KindChannel, ban.RoomID)
	if err != nil {
		if !errors.Is(err, core.ErrNotFound) {
			return nil, err
		}
	} else {
		out.Room = apiRoom(room)
	}

	user, err := s.api.core.GetUser(ctx, ban.UserID)
	if err != nil {
		if !errors.Is(err, core.ErrNotFound) {
			return nil, err
		}
	} else {
		apiUser, err := directoryMember(ctx, s.api, user, nil)
		if err != nil {
			return nil, err
		}
		out.User = apiUser
	}

	moderator, err := s.api.core.GetUser(ctx, ban.ModeratorID)
	if err != nil {
		if !errors.Is(err, core.ErrNotFound) {
			return nil, err
		}
	} else {
		apiModerator, err := directoryMember(ctx, s.api, moderator, nil)
		if err != nil {
			return nil, err
		}
		out.Moderator = apiModerator
	}

	return out, nil
}

func apiRoom(room *readmodel.Room) *apiv1.Room {
	if room == nil {
		return nil
	}
	return &apiv1.Room{
		CreatedAt:             room.GetCreatedAt(),
		Id:                    room.Id,
		Kind:                  APIRoomKind(room.Kind),
		Name:                  room.Name,
		Description:           room.Description,
		Archived:              room.Archived,
		GroupId:               room.GroupId,
		Universal:             room.Universal,
		Private:               room.Private,
		SlowModeSeconds:       room.SlowModeSeconds,
		ThreadSlowModeSeconds: new(core.EffectiveThreadSlowModeSeconds(room)),
		ThreadingMode:         apiRoomThreadingMode(room),
		DefaultRoom:           new(room.DefaultRoom),
		ShowMembershipEvents:  new(room.ShowMembershipEvents),
		Format:                APIRoomFormat(room.Format),
	}
}

// APIRoomFormat maps the durable channel format to the public API.
func APIRoomFormat(format evtv1.RoomFormat) apiv1.RoomFormat {
	return apiv1.RoomFormat(format)
}

func coreRoomThreadingMode(mode apiv1.RoomThreadingMode, allowUnspecified bool) (evtv1.RoomThreadingMode, error) {
	switch mode {
	case apiv1.RoomThreadingMode_ROOM_THREADING_MODE_UNSPECIFIED:
		if allowUnspecified {
			return evtv1.RoomThreadingMode_ROOM_THREADING_MODE_UNSPECIFIED, nil
		}
	case apiv1.RoomThreadingMode_ROOM_THREADING_MODE_REQUIRED:
		return evtv1.RoomThreadingMode_ROOM_THREADING_MODE_REQUIRED, nil
	case apiv1.RoomThreadingMode_ROOM_THREADING_MODE_ENCOURAGED:
		return evtv1.RoomThreadingMode_ROOM_THREADING_MODE_ENCOURAGED, nil
	case apiv1.RoomThreadingMode_ROOM_THREADING_MODE_ENABLED:
		return evtv1.RoomThreadingMode_ROOM_THREADING_MODE_ENABLED, nil
	case apiv1.RoomThreadingMode_ROOM_THREADING_MODE_DISABLED:
		return evtv1.RoomThreadingMode_ROOM_THREADING_MODE_DISABLED, nil
	}
	return evtv1.RoomThreadingMode_ROOM_THREADING_MODE_UNSPECIFIED, fmt.Errorf("%w: invalid room threading mode", core.ErrInvalidArgument)
}

func apiRoomThreadingMode(room *readmodel.Room) apiv1.RoomThreadingMode {
	return APIRoomThreadingModeValue(core.EffectiveRoomThreadingMode(room))
}

// APIRoomThreadingModeValue maps a stored room threading mode to its public API
// value. An unknown stored value maps to UNSPECIFIED.
func APIRoomThreadingModeValue(mode evtv1.RoomThreadingMode) apiv1.RoomThreadingMode {
	switch mode {
	case evtv1.RoomThreadingMode_ROOM_THREADING_MODE_REQUIRED:
		return apiv1.RoomThreadingMode_ROOM_THREADING_MODE_REQUIRED
	case evtv1.RoomThreadingMode_ROOM_THREADING_MODE_ENCOURAGED:
		return apiv1.RoomThreadingMode_ROOM_THREADING_MODE_ENCOURAGED
	case evtv1.RoomThreadingMode_ROOM_THREADING_MODE_ENABLED:
		return apiv1.RoomThreadingMode_ROOM_THREADING_MODE_ENABLED
	case evtv1.RoomThreadingMode_ROOM_THREADING_MODE_DISABLED:
		return apiv1.RoomThreadingMode_ROOM_THREADING_MODE_DISABLED
	default:
		return apiv1.RoomThreadingMode_ROOM_THREADING_MODE_UNSPECIFIED
	}
}

func apiRoomThreadingModeChangeValue(mode evtv1.RoomThreadingMode) apiv1.RoomThreadingMode {
	if !core.IsValidRoomThreadingMode(mode) {
		return apiv1.RoomThreadingMode_ROOM_THREADING_MODE_DISABLED
	}
	return APIRoomThreadingModeValue(mode)
}

func apiRoomSummary(room *readmodel.Room) *apiv1.RoomSummary {
	if room == nil {
		return nil
	}
	return &apiv1.RoomSummary{
		Id:   room.GetId(),
		Kind: APIRoomKind(room.GetKind()),
		Name: room.GetName(),
	}
}

// APIRoomKind maps a stored room kind to its public API value. An unknown
// stored value maps to UNSPECIFIED.
func APIRoomKind(kind evtv1.RoomKind) apiv1.RoomKind {
	switch kind {
	case evtv1.RoomKind_ROOM_KIND_CHANNEL:
		return apiv1.RoomKind_ROOM_KIND_CHANNEL
	case evtv1.RoomKind_ROOM_KIND_DM:
		return apiv1.RoomKind_ROOM_KIND_DM
	default:
		return apiv1.RoomKind_ROOM_KIND_UNSPECIFIED
	}
}
