package connectapi

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

type messageService struct {
	api *API
}

func (s *messageService) CreateMessage(ctx context.Context, req *connect.Request[apiv1.CreateMessageRequest]) (*connect.Response[apiv1.CreateMessageResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	if req.Msg.Ui != nil && req.Msg.Ui.Json == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("empty UI document"))
	}
	descriptions := make([]core.MessageAttachmentDescriptionInput, 0, len(req.Msg.GetAttachmentDescriptions()))
	for _, description := range req.Msg.GetAttachmentDescriptions() {
		if description == nil {
			continue
		}
		descriptions = append(descriptions, core.MessageAttachmentDescriptionInput{
			AssetID: description.GetAssetId(), Description: description.GetDescription(),
		})
	}
	result, err := s.api.core.Messages().PostMessage(ctx, core.MessagePostInput{
		ActorID:                caller.UserID,
		InitialUI:              req.Msg.GetUi().GetJson(),
		RoomID:                 req.Msg.RoomId,
		Body:                   req.Msg.Body,
		AttachmentAssetIDs:     append([]string(nil), req.Msg.GetAttachmentAssetIds()...),
		AttachmentDescriptions: descriptions,
		ThreadRootEventID:      req.Msg.ThreadRootEventId,
		InReplyTo:              req.Msg.InReplyTo,
		AlsoSendToChannel:      req.Msg.AlsoSendToChannel,
		CreateThread:           req.Msg.CreateThread,
		ThreadTitle:            req.Msg.GetThreadTitle(),
		LinkPreviewToken:       req.Msg.GetLinkPreviewToken(),
		IdempotencyKey:         req.Msg.GetIdempotencyKey(),
	})
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, connectInternalError(errors.New("message create returned no result"))
	}
	if result.Event == nil {
		return nil, connectInternalError(errors.New("message create returned no event"))
	}

	roomID := result.Event.GetMessagePosted().GetRoomId()
	kind := core.KindChannel
	if room, err := s.api.core.FindRoomByID(ctx, roomID); err == nil && room != nil {
		kind = core.KindOfRoom(room)
	}
	apiEvent, err := s.hydratePostedEvent(ctx, caller.UserID, kind, result.Event)
	if err != nil {
		return nil, err
	}
	response := &apiv1.CreateMessageResponse{Message: messageFromTimelineEvent(apiEvent)}
	if req.Msg.Ui != nil {
		publication, _ := s.api.core.MessageUIPublication(ctx, caller.UserID, roomID, result.Event.GetId())
		response.UiPublication = uiPublication(publication)
	}
	return connect.NewResponse(response), nil
}

func (s *messageService) SetAttachmentDescription(ctx context.Context, req *connect.Request[apiv1.SetAttachmentDescriptionRequest]) (*connect.Response[apiv1.SetAttachmentDescriptionResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	event, kind, err := s.api.core.Messages().SetAttachmentDescription(ctx, core.MessageAttachmentDescriptionSetInput{
		ActorID:      caller.UserID,
		RoomID:       req.Msg.RoomId,
		EventID:      req.Msg.EventId,
		AttachmentID: req.Msg.AttachmentId,
		Description:  req.Msg.Description,
	})
	if err != nil {
		return nil, err
	}
	apiEvent, err := s.hydratePostedEvent(ctx, caller.UserID, kind, event)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.SetAttachmentDescriptionResponse{
		Message: messageFromTimelineEvent(apiEvent),
	}), nil
}

func (s *messageService) UpdateMessage(ctx context.Context, req *connect.Request[apiv1.UpdateMessageRequest]) (*connect.Response[apiv1.UpdateMessageResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	req.Msg, err = normalizeUpdateMask(req.Msg)
	if err != nil {
		return nil, err
	}

	event, kind, err := s.api.core.Messages().UpdateMessage(ctx, core.MessageUpdateInput{
		ActorID:           caller.UserID,
		RoomID:            req.Msg.RoomId,
		EventID:           req.Msg.EventId,
		Body:              req.Msg.Body,
		AlsoSendToChannel: req.Msg.AlsoSendToChannel,
	})
	if err != nil {
		return nil, err
	}
	apiEvent, err := s.hydratePostedEvent(ctx, caller.UserID, kind, event)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.UpdateMessageResponse{
		Message: messageFromTimelineEvent(apiEvent),
	}), nil
}

func (s *messageService) DeleteMessage(ctx context.Context, req *connect.Request[apiv1.DeleteMessageRequest]) (*connect.Response[apiv1.DeleteMessageResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	if err := s.api.core.Messages().DeleteMessage(ctx, core.MessageDeleteInput{
		ActorID: caller.UserID,
		RoomID:  req.Msg.RoomId,
		EventID: req.Msg.EventId,
	}); err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.DeleteMessageResponse{}), nil
}

func (s *messageService) DeleteAttachment(ctx context.Context, req *connect.Request[apiv1.DeleteAttachmentRequest]) (*connect.Response[apiv1.DeleteAttachmentResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	if err := s.api.core.Messages().DeleteAttachment(ctx, core.MessageAttachmentDeleteInput{
		ActorID:      caller.UserID,
		RoomID:       req.Msg.RoomId,
		EventID:      req.Msg.EventId,
		AttachmentID: req.Msg.AttachmentId,
	}); err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.DeleteAttachmentResponse{}), nil
}

func (s *messageService) DeleteLinkPreview(ctx context.Context, req *connect.Request[apiv1.DeleteLinkPreviewRequest]) (*connect.Response[apiv1.DeleteLinkPreviewResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}

	if err := s.api.core.Messages().DeleteLinkPreview(ctx, core.MessageLinkPreviewDeleteInput{
		ActorID: caller.UserID,
		RoomID:  req.Msg.RoomId,
		EventID: req.Msg.EventId,
		URL:     req.Msg.Url,
	}); err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.DeleteLinkPreviewResponse{}), nil
}

func (s *messageService) hydratePostedEvent(ctx context.Context, viewerID string, kind core.RoomKind, event *evtv1.Event) (*apiv1.RoomTimelineEvent, error) {
	reactionsByMessageID, err := s.api.core.GetReactionsBatch(ctx, []string{event.Id})
	if err != nil {
		return nil, err
	}
	h := &timelineHydrator{
		api:                  s.api,
		ctx:                  ctx,
		viewerID:             viewerID,
		kind:                 kind,
		reactionsByMessageID: reactionsByMessageID,
		userIDs:              make(map[string]struct{}),
		thumbnail:            defaultTimelineAttachmentThumbnail(),
	}
	return h.event(ctx, &core.RoomEvent{Event: event})
}

func messageFromTimelineEvent(event *apiv1.RoomTimelineEvent) *apiv1.Message {
	if event == nil {
		return nil
	}
	posted := event.GetMessagePosted()
	if posted == nil {
		return nil
	}
	return posted.GetMessage()
}
