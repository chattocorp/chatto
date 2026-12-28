package connectapi

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
)

func (s *adminRoomLayoutService) ListRooms(ctx context.Context, req *connect.Request[adminv1.ListRoomsRequest]) (*connect.Response[adminv1.ListRoomsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	rooms, err := s.api.core.ListRooms(ctx, core.KindChannel)
	if err != nil {
		return nil, err
	}
	visible := rooms[:0:0]
	for _, room := range rooms {
		if req.Msg.Name != "" && room.GetName() != req.Msg.Name {
			continue
		}
		_, err := s.api.core.RoomLayout().GetAdminRoom(ctx, caller.UserID, room.GetId())
		if errors.Is(err, core.ErrPermissionDenied) || errors.Is(err, core.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		visible = append(visible, room)
	}
	limit, offset := apiPagination(req.Msg.GetPage(), 20, 100)
	selected, total, more := adminRoomPage(visible, "", limit, offset)
	result := make([]*apiv1.Room, 0, len(selected))
	for _, room := range selected {
		result = append(result, apiRoom(room))
	}
	return connect.NewResponse(&adminv1.ListRoomsResponse{Rooms: result, Page: apiPageInfo(total, more)}), nil
}
