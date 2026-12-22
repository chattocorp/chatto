package connectapi

import (
	"context"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

type moderationService struct{ api *API }

func (s *moderationService) ReportMessage(ctx context.Context, req *connect.Request[apiv1.ReportMessageRequest]) (*connect.Response[apiv1.ReportMessageResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	m := req.Msg
	if err = s.api.core.ReportMessage(ctx, caller.UserID, m.RoomId, m.EventId, m.ContentVersion, evtv1.ReportCategory(m.Category), m.Note); err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.ReportMessageResponse{}), nil
}

// Report identities need names and avatars only. Do not fetch presence,
// profile text or account settings while reviewing private evidence.
func (s *moderationService) reportUser(ctx context.Context, user *readmodel.User) (*apiv1.User, error) {
	u := &apiv1.User{Id: user.GetId(), Deleted: user.GetDeleted()}
	if u.Deleted {
		return u, nil
	}
	u.Login = user.GetLogin()
	u.DisplayName = user.GetDisplayName()
	if user.GetIsBot() {
		u.Bot = &apiv1.BotInfo{OwnerUserId: user.GetBotOwnerUserId()}
	}
	if err := setUserAvatarURLs(ctx, s.api, u, nil); err != nil {
		return nil, err
	}
	return u, nil
}

func (s *moderationService) ListCases(ctx context.Context, req *connect.Request[apiv1.ListCasesRequest]) (*connect.Response[apiv1.ListCasesResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	limit, offset := apiPagination(req.Msg.Page, 20, 50)
	reviews, total, err := s.api.core.ListCases(ctx, caller.UserID, limit, offset)
	if err != nil {
		return nil, err
	}
	out := &apiv1.ListCasesResponse{Page: apiPageInfo(total, offset+len(reviews) < total)}
	for _, v := range reviews {
		if len(v.Evidence) == 0 {
			out.Cases = append(out.Cases, &apiv1.ModerationCase{Id: v.ID, Revision: v.Revision, Actions: v.Actions})
			continue
		}
		b := v.Evidence[0]
		author, err := s.reportUser(ctx, v.Author)
		if err != nil {
			return nil, err
		}
		target := &apiv1.ReportedMessage{
			Author:            author,
			ThreadRootEventId: v.ThreadRootID,
			EventId:           v.MessageID,
			PostedAt:          b.PostedAt,
			RoomName:          v.RoomName,
			DirectMessage:     b.Dm,
		}
		if v.ContextRoomID != "" {
			target.ContextRoomId = &v.ContextRoomID
		}
		item := &apiv1.ModerationCase{Id: v.ID, Message: target, Revision: v.Revision, Actions: v.Actions}

		for _, version := range v.Evidence {
			row := &apiv1.ReportedMessageVersion{Id: version.ID, EditedAt: version.EditedAt}
			if !version.Unavailable {
				content := &apiv1.ReportedMessageContent{Body: version.Body}
				for _, a := range version.Files {
					content.Attachments = append(content.Attachments, &apiv1.ReportAttachment{Name: a.Attachment.Filename, Size: a.Attachment.Size, Description: a.Description})
				}
				row.Content = content
			}

			item.Versions = append(item.Versions, row)
			for _, r := range version.Reports {
				reporter, err := s.reportUser(ctx, r.Reporter)
				if err != nil {
					return nil, err
				}

				row.Reports = append(row.Reports, &apiv1.ModerationReport{
					Reporter:   reporter,
					Category:   apiv1.MessageReportCategory(r.Report.Category),
					Note:       r.Report.Note,
					ReportedAt: r.Time,
				})
			}
		}
		out.Cases = append(out.Cases, item)
	}
	return connect.NewResponse(out), nil
}

func (s *moderationService) GetEvidenceAttachment(ctx context.Context, req *connect.Request[apiv1.GetEvidenceAttachmentRequest], stream *connect.ServerStream[apiv1.GetEvidenceAttachmentResponse]) error {
	caller, err := requireCaller(ctx)
	if err != nil {
		return err
	}
	return connectError(s.api.core.StreamEvidenceAttachment(ctx, caller.UserID, req.Msg.Id, req.Msg.VersionId, req.Msg.Index, func(data []byte) error { return stream.Send(&apiv1.GetEvidenceAttachmentResponse{Data: data}) }))
}

func (s *moderationService) ResolveCase(ctx context.Context, req *connect.Request[apiv1.ResolveCaseRequest]) (*connect.Response[apiv1.ResolveCaseResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	d := req.Msg.Decision
	var action evtv1.ReportAction
	switch {
	case d.GetDismiss() != nil:
		action = evtv1.ReportAction_REPORT_ACTION_DISMISS
	case d.GetDeleteMessage() != nil:
		action = evtv1.ReportAction_REPORT_ACTION_DELETE_MESSAGE
	case d.GetRemoveFromRoom() != nil:
		action = evtv1.ReportAction_REPORT_ACTION_REMOVE_FROM_ROOM
	case d.GetDeactivateAccount() != nil:
		action = evtv1.ReportAction_REPORT_ACTION_DEACTIVATE_ACCOUNT
	default:
		return nil, core.ErrInvalidArgument
	}
	if err = s.api.core.ResolveCase(ctx, caller.UserID, req.Msg.Id, req.Msg.Revision, action, d.Reason); err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.ResolveCaseResponse{}), nil
}
