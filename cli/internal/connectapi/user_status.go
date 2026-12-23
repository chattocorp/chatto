package connectapi

import (
	"context"
	"time"

	"connectrpc.com/connect"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (s *accountService) SetCustomStatus(ctx context.Context, req *connect.Request[apiv1.SetCustomStatusRequest]) (*connect.Response[apiv1.SetCustomStatusResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	expiresAt, err := apiTimestampToTime(req.Msg.ExpiresAt)
	if err != nil {
		return nil, err
	}

	updated, err := s.api.core.SetUserStatusSelection(ctx, caller.UserID, req.Msg.EmojiRef.GetUnicode(), req.Msg.EmojiRef.GetCustomEmojiId(), req.Msg.Text, expiresAt)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&apiv1.SetCustomStatusResponse{
		Status: coreCustomStatusToAPI(updated.GetCustomStatus()),
	}), nil
}

func (s *accountService) DeleteCustomStatus(ctx context.Context, _ *connect.Request[apiv1.DeleteCustomStatusRequest]) (*connect.Response[apiv1.DeleteCustomStatusResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	updated, err := s.api.core.ClearUserCustomStatus(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&apiv1.DeleteCustomStatusResponse{
		Status: coreCustomStatusToAPI(updated.GetCustomStatus()),
	}), nil
}

func apiTimestampToTime(ts *timestamppb.Timestamp) (*time.Time, error) {
	if ts == nil {
		return nil, nil
	}
	if err := ts.CheckValid(); err != nil {
		return nil, invalidArgument("expires_at is invalid")
	}
	expiresAt := ts.AsTime()
	return &expiresAt, nil
}

func coreCustomStatusToAPI(status *evtv1.CustomUserStatus) *apiv1.CustomUserStatus {
	if status == nil {
		return nil
	}
	var ref apiv1.EmojiRef
	switch {
	case status.GetCustomEmojiId() != "":
		ref.Value = &apiv1.EmojiRef_CustomEmojiId{CustomEmojiId: status.GetCustomEmojiId()}
	case status.Emoji != "":
		ref.Value = &apiv1.EmojiRef_Unicode{Unicode: status.Emoji}
	default:
		return nil
	}
	return &apiv1.CustomUserStatus{
		EmojiRef:  &ref,
		Text:      status.GetText(),
		ExpiresAt: status.GetExpiresAt(),
	}
}
