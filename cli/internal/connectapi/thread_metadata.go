package connectapi

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/parallel"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
)

// UpdateThread changes thread metadata. The title is the only editable field.
func (s *threadService) UpdateThread(ctx context.Context, req *connect.Request[apiv1.UpdateThreadRequest]) (*connect.Response[apiv1.UpdateThreadResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	req.Msg, err = normalizeUpdateMask(req.Msg)
	if err != nil {
		return nil, err
	}
	if req.Msg.Title == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("provide at least one thread field to update"))
	}
	if err := s.api.core.UpdateThreadTitle(ctx, caller.UserID, req.Msg.RoomId, req.Msg.ThreadRootEventId, req.Msg.GetTitle()); err != nil {
		return nil, err
	}
	room, err := s.api.core.FindRoomByID(ctx, req.Msg.RoomId)
	if err != nil {
		return nil, err
	}
	kind := core.KindOfRoom(room)
	root, err := s.api.core.GetRoomEventByEventID(ctx, kind, req.Msg.RoomId, req.Msg.ThreadRootEventId)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, core.ErrMessageNotFound
	}
	apiEvent, err := (&messageService{api: s.api}).hydratePostedEvent(ctx, caller.UserID, kind, root)
	if err != nil {
		return nil, err
	}
	thread := messageFromTimelineEvent(apiEvent).GetThread()
	if thread == nil {
		return nil, core.ErrMessageNotFound
	}
	return connect.NewResponse(&apiv1.UpdateThreadResponse{Thread: thread}), nil
}

// ListRoomThreads lists the established threads of one room as root messages.
func (s *threadService) ListRoomThreads(ctx context.Context, req *connect.Request[apiv1.ListRoomThreadsRequest]) (*connect.Response[apiv1.ListRoomThreadsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	limit, offset := apiPagination(req.Msg.GetPage(), defaultFollowedThreadLimit, maxFollowedThreadLimit)
	page, err := s.api.core.ListRoomThreads(ctx, caller.UserID, req.Msg.RoomId, core.ThreadOrder(req.Msg.GetOrder()), limit, offset)
	if err != nil {
		return nil, err
	}
	rootIDs := make([]string, 0, len(page.Threads))
	for _, thread := range page.Threads {
		rootIDs = append(rootIDs, thread.ThreadRootEventID)
	}
	reactionsByMessageID, err := s.api.core.GetReactionsBatch(ctx, rootIDs)
	if err != nil {
		return nil, err
	}
	room, err := s.api.core.FindRoomByID(ctx, req.Msg.RoomId)
	if err != nil {
		return nil, err
	}
	kind := core.KindOfRoom(room)
	h := &timelineHydrator{
		api: s.api, ctx: ctx, viewerID: caller.UserID, kind: kind,
		reactionsByMessageID: reactionsByMessageID,
		userIDs:              make(map[string]struct{}),
		thumbnail:            defaultTimelineAttachmentThumbnail(),
	}
	// The hydrator is safe for concurrent use and collects referenced users.
	roots, err := parallel.MapNonNil(ctx, maxConnectAPIHydrationConcurrency, page.Threads, func(ctx context.Context, _ int, thread *core.FollowedThread) (*apiv1.Message, error) {
		event, err := s.api.core.GetRoomEventByEventID(ctx, kind, thread.RoomID, thread.ThreadRootEventID)
		if err != nil || event == nil {
			return nil, err
		}
		apiEvent, err := h.event(ctx, &core.RoomEvent{Event: event})
		if err != nil {
			return nil, err
		}
		return messageFromTimelineEvent(apiEvent), nil
	})
	if err != nil {
		return nil, err
	}
	users, err := h.users()
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.ListRoomThreadsResponse{
		RootMessages: roots,
		Includes:     &apiv1.RoomTimelineIncludes{Users: users},
		Page:         apiPageInfo(page.TotalCount, page.HasMore),
	}), nil
}
