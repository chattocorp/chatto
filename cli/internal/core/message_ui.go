package core

import (
	"context"
	"errors"
	"slices"

	"github.com/chattocorp/chatto/cli/internal/genui"
	pub "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	state "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	rt "github.com/chattocorp/chatto/cli/internal/pb/chatto/realtime/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/nats-io/nats.go/jetstream"
	"golang.org/x/sync/errgroup"
)

// UIChange replaces one document. An empty Viewer selects the shared view.
type UIChange struct {
	Viewer, Document string
	Clear            bool
}

// UIView is resolved for a single authorized reader. No publication revision crosses this boundary.
type UIView struct{ EventID, InstanceID, ID, Document string }

// UIPublication contains only author-visible metadata.
type UIPublication struct {
	Revision  string
	Available bool
}

func validateUIDocument(doc string) error {
	if genui.Validate([]byte(doc)) != nil {
		return invalidArgument("invalid GenUI document")
	}
	return nil
}

func (c *ChattoCore) limitUI(ctx context.Context, author, id string) error {
	key := "author." + author
	if id != "" {
		key = "message." + id
	}
	return c.allowRateLimit(ctx, "genui.publish", c.rateLimitHash("genui.publish", key))
}
func (c *ChattoCore) requireUIPublisher(ctx context.Context, user string, kind RoomKind, room string) error {
	if c.CaptureUserContentSnapshot(user).Deleted() || c.userModel.users.Projection().Deactivated(user) {
		return ErrPermissionDenied
	}
	ok, err := c.PermResolver().HasRoomPermission(ctx, user, kind, room, PermGenUIPublish)
	if err != nil {
		return err
	}
	if !ok {
		return ErrPermissionDenied
	}
	return nil
}

func (c *ChattoCore) uiReader(ctx context.Context, user, room, id string) (RoomKind, error) {
	_, kind, err := c.requireRoomMember(ctx, user, room)
	if err != nil {
		return kind, err
	}
	ok, err := c.CanReadMessage(ctx, user, kind, room, id)
	if errors.Is(err, ErrNotFound) {
		return kind, ErrMessageNotFound
	}
	if err != nil {
		return kind, err
	}
	if !ok {
		return kind, ErrPermissionDenied
	}
	return kind, nil
}

// uiSource resolves echoes only after checking the requested placement.
func (c *ChattoCore) uiSource(ctx context.Context, user, room, id string) (*TimelineEntry, RoomKind, error) {
	kind, err := c.uiReader(ctx, user, room, id)
	if err != nil {
		return nil, kind, err
	}
	entry, ok := c.roomModel.timelineEntry(id)
	if !ok || entry.RoomID != room || !entry.IsMessagePost() || c.roomModel.isHiddenEcho(id) || c.roomModel.messageHydrationState(id).HasDeletedAt {
		return nil, kind, ErrMessageNotFound
	}
	if entry.EchoOfEventID != "" {
		id = entry.EchoOfEventID
		if _, err = c.uiReader(ctx, user, room, id); err != nil {
			return nil, kind, err
		}
		entry, ok = c.roomModel.timelineEntry(id)
		if !ok || entry.RoomID != room || !entry.IsMessagePost() || entry.EchoOfEventID != "" {
			return nil, kind, ErrMessageNotFound
		}
	}
	if body, deleted, found := c.roomModel.latestBodyReference(id); !found || deleted || body.StreamSeq == 0 {
		return nil, kind, ErrMessageNotFound
	}
	return entry, kind, nil
}

// GetMessageUI returns only the caller's effective document. An unavailable
// private document must never reveal an older shared form.
func (c *ChattoCore) GetMessageUI(ctx context.Context, user, room, id string) (UIView, error) {
	views, err := c.readMessageUIs(ctx, user, room, []string{id}, false)
	if err != nil {
		return UIView{}, err
	}
	return views[0], nil
}

// BatchGetMessageUIs preserves request order and skips inaccessible messages.
func (c *ChattoCore) BatchGetMessageUIs(ctx context.Context, user, room string, ids []string) ([]UIView, error) {
	return c.readMessageUIs(ctx, user, room, ids, true)
}

func skipUIRead(err error) bool {
	return errors.Is(err, ErrMessageNotFound) || errors.Is(err, ErrPermissionDenied) || errors.Is(err, ErrNotRoomMember)
}

func (c *ChattoCore) readMessageUIs(ctx context.Context, user, room string, ids []string, batch bool) ([]UIView, error) {
	if len(ids) > 20 {
		return nil, ErrLimitExceeded
	}
	if err := c.roomModel.waitForContentCurrent(ctx); err != nil {
		return nil, err
	}
	views := make([]UIView, len(ids))
	group, readCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for i, id := range ids {
		group.Go(func() error {
			v, err := c.readUI(readCtx, user, room, id)
			if batch && skipUIRead(err) {
				return nil
			}
			views[i] = v
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	// A retraction or access change can commit while the reads are in flight.
	if err := c.roomModel.waitForContentCurrent(ctx); err != nil {
		return nil, err
	}
	result := views[:0]
	for i, v := range views {
		if v.EventID == "" {
			continue
		}
		_, _, err := c.uiSource(ctx, user, room, ids[i])
		if batch && skipUIRead(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, nil
}

func (c *ChattoCore) readUI(ctx context.Context, user, room, id string) (UIView, error) {
	entry, kind, err := c.uiSource(ctx, user, room, id)
	if err != nil {
		return UIView{}, err
	}
	r, err := c.loadUI(ctx, entry)
	if err != nil {
		return UIView{}, err
	}
	if r.sequence == 0 {
		return UIView{}, ErrMessageNotFound
	}
	fallback := UIView{EventID: entry.EventID}
	author := timelineEntryMessageAuthorID(entry)
	if _, err = c.uiReader(ctx, author, room, entry.EventID); err != nil || c.requireUIPublisher(ctx, author, kind, room) != nil {
		return fallback, nil
	}
	if r.snapshot == nil {
		return fallback, nil
	}
	v := UIView{
		EventID:    entry.EventID,
		InstanceID: r.snapshot.InstanceId,
		ID:         r.snapshot.Shared.GetViewId(),
		Document:   r.snapshot.Shared.GetJson(),
	}
	if personal, ok := r.snapshot.Viewers[user]; ok {
		v.ID = personal.GetViewId()
		if personal.GetDocument() != nil {
			raw, err := r.open(ctx, c, user, v.ID, personal.Document)
			if err != nil && !uiUnavailable(err) {
				return UIView{}, err
			}
			if err != nil {
				return fallback, nil
			}
			v.Document = string(raw)
		}
	}
	if v.ID == "" || validateUIDocument(v.Document) != nil {
		return fallback, nil
	}
	return v, nil
}

// MessageUIPublication exposes only the precondition for the next author write.
func (c *ChattoCore) MessageUIPublication(ctx context.Context, user, room, id string) (UIPublication, error) {
	if err := c.roomModel.waitForContentCurrent(ctx); err != nil {
		return UIPublication{}, err
	}
	entry, kind, err := c.uiSource(ctx, user, room, id)
	if err != nil {
		return UIPublication{}, err
	}
	if timelineEntryMessageAuthorID(entry) != user {
		return UIPublication{}, ErrNotMessageAuthor
	}
	if err = c.requireUIPublisher(ctx, user, kind, room); err != nil {
		return UIPublication{}, err
	}
	r, err := c.loadUI(ctx, entry)
	if err != nil {
		return UIPublication{}, err
	}
	if r.sequence == 0 {
		return UIPublication{}, ErrMessageNotFound
	}
	return UIPublication{Revision: r.revision, Available: r.snapshot != nil}, nil
}

// UI lives outside the room aggregate. Authorize against current room state
// and serialize competing publishers with the snapshot revision.
func (c *ChattoCore) uiMutation(ctx context.Context, user, room, id string, remove bool) (*TimelineEntry, RoomKind, error) {
	var entry *TimelineEntry
	var kind RoomKind
	if err := c.roomModel.waitForContentCurrent(ctx); err != nil {
		return nil, kind, err
	}
	err := c.authorizeAtStableInputs(ctx, func() error {
		var err error
		entry, kind, err = c.uiSource(ctx, user, room, id)
		if err != nil {
			return err
		}
		target, err := c.FindRoomByID(ctx, room)
		if err != nil {
			return err
		}
		if target.GetArchived() {
			return ErrRoomArchived
		}
		if remove {
			if timelineEntryMessageAuthorID(entry) == user {
				return nil
			}
			allowed, err := c.authorization.messagePermission(ctx, user, kind, room, entry.EventID, PermMessageManage)
			if err != nil {
				return err
			}
			if !allowed {
				return ErrPermissionDenied
			}
			return nil
		}
		if entry.HistoricalImport {
			return ErrMessageNotFound
		}
		if err = c.requireUIPublisher(ctx, user, kind, room); err != nil {
			return err
		}
		// UI publication is independent of text editing. uiSource already
		// checked the original message and its current body.
		if timelineEntryMessageAuthorID(entry) != user {
			return ErrNotMessageAuthor
		}
		return nil
	})
	return entry, kind, err
}

// DeleteMessageUI removes the current snapshot. An authorized author can attach again.
func (c *ChattoCore) DeleteMessageUI(ctx context.Context, user, room, id string) error {
	for range 5 {
		entry, kind, err := c.uiMutation(ctx, user, room, id, true)
		if err != nil {
			return err
		}
		key := uiKey(room, entry.EventID)
		item, err := c.storage.runtimeStateKV.Get(ctx, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return ErrMessageNotFound
		}
		if err != nil {
			return err
		}
		revision, err := c.storage.runtimeStateKV.DeleteAt(ctx, key, item.Revision())
		if errors.Is(err, jetstream.ErrKeyRevisionMismatch) {
			continue
		}
		if err != nil {
			return err
		}
		if err = c.messageUI.wait(ctx, revision); err != nil {
			return err
		}
		c.notifyUI(ctx, user, kind, room, entry.EventID, nil, true)
		return nil
	}
	return events.ErrConflict
}

func validateChanges(changes []UIChange) error {
	if len(changes) == 0 || len(changes) > 129 {
		return invalidArgument("invalid view count")
	}
	seen := map[string]bool{}
	for _, ch := range changes {
		if seen[ch.Viewer] || ch.Clear && ch.Document != "" {
			return invalidArgument("invalid audience change")
		}
		seen[ch.Viewer] = true
		if !ch.Clear {
			if err := validateUIDocument(ch.Document); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *uiRecord) apply(ctx context.Context, c *ChattoCore, entry *TimelineEntry, changes []UIChange) error {
	if r.snapshot == nil {
		r.snapshot = new(state.MessageUISnapshot)
	}
	s := r.snapshot
	if s.InstanceId == "" {
		s.InstanceId = NewEventID()
	}
	for viewer := range s.Viewers {
		if c.CaptureUserContentSnapshot(viewer).Deleted() {
			delete(s.Viewers, viewer)
		}
	}
	if s.Viewers == nil {
		s.Viewers = map[string]*state.PersonalMessageUI{}
	}
	// Apply shared first so the outcome is independent of request order.
	for _, ch := range changes {
		if ch.Viewer == "" {
			s.Shared = nil
			if !ch.Clear {
				s.Shared = &state.SharedMessageUI{ViewId: NewEventID(), Json: ch.Document}
			}
			for user, v := range s.Viewers {
				if v.Document == nil {
					delete(s.Viewers, user)
				}
			}
		} else if !ch.Clear {
			if c.CaptureUserContentSnapshot(ch.Viewer).Deleted() {
				return ErrPermissionDenied
			}
			if s.Viewers[ch.Viewer] != nil && s.Viewers[ch.Viewer].Document != nil {
				continue
			}
			if _, err := c.uiReader(ctx, ch.Viewer, entry.RoomID, entry.EventID); err != nil {
				return ErrPermissionDenied
			}
		}
	}
	for _, ch := range changes {
		if ch.Viewer == "" {
			continue
		}
		if ch.Clear {
			if s.Viewers[ch.Viewer] != nil && s.Shared != nil {
				s.Viewers[ch.Viewer] = &state.PersonalMessageUI{ViewId: NewEventID()}
			} else {
				delete(s.Viewers, ch.Viewer)
			}
			continue
		}
		id := NewEventID()
		box, err := r.seal(ctx, c, ch.Viewer, id, []byte(ch.Document))
		if err != nil {
			return err
		}
		s.Viewers[ch.Viewer] = &state.PersonalMessageUI{ViewId: id, Document: box}
	}
	return nil
}

// SetMessageUI conditionally changes all requested audiences in one KV write.
func (c *ChattoCore) SetMessageUI(ctx context.Context, user, room, id, expected string, changes []UIChange) (UIPublication, error) {
	return c.setMessageUI(ctx, user, room, id, expected, changes, false)
}

func (c *ChattoCore) setMessageUI(ctx context.Context, user, room, id, expected string, changes []UIChange, initialPost bool) (UIPublication, error) {
	var empty UIPublication
	entry, kind, err := c.uiMutation(ctx, user, room, id, false)
	if err != nil {
		return empty, err
	}
	if !initialPost {
		if err = c.limitUI(ctx, user, ""); err != nil {
			return empty, err
		}
	}
	if err = c.limitUI(ctx, user, entry.EventID); err != nil {
		return empty, err
	}
	if !initialPost {
		if err = validateChanges(changes); err != nil {
			return empty, err
		}
	}
	r, err := c.loadUI(ctx, entry)
	if err != nil {
		return empty, err
	}
	if expected != r.revision {
		return empty, events.ErrConflict
	}
	first := r.sequence == 0
	if first {
		if !slices.ContainsFunc(changes, func(ch UIChange) bool { return !ch.Clear }) {
			return empty, invalidArgument("initial UI requires a document")
		}
		// A readable encrypted body can be empty, as with attachment-only posts.
		body, err := c.GetFullMessageBody(ctx, entry.EventID)
		if err != nil {
			return empty, err
		}
		if body == nil {
			return empty, ErrMessageNotFound
		}
	}
	if err = r.apply(ctx, c, entry, changes); err != nil {
		return empty, err
	}
	encoded, err := r.encode(ctx, c)
	if err != nil {
		return empty, err
	}
	if err = r.save(ctx, c, encoded); err != nil {
		return empty, err
	}
	if err = c.roomModel.waitForContentCurrent(ctx); err != nil {
		return empty, err
	}
	if c.roomModel.messageHydrationState(entry.EventID).HasDeletedAt {
		_, _ = c.storage.runtimeStateKV.DeleteAt(ctx, r.key, r.sequence)
		return empty, ErrMessageNotFound
	}
	if first {
		if err = c.messageUI.wait(ctx, r.sequence); err != nil {
			return empty, err
		}
	}
	c.notifyUI(ctx, user, kind, room, entry.EventID, changes, first)
	return UIPublication{Revision: r.revision, Available: true}, nil
}

func (c *ChattoCore) notifyUI(ctx context.Context, user string, kind RoomKind, room, id string, changes []UIChange, presenceChanged bool) {
	notice := func() *pub.PubSubEvent {
		return newPubSubEvent(user, &pub.PubSubEvent{Event: &pub.PubSubEvent_MessageUiChanged{MessageUiChanged: &rt.MessageUIChangedEvent{RoomId: room, MessageEventId: id, PresenceChanged: presenceChanged}}})
	}
	if presenceChanged || slices.ContainsFunc(changes, func(ch UIChange) bool { return ch.Viewer == "" }) {
		if err := c.publishRoomPubSubEvent(ctx, kind, room, notice()); err != nil {
			c.logger.Warn("message UI notification failed")
		}
		return
	}
	for _, ch := range changes {
		if err := c.publishUserPubSubEvent(ctx, ch.Viewer, notice()); err != nil {
			c.logger.Warn("personal UI notification failed")
		}
	}
}
