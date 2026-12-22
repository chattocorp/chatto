package core

import (
	"context"
	"errors"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// DeletionGraceDays is the operator's policy for new erasure deadlines only.
func (c *ChattoCore) DeletionGraceDays() int { return c.config.DeletionGraceDays }

func (c *ChattoCore) erasureDeadline() *timestamppb.Timestamp {
	if c.config.DeletionGraceDays <= 0 {
		return nil
	}
	return timestamppb.New(time.Now().Add(time.Duration(c.config.DeletionGraceDays) * 24 * time.Hour))
}

func withinGrace(at *timestamppb.Timestamp) bool {
	return at != nil && at.IsValid() && time.Now().Before(at.AsTime())
}

func (c *ChattoCore) bodyErasure(body *evtv1.MessageBody) *evtv1.MessageErasure {
	if body.GetBodyEventId() == "" || c.config.DeletionGraceDays == 0 {
		return nil
	}
	return &evtv1.MessageErasure{BodyEventId: body.BodyEventId, EraseAt: c.erasureDeadline()}
}

func messageErasure(e *evtv1.Event) *evtv1.MessageErasure {
	if edit := e.GetMessageEdited(); edit != nil {
		return edit.Erasure
	}
	return e.GetMessageRetracted().GetErasure()
}

func erasureNotBefore(d events.DurableDelivery) (time.Time, error) {
	e, err := decodeDurableCoreDelivery(d)
	if err != nil {
		return time.Time{}, err
	}
	at := messageErasure(e).GetEraseAt()
	if a := e.GetAssetDeleted(); a != nil {
		at = a.EraseAt
	}
	if u := e.GetUserKeyShreddingRequested(); u != nil {
		at = u.EraseAt
	}
	if closed := e.GetModerationCaseChanged().GetClosed(); closed != nil {
		at = closed.EraseAt
	}
	if at == nil {
		return time.Time{}, nil
	}
	return at.AsTime(), at.CheckValid()
}

// Retention belongs to the timeline so replay and live reads use the same
// event order. Never extend a version deadline on a later account deletion.
func (p *RoomTimelineProjection) retainBodyLocked(id string, at time.Time) {
	now := time.Now()
	if now.After(p.nextRetentionSweep) {
		for key, end := range p.retainedBodies {
			if !now.Before(end) {
				delete(p.retainedBodies, key)
			}
		}
		p.nextRetentionSweep = now.Add(time.Hour)
	}
	if id == "" || !now.Before(at) {
		return
	}
	if p.retainedBodies == nil {
		p.retainedBodies = make(map[string]time.Time)
	}
	if old, ok := p.retainedBodies[id]; !ok || at.Before(old) {
		p.retainedBodies[id] = at
	}
}

func (p *RoomTimelineProjection) retained(id string) bool {
	p.RLock()
	defer p.RUnlock()
	return time.Now().Before(p.retainedBodies[id])
}

// Read the authoritative record, bypassing timeline caches after erasure.
func (c *ChattoCore) storedBody(ctx context.Context, seq uint64) (*evtv1.MessageBodyEvent, error) {
	raw, err := c.storage.serverEvtStream.GetMsg(ctx, seq)
	if errors.Is(err, jetstream.ErrMsgNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var e evtv1.Event
	if err := proto.Unmarshal(raw.Data, &e); err != nil {
		return nil, err
	}
	b := e.GetMessageBody()
	if b == nil || b.Body == nil || raw.Subject != evtstream.RoomAggregate(b.RoomId).SubjectFor(&e) {
		return nil, ErrMessageBodyCorrupt
	}
	if b.Body.BodyEventId == "" {
		b.Body.BodyEventId = e.Id
	}
	if b.Body.BodyEventId != e.Id {
		return nil, ErrMessageBodyCorrupt
	}
	return b, nil
}

func (c *ChattoCore) protectRetainedBody(ctx context.Context, seq uint64) (bool, error) {
	p := c.roomModel.timeline.Projection()
	p.RLock()
	empty := len(p.retainedBodies) == 0
	p.RUnlock()
	if empty {
		return false, nil
	}
	b, err := c.storedBody(ctx, seq)
	return b != nil && p.retained(b.Body.BodyEventId), err
}
