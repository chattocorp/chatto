package connectapi

import (
	"context"
	"slices"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type roomDirectoryService struct {
	api *API
}

func (s *roomDirectoryService) ListRooms(ctx context.Context, req *connect.Request[apiv1.ListRoomsRequest]) (*connect.Response[apiv1.ListRoomsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	archiveFilter, err := coreRoomArchiveFilter(req.Msg.GetArchiveFilter())
	if err != nil {
		return nil, err
	}

	limit, offset := apiPagination(req.Msg.GetPage(), 50, 100)
	page, err := s.api.core.RoomDirectoryReads().ListRoomsPage(ctx, caller.UserID, core.RoomDirectoryListOptions{
		IncludeChannels: roomDirectoryScopeIncludesChannels(req.Msg.GetScope()),
		IncludeDMs:      roomDirectoryScopeIncludesDMs(req.Msg.GetScope()),
		IncludeEmptyDMs: true,
		ArchiveFilter:   archiveFilter,
	}, limit, offset)
	if err != nil {
		return nil, err
	}

	apiRooms := make([]*apiv1.RoomWithViewerState, 0, len(page.Rooms))
	for _, room := range page.Rooms {
		apiRoom, err := s.api.apiRoomWithViewerState(ctx, caller.UserID, room)
		if err != nil {
			return nil, err
		}
		apiRooms = append(apiRooms, apiRoom)
	}

	return connect.NewResponse(&apiv1.ListRoomsResponse{Rooms: apiRooms, Page: apiPageInfo(page.TotalCount, page.HasMore)}), nil
}

func coreRoomArchiveFilter(filter apiv1.RoomArchiveFilter) (core.RoomArchiveFilter, error) {
	switch filter {
	case apiv1.RoomArchiveFilter_ROOM_ARCHIVE_FILTER_UNSPECIFIED, apiv1.RoomArchiveFilter_ROOM_ARCHIVE_FILTER_ACTIVE:
		return core.RoomArchiveActive, nil
	case apiv1.RoomArchiveFilter_ROOM_ARCHIVE_FILTER_ARCHIVED:
		return core.RoomArchiveArchived, nil
	case apiv1.RoomArchiveFilter_ROOM_ARCHIVE_FILTER_ALL:
		return core.RoomArchiveAll, nil
	default:
		return 0, core.ErrInvalidArgument
	}
}

func (s *roomDirectoryService) ListRoomGroups(ctx context.Context, req *connect.Request[apiv1.ListRoomGroupsRequest]) (*connect.Response[apiv1.ListRoomGroupsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	groups, err := s.api.core.RoomDirectoryReads().ListRoomGroups(ctx, caller.UserID, core.RoomDirectoryGroupOptions{})
	if err != nil {
		return nil, err
	}

	apiGroups := make([]*apiv1.RoomGroup, 0, len(groups))
	for _, group := range groups {
		apiGroups = append(apiGroups, apiRoomGroup(group))
	}
	return connect.NewResponse(&apiv1.ListRoomGroupsResponse{Groups: apiGroups}), nil
}

func (s *roomDirectoryService) GetRoomGroup(ctx context.Context, req *connect.Request[apiv1.GetRoomGroupRequest]) (*connect.Response[apiv1.GetRoomGroupResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	group, err := s.api.core.RoomDirectoryReads().GetRoomGroup(ctx, caller.UserID, req.Msg.GetGroupId(), core.RoomDirectoryGroupOptions{})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.GetRoomGroupResponse{Group: apiRoomGroup(group)}), nil
}

func (s *roomDirectoryService) BatchGetRoomGroups(ctx context.Context, req *connect.Request[apiv1.BatchGetRoomGroupsRequest]) (*connect.Response[apiv1.BatchGetRoomGroupsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	groups, err := s.api.core.RoomDirectoryReads().BatchGetRoomGroups(ctx, caller.UserID, req.Msg.GetGroupIds(), core.RoomDirectoryGroupOptions{})
	if err != nil {
		return nil, err
	}

	apiGroups := make([]*apiv1.RoomGroup, 0, len(groups))
	for _, group := range groups {
		apiGroups = append(apiGroups, apiRoomGroup(group))
	}
	return connect.NewResponse(&apiv1.BatchGetRoomGroupsResponse{Groups: apiGroups}), nil
}

func (s *roomDirectoryService) GetRoom(ctx context.Context, req *connect.Request[apiv1.GetRoomRequest]) (*connect.Response[apiv1.GetRoomResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	room, err := s.api.core.RoomDirectoryReads().GetRoom(ctx, caller.UserID, req.Msg.GetRoomId())
	if err != nil {
		return nil, err
	}
	apiRoom, err := s.api.apiRoomWithViewerState(ctx, caller.UserID, room)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.GetRoomResponse{Room: apiRoom}), nil
}

func (s *roomDirectoryService) BatchGetRooms(ctx context.Context, req *connect.Request[apiv1.BatchGetRoomsRequest]) (*connect.Response[apiv1.BatchGetRoomsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	rooms, err := s.api.core.RoomDirectoryReads().BatchGetRooms(ctx, caller.UserID, req.Msg.GetRoomIds())
	if err != nil {
		return nil, err
	}

	apiRooms := make([]*apiv1.RoomWithViewerState, 0, len(rooms))
	for _, room := range rooms {
		apiRoom, err := s.api.apiRoomWithViewerState(ctx, caller.UserID, room)
		if err != nil {
			return nil, err
		}
		apiRooms = append(apiRooms, apiRoom)
	}
	return connect.NewResponse(&apiv1.BatchGetRoomsResponse{Rooms: apiRooms}), nil
}

func apiRoomWithViewerState(room *core.DirectoryRoom) *apiv1.RoomWithViewerState {
	if room == nil {
		return nil
	}
	state := room.ViewerState
	viewerState := &apiv1.RoomViewerState{
		IsMember:        state.IsMember,
		HasUnread:       state.HasUnread,
		CanRejoin:       &state.CanRejoin,
		CanShareHistory: state.CanShareHistory,
		Permissions: permissionGrants(
			permissionGrant(core.PermCallStart, state.CallPermissions.Start),
			permissionGrant(core.PermCallJoin, state.CallPermissions.Join),
			permissionGrant(core.PermCallVoice, state.CallPermissions.Voice),
			permissionGrant(core.PermCallCamera, state.CallPermissions.Camera),
			permissionGrant(core.PermCallScreenShare, state.CallPermissions.ScreenShare),

			permissionGrant(core.PermRoomList, state.CanListRoom),
			permissionGrant(core.PermRoomJoin, state.CanJoinRoom),
			permissionGrant(core.PermRoomInvite, state.CanInvite),
			permissionGrant(core.PermMessageRead, state.CanReadMessages),
			permissionGrant(core.PermMessageReadInteractions, state.CanReadInteractions),
			permissionGrant(core.PermMessagePost, state.CanPostMessage),
			permissionGrant(core.PermMessagePostInThread, state.CanPostInThread),
			permissionGrant(core.PermMessagePostInInteractions, state.CanPostInteractions),
			permissionGrant(core.PermMessageAttach, state.CanAttach),
			permissionGrant(core.PermMessageReact, state.CanReact),
			permissionGrant(core.PermMessageEcho, state.CanEchoMessage),
			permissionGrant(core.PermMessagePin, state.CanPinMessages),
			permissionGrant(core.PermRoomManageNotice, state.CanManageNotice),
			permissionGrant(core.PermMessageManage, state.CanManageOthersMessage),
			permissionGrant(core.PermRoomManage, state.CanManageRoom),
			permissionGrant(core.PermRoomMemberRemove, state.CanBanRoomMembers),
		),
	}
	if state.Invitation != nil {
		viewerState.Invitation = apiRoomInvitation(*state.Invitation, state.CanAcceptInvitation)
	}
	if !state.SlowModeNextPostAt.IsZero() {
		viewerState.SlowModeNextPostAt = timestamppb.New(state.SlowModeNextPostAt)
	}
	result := &apiv1.RoomWithViewerState{
		Room:        apiRoom(room.Room),
		ViewerState: viewerState,
	}
	if !room.LastMessageAt.IsZero() {
		result.LastMessageAt = timestamppb.New(room.LastMessageAt)
	}
	if !room.LastRootMessageAt.IsZero() {
		result.LastRootMessageAt = timestamppb.New(room.LastRootMessageAt)
	}
	return result
}

// privateRoomLabelMemberLimit is the maximum number of member IDs that a
// private room without a name lists for its label. It is the DM participant
// limit, so a label never names more people than a group DM does.
const privateRoomLabelMemberLimit = core.MaxDMParticipants

// apiRoomWithViewerState returns the canonical public room resource. DM
// participant IDs and history state are part of this resource in every API
// that returns it. A private channel without a name also lists up to
// privateRoomLabelMemberLimit active members for its members, so clients can
// make a label from them. Member IDs are sorted, so that the label does not
// change order between reads.
func (a *API) apiRoomWithViewerState(ctx context.Context, userID string, room *core.DirectoryRoom) (*apiv1.RoomWithViewerState, error) {
	result := apiRoomWithViewerState(room)
	if room == nil || room.Room == nil || !room.ViewerState.IsMember {
		return result, nil
	}
	if core.KindOfRoom(room.Room) != core.KindDM {
		if !room.Room.Private || room.Room.GetName() != "" {
			return result, nil
		}
		// Deleted accounts are left out, because the label names only
		// people who can still take part.
		memberIDs, err := a.core.RoomMemberships().ListActiveRoomMemberIDs(ctx, userID, room.Room.GetId())
		if err != nil {
			return nil, err
		}
		slices.Sort(memberIDs)
		result.MemberUserIds = memberIDs[:min(len(memberIDs), privateRoomLabelMemberLimit)]
		return result, nil
	}

	exists := !room.LastRootMessageAt.IsZero()
	result.HasMessageHistory = &exists

	// DM participants include deleted accounts; clients show them as deleted
	// users.
	var err error
	result.MemberUserIds, err = a.core.RoomMemberships().ListRoomMemberIDsForList(ctx, userID, room.Room.GetId())
	if err != nil {
		return nil, err
	}
	slices.Sort(result.MemberUserIds)
	return result, nil
}

func apiRoomGroup(group *core.DirectoryRoomGroup) *apiv1.RoomGroup {
	if group == nil || group.Group == nil {
		return nil
	}
	apiGroup := &apiv1.RoomGroup{
		Id:          group.Group.GetId(),
		Name:        group.Group.GetName(),
		Description: group.Group.GetDescription(),
		ViewerState: &apiv1.RoomGroupViewerState{
			Permissions: permissionGrants(
				permissionGrant(core.PermRoomCreate, group.ViewerState.CanCreateRoom),
				permissionGrant(core.PermRoomManage, group.ViewerState.CanManageRoomGroup),
			),
		},
	}
	for _, item := range group.Items {
		switch {
		case item.Room != nil:
			apiGroup.Items = append(apiGroup.Items, &apiv1.RoomGroupItem{
				Item: &apiv1.RoomGroupItem_Room{Room: apiRoomWithViewerState(item.Room)},
			})
		case item.SidebarLink != nil:
			apiGroup.Items = append(apiGroup.Items, &apiv1.RoomGroupItem{
				Item: &apiv1.RoomGroupItem_SidebarLink{SidebarLink: apiSidebarLink(item.SidebarLink)},
			})
		}
	}
	return apiGroup
}

func permissionGrant(permission core.Permission, granted bool) *apiv1.PermissionGrant {
	return &apiv1.PermissionGrant{
		Permission: string(permission),
		Granted:    granted,
	}
}

func permissionGrants(grants ...*apiv1.PermissionGrant) []*apiv1.PermissionGrant {
	return grants
}

func roomDirectoryScopeIncludesChannels(scope apiv1.RoomDirectoryScope) bool {
	return scope == apiv1.RoomDirectoryScope_ROOM_DIRECTORY_SCOPE_UNSPECIFIED ||
		scope == apiv1.RoomDirectoryScope_ROOM_DIRECTORY_SCOPE_ALL ||
		scope == apiv1.RoomDirectoryScope_ROOM_DIRECTORY_SCOPE_CHANNELS
}

func roomDirectoryScopeIncludesDMs(scope apiv1.RoomDirectoryScope) bool {
	return scope == apiv1.RoomDirectoryScope_ROOM_DIRECTORY_SCOPE_UNSPECIFIED ||
		scope == apiv1.RoomDirectoryScope_ROOM_DIRECTORY_SCOPE_ALL ||
		scope == apiv1.RoomDirectoryScope_ROOM_DIRECTORY_SCOPE_DMS
}

func apiSidebarLink(link *readmodel.SidebarLink) *apiv1.SidebarLink {
	if link == nil {
		return nil
	}
	return &apiv1.SidebarLink{
		Id:    link.GetId(),
		Label: link.GetLabel(),
		Url:   link.GetUrl(),
	}
}
