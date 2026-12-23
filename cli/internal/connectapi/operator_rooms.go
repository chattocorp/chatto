package connectapi

import (
	"context"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	operatorv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/operator/v1"
)

type operatorRoomService struct {
	api *API
}

func (s *operatorRoomService) ListRooms(ctx context.Context, req *connect.Request[operatorv1.ListRoomsRequest]) (*connect.Response[operatorv1.ListRoomsResponse], error) {
	result, info, err := s.api.adminRooms(ctx, req.Msg.GetName(), req.Msg.GetPage())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&operatorv1.ListRoomsResponse{
		Rooms: result,
		Page:  info,
	}), nil
}

func (s *operatorRoomService) CreateRoom(ctx context.Context, req *connect.Request[operatorv1.CreateRoomRequest]) (*connect.Response[operatorv1.CreateRoomResponse], error) {
	if err := core.ValidateRoomName(req.Msg.GetName()); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := core.ValidateRoomDescription(req.Msg.GetDescription()); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	var room *readmodel.Room
	var err error
	if req.Msg.GetOperationKey() != "" {
		room, err = s.api.core.CreateHistoricalOperatorRoom(ctx, req.Msg.GetOperationKey(), req.Msg.GetGroupId(), req.Msg.GetName(), req.Msg.GetDescription())
	} else {
		room, err = s.api.core.CreateRoom(ctx, core.SystemActorID, core.KindChannel, req.Msg.GetGroupId(), req.Msg.GetName(), req.Msg.GetDescription())
	}
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&operatorv1.CreateRoomResponse{Room: apiRoom(room)}), nil
}

func (s *operatorRoomService) AddMember(ctx context.Context, req *connect.Request[operatorv1.AddMemberRequest]) (*connect.Response[operatorv1.AddMemberResponse], error) {
	if req.Msg.GetRoomId() == "" || req.Msg.GetUserId() == "" {
		return nil, invalidArgument("room_id and user_id are required")
	}
	membership, err := s.api.core.AddMember(ctx, core.SystemActorID, core.KindChannel, req.Msg.GetRoomId(), req.Msg.GetUserId())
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
	return connect.NewResponse(&operatorv1.AddMemberResponse{RoomId: membership.GetRoomId(), Member: member}), nil
}
