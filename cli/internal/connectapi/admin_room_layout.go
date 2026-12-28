package connectapi

import (
	"context"
	"errors"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

type adminRoomLayoutService struct {
	api *API
}

func (s *adminRoomLayoutService) GetRoom(ctx context.Context, req *connect.Request[adminv1.GetRoomRequest]) (*connect.Response[adminv1.GetRoomResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	details, err := s.api.core.RoomLayout().GetAdminRoom(ctx, targetActorID(caller), req.Msg.GetRoomId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.GetRoomResponse{
		Room:                       apiRoom(details.Room),
		ViewerCanManageRoom:        details.CanManageRoom,
		ViewerCanManagePermissions: details.CanManagePermissions,
	}), nil
}

func (s *adminRoomLayoutService) GetRoomGroup(ctx context.Context, req *connect.Request[adminv1.GetRoomGroupRequest]) (*connect.Response[adminv1.GetRoomGroupResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	details, err := s.api.core.RoomLayout().GetAdminRoomGroup(ctx, caller.UserID, req.Msg.GetGroupId())
	if err != nil {
		return nil, err
	}
	canCreateRoom, err := s.api.core.CanCreateRoom(ctx, caller.UserID, core.KindChannel, details.Group.GetId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.GetRoomGroupResponse{
		Group: &adminv1.AdminRoomLayoutGroup{
			Id:            details.Group.GetId(),
			Name:          details.Group.GetName(),
			Description:   details.Group.GetDescription(),
			CanCreateRoom: canCreateRoom,
		},
		ViewerCanManageGroup:       details.CanManageGroup,
		ViewerCanManagePermissions: details.CanManagePermissions,
	}), nil
}

func (s *adminRoomLayoutService) GetRoomGroupLayout(ctx context.Context, req *connect.Request[adminv1.GetRoomGroupLayoutRequest]) (*connect.Response[adminv1.GetRoomGroupLayoutResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	layout, err := s.api.core.RoomLayout().GetRoomGroupLayout(ctx, caller.UserID, req.Msg.GetGroupId())
	if err != nil {
		return nil, err
	}
	return roomGroupLayoutResponse(layout)
}

func roomGroupLayoutResponse(layout *core.AdminRoomGroupLayout) (*connect.Response[adminv1.GetRoomGroupLayoutResponse], error) {
	group := apiAdminRoomLayoutGroup(layout.Group, layout.RoomsByID, layout.CanManageRoom)
	if len(group.Items) != len(layout.Group.GetEntries()) {
		return nil, errors.New("incomplete room group layout")
	}
	group.CanCreateRoom = layout.CanCreateRoom
	return connect.NewResponse(&adminv1.GetRoomGroupLayoutResponse{Group: group}), nil
}

func (s *adminRoomLayoutService) ListRoomGroups(ctx context.Context, req *connect.Request[adminv1.ListRoomGroupsRequest]) (*connect.Response[adminv1.ListRoomGroupsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	canManageRooms, err := s.api.core.CanManageAnyRoom(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	if !canManageRooms {
		return nil, core.ErrPermissionDenied
	}

	groups, err := s.getAdminRoomLayoutGroups(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ListRoomGroupsResponse{Groups: groups}), nil
}

func (s *adminRoomLayoutService) CreateRoomGroup(ctx context.Context, req *connect.Request[adminv1.CreateRoomGroupRequest]) (*connect.Response[adminv1.CreateRoomGroupResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	group, err := s.api.core.RoomLayout().AdminCreateRoomGroup(ctx, caller.UserID, req.Msg.GetName(), req.Msg.GetDescription())
	if err != nil {
		return nil, err
	}
	apiGroup, err := s.adminRoomLayoutGroupForViewer(ctx, caller.UserID, group, nil)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.CreateRoomGroupResponse{
		Group: apiGroup,
	}), nil
}

func (s *adminRoomLayoutService) UpdateRoomGroup(ctx context.Context, req *connect.Request[adminv1.UpdateRoomGroupRequest]) (*connect.Response[adminv1.UpdateRoomGroupResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	req.Msg, err = normalizeUpdateMask(req.Msg)
	if err != nil {
		return nil, err
	}

	group, err := s.api.core.RoomLayout().AdminUpdateRoomGroup(ctx, caller.UserID, req.Msg.GetGroupId(), req.Msg.Name, req.Msg.Description)
	if err != nil {
		return nil, err
	}
	roomsByID, err := s.channelRoomsByID(ctx)
	if err != nil {
		return nil, err
	}
	apiGroup, err := s.adminRoomLayoutGroupForViewer(ctx, caller.UserID, group, roomsByID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.UpdateRoomGroupResponse{
		Group: apiGroup,
	}), nil
}

func (s *adminRoomLayoutService) DeleteRoomGroup(ctx context.Context, req *connect.Request[adminv1.DeleteRoomGroupRequest]) (*connect.Response[adminv1.DeleteRoomGroupResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	if err := s.api.core.RoomLayout().AdminDeleteRoomGroup(ctx, caller.UserID, req.Msg.GetGroupId()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.DeleteRoomGroupResponse{}), nil
}

func (s *adminRoomLayoutService) ReorderRoomGroups(ctx context.Context, req *connect.Request[adminv1.ReorderRoomGroupsRequest]) (*connect.Response[adminv1.ReorderRoomGroupsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	if err := s.api.core.RoomLayout().AdminReorderRoomGroups(ctx, caller.UserID, req.Msg.GetOrderedGroupIds()); err != nil {
		return nil, err
	}
	groups, err := s.getAdminRoomLayoutGroups(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ReorderRoomGroupsResponse{Groups: groups}), nil
}

func (s *adminRoomLayoutService) MoveRoomGroup(ctx context.Context, req *connect.Request[adminv1.MoveRoomGroupRequest]) (*connect.Response[adminv1.MoveRoomGroupResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	beforeGroupID := ""
	if req.Msg.BeforeGroupId != nil {
		beforeGroupID = req.Msg.GetBeforeGroupId()
	}
	if err := s.api.core.RoomLayout().AdminMoveRoomGroup(ctx, caller.UserID, req.Msg.GetGroupId(), beforeGroupID); err != nil {
		return nil, err
	}
	groups, err := s.getAdminRoomLayoutGroups(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.MoveRoomGroupResponse{Groups: groups}), nil
}

func (s *adminRoomLayoutService) MoveRoomToGroup(ctx context.Context, req *connect.Request[adminv1.MoveRoomToGroupRequest]) (*connect.Response[adminv1.MoveRoomToGroupResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	moved, err := s.api.core.RoomLayout().AdminMoveRoomToGroup(ctx, caller.UserID, req.Msg.GetRoomId(), req.Msg.GetGroupId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.MoveRoomToGroupResponse{Room: apiRoom(moved)}), nil
}

func (s *adminRoomLayoutService) ReorderSidebarItemsInGroup(ctx context.Context, req *connect.Request[adminv1.ReorderSidebarItemsInGroupRequest]) (*connect.Response[adminv1.ReorderSidebarItemsInGroupResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	group, err := s.api.core.RoomLayout().AdminReorderSidebarItemsInGroup(ctx, caller.UserID, req.Msg.GetGroupId(), adminRoomLayoutItemInputsToCore(req.Msg.GetItems()))
	if err != nil {
		return nil, err
	}
	roomsByID, err := s.channelRoomsByID(ctx)
	if err != nil {
		return nil, err
	}
	apiGroup, err := s.adminRoomLayoutGroupForViewer(ctx, caller.UserID, group, roomsByID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ReorderSidebarItemsInGroupResponse{
		Group: apiGroup,
	}), nil
}

func (s *adminRoomLayoutService) MoveSidebarItem(ctx context.Context, req *connect.Request[adminv1.MoveSidebarItemRequest]) (*connect.Response[adminv1.MoveSidebarItemResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	group, err := s.api.core.RoomLayout().AdminMoveSidebarItem(
		ctx,
		caller.UserID,
		adminRoomLayoutItemInputToCore(req.Msg.GetItem()),
		req.Msg.GetGroupId(),
		adminRoomLayoutItemInputToCore(req.Msg.GetBefore()),
	)
	if err != nil {
		return nil, err
	}
	roomsByID, err := s.channelRoomsByID(ctx)
	if err != nil {
		return nil, err
	}
	apiGroup, err := s.adminRoomLayoutGroupForViewer(ctx, caller.UserID, group, roomsByID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.MoveSidebarItemResponse{
		Group: apiGroup,
	}), nil
}

func (s *adminRoomLayoutService) CreateSidebarLink(ctx context.Context, req *connect.Request[adminv1.CreateSidebarLinkRequest]) (*connect.Response[adminv1.CreateSidebarLinkResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	link, err := s.api.core.RoomLayout().AdminCreateSidebarLink(ctx, caller.UserID, req.Msg.GetGroupId(), req.Msg.GetLabel(), req.Msg.GetUrl())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.CreateSidebarLinkResponse{SidebarLink: apiSidebarLink(link)}), nil
}

func (s *adminRoomLayoutService) UpdateSidebarLink(ctx context.Context, req *connect.Request[adminv1.UpdateSidebarLinkRequest]) (*connect.Response[adminv1.UpdateSidebarLinkResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	req.Msg, err = normalizeUpdateMask(req.Msg)
	if err != nil {
		return nil, err
	}

	link, err := s.api.core.RoomLayout().AdminUpdateSidebarLink(ctx, caller.UserID, req.Msg.GetLinkId(), req.Msg.Label, req.Msg.Url)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.UpdateSidebarLinkResponse{SidebarLink: apiSidebarLink(link)}), nil
}

func (s *adminRoomLayoutService) DeleteSidebarLink(ctx context.Context, req *connect.Request[adminv1.DeleteSidebarLinkRequest]) (*connect.Response[adminv1.DeleteSidebarLinkResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	if err := s.api.core.RoomLayout().AdminDeleteSidebarLink(ctx, caller.UserID, req.Msg.GetLinkId()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.DeleteSidebarLinkResponse{}), nil
}

func (s *adminRoomLayoutService) MoveSidebarLinkToGroup(ctx context.Context, req *connect.Request[adminv1.MoveSidebarLinkToGroupRequest]) (*connect.Response[adminv1.MoveSidebarLinkToGroupResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	link, err := s.api.core.RoomLayout().AdminMoveSidebarLinkToGroup(ctx, caller.UserID, req.Msg.GetLinkId(), req.Msg.GetGroupId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.MoveSidebarLinkToGroupResponse{SidebarLink: apiSidebarLink(link)}), nil
}

func (s *adminRoomLayoutService) getAdminRoomLayoutGroups(ctx context.Context, userID string) ([]*adminv1.AdminRoomLayoutGroup, error) {
	groups, err := s.api.core.ListRoomGroupsOrdered(ctx, core.KindChannel)
	if err != nil {
		return nil, err
	}
	roomsByID, err := s.channelRoomsByID(ctx)
	if err != nil {
		return nil, err
	}
	apiGroups := make([]*adminv1.AdminRoomLayoutGroup, 0, len(groups))
	for _, group := range groups {
		apiGroup, err := s.adminRoomLayoutGroupForViewer(ctx, userID, group, roomsByID)
		if err != nil {
			return nil, err
		}
		apiGroups = append(apiGroups, apiGroup)
	}
	return apiGroups, nil
}

// adminRoomLayoutGroupForViewer keeps capabilities consistent in list and
// mutation responses. The capability is advisory; commands authorize again.
func (s *adminRoomLayoutService) adminRoomLayoutGroupForViewer(ctx context.Context, userID string, group *readmodel.RoomGroup, roomsByID map[string]*readmodel.Room) (*adminv1.AdminRoomLayoutGroup, error) {
	apiGroup := apiAdminRoomLayoutGroup(group, roomsByID, nil)
	canCreateRoom, err := s.api.core.CanCreateRoom(ctx, userID, core.KindChannel, group.GetId())
	if err != nil {
		return nil, err
	}
	apiGroup.CanCreateRoom = canCreateRoom
	return apiGroup, nil
}

func (s *adminRoomLayoutService) channelRoomsByID(ctx context.Context) (map[string]*readmodel.Room, error) {
	rooms, err := s.api.core.ListRooms(ctx, core.KindChannel)
	if err != nil {
		return nil, err
	}
	roomsByID := make(map[string]*readmodel.Room, len(rooms))
	for _, room := range rooms {
		roomsByID[room.GetId()] = room
	}
	return roomsByID, nil
}

func apiAdminRoomLayoutGroup(group *readmodel.RoomGroup, roomsByID map[string]*readmodel.Room, manage map[string]bool) *adminv1.AdminRoomLayoutGroup {
	if group == nil {
		return nil
	}
	apiGroup := &adminv1.AdminRoomLayoutGroup{
		Id:          group.GetId(),
		Name:        group.GetName(),
		Description: group.GetDescription(),
	}
	sidebarLinksByID := make(map[string]*readmodel.SidebarLink, len(group.GetSidebarLinks()))
	for _, link := range group.GetSidebarLinks() {
		sidebarLinksByID[link.GetId()] = link
	}
	for _, entry := range group.GetEntries() {
		switch entry.GetKind() {
		case evtv1.SidebarGroupEntry_ROOM:
			room := roomsByID[entry.GetId()]
			if room == nil {
				continue
			}
			item := &adminv1.AdminRoomLayoutItem{Item: &adminv1.AdminRoomLayoutItem_Room{Room: apiRoom(room)}}
			if allowed, ok := manage[room.Id]; ok {
				item.ViewerCanManageRoom = &allowed
			}
			apiGroup.Items = append(apiGroup.Items, item)
		case evtv1.SidebarGroupEntry_SIDEBAR_LINK:
			link := sidebarLinksByID[entry.GetId()]
			if link == nil {
				continue
			}
			apiGroup.Items = append(apiGroup.Items, &adminv1.AdminRoomLayoutItem{
				Item: &adminv1.AdminRoomLayoutItem_SidebarLink{SidebarLink: apiSidebarLink(link)},
			})
		}
	}
	return apiGroup
}

func adminRoomLayoutItemInputsToCore(items []*adminv1.AdminRoomLayoutItemInput) []*evtv1.SidebarGroupEntry {
	entries := make([]*evtv1.SidebarGroupEntry, 0, len(items))
	for _, item := range items {
		entries = append(entries, adminRoomLayoutItemInputToCore(item))
	}
	return entries
}

func adminRoomLayoutItemInputToCore(item *adminv1.AdminRoomLayoutItemInput) *evtv1.SidebarGroupEntry {
	if item == nil {
		return nil
	}
	switch target := item.GetItem().(type) {
	case *adminv1.AdminRoomLayoutItemInput_RoomId:
		return &evtv1.SidebarGroupEntry{Kind: evtv1.SidebarGroupEntry_ROOM, Id: target.RoomId}
	case *adminv1.AdminRoomLayoutItemInput_SidebarLinkId:
		return &evtv1.SidebarGroupEntry{Kind: evtv1.SidebarGroupEntry_SIDEBAR_LINK, Id: target.SidebarLinkId}
	default:
		return &evtv1.SidebarGroupEntry{}
	}
}
