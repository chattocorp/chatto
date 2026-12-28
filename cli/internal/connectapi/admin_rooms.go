package connectapi

import (
	"context"
	"sort"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
)

type adminRoomService struct{ api *API }

func (s *adminRoomService) ListRooms(ctx context.Context, req *connect.Request[adminv1.ListRoomsRequest]) (*connect.Response[adminv1.ListRoomsResponse], error) {
	if err := requireSystem(ctx); err != nil {
		return nil, err
	}
	result, info, err := s.api.adminRooms(ctx, req.Msg.GetName(), req.Msg.GetPage())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ListRoomsResponse{
		Rooms: result,
		Page:  info,
	}), nil
}

func (a *API) adminRooms(ctx context.Context, name string, page *apiv1.PageRequest) ([]*apiv1.Room, *apiv1.PageInfo, error) {
	rooms, err := a.core.ListRooms(ctx, core.KindChannel)
	if err != nil {
		return nil, nil, err
	}
	limit, offset := apiPagination(page, 20, 100)
	selected, total, more := adminRoomPage(rooms, name, limit, offset)
	result := make([]*apiv1.Room, 0, len(selected))
	for _, room := range selected {
		result = append(result, apiRoom(room))
	}
	return result, apiPageInfo(total, more), nil
}

// adminRoomPage retains every exact-name match, including archived rooms,
// and applies offsets only after ordering by stable room ID.
func adminRoomPage(rooms []*readmodel.Room, name string, limit, offset int) ([]*readmodel.Room, int, bool) {
	filtered := make([]*readmodel.Room, 0, len(rooms))
	for _, room := range rooms {
		if name == "" || room.GetName() == name {
			filtered = append(filtered, room)
		}
	}
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].GetId() < filtered[j].GetId() })
	return apiSlicePage(filtered, limit, offset)
}
