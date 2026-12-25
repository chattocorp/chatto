package core

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/events/memsize"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ModerationProjection keeps encrypted submissions for open cases only.
type ModerationProjection struct {
	mu        sync.RWMutex
	seq       uint64
	open      map[string]reportGroup
	byMessage map[string]string
	order     []string
}

func (p *ModerationProjection) Subjects() []string {
	return []string{evtstream.ReportSubjectFilter()}
}

func (p *ModerationProjection) estimate() (int64, int64, []ProjectionAdminMetric) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	// The keys and the order share the ID strings of the submissions.
	size := memsize.Map(p.open) + memsize.Map(p.byMessage) + memsize.Slice(p.order)
	for _, g := range p.open {
		size += memsize.Slice(g.submissions)
		for _, e := range g.submissions {
			size += protoBytes(e)
		}
	}
	return int64(len(p.open)), size, nil
}

func (p *ModerationProjection) Apply(e *evtv1.Event, seq uint64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if seq <= p.seq {
		return nil
	}
	if err := p.apply(e); err != nil {
		return err
	}
	p.seq = seq
	return nil
}

type reportGroup struct {
	submissions []*evtv1.Event
}

func (g reportGroup) first() *evtv1.ModerationCaseChangedEvent {
	return g.submissions[0].GetModerationCaseChanged()
}

func validEncrypted(data *evtv1.EncryptedData) bool {
	return len(data.GetCiphertext()) > 0 && len(data.GetNonce()) > 0
}

func newReportEvent(actor string, change *evtv1.ModerationCaseChangedEvent) *evtv1.Event {
	return newEvent(actor, &evtv1.Event{
		Event: &evtv1.Event_ModerationCaseChanged{ModerationCaseChanged: change},
	})
}

// apply validates the transition before advancing the replay cursor.
func (p *ModerationProjection) apply(e *evtv1.Event) error {
	f := e.GetModerationCaseChanged()
	if e.GetId() == "" || f.GetCaseId() == "" {
		return errors.New("missing inbox entry ID")
	}
	g, exists := p.open[f.CaseId]
	if sub := f.GetSubmitted(); sub != nil {
		if sub.MessageId == "" || sub.AuthorId == "" || !validEncrypted(sub.Report) {
			return errors.New("incomplete report submission")
		}
		if !exists {
			if p.byMessage[sub.MessageId] != "" || e.Id != f.CaseId || sub.ContentKey.GetWrappingKeyRef() == "" {
				return errors.New("invalid initial report")
			}
			if p.open == nil {
				p.open = make(map[string]reportGroup)
				p.byMessage = make(map[string]string)
			}
			p.open[f.CaseId] = reportGroup{submissions: []*evtv1.Event{e}}
			p.byMessage[sub.MessageId] = f.CaseId
			p.order = append(p.order, f.CaseId)
		} else {
			first := g.first().GetSubmitted()
			if sub.ContentKey != nil || sub.MessageId != first.MessageId || sub.AuthorId != first.AuthorId {
				return errors.New("invalid follow-up report")
			}
			g.submissions = append(g.submissions, e)
			p.open[f.CaseId] = g
		}
		return nil
	}
	if !exists {
		return errors.New("missing inbox entry")
	}

	switch change := f.Change.(type) {
	case *evtv1.ModerationCaseChangedEvent_Closed:
		if !validReportAction(change.Closed.GetAction()) || (change.Closed.Action == reportDismiss) != (change.Closed.ActionEventId == "") {
			return errors.New("invalid report decision")
		}
		if change.Closed.WrappingKeyRef != g.first().GetSubmitted().ContentKey.WrappingKeyRef {
			return errors.New("wrong case key")
		}
		delete(p.byMessage, g.first().GetSubmitted().MessageId)
		delete(p.open, f.CaseId)
		p.order = slices.DeleteFunc(p.order, func(id string) bool { return id == f.CaseId })
	default:
		return errors.New("unsupported inbox transition")
	}
	return nil
}

func (c *ChattoCore) reportInbox(ctx context.Context) ([]reportGroup, uint64, error) {
	p := c.reports.Projection()
	if err := waitForProjectionSubjectsCurrent(ctx, c.EventPublisher, "moderation", c.reports.Projector(), p.Subjects()...); err != nil {
		return nil, 0, err
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	groups := make([]reportGroup, 0, len(p.order))
	for _, id := range p.order {
		groups = append(groups, p.open[id])
	}
	return groups, p.seq, nil
}

func (c *ChattoCore) configureReportErasure() error {
	_, err := c.newEVTEffectJob(jobTypeReportErasure, c.reports.Projection().Subjects(), func(ctx context.Context, d events.DurableDelivery) error {
		e, err := decodeDurableCoreDelivery(d)
		if err != nil {
			return err
		}
		closed := e.GetModerationCaseChanged().GetClosed()
		if withinGrace(closed.GetEraseAt()) {
			return errors.New("case key erasure not due")
		}
		return c.KeyWrapper().ShredKey(ctx, closed.GetWrappingKeyRef())
	}, jobqueue.EffectOptions{NotBefore: erasureNotBefore, MaxAttempts: jobqueue.UnlimitedAttempts, RetryDelay: 30 * time.Second, Accept: func(d events.DurableDelivery) (bool, error) {
		e, err := decodeDurableCoreDelivery(d)
		return e.GetModerationCaseChanged().GetClosed() != nil, err
	}})
	return err
}

func (c *ChattoCore) appendReport(ctx context.Context, messageID string, e *evtv1.Event, seq uint64) error {
	a := evtstream.ReportAggregate(messageID)
	_, err := c.EventPublisher.AppendAt(ctx, a.SubjectFor(e), e, events.ExpectFilterSeq(a.AllEventsFilter(), seq))
	return err
}

// CanReviewReports limits private evidence to activated moderation roles.
func (c *ChattoCore) CanReviewReports(ctx context.Context, actor string) bool {
	return c.requireReviewer(ctx, actor) == nil
}

func (c *ChattoCore) requireReviewer(ctx context.Context, actor string) error {
	for _, role := range []string{RoleModerator, RoleAdmin, RoleOwner} {
		if privilegedRoleAllows(ctx, actor, role) && c.rbacModel.hasRole(actor, role) {
			return nil
		}
	}
	return ErrPermissionDenied
}

func (c *ChattoCore) reportKey(ctx context.Context, f *evtv1.ModerationCaseChangedEvent) ([]byte, error) {
	return c.unwrapEventKey(ctx, f.GetSubmitted().ContentKey, []byte(f.CaseId))
}

func decryptCaseValue(key []byte, data *evtv1.EncryptedData, binding string, dest proto.Message) error {
	b, err := encryption.DecryptWithContentKey(key, data.GetCiphertext(), data.GetNonce(), []byte(binding))
	if err != nil {
		return err
	}
	if err := proto.Unmarshal(b, dest); err != nil {
		return errInvalidReport
	}
	return nil
}

// Bind the private submission to its immutable event ID.
func reportBinding(e *evtv1.Event) string {
	return "report:" + e.Id
}

var errInvalidReport = errors.New("invalid private report")

func reportDataUnavailable(err error) bool {
	return errors.Is(err, errInvalidReport) ||
		errors.Is(err, ErrMessageBodyCorrupt) ||
		errors.Is(err, encryption.ErrKeyNotFound) ||
		errors.Is(err, encryption.ErrDecryptionFailed) ||
		errors.Is(err, encryption.ErrInvalidNonceSize)
}

func (g reportGroup) revision() string { return g.submissions[len(g.submissions)-1].Id }

func readReport(e *evtv1.Event, key []byte) (*evtv1.PrivateReport, error) {
	report := new(evtv1.PrivateReport)
	if err := decryptCaseValue(key, e.GetModerationCaseChanged().GetSubmitted().Report, reportBinding(e), report); err != nil {
		return nil, err
	}
	if report.ReporterId == "" || report.Version.GetBodySequence() == 0 || report.Version.GetRoomId() == "" || report.Version.GetBodyEventId() == "" {
		return nil, errInvalidReport
	}
	return report, nil
}

// ReportMessage checks visibility through the same path as GetMessage. Use
// the canonical ID so an echo cannot create a second review for one reply.
func (c *ChattoCore) ReportMessage(ctx context.Context, actor, room, id, expectedVersion string, category evtv1.ReportCategory, note string) error {
	if category < evtv1.ReportCategory_REPORT_CATEGORY_SPAM || category > evtv1.ReportCategory_REPORT_CATEGORY_OTHER || utf8.RuneCountInString(note) > 1000 {
		return ErrInvalidArgument
	}
	result, err := c.RoomTimelineReads().GetMessage(ctx, actor, room, id)
	if err != nil {
		return err
	}
	version := c.CurrentMessageBodyVersion(id)
	b, err := c.GetFullMessageBody(ctx, id)
	if err != nil {
		return err
	}
	if b == nil {
		return ErrMessageNotFound
	}
	if !version.current || expectedVersion != version.reference.BodyEventID || version != c.CurrentMessageBodyVersion(id) {
		return ErrReportedVersionChanged
	}
	if b.AuthorId == actor {
		return ErrPermissionDenied
	}
	_, err = retryOnConflict(ctx, "report message", nil, func(int) (bool, error) {
		lane := evtstream.ReportAggregate(b.MessageEventID)
		tail, err := c.EventPublisher.LastSubjectPosition(ctx, lane.AllEventsFilter())
		if err != nil {
			return false, err
		}
		if !tail.IsZero() {
			if err = c.reports.Projector().WaitFor(ctx, tail); err != nil {
				return false, err
			}
		}
		p := c.reports.Projection()
		p.mu.RLock()
		g, exists := p.open[p.byMessage[b.MessageEventID]]
		p.mu.RUnlock()
		seq := tail.Seq
		sub := &evtv1.ReportSubmitted{MessageId: b.MessageEventID, AuthorId: b.AuthorId}
		f := &evtv1.ModerationCaseChangedEvent{Change: &evtv1.ModerationCaseChangedEvent_Submitted{Submitted: sub}}
		e := newReportEvent(SystemActorID, f)
		report := &evtv1.PrivateReport{ReporterId: actor, Category: category, Note: note}
		var key []byte
		if exists {
			f.CaseId = g.first().CaseId
			key, err = c.reportKey(ctx, g.first())
			if err != nil {
				return false, err
			}
			for _, prior := range g.submissions {
				r, err := readReport(prior, key)
				if err != nil {
					return false, err
				}
				if r.Version.BodyEventId == expectedVersion && r.ReporterId == actor {
					return true, nil
				}
			}
		}
		// This key protects only the report and its private reference.
		var ref string
		cleanup := true
		defer func() {
			if cleanup && ref != "" {
				c.eraseReport(context.WithoutCancel(ctx), ref)
			}
		}()
		if key == nil {
			f.CaseId = e.Id
			key, err = encryption.GenerateKey()
			if err != nil {
				return false, err
			}
			ref, err = c.KeyWrapper().CreateKey(ctx, "message-report")
			if err != nil {
				return false, err
			}
			sub.ContentKey, err = c.wrapEventKey(ctx, ref, key, []byte(e.Id))
			if err != nil {
				return false, err
			}
		}
		report.Version = &evtv1.ReportedVersion{
			RoomId: room, Dm: result.Kind == KindDM, BodyEventId: version.reference.BodyEventID, BodySequence: version.reference.StreamSeq, PostedAt: timestamppb.New(b.CreatedAt),
		}
		if b.UpdatedAt != nil {
			report.Version.EditedAt = timestamppb.New(*b.UpdatedAt)
		}
		sub.Report, err = encryptCaseValue(key, reportBinding(e), report)
		if err != nil {
			return false, err
		}
		err = c.appendReport(ctx, b.MessageEventID, e, seq)
		cleanup = errors.Is(err, events.ErrConflict)
		return err == nil, err
	})
	return err
}

func encryptCaseValue(key []byte, binding string, v proto.Message) (*evtv1.EncryptedData, error) {
	data, err := proto.Marshal(v)
	if err != nil {
		return nil, err
	}
	encrypted, err := encryption.EncryptWithContentKey(key, data, []byte(binding))
	if err != nil {
		return nil, err
	}
	return &evtv1.EncryptedData{Ciphertext: encrypted.Ciphertext, Nonce: encrypted.Nonce}, nil
}

const reportChunk = 512 * 1024

func (c *ChattoCore) eraseReport(ctx context.Context, ref string) {
	if err := c.KeyWrapper().ShredKey(ctx, ref); err != nil {
		c.logger.Error("report key removal failed")
	}
}

// ModerationCase is the private, short-lived view of an open message.
type ModerationCase struct {
	ID, MessageID, AuthorID, ContextRoomID string
	ThreadRootID, RoomName                 string
	Author                                 *readmodel.User
	Revision                               string
	Evidence                               []CaseEvidence
	Actions                                *apiv1.ReportActions
	deleteTarget                           *evtv1.ReportedVersion
}

// EvidenceFile points to the original object. Never serialize its storage key.
type EvidenceFile struct {
	Attachment  *evtv1.Attachment
	Description string
}

// CaseEvidence is resolved for one authorized request only.
type CaseEvidence struct {
	ID string
	*evtv1.ReportedVersion
	Body        string
	Unavailable bool
	Files       []EvidenceFile
	Reports     []ReportSubmission
}

// ReportSubmission keeps each note with its current reporter identity and original time.
type ReportSubmission struct {
	Reporter *readmodel.User

	Report *evtv1.PrivateReport
	Time   *timestamppb.Timestamp
}

const (
	reportDismiss    = evtv1.ReportAction_REPORT_ACTION_DISMISS
	reportDelete     = evtv1.ReportAction_REPORT_ACTION_DELETE_MESSAGE
	reportRemove     = evtv1.ReportAction_REPORT_ACTION_REMOVE_FROM_ROOM
	reportDeactivate = evtv1.ReportAction_REPORT_ACTION_DEACTIVATE_ACCOUNT
)

func validReportAction(action evtv1.ReportAction) bool {
	switch action {
	case reportDismiss, reportDelete, reportRemove, reportDeactivate:
		return true
	}
	return false
}

func (c *ChattoCore) reviewReport(ctx context.Context, actor string, g reportGroup) (*ModerationCase, error) {
	f := g.first().GetSubmitted()
	if f.AuthorId == actor {
		return nil, ErrPermissionDenied
	}
	key, err := c.reportKey(ctx, g.first())
	if err != nil {
		return nil, err
	}
	v := &ModerationCase{ID: g.first().CaseId, Revision: g.revision(), MessageID: f.MessageId, AuthorID: f.AuthorId}
	versions := map[string]int{}
	ids := []string{f.AuthorId}
	for _, e := range g.submissions {
		sub := e.GetModerationCaseChanged().GetSubmitted()
		r, err := readReport(e, key)
		if err != nil {
			return nil, err
		}
		index, ok := versions[r.Version.BodyEventId]
		if !ok {
			index = len(v.Evidence)
			versions[r.Version.BodyEventId] = index
			evidence, err := c.resolveEvidence(ctx, sub, r.Version, e.Id)
			if err != nil {
				return nil, err
			}
			v.Evidence = append(v.Evidence, evidence)
		}
		row := &v.Evidence[index]
		row.Reports = append(row.Reports, ReportSubmission{Report: r, Time: e.CreatedAt})
	}
	for _, version := range v.Evidence {
		for _, report := range version.Reports {
			ids = append(ids, report.Report.ReporterId)
		}
	}
	users, err := c.GetUserReferences(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i, user := range users {
		if user == nil || user.GetDeleted() {
			users[i] = DeletedUserReference(ids[i])
		}
	}
	v.Author = users[0]
	reporters := users[1:]
	for _, version := range v.Evidence {
		for i := range version.Reports {
			version.Reports[i].Reporter = reporters[0]
			reporters = reporters[1:]
		}
	}
	b := v.Evidence[0]
	if !b.Dm {
		if room, err := c.GetRoom(ctx, KindChannel, b.RoomId); err == nil {
			v.RoomName = room.Name
		}
		if _, err := c.RoomTimelineReads().GetMessage(ctx, actor, b.RoomId, f.MessageId); err == nil {
			v.ContextRoomID = b.RoomId
			if entry, ok := c.roomModel.timelineEntry(f.MessageId); ok {
				v.ThreadRootID = entry.ThreadRootEventID
			}
		}
	}
	a := &apiv1.ReportActions{}
	v.Actions = a
	a.Dismiss = apiv1.ReportDismissState_REPORT_DISMISS_STATE_ALLOWED.Enum()
	a.DeleteMessage = apiv1.ReportDeleteMessageState_REPORT_DELETE_MESSAGE_STATE_MESSAGE_UNAVAILABLE.Enum()
	current := c.CurrentMessageBodyVersion(f.MessageId)
	if current.current && current.reference.AuthorID == f.AuthorId && !v.Author.GetDeleted() {
		for _, ev := range v.Evidence {
			if ev.Unavailable || ev.BodyEventId != current.reference.BodyEventID || ev.RoomId != current.reference.RoomID {
				continue
			}
			a.DeleteMessage = apiv1.ReportDeleteMessageState_REPORT_DELETE_MESSAGE_STATE_PERMISSION_DENIED.Enum()
			if c.authorizeReportedDeletion(ctx, actor, ev.ReportedVersion, f.MessageId) == nil {
				a.DeleteMessage = apiv1.ReportDeleteMessageState_REPORT_DELETE_MESSAGE_STATE_ALLOWED.Enum()
				v.deleteTarget = ev.ReportedVersion
			}
			break
		}
	}
	a.RemoveFromRoom = apiv1.ReportRemoveFromRoomState_REPORT_REMOVE_FROM_ROOM_STATE_NOT_APPLICABLE.Enum()
	if !b.Dm {
		if _, err := c.RoomCommands().authorizeRoomRemoval(ctx, actor, b.RoomId); err != nil {
			a.RemoveFromRoom = apiv1.ReportRemoveFromRoomState_REPORT_REMOVE_FROM_ROOM_STATE_PERMISSION_DENIED.Enum()
		} else if room, _, err := c.requireRoomMember(ctx, f.AuthorId, b.RoomId); err == nil && !room.GetUniversal() {
			a.RemoveFromRoom = apiv1.ReportRemoveFromRoomState_REPORT_REMOVE_FROM_ROOM_STATE_ALLOWED.Enum()
		}
	}
	a.DeactivateAccount = apiv1.ReportDeactivateAccountState_REPORT_DEACTIVATE_ACCOUNT_STATE_PERMISSION_DENIED.Enum()
	if v.Author.GetDeleted() || v.Author.GetDeactivated() {
		a.DeactivateAccount = apiv1.ReportDeactivateAccountState_REPORT_DEACTIVATE_ACCOUNT_STATE_ACCOUNT_UNAVAILABLE.Enum()
	} else if ok, err := c.CanChangeUserDeactivation(ctx, actor, f.AuthorId); err == nil && ok {
		a.DeactivateAccount = apiv1.ReportDeactivateAccountState_REPORT_DEACTIVATE_ACCOUNT_STATE_ALLOWED.Enum()
	}
	return v, nil
}

// ListCases paginates before decrypting evidence.
func (c *ChattoCore) ListCases(ctx context.Context, actor string, limit, offset int) ([]*ModerationCase, int, error) {
	if err := c.requireReviewer(ctx, actor); err != nil {
		return nil, 0, err
	}
	if offset < 0 || limit < 1 || limit > 50 {
		return nil, 0, ErrInvalidArgument
	}
	groups, _, err := c.reportInbox(ctx)
	if err != nil {
		return nil, 0, err
	}
	groups = slices.DeleteFunc(groups, func(g reportGroup) bool { return g.first().GetSubmitted().AuthorId == actor })
	var out []*ModerationCase
	offset = min(offset, len(groups))
	for _, g := range groups[offset:min(offset+limit, len(groups))] {
		v, err := c.reviewReport(ctx, actor, g)
		if reportDataUnavailable(err) {
			// No identities or actions against a user without authenticated case data.
			v = &ModerationCase{ID: g.first().CaseId, Revision: g.revision(), Actions: &apiv1.ReportActions{Dismiss: apiv1.ReportDismissState_REPORT_DISMISS_STATE_ALLOWED.Enum()}}
		} else if err != nil {
			return nil, 0, err
		}
		out = append(out, v)
	}
	return out, len(groups), nil
}

func (c *ChattoCore) findReport(ctx context.Context, actor, id string) (reportGroup, uint64, error) {
	if err := c.requireReviewer(ctx, actor); err != nil {
		return reportGroup{}, 0, err
	}
	p := c.reports.Projection()
	if err := waitForProjectionSubjectsCurrent(ctx, c.EventPublisher, "moderation", c.reports.Projector(), p.Subjects()...); err != nil {
		return reportGroup{}, 0, err
	}
	p.mu.RLock()
	g, ok := p.open[id]
	cursor := p.seq
	p.mu.RUnlock()
	if !ok || g.first().GetSubmitted().AuthorId == actor {
		return reportGroup{}, 0, ErrNotFound
	}
	// Also handles earlier private development events on the singleton lane.
	seq, err := c.EventPublisher.LastSubjectSeq(ctx, evtstream.ReportAggregate(g.first().GetSubmitted().MessageId).AllEventsFilter())
	if err != nil {
		return reportGroup{}, 0, err
	}
	if seq > cursor {
		return reportGroup{}, 0, ErrInvalidArgument
	}
	return g, seq, nil
}

func (c *ChattoCore) authorizeReportedDeletion(ctx context.Context, actor string, b *evtv1.ReportedVersion, id string) error {
	if err := c.requireReviewer(ctx, actor); err != nil {
		return err
	}
	if !b.Dm {
		return c.authorizeMessageMutation(ctx, actor, KindChannel, b.RoomId, id, messageMutationAuthorization{}, time.Now())
	}
	ok, err := c.CanManageOthersMessage(ctx, actor, KindDM, b.RoomId)
	if err != nil {
		return err
	}
	if !ok {
		return ErrPermissionDenied
	}
	return nil
}

// StreamEvidenceAttachment opens one authorized reader for the whole download.
func (c *ChattoCore) StreamEvidenceAttachment(ctx context.Context, actor, id, evidenceID string, index uint32, send func([]byte) error) error {
	g, _, err := c.findReport(ctx, actor, id)
	if err != nil {
		return err
	}
	key, err := c.reportKey(ctx, g.first())
	if err != nil {
		return err
	}
	for _, e := range g.submissions {
		if e.Id != evidenceID {
			continue
		}
		sub := e.GetModerationCaseChanged().GetSubmitted()
		r, err := readReport(e, key)
		if err != nil {
			return err
		}
		b, err := c.resolveEvidence(ctx, sub, r.Version, e.Id)
		if err != nil {
			return err
		}
		if b.Unavailable {
			return ErrNotFound
		}
		if uint64(index) >= uint64(len(b.Files)) {
			return ErrInvalidArgument
		}
		reader, info, err := c.GetAttachmentReader(ctx, b.Files[index].Attachment)
		if err != nil {
			return err
		}
		if closer, ok := reader.(io.Closer); ok {
			defer closer.Close()
		}
		for left := info.Size; left > 0; {
			block := make([]byte, min(int64(reportChunk), left))
			if _, err := io.ReadFull(reader, block); err != nil {
				return err
			}
			if err := send(block); err != nil {
				return err
			}
			left -= int64(len(block))
		}
		return nil
	}
	return ErrNotFound
}

// caseDecision joins the domain write to its private decision. Keep the
// domain event first so existing projection waits use the domain sequence.
// Both guards must succeed, even when two reviewers choose different actions.
type caseDecision struct {
	messageID      string
	deletionBodyID string
	event          *evtv1.Event
	seq            uint64
}

func (d *caseDecision) commit(ctx context.Context, publisher *evtstream.Publisher, entries []evtstream.BatchEntry) ([]uint64, error) {
	if d == nil {
		return publisher.AppendBatch(ctx, entries)
	}
	closed := d.event.GetModerationCaseChanged().GetClosed()
	closed.ActionEventId = entries[0].Event.Id
	a := evtstream.ReportAggregate(d.messageID)
	decision := evtstream.BatchEntry{
		Subject: a.SubjectFor(d.event),
		Event:   d.event,
		Expect:  events.ExpectFilterSeq(a.AllEventsFilter(), d.seq),
	}
	seqs, err := publisher.AppendBatch(ctx, append(entries, decision))
	if err != nil {
		closed.ActionEventId = ""
		// A new report or decision invalidates this review. A domain retry
		// cannot update the reviewer's view of the case.
		if errors.Is(err, events.ErrConflict) {
			tail, readErr := publisher.LastSubjectSeq(ctx, a.AllEventsFilter())
			if readErr != nil {
				return nil, readErr
			}
			if tail != d.seq {
				return nil, ErrInvalidArgument
			}
		}
		return nil, err
	}
	return seqs[:len(entries)], nil
}

func reportAllowed(a *apiv1.ReportActions, action evtv1.ReportAction) bool {
	switch action {
	case reportDismiss:
		return a.GetDismiss() == apiv1.ReportDismissState_REPORT_DISMISS_STATE_ALLOWED
	case reportDelete:
		return a.GetDeleteMessage() == apiv1.ReportDeleteMessageState_REPORT_DELETE_MESSAGE_STATE_ALLOWED
	case reportRemove:
		return a.GetRemoveFromRoom() == apiv1.ReportRemoveFromRoomState_REPORT_REMOVE_FROM_ROOM_STATE_ALLOWED
	case reportDeactivate:
		return a.GetDeactivateAccount() == apiv1.ReportDeactivateAccountState_REPORT_DEACTIVATE_ACCOUNT_STATE_ALLOWED
	}
	return false
}

// ResolveCase commits one decision for exactly the submissions reviewed.
func (c *ChattoCore) ResolveCase(ctx context.Context, actor, id, revision string, action evtv1.ReportAction, reason string) error {
	if utf8.RuneCountInString(reason) > 1000 {
		return ErrInvalidArgument
	}
	g, seq, err := c.findReport(ctx, actor, id)
	if err != nil {
		return err
	}
	if !validReportAction(action) || revision != g.revision() {
		return ErrInvalidArgument
	}
	sub := g.first().GetSubmitted()
	// Dismissal is available even when the case key is gone.
	var review *ModerationCase
	if action != reportDismiss {
		review, err = c.reviewReport(ctx, actor, g)
		if reportDataUnavailable(err) {
			return ErrPermissionDenied
		}
		if err != nil {
			return err
		}
		if !reportAllowed(review.Actions, action) {
			return ErrPermissionDenied
		}
	}
	closed := &evtv1.ReportClosed{
		Action:         action,
		WrappingKeyRef: g.first().GetSubmitted().ContentKey.WrappingKeyRef,
		EraseAt:        c.erasureDeadline(),
	}
	finish := newReportEvent(actor, &evtv1.ModerationCaseChangedEvent{CaseId: id, Change: &evtv1.ModerationCaseChangedEvent_Closed{Closed: closed}})
	if reason != "" {
		closed.Reason, err = c.encryptUserPIIString(ctx, finish.Id, actor, "moderation_case_changed", "reason", reason)
		if err != nil {
			return err
		}
	}
	decision := &caseDecision{messageID: sub.MessageId, event: finish, seq: seq}
	switch action {
	case reportDismiss:
		err = c.appendReport(ctx, sub.MessageId, finish, seq)
	case reportDeactivate:
		err = c.setUserDeactivated(ctx, actor, sub.AuthorId, true, decision)
	case reportRemove:
		err = c.RoomCommands().RemoveUser(ctx, RoomRemoveUserInput{
			ActorID: actor, RoomID: review.Evidence[0].RoomId, UserID: sub.AuthorId, Reason: "Moderation", decision: decision,
		})
	case reportDelete:
		target := review.deleteTarget
		decision.deletionBodyID = target.BodyEventId
		if target.Dm {
			authorize := func(ctx context.Context) error { return c.authorizeReportedDeletion(ctx, actor, target, sub.MessageId) }
			err = c.DeleteMessage(ctx, actor, KindDM, target.RoomId, sub.MessageId, withDeleteMessageCommitAuthorization(authorize), withCaseDecision(decision))
		} else {
			err = c.Messages().DeleteMessage(ctx, MessageDeleteInput{ActorID: actor, RoomID: target.RoomId, EventID: sub.MessageId, decision: decision})
		}
	}
	// A concurrent manual action can make the domain command a no-op.
	// Never claim that it closed this case.
	if err == nil && action != reportDismiss && closed.ActionEventId == "" {
		return ErrInvalidArgument
	}
	if err != nil {
		return err
	}
	return waitForProjectionSubjectsCurrent(ctx, c.EventPublisher, "moderation", c.reports.Projector(), c.reports.Projection().Subjects()...)
}
