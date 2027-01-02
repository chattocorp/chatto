package connectapi

import (
	"context"
	"time"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type roomInvitationService struct{ api *API }

// apiRoomInvitation builds the recipient view, also used in the room
// directory and realtime snapshots. It must omit the sender's history choice.
func apiRoomInvitation(v core.RoomInvitationState, canAccept bool) *apiv1.RoomInvitation {
	status := apiv1.RoomInvitationStatus_ROOM_INVITATION_STATUS_PENDING
	switch v.Status {
	case "accepted":
		status = apiv1.RoomInvitationStatus_ROOM_INVITATION_STATUS_ACCEPTED
	case "declined":
		status = apiv1.RoomInvitationStatus_ROOM_INVITATION_STATUS_DECLINED
	default:
		if !time.Now().Before(v.ExpiresAt) {
			status = apiv1.RoomInvitationStatus_ROOM_INVITATION_STATUS_EXPIRED
		}
	}
	return &apiv1.RoomInvitation{
		Id: v.ID, RoomId: v.RoomID, SenderId: v.SenderID, RecipientId: v.RecipientID,
		CreatedAt: timestamppb.New(v.CreatedAt), ExpiresAt: timestamppb.New(v.ExpiresAt),
		Status: status, CanAccept: canAccept,
	}
}

func invitationForActor(actor string, v core.RoomInvitationView) *apiv1.RoomInvitation {
	invitation := apiRoomInvitation(v.RoomInvitationState, v.CanAccept)
	if actor == v.SenderID {
		invitation.IncludeHistory = new(v.IncludeHistory)
	}
	return invitation
}

func (s *roomInvitationService) CreateRoomInvitation(ctx context.Context, req *connect.Request[apiv1.CreateRoomInvitationRequest]) (*connect.Response[apiv1.CreateRoomInvitationResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	v, err := s.api.core.RoomInvitations().Create(ctx, caller.UserID, req.Msg.RoomId, req.Msg.RecipientId, req.Msg.GetIncludeHistory())
	if err != nil {
		return nil, err
	}
	result := invitationForActor(caller.UserID, core.RoomInvitationView{RoomInvitationState: v})
	return connect.NewResponse(&apiv1.CreateRoomInvitationResponse{Invitation: result}), nil
}
func (s *roomInvitationService) GetRoomInvitation(ctx context.Context, req *connect.Request[apiv1.GetRoomInvitationRequest]) (*connect.Response[apiv1.GetRoomInvitationResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.api.core.RoomInvitations().BatchGet(ctx, caller.UserID, []string{req.Msg.InvitationId})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, core.ErrNotFound
	}
	result := invitationForActor(caller.UserID, rows[0])
	return connect.NewResponse(&apiv1.GetRoomInvitationResponse{Invitation: result}), nil
}
func (s *roomInvitationService) BatchGetRoomInvitations(ctx context.Context, req *connect.Request[apiv1.BatchGetRoomInvitationsRequest]) (*connect.Response[apiv1.BatchGetRoomInvitationsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.api.core.RoomInvitations().BatchGet(ctx, caller.UserID, req.Msg.InvitationIds)
	if err != nil {
		return nil, err
	}
	result := &apiv1.BatchGetRoomInvitationsResponse{}
	for _, row := range rows {
		result.Invitations = append(result.Invitations, invitationForActor(caller.UserID, row))
	}
	return connect.NewResponse(result), nil
}
func (s *roomInvitationService) ListRoomInvitations(ctx context.Context, req *connect.Request[apiv1.ListRoomInvitationsRequest]) (*connect.Response[apiv1.ListRoomInvitationsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	limit, offset := apiPagination(req.Msg.Page, 50, 100)
	rows, total, err := s.api.core.RoomInvitations().ListPage(ctx, caller.UserID, req.Msg.Sent, req.Msg.PendingOnly, limit, offset)
	if err != nil {
		return nil, err
	}
	result := &apiv1.ListRoomInvitationsResponse{Page: apiPageInfo(total, offset+len(rows) < total)}
	for _, row := range rows {
		result.Invitations = append(result.Invitations, invitationForActor(caller.UserID, row))
	}
	return connect.NewResponse(result), nil
}

func (s *roomInvitationService) ListPendingInvitees(ctx context.Context, req *connect.Request[apiv1.ListPendingInviteesRequest]) (*connect.Response[apiv1.ListPendingInviteesResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.api.core.RoomInvitations().ListPendingInvitees(ctx, caller.UserID, req.Msg.RoomId)
	if err != nil {
		return nil, err
	}
	limit, offset := apiPagination(req.Msg.Page, 50, 100)
	start := min(offset, len(rows))
	end := min(start+limit, len(rows))
	result := &apiv1.ListPendingInviteesResponse{Page: apiPageInfo(len(rows), end < len(rows))}
	for _, v := range rows[start:end] {
		result.Invitees = append(result.Invitees, &apiv1.PendingInvitee{RecipientId: v.RecipientID, ExpiresAt: timestamppb.New(v.ExpiresAt)})
	}
	return connect.NewResponse(result), nil
}

func (s *roomInvitationService) AcceptRoomInvitation(ctx context.Context, req *connect.Request[apiv1.AcceptRoomInvitationRequest]) (*connect.Response[apiv1.AcceptRoomInvitationResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	v, err := s.api.core.RoomInvitations().Respond(ctx, caller.UserID, req.Msg.InvitationId, true)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.AcceptRoomInvitationResponse{Invitation: apiRoomInvitation(v, false)}), nil
}
func (s *roomInvitationService) DeclineRoomInvitation(ctx context.Context, req *connect.Request[apiv1.DeclineRoomInvitationRequest]) (*connect.Response[apiv1.DeclineRoomInvitationResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	v, err := s.api.core.RoomInvitations().Respond(ctx, caller.UserID, req.Msg.InvitationId, false)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.DeclineRoomInvitationResponse{Invitation: apiRoomInvitation(v, false)}), nil
}
