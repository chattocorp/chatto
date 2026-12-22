package core

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

func TestMessageReports(t *testing.T) {
	c, _ := setupTestCore(t)
	c.config.DeletionGraceDays = 7
	ctx := testContext(t)
	room := mustCreateRoom(t, ctx, c, "test-user", KindChannel, "", "General", "General discussion")
	member := func(name string) string {
		u := mustCreateUser(t, ctx, c, "system", name, name, "password123")
		if _, err := c.JoinRoom(ctx, u.Id, KindChannel, u.Id, room.Id); err != nil {
			t.Fatal(err)
		}
		return u.Id
	}
	author, reader, other, mod := member("author"), member("reader"), member("other"), member("reviewer")
	if err := c.AssignAdminRole(ctx, mod); err != nil {
		t.Fatal(err)
	}
	data := append(createTestPNG(125, 125), make([]byte, reportChunk)...)
	a, err := c.UploadAttachment(ctx, author, room.Id, "image.png", "image/png", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	e, err := c.PostMessage(ctx, KindChannel, room.Id, author, "original", []string{a.Id}, "", "", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	report := func(id string) error {
		return c.ReportMessage(ctx, id, room.Id, e.Id, c.CurrentMessageBodyVersion(e.Id).reference.BodyEventID, evtv1.ReportCategory_REPORT_CATEGORY_SPAM, "note")
	}
	if err := report(author); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("self-report: %v", err)
	}
	for _, id := range []string{reader, reader, other} {
		if err := report(id); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := c.ListCases(ctx, reader, 20, 0); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("reader access: %v", err)
	}
	before, _, err := c.ListCases(ctx, mod, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.EditMessage(ctx, author, KindChannel, room.Id, e.Id, "edited"); err != nil {
		t.Fatal(err)
	}
	if err := c.ResolveCase(ctx, mod, before[0].ID, before[0].Revision, reportDelete, ""); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("unreported edit could be deleted: %v", err)
	}
	if err := c.Messages().DeleteMessage(ctx, MessageDeleteInput{ActorID: mod, RoomID: room.Id, EventID: e.Id, decision: &caseDecision{deletionBodyID: before[0].Evidence[0].BodyEventId}}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("concurrent edit could be deleted: %v", err)
	}
	for _, id := range []string{other, reader, reader} {
		if err = report(id); err != nil {
			t.Fatal(err)
		}
	}
	if err = c.ResolveCase(ctx, mod, before[0].ID, before[0].Revision, reportDelete, ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("stale review: %v", err)
	}
	if err := c.DeleteMessage(ctx, author, KindChannel, room.Id, e.Id); err != nil {
		t.Fatal(err)
	}
	page, total, err := c.ListCases(ctx, mod, 20, 0)
	if err != nil || total != 1 || len(page) != 1 || len(page[0].Evidence[0].Reports) != 2 || page[0].Evidence[0].Body != "original" {
		t.Fatalf("review: %d %v", total, err)
	}
	if len(page[0].Evidence) != 2 || page[0].Evidence[0].Reports[1].Reporter.Id != other || page[0].Author.Id != author {
		t.Fatal("unexpected report identity or duplicate version")
	}
	if page[0].Actions.GetDeleteMessage() != apiv1.ReportDeleteMessageState_REPORT_DELETE_MESSAGE_STATE_MESSAGE_UNAVAILABLE {
		t.Fatal("deleted message must be unavailable")
	}
	id := page[0].ID
	edited := page[0].Evidence[1]
	if edited.Body != "edited" || edited.ID == id || len(edited.Reports) != 2 {
		t.Fatal("reports do not reference the edited version")
	}
	download := func(actor, version string) ([]byte, error) {
		var result []byte
		err := c.StreamEvidenceAttachment(ctx, actor, id, version, 0, func(block []byte) error {
			require.LessOrEqual(t, len(block), reportChunk)
			result = append(result, block...)
			return nil
		})
		return result, err
	}
	_, err = download(mod, "invalid")
	require.ErrorIs(t, err, ErrNotFound)
	_, err = download(reader, id)
	require.ErrorIs(t, err, ErrPermissionDenied)
	for _, version := range []string{id, edited.ID} {
		got, err := download(mod, version)
		require.NoError(t, err)
		require.Equal(t, data, got)
	}
	if _, _, err := c.ListCases(withPrivilegedModeEvaluation(ctx, mod, false), mod, 20, 0); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("inactive: %v", err)
	}
	groups, _, err := c.reportInbox(ctx)
	if err != nil {
		t.Fatal(err)
	}
	submission := groups[0].first().GetSubmitted()
	ref := submission.ContentKey.GetWrappingKeyRef()
	if ref == "" || submission.Report == nil {
		t.Fatal("the first submission must store the wrapped key and evidence")
	}
	next := groups[0].submissions[1].GetModerationCaseChanged().GetSubmitted()
	if next.ContentKey != nil || next.Report == nil {
		t.Fatal("a repeated version must only store the new report")
	}
	var replay ModerationProjection
	for _, event := range groups[0].submissions {
		if err := replay.apply(event); err != nil {
			t.Fatal(err)
		}
	}
	closeEvent := newReportEvent(mod, &evtv1.ModerationCaseChangedEvent{
		CaseId: id,
		Change: &evtv1.ModerationCaseChangedEvent_Closed{Closed: &evtv1.ReportClosed{
			Action: reportDeactivate, WrappingKeyRef: ref,
		}},
	})
	if replay.apply(closeEvent) == nil {
		t.Fatal("closed without an action event")
	}
	closeEvent.GetModerationCaseChanged().GetClosed().Action = reportDismiss
	if err := replay.apply(closeEvent); err != nil || len(replay.open) != 0 {
		t.Fatal("closed entry did not schedule erasure")
	}
	c.config.DeletionGraceDays = 0
	timeline := c.roomModel.timeline.Projection()
	snap, err := timeline.Snapshot()
	require.NoError(t, err)
	restored := NewRoomTimelineProjection()
	require.NoError(t, restored.Restore(snap))
	require.True(t, restored.retained(edited.BodyEventId))
	c.secureDeleteObsoleteProjectedMessageBodyEvents(ctx)
	if _, err := download(mod, id); err != nil {
		t.Fatalf("policy change shortened existing grace period: %v", err)
	}
	timeline.Lock()
	clear(timeline.retainedBodies)
	timeline.Unlock()
	expired, _, err := c.ListCases(ctx, mod, 20, 0)
	if err != nil || len(expired) != 1 || len(expired[0].Evidence[0].Reports) != 2 || !expired[0].Evidence[0].Unavailable || expired[0].Evidence[0].Body != "" || len(expired[0].Evidence[0].Files) != 0 {
		t.Fatalf("expired report: %v", err)
	}
	if _, err := download(mod, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired attachment: %v", err)
	}
	if err := c.ResolveCase(ctx, reader, id, page[0].Revision, reportDismiss, ""); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("reader action: %v", err)
	}
	if err := c.ResolveCase(ctx, mod, id, page[0].Revision, reportDismiss, "reviewed"); err != nil {
		t.Fatal(err)
	}
	require.Eventually(t, func() bool { exists, err := c.KeyWrapper().KeyExists(ctx, ref); return err == nil && !exists }, 5*time.Second, 10*time.Millisecond)
	if _, err := download(mod, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("attachment after close: %v", err)
	}
	if _, total, err = c.ListCases(ctx, mod, 20, 0); err != nil || total != 0 {
		t.Fatalf("closed: %d %v", total, err)
	}
	if err := c.ResolveCase(ctx, mod, id, page[0].Revision, reportDismiss, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale action: %v", err)
	}
}

func TestReportKeyErasureUsesGraceAtClosure(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	author := mustCreateUser(t, ctx, c, SystemActorID, "author", "author", "password123").Id
	reader := mustCreateUser(t, ctx, c, SystemActorID, "reader", "reader", "password123").Id
	mod := mustCreateUser(t, ctx, c, SystemActorID, "reviewer", "reviewer", "password123").Id
	require.NoError(t, c.AssignAdminRole(ctx, mod))
	dm, _, err := c.FindOrCreateDM(ctx, reader, []string{author})
	require.NoError(t, err)
	msg, err := c.PostMessage(ctx, KindDM, dm.Id, author, "reported", nil, "", "", nil, false)
	require.NoError(t, err)
	require.NoError(t, c.ReportMessage(ctx, reader, dm.Id, msg.Id, c.CurrentMessageBodyVersion(msg.Id).reference.BodyEventID, evtv1.ReportCategory_REPORT_CATEGORY_SPAM, ""))
	page, _, err := c.ListCases(ctx, mod, 20, 0)
	require.NoError(t, err)
	require.Len(t, page, 1)
	groups, _, err := c.reportInbox(ctx)
	require.NoError(t, err)
	ref := groups[0].first().GetSubmitted().ContentKey.WrappingKeyRef

	c.config.DeletionGraceDays = 7
	earliest := time.Now().Add(7 * 24 * time.Hour)
	require.NoError(t, c.ResolveCase(ctx, mod, page[0].ID, page[0].Revision, reportDismiss, ""))
	latest := time.Now().Add(7 * 24 * time.Hour)
	c.config.DeletionGraceDays = 0

	_, total, err := c.ListCases(ctx, mod, 20, 0)
	require.NoError(t, err)
	require.Zero(t, total)
	require.Eventually(t, func() bool {
		return len(jobsOfType(t, ctx, c, jobTypeReportErasure)) == 1
	}, 5*time.Second, 10*time.Millisecond)
	job := jobsOfType(t, ctx, c, jobTypeReportErasure)[0]
	require.WithinRange(t, job.NextAttemptAt, earliest, latest)
	exists, err := c.KeyWrapper().KeyExists(ctx, ref)
	require.NoError(t, err)
	require.True(t, exists)
}

func TestReportDM(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	user := func(name string) string {
		return mustCreateUser(t, ctx, c, SystemActorID, name, name, "password123").Id
	}
	author, reader, mod := user("author"), user("reader"), user("reviewer")
	for _, id := range []string{author, mod} {
		if err := c.AssignAdminRole(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	dm, _, err := c.FindOrCreateDM(ctx, reader, []string{author})
	if err != nil {
		t.Fatal(err)
	}
	post := func(text string) string {
		e, err := c.PostMessage(ctx, KindDM, dm.Id, author, text, nil, "", "", nil, false)
		if err != nil {
			t.Fatal(err)
		}
		return e.Id
	}
	private, id := post("private"), post("reported")
	if err := c.ReportMessage(ctx, mod, dm.Id, id, c.CurrentMessageBodyVersion(id).reference.BodyEventID, evtv1.ReportCategory_REPORT_CATEGORY_SPAM, ""); err == nil {
		t.Fatal("outsider reported a DM")
	}
	if err := c.ReportMessage(ctx, reader, dm.Id, id, c.CurrentMessageBodyVersion(id).reference.BodyEventID, evtv1.ReportCategory_REPORT_CATEGORY_SPAM, ""); err != nil {
		t.Fatal(err)
	}
	if _, total, err := c.ListCases(ctx, author, 20, 0); err != nil || total != 0 {
		t.Fatalf("own content: %v", err)
	}
	page, total, err := c.ListCases(ctx, mod, 20, 0)
	if err != nil || total != 1 {
		t.Fatalf("list: %v", err)
	}
	v := page[0]
	if v.ContextRoomID != "" || !v.Evidence[0].Dm || v.Evidence[0].Body != "reported" || reportAllowed(v.Actions, reportRemove) {
		t.Fatal("wrong DM review scope")
	}
	if err := c.ResolveCase(ctx, mod, v.ID, v.Revision, reportRemove, ""); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("DM removal: %v", err)
	}
	require.NoError(t, c.AssignOwnerRole(ctx, author))
	scope := PermissionTargetScope{Kind: MatrixScopeDM}
	require.NoError(t, c.SetUserPermissionState(ctx, author, mod, scope, PermMessageManage, PermissionStateDeny))
	denied, _, err := c.ListCases(ctx, mod, 20, 0)
	require.NoError(t, err)
	require.False(t, reportAllowed(denied[0].Actions, reportDelete))
	require.ErrorIs(t, c.ResolveCase(ctx, mod, v.ID, v.Revision, reportDelete, ""), ErrPermissionDenied)
	require.NoError(t, c.SetUserPermissionState(ctx, author, mod, scope, PermMessageManage, PermissionStateAllow))
	if err := c.ResolveCase(ctx, mod, v.ID, v.Revision, reportDelete, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RoomTimelineReads().GetMessage(ctx, reader, dm.Id, id); err == nil {
		t.Fatal("reported message still readable")
	}
	if _, err := c.RoomTimelineReads().GetMessage(ctx, reader, dm.Id, private); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RoomTimelineReads().GetMessage(ctx, mod, dm.Id, private); err == nil {
		t.Fatal("reviewer read unrelated DM")
	}
}

func TestReportRoomDecisions(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, "", "General", "General discussion")
	member := func(name string) string {
		t.Helper()
		user := mustCreateUser(t, ctx, c, SystemActorID, name, name, "password123")
		if _, err := c.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
			t.Fatal(err)
		}
		return user.Id
	}
	author, reader, moderator, admin := member("author"), member("reader"), member("reviewer"), member("adminuser")
	if err := c.AssignServerRole(ctx, SystemActorID, moderator, RoleModerator); err != nil {
		t.Fatal(err)
	}
	if err := c.AssignAdminRole(ctx, admin); err != nil {
		t.Fatal(err)
	}
	report := func() string {
		t.Helper()
		msg, err := c.PostMessage(ctx, KindChannel, room.Id, author, "post", nil, "", "", nil, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.ReportMessage(ctx, reader, room.Id, msg.Id, c.CurrentMessageBodyVersion(msg.Id).reference.BodyEventID, evtv1.ReportCategory_REPORT_CATEGORY_SPAM, ""); err != nil {
			t.Fatal(err)
		}
		return msg.Id
	}
	entry := func(reviewer string) *ModerationCase {
		t.Helper()
		page, total, err := c.ListCases(ctx, reviewer, 20, 0)
		if err != nil || total != 1 {
			t.Fatalf("inbox %d %v", total, err)
		}
		return page[0]
	}
	first := report()
	v := entry(moderator)
	if v.ContextRoomID != room.Id || reportAllowed(v.Actions, reportDeactivate) {
		t.Fatal("incorrect moderator access")
	}
	_, seq, err := c.reportInbox(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Model a second reviewer who read the same case before deletion.
	stale := &caseDecision{messageID: first, seq: seq, event: newReportEvent(admin, &evtv1.ModerationCaseChangedEvent{
		CaseId: v.ID, Change: &evtv1.ModerationCaseChangedEvent_Closed{Closed: &evtv1.ReportClosed{Action: reportDeactivate}},
	})}
	if err := c.ResolveCase(ctx, moderator, v.ID, v.Revision, reportDelete, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.setUserDeactivated(ctx, admin, author, true, stale); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("stale batch: %v", err)
	}
	if u, err := c.GetUser(ctx, author); err != nil || u.GetDeactivated() {
		t.Fatal("losing decision changed account")
	}
	if _, err := c.RoomTimelineReads().GetMessage(ctx, reader, room.Id, first); err == nil {
		t.Fatal("message not removed")
	}
	report()
	v = entry(moderator)
	if err := c.ResolveCase(ctx, moderator, v.ID, v.Revision, reportRemove, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.requireRoomMember(ctx, author, room.Id); err == nil {
		t.Fatal("still in room")
	}
	if _, err := c.JoinRoom(ctx, author, KindChannel, author, room.Id); err != nil {
		t.Fatal(err)
	}
	report()
	v = entry(admin)
	if err := c.ResolveCase(ctx, admin, v.ID, v.Revision, reportDeactivate, ""); err != nil {
		t.Fatal(err)
	}
	if u, err := c.GetUser(ctx, author); err != nil || !u.GetDeactivated() {
		t.Fatalf("deactivation: %v", err)
	}

	// Replay the actual log into an empty inbox. Each decision must reference
	// a domain event in the same commit, and retries cannot act again.
	records, _, err := c.EventPublisher.SubjectEventsWithSubjectsAfter(ctx, evtstream.EventSubjectFilter(), seq)
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]evtv1.ReportAction{}
	decisions := map[string]bool{}
	for _, record := range records {
		e := record.Event
		switch {
		case e.GetMessageRetracted() != nil:
			actions[e.Id] = reportDelete
		case e.GetRoomMemberRemoved() != nil:
			actions[e.Id] = reportRemove
		case e.GetUserAccountDeactivationChanged() != nil:
			actions[e.Id] = reportDeactivate
		case e.GetModerationCaseChanged().GetClosed() != nil:
			f := e.GetModerationCaseChanged()
			if decisions[f.CaseId] || actions[f.GetClosed().ActionEventId] != f.GetClosed().Action {
				t.Fatal("duplicate or unlinked action")
			}
			decisions[f.CaseId] = true
		}
	}
	if len(decisions) != 3 {
		t.Fatalf("got %d decisions", len(decisions))
	}

	var replay ModerationProjection
	history, _, err := c.EventPublisher.SubjectEventsWithSubjectsAfter(ctx, evtstream.ReportSubjectFilter(), 0)
	require.NoError(t, err)
	for _, record := range history {
		require.NoError(t, replay.Apply(record.Event, record.Sequence))
	}
	require.Empty(t, replay.open)
	if err := c.ResolveCase(ctx, admin, v.ID, v.Revision, reportDeactivate, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("retry after replay: %v", err)
	}
}

func TestReportDeletedAuthor(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	user := func(name string) string {
		return mustCreateUser(t, ctx, c, SystemActorID, name, name, "password123").Id
	}
	author, reader, mod := user("author"), user("reader"), user("reviewer")
	for _, id := range []string{author, mod} {
		if err := c.AssignAdminRole(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	dm, _, err := c.FindOrCreateDM(ctx, reader, []string{author})
	if err != nil {
		t.Fatal(err)
	}
	post := func(text string) string {
		e, err := c.PostMessage(ctx, KindDM, dm.Id, author, text, nil, "", "", nil, false)
		if err != nil {
			t.Fatal(err)
		}
		return e.Id
	}
	id := post("reported")
	if err := c.ReportMessage(ctx, mod, dm.Id, id, c.CurrentMessageBodyVersion(id).reference.BodyEventID, evtv1.ReportCategory_REPORT_CATEGORY_SPAM, ""); err == nil {
		t.Fatal("outsider reported a DM")
	}
	if err := c.ReportMessage(ctx, reader, dm.Id, id, c.CurrentMessageBodyVersion(id).reference.BodyEventID, evtv1.ReportCategory_REPORT_CATEGORY_SPAM, ""); err != nil {
		t.Fatal(err)
	}
	if _, total, err := c.ListCases(ctx, author, 20, 0); err != nil || total != 0 {
		t.Fatalf("own content: %v", err)
	}
	c.config.DeletionGraceDays = 7
	// Keep the real request and worker, but shorten this test's persisted deadline.
	appendRequest := c.keyShredding.appendRequestAtFn
	var due time.Time
	c.keyShredding.appendRequestAtFn = func(ctx context.Context, subject string, event *evtv1.Event, filter string, seq uint64) (uint64, error) {
		req := event.GetUserKeyShreddingRequested()
		require.WithinDuration(t, time.Now().Add(7*24*time.Hour), req.EraseAt.AsTime(), time.Minute)
		due = time.Now().Add(2 * time.Second)
		req.EraseAt = timestamppb.New(due)
		return appendRequest(ctx, subject, event, filter, seq)
	}
	if err := c.DeleteUser(ctx, author, author); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RoomTimelineReads().GetMessage(ctx, reader, dm.Id, id); err == nil {
		t.Fatal("deleted author still visible")
	}
	page, total, err := c.ListCases(ctx, mod, 20, 0)
	if err != nil || total != 1 || page[0].Evidence[0].Body != "reported" || reportAllowed(page[0].Actions, reportDelete) {
		t.Fatalf("retained DM review failed: %v", err)
	}
	if _, err := c.RoomTimelineReads().GetMessage(ctx, reader, dm.Id, id); err == nil {
		t.Fatal("review restored access")
	}

	require.Eventually(t, func() bool {
		completed, err := c.keyShredding.factExists(ctx, author, evtstream.EventUserKeyShredded)
		return err == nil && completed
	}, 10*time.Second, 20*time.Millisecond)
	require.False(t, time.Now().Before(due))
	page, total, err = c.ListCases(ctx, mod, 20, 0)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.True(t, page[0].Evidence[0].Unavailable)
	require.Empty(t, page[0].Evidence[0].Body)
	require.Len(t, page[0].Evidence[0].Reports, 1)
}

// A missing or unknown state never authorizes a decision.
func TestReportIndependentMessagesAndUnreadableCase(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	author := mustCreateUser(t, ctx, c, SystemActorID, "author", "author", "password123").Id
	reader := mustCreateUser(t, ctx, c, SystemActorID, "reader", "reader", "password123").Id
	mod := mustCreateUser(t, ctx, c, SystemActorID, "reviewer", "reviewer", "password123").Id
	require.NoError(t, c.AssignAdminRole(ctx, mod))
	dm, _, err := c.FindOrCreateDM(ctx, reader, []string{author})
	require.NoError(t, err)
	report := func(text string) string {
		t.Helper()
		post, err := c.PostMessage(ctx, KindDM, dm.Id, author, text, nil, "", "", nil, false)
		require.NoError(t, err)
		require.NoError(t, c.ReportMessage(ctx, reader, dm.Id, post.Id, c.CurrentMessageBodyVersion(post.Id).reference.BodyEventID, evtv1.ReportCategory_REPORT_CATEGORY_SPAM, ""))
		return post.Id
	}
	first := report("first")
	groups, _, err := c.reportInbox(ctx)
	require.NoError(t, err)
	g, seq, err := c.findReport(ctx, mod, groups[0].first().CaseId)
	require.NoError(t, err)
	ref := g.first().GetSubmitted().ContentKey.WrappingKeyRef
	require.NoError(t, c.KeyWrapper().ShredKey(ctx, ref))
	second := report("second")
	page, total, err := c.ListCases(ctx, mod, 20, 0)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Len(t, page, 2)
	require.Nil(t, page[0].Author)
	require.Empty(t, page[0].Evidence)
	require.True(t, reportAllowed(page[0].Actions, reportDismiss))
	for _, action := range []evtv1.ReportAction{reportDeactivate, reportRemove, reportDelete} {
		require.False(t, reportAllowed(page[0].Actions, action))
		require.ErrorIs(t, c.ResolveCase(ctx, mod, page[0].ID, page[0].Revision, action, ""), ErrPermissionDenied)
	}
	require.Equal(t, second, page[1].MessageID)
	_, after, err := c.findReport(ctx, mod, page[0].ID)
	require.NoError(t, err)
	require.Equal(t, seq, after)
	require.NoError(t, c.ResolveCase(ctx, mod, page[0].ID, page[0].Revision, reportDismiss, ""))
	require.NoError(t, c.ReportMessage(ctx, reader, dm.Id, first, c.CurrentMessageBodyVersion(first).reference.BodyEventID, evtv1.ReportCategory_REPORT_CATEGORY_OTHER, ""))
	page, _, err = c.ListCases(ctx, mod, 20, 0)
	require.NoError(t, err)
	require.Len(t, page, 2)
	require.Equal(t, first, page[1].MessageID)
	require.Equal(t, "first", page[1].Evidence[0].Body)
}
