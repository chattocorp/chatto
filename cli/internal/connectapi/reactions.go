package connectapi

import (
	"context"
	"slices"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
)

func (s *messageService) AddReaction(ctx context.Context, req *connect.Request[apiv1.AddReactionRequest]) (*connect.Response[apiv1.AddReactionResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	added, err := s.api.core.ReactionModel().AddReaction(ctx, core.ReactionMutationInput{
		ActorID:        caller.UserID,
		RoomID:         req.Msg.RoomId,
		MessageEventID: req.Msg.MessageEventId,
		Emoji:          req.Msg.Emoji,
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.AddReactionResponse{
		Added:    added,
		Reaction: s.reactionSummary(ctx, caller.UserID, req.Msg.RoomId, req.Msg.MessageEventId, req.Msg.Emoji),
	}), nil
}

func (s *messageService) RemoveReaction(ctx context.Context, req *connect.Request[apiv1.RemoveReactionRequest]) (*connect.Response[apiv1.RemoveReactionResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	removed, err := s.api.core.ReactionModel().RemoveReaction(ctx, core.ReactionMutationInput{
		ActorID:        caller.UserID,
		RoomID:         req.Msg.RoomId,
		MessageEventID: req.Msg.MessageEventId,
		Emoji:          req.Msg.Emoji,
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.RemoveReactionResponse{
		Removed:  removed,
		Reaction: s.reactionSummary(ctx, caller.UserID, req.Msg.RoomId, req.Msg.MessageEventId, req.Msg.Emoji),
	}), nil
}

func (s *messageService) reactionSummary(ctx context.Context, viewerID, roomID, messageEventID, emoji string) *apiv1.MessageReaction {
	room, err := s.api.core.FindRoomByID(ctx, roomID)
	if err != nil {
		return nil
	}
	member, err := s.api.core.RoomMembershipExists(ctx, core.KindOfRoom(room), viewerID, roomID)
	if err != nil || !member {
		return nil
	}
	canRead, err := s.api.core.CanReadMessage(ctx, viewerID, core.KindOfRoom(room), roomID, messageEventID)
	if err != nil || !canRead {
		return nil
	}
	summaries, err := s.api.core.GetReactions(ctx, messageEventID)
	if err != nil {
		return nil
	}
	group := s.api.core.ReactionGroup(emoji)
	for _, summary := range summaries {
		if summary.Emoji != group {
			continue
		}
		userIDs := firstN(summary.UserIDs, 5)
		return &apiv1.MessageReaction{
			Emoji:          summary.Emoji,
			Count:          int32(len(summary.UserIDs)),
			HasReacted:     slices.Contains(summary.UserIDs, viewerID),
			PreviewUserIds: userIDs,
		}
	}
	return nil
}
