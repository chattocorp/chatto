package connectapi

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/stretchr/testify/require"
)

func TestModerationServiceCase(t *testing.T) {
	env := newConnectAPITestEnv(t)
	service := &moderationService{api: env.api}
	require.NoError(t, env.core.AssignOwnerRole(env.ctx, env.viewer.Id))
	author, err := env.core.CreateUser(env.ctx, core.SystemActorID, "case-author", "Author", "password")
	require.NoError(t, err)
	dm, _, err := env.core.FindOrCreateDM(env.ctx, env.viewer.Id, []string{author.Id})
	require.NoError(t, err)
	post, err := env.core.PostMessage(env.ctx, core.KindDM, dm.Id, author.Id, "first", nil, "", "", nil, false)
	require.NoError(t, err)
	ctx := withArmedBearerCredential(env.ctx, env.viewer, "case-reviewer")
	body, err := env.core.GetFullMessageBody(ctx, post.Id)
	require.NoError(t, err)
	report := connect.NewRequest(&apiv1.ReportMessageRequest{RoomId: dm.Id, EventId: post.Id, ContentVersion: body.ContentVersion, Category: apiv1.MessageReportCategory_MESSAGE_REPORT_CATEGORY_SPAM})
	_, err = service.ReportMessage(ctx, report)
	require.NoError(t, err)
	require.NoError(t, env.core.EditMessage(env.ctx, author.Id, core.KindDM, dm.Id, post.Id, "second"))
	_, err = service.ReportMessage(ctx, report)
	require.ErrorIs(t, err, core.ErrReportedVersionChanged)
	body, err = env.core.GetFullMessageBody(ctx, post.Id)
	require.NoError(t, err)
	report.Msg.ContentVersion = body.ContentVersion
	_, err = service.ReportMessage(ctx, report)
	require.NoError(t, err)
	list := connect.NewRequest(&apiv1.ListCasesRequest{})
	page, err := service.ListCases(ctx, list)
	require.NoError(t, err)
	require.Len(t, page.Msg.Cases, 1)
	item := page.Msg.Cases[0]
	require.True(t, item.Message.DirectMessage)
	require.Nil(t, item.Message.ContextRoomId)
	require.Len(t, item.Versions, 2)
	require.Nil(t, item.Versions[0].Content)
	require.Equal(t, "second", item.Versions[1].Content.Body)
	for _, v := range item.Versions {
		require.Len(t, v.Reports, 1)
	}
	request := connect.NewRequest(&apiv1.ResolveCaseRequest{Id: item.Id, Revision: item.Revision})
	_, err = service.ResolveCase(ctx, request)
	require.ErrorIs(t, err, core.ErrInvalidArgument)
	request.Msg.Decision = &apiv1.ModerationDecision{Action: &apiv1.ModerationDecision_Dismiss{Dismiss: &apiv1.DismissCase{}}}
	_, err = service.ResolveCase(ctx, request)
	require.NoError(t, err)
	page, err = service.ListCases(ctx, list)
	require.NoError(t, err)
	require.Empty(t, page.Msg.Cases)
}
