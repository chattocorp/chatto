package connectapi

import (
	"context"
	"github.com/chattocorp/chatto/cli/internal/evtstream"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

type adminImportService struct{ api *API }

func (s *adminImportService) ImportUser(ctx context.Context, req *connect.Request[adminv1.ImportUserRequest]) (*connect.Response[adminv1.ImportUserResponse], error) {
	ctx, err := s.api.importContext(ctx, "")
	if err != nil {
		return nil, err
	}
	user, err := s.api.core.ImportHistoricalUser(ctx, req.Msg.GetOperationKey(), core.HistoricalUserInput{
		Login: req.Msg.GetLogin(), DisplayName: req.Msg.GetDisplayName(), Email: req.Msg.GetVerifiedEmail(),
		BotOwnerID: req.Msg.GetBotOwnerUserId(), Deactivated: req.Msg.GetDeactivated(),
	})
	if err != nil {
		return nil, err
	}
	member, err := (&adminUserManagementService{api: s.api}).adminMemberAfterMutationForUser(ctx, evtstream.Importer(ctx), user)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ImportUserResponse{Member: member}), nil
}

func (s *adminImportService) ImportUserAvatar(ctx context.Context, req *connect.Request[adminv1.ImportUserAvatarRequest]) (*connect.Response[adminv1.ImportUserAvatarResponse], error) {
	ctx, err := s.api.importContext(ctx, "")
	if err != nil {
		return nil, err
	}
	if err := s.api.core.ImportHistoricalUserAvatar(ctx, req.Msg.GetOperationKey(), req.Msg.GetUserId(), req.Msg.GetImage()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ImportUserAvatarResponse{}), nil
}

func (s *adminImportService) ImportRoom(ctx context.Context, req *connect.Request[adminv1.ImportRoomRequest]) (*connect.Response[adminv1.ImportRoomResponse], error) {
	ctx, err := s.api.importContext(ctx, "")
	if err != nil {
		return nil, err
	}
	r := req.Msg
	if err := core.ValidateRoomName(r.Name); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := core.ValidateRoomDescription(r.Description); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	room, err := s.api.core.CreateHistoricalOperatorRoom(ctx, r.OperationKey, r.GroupId, r.Name, r.Description)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ImportRoomResponse{Room: apiRoom(room)}), nil
}

// Keep the destination room on each core input even when the batch supplies
// it once. A missing attachment list must stay nil for exact retries.
func historicalMessageInput(roomID string, msg *adminv1.HistoricalMessage) (core.HistoricalMessageInput, error) {
	var input core.HistoricalMessageInput
	if msg.GetCreatedAt() == nil || msg.CreatedAt.CheckValid() != nil {
		return input, invalidArgument("a valid creation time is required")
	}
	edited, err := operatorHistoricalTime(msg.GetContent().GetEditedAt())
	if err != nil {
		return input, err
	}
	deleted, err := operatorHistoricalTime(msg.GetDeleted().GetDeletedAt())
	if err != nil {
		return input, err
	}
	input = core.HistoricalMessageInput{
		RoomID: roomID, AuthorID: msg.AuthorId, CreatedAt: msg.CreatedAt.AsTime(), EditedAt: edited,
		Body: msg.GetContent().GetBody(), Deleted: msg.GetDeleted() != nil, DeletedAt: deleted, SourceActorID: msg.SourceActorId,
	}
	if p := msg.GetContent().GetPreview(); p != nil {
		if p.Url == "" {
			return input, invalidArgument("preview URL is required")
		}
		input.LinkPreview = &evtv1.LinkPreview{Url: p.Url, Title: p.Title, Description: p.Description, EmbedType: p.EmbedType}
	}
	return input, nil
}

func (s *adminImportService) ImportMessage(ctx context.Context, req *connect.Request[adminv1.ImportMessageRequest]) (*connect.Response[adminv1.ImportMessageResponse], error) {
	ctx, err := s.api.importContext(ctx, req.Msg.GetRoomId())
	if err != nil {
		return nil, err
	}
	r := req.Msg
	input, err := historicalMessageInput(r.RoomId, r.Message)
	if err != nil {
		return nil, err
	}
	input.AttachmentAssetIDs = r.GetAttachmentAssetIds()
	input.ThreadRootEventID = r.GetThreadRootEventId()
	input.CreateThread = r.GetCreateThread() != nil
	input.InReplyTo = r.GetInReplyTo()
	input.IdempotencyKey = r.GetIdempotencyKey()
	input.OperationKey = r.GetOperationKey()
	event, err := s.api.core.ImportHistoricalMessage(ctx, input)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ImportMessageResponse{MessageId: event.GetId()}), nil
}

func (s *adminImportService) ImportMessages(ctx context.Context, req *connect.Request[adminv1.ImportMessagesRequest]) (*connect.Response[adminv1.ImportMessagesResponse], error) {
	ctx, err := s.api.importContext(ctx, req.Msg.GetRoomId())
	if err != nil {
		return nil, err
	}
	operations := make([]core.HistoricalMessageOperation, 0, len(req.Msg.Operations))
	for _, op := range req.Msg.Operations {
		if op == nil || op.Message == nil {
			return nil, invalidArgument("message operation is required")
		}
		input, err := historicalMessageInput(req.Msg.RoomId, op.Message)
		if err != nil {
			return nil, err
		}
		input.OperationKey = op.OperationKey
		input.ThreadRootEventID = op.GetThreadRootEventId()
		input.CreateThread = op.GetCreateThread() != nil
		input.InReplyTo = op.GetInReplyTo()
		operation := core.HistoricalMessageOperation{Message: input, ThreadRootOperation: op.GetThreadRootOperationKey(), ReplyToOperation: op.GetInReplyToOperationKey()}
		for _, r := range op.Reactions {
			if r == nil || r.Change == nil {
				return nil, invalidArgument("reaction operation is required")
			}
			at, err := operatorHistoricalTime(r.OccurredAt)
			if err != nil {
				return nil, err
			}
			operation.Reactions = append(operation.Reactions, core.HistoricalMessageChange{OperationKey: r.OperationKey, ActorID: r.ActorId, OccurredAt: at, UserID: r.Change.UserId, Emoji: r.Change.Emoji, Present: r.Change.Present})
		}
		operations = append(operations, operation)
	}
	posts, err := s.api.core.ImportHistoricalMessages(ctx, operations)
	if err != nil {
		return nil, err
	}
	response := &adminv1.ImportMessagesResponse{}
	for _, post := range posts {
		response.MessageIds = append(response.MessageIds, post.Id)
	}
	return connect.NewResponse(response), nil
}

func (s *adminImportService) ImportRoomEvent(ctx context.Context, req *connect.Request[adminv1.ImportRoomEventRequest]) (*connect.Response[adminv1.ImportRoomEventResponse], error) {
	ctx, err := s.api.importContext(ctx, req.Msg.GetRoomId())
	if err != nil {
		return nil, err
	}
	r := req.Msg
	at, err := operatorHistoricalTime(r.OccurredAt)
	if err != nil {
		return nil, err
	}
	in := core.HistoricalRoomChange{RoomID: r.RoomId, OperationKey: r.OperationKey, ActorID: r.ActorId, OccurredAt: at, Hidden: r.Hidden}
	switch v := r.Change.(type) {
	case *adminv1.ImportRoomEventRequest_JoinedUserId:
		in.Kind, in.Value = "joined", v.JoinedUserId
	case *adminv1.ImportRoomEventRequest_LeftUserId:
		in.Kind, in.Value = "left", v.LeftUserId
	case *adminv1.ImportRoomEventRequest_Name:
		in.Kind, in.Value = "name", v.Name
	case *adminv1.ImportRoomEventRequest_Topic:
		in.Kind, in.Value = "topic", v.Topic
	case *adminv1.ImportRoomEventRequest_Purpose:
		in.Kind, in.Value = "purpose", v.Purpose
	case *adminv1.ImportRoomEventRequest_Archived:
		in.Kind = "unarchived"
		if v.Archived {
			in.Kind = "archived"
		}
	default:
		return nil, invalidArgument("room change is required")
	}
	id, err := s.api.core.ImportHistoricalRoomEvent(ctx, in)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ImportRoomEventResponse{EventId: id}), nil
}

func (s *adminImportService) ImportMessageChange(ctx context.Context, req *connect.Request[adminv1.ImportMessageChangeRequest]) (*connect.Response[adminv1.ImportMessageChangeResponse], error) {
	ctx, err := s.api.importContext(ctx, req.Msg.GetRoomId())
	if err != nil {
		return nil, err
	}
	r := req.Msg
	at, err := operatorHistoricalTime(r.OccurredAt)
	if err != nil {
		return nil, err
	}
	in := core.HistoricalMessageChange{RoomID: r.RoomId, MessageID: r.MessageId, OperationKey: r.OperationKey, ActorID: r.ActorId, OccurredAt: at}
	switch v := r.Change.(type) {
	case *adminv1.ImportMessageChangeRequest_Edit:
		in.Kind, in.Body, in.AssetIDs = "edit", v.Edit.GetBody(), v.Edit.GetAttachmentAssetIds()
	case *adminv1.ImportMessageChangeRequest_Deleted:
		in.Kind = "deleted"
	case *adminv1.ImportMessageChangeRequest_Reaction:
		in.Kind, in.UserID, in.Emoji, in.Present = "reaction", v.Reaction.GetUserId(), v.Reaction.GetEmoji(), v.Reaction.GetPresent()
	case *adminv1.ImportMessageChangeRequest_CreateThread:
		in.Kind = "thread"
	default:
		return nil, invalidArgument("message change is required")
	}
	if err := s.api.core.ImportHistoricalMessageChange(ctx, in); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ImportMessageChangeResponse{}), nil
}

func (s *adminImportService) ImportReaction(ctx context.Context, req *connect.Request[adminv1.ImportReactionRequest]) (*connect.Response[adminv1.ImportReactionResponse], error) {
	ctx, err := s.api.importContext(ctx, req.Msg.GetRoomId())
	if err != nil {
		return nil, err
	}
	added, err := s.api.core.ImportHistoricalReaction(ctx, core.HistoricalReactionInput{
		RoomID: req.Msg.GetRoomId(), MessageEventID: req.Msg.GetMessageEventId(), UserID: req.Msg.GetUserId(), Emoji: req.Msg.GetEmoji(),
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ImportReactionResponse{Added: added}), nil
}

func (s *adminImportService) ImportReactionChanges(ctx context.Context, req *connect.Request[adminv1.ImportReactionChangesRequest]) (*connect.Response[adminv1.ImportReactionChangesResponse], error) {
	ctx, err := s.api.importContext(ctx, req.Msg.GetRoomId())
	if err != nil {
		return nil, err
	}
	changes := make([]core.HistoricalMessageChange, 0, len(req.Msg.Operations))
	for _, operation := range req.Msg.Operations {
		if operation == nil || operation.Change == nil {
			return nil, invalidArgument("reaction operation is required")
		}
		at, err := operatorHistoricalTime(operation.OccurredAt)
		if err != nil {
			return nil, err
		}
		changes = append(changes, core.HistoricalMessageChange{
			RoomID: req.Msg.RoomId, MessageID: operation.MessageId, OperationKey: operation.OperationKey,
			ActorID: operation.ActorId, OccurredAt: at, Kind: "reaction",
			UserID: operation.Change.UserId, Emoji: operation.Change.Emoji, Present: operation.Change.Present,
		})
	}
	if err := s.api.core.ImportHistoricalReactionChanges(ctx, changes); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ImportReactionChangesResponse{}), nil
}

func (a *API) importContext(ctx context.Context, roomID string) (context.Context, error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	if err := a.core.AuthorizeImport(ctx, caller.UserID, roomID); err != nil {
		return nil, err
	}
	return evtstream.WithImporter(ctx, caller.UserID), nil
}
