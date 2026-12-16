package connectapi

import (
	"context"

	"connectrpc.com/connect"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// MarkServerAsRead updates only the authenticated caller's read state.
func (s *roomService) MarkServerAsRead(ctx context.Context, _ *connect.Request[apiv1.MarkServerAsReadRequest]) (*connect.Response[apiv1.MarkServerAsReadResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.api.core.ReadState().MarkServerAsRead(ctx, caller.UserID); err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.MarkServerAsReadResponse{}), nil
}

func (s *roomService) MarkRoomAsRead(ctx context.Context, req *connect.Request[apiv1.MarkRoomAsReadRequest]) (*connect.Response[apiv1.MarkRoomAsReadResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	result, err := s.api.core.ReadState().MarkRoomAsReadWithThreads(ctx, caller.UserID, req.Msg.RoomId, req.Msg.UpToEventId, req.Msg.IncludeThreads)
	if err != nil {
		return nil, err
	}

	resp := &apiv1.MarkRoomAsReadResponse{}
	if !result.LastReadAt.IsZero() {
		resp.LastReadAt = timestamppb.New(result.LastReadAt)
	}
	if !result.PreviousLastReadAt.IsZero() {
		resp.PreviousLastReadAt = timestamppb.New(result.PreviousLastReadAt)
	}
	return connect.NewResponse(resp), nil
}

func (s *threadService) MarkThreadAsRead(ctx context.Context, req *connect.Request[apiv1.MarkThreadAsReadRequest]) (*connect.Response[apiv1.MarkThreadAsReadResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	result, err := s.api.core.ReadState().MarkThreadAsRead(ctx, caller.UserID, req.Msg.RoomId, req.Msg.ThreadRootEventId, req.Msg.UpToEventId)
	if err != nil {
		return nil, err
	}

	resp := &apiv1.MarkThreadAsReadResponse{}
	if !result.LastReadAt.IsZero() {
		resp.LastReadAt = timestamppb.New(result.LastReadAt)
	}
	if !result.PreviousLastReadAt.IsZero() {
		resp.PreviousLastReadAt = timestamppb.New(result.PreviousLastReadAt)
	}
	return connect.NewResponse(resp), nil
}
