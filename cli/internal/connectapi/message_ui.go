package connectapi

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	api "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
)

func uiPublication(p core.UIPublication) *api.MessageUIPublication {
	result := &api.MessageUIPublication{State: api.MessageUIPublicationState_MESSAGE_UI_PUBLICATION_STATE_UNAVAILABLE}
	if p.Removed {
		result.State = api.MessageUIPublicationState_MESSAGE_UI_PUBLICATION_STATE_REMOVED
	} else if p.Available {
		result.State = api.MessageUIPublicationState_MESSAGE_UI_PUBLICATION_STATE_AVAILABLE
	}
	if p.Revision != "" {
		result.Revision = new(p.Revision)
	}
	return result
}

func effectiveView(v core.UIView) *api.MessageUI {
	result := &api.MessageUI{EventId: v.EventID, Interaction: api.MessageUIInteraction_MESSAGE_UI_INTERACTION_UNAVAILABLE}
	if v.ID != "" {
		result.ViewId = new(v.ID)
		result.Document = &api.GenUIDocument{Json: v.Document}
	}
	return result
}

func (s *messageService) GetMessageUI(ctx context.Context, req *connect.Request[api.GetMessageUIRequest]) (*connect.Response[api.GetMessageUIResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	v, err := s.api.core.GetMessageUI(ctx, caller.UserID, req.Msg.RoomId, req.Msg.EventId)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&api.GetMessageUIResponse{View: effectiveView(v)}), nil
}

func (s *messageService) BatchGetMessageUIs(ctx context.Context, req *connect.Request[api.BatchGetMessageUIsRequest]) (*connect.Response[api.BatchGetMessageUIsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	result := new(api.BatchGetMessageUIsResponse)
	if len(req.Msg.EventIds) > 20 {
		return nil, core.ErrLimitExceeded
	}
	for _, id := range req.Msg.EventIds {
		v, err := s.api.core.GetMessageUI(ctx, caller.UserID, req.Msg.RoomId, id)
		if errors.Is(err, core.ErrMessageNotFound) || errors.Is(err, core.ErrPermissionDenied) || errors.Is(err, core.ErrNotRoomMember) {
			continue
		}
		if err != nil {
			return nil, err
		}
		result.Views = append(result.Views, effectiveView(v))
	}
	return connect.NewResponse(result), nil
}

func (s *messageService) GetMessageUIPublication(ctx context.Context, req *connect.Request[api.GetMessageUIPublicationRequest]) (*connect.Response[api.GetMessageUIPublicationResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.api.core.MessageUIPublication(ctx, caller.UserID, req.Msg.RoomId, req.Msg.EventId)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&api.GetMessageUIPublicationResponse{Publication: uiPublication(p)}), nil
}

func (s *messageService) SetMessageUI(ctx context.Context, req *connect.Request[api.SetMessageUIRequest]) (*connect.Response[api.SetMessageUIResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	changes := make([]core.UIChange, 0, len(req.Msg.Changes))
	for _, ch := range req.Msg.Changes {
		if ch.GetShared() == nil && ch.GetUserId() == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("missing UI audience"))
		}
		changes = append(changes, core.UIChange{Viewer: ch.GetUserId(), Document: ch.GetReplace().GetJson(), Clear: ch.GetClear() != nil})
	}
	p, err := s.api.core.SetMessageUI(ctx, caller.UserID, req.Msg.RoomId, req.Msg.EventId, req.Msg.GetExpectedRevision(), changes)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&api.SetMessageUIResponse{Publication: uiPublication(p)}), nil
}

func (s *messageService) DeleteMessageUI(ctx context.Context, req *connect.Request[api.DeleteMessageUIRequest]) (*connect.Response[api.DeleteMessageUIResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.api.core.DeleteMessageUI(ctx, caller.UserID, req.Msg.RoomId, req.Msg.EventId); err != nil {
		return nil, err
	}
	return connect.NewResponse(&api.DeleteMessageUIResponse{}), nil
}
