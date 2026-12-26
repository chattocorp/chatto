package core

import (
	"context"
	"encoding/json"
	"errors"

	api "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	pub "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	rt "github.com/chattocorp/chatto/cli/internal/pb/chatto/realtime/v1"
)

var (
	ErrUIActionUnavailable = errors.New("refresh the message UI before submitting an action")
	ErrUIActionDelivery    = errors.New("message UI publication outcome unknown")
)

// UIActionInput identifies a button. The caller cannot select its data or destination.
type UIActionInput struct {
	RoomID, EventID, ViewID, ActionID, IdempotencyKey string
}

// Only decode the component tree of a validated document. Never search inside
// opaque action data, and preserve its original number and string encodings.
type uiControl struct {
	Children []uiControl
	Disabled bool
	Action   *struct {
		ID   string
		Data json.RawMessage
	}
}

func (n *uiControl) enabled(id string) (*string, bool) {
	if n.Action != nil && n.Action.ID == id && !n.Disabled {
		if n.Action.Data == nil {
			return nil, true
		}
		return new(string(n.Action.Data)), true
	}
	for i := range n.Children {
		if data, ok := n.Children[i].enabled(id); ok {
			return data, true
		}
	}
	return nil, false
}

// interactionParties checks both sides at dispatch and again before live fan-out.
// A later replacement does not change the document captured at dispatch.
func (c *ChattoCore) interactionParties(ctx context.Context, actor, room, id string) (string, RoomKind, error) {
	if err := c.roomModel.waitForContentCurrent(ctx); err != nil {
		return "", "", err
	}
	entry, kind, err := c.uiSource(ctx, actor, room, id)
	if err != nil {
		return "", kind, err
	}
	if entry.EventID != id || !entry.UIAttached {
		return "", kind, ErrMessageNotFound
	}
	target, err := c.FindRoomByID(ctx, room)
	if err != nil {
		return "", kind, err
	}
	if target.GetArchived() {
		return "", kind, ErrRoomArchived
	}
	author := timelineEntryMessageAuthorID(entry)
	if _, err = c.uiReader(ctx, author, room, id); err != nil {
		return "", kind, ErrUIActionUnavailable
	}
	if err = c.requireUIPublisher(ctx, author, kind, room); err != nil {
		return "", kind, ErrUIActionUnavailable
	}
	return author, kind, nil
}

// SubmitMessageUIAction publishes one best-effort event. Exact retries may
// publish again. The stable interaction ID lets the application deduplicate.
func (c *ChattoCore) SubmitMessageUIAction(ctx context.Context, actor string, in UIActionInput) (string, error) {
	return c.submitMessageUIAction(ctx, actor, in, c.publishUserPubSubEvent)
}

func (c *ChattoCore) submitMessageUIAction(ctx context.Context, actor string, in UIActionInput, publish func(context.Context, string, *pub.PubSubEvent) error) (string, error) {
	activation, err := messageClaimKey("", actor, in.IdempotencyKey)
	if err != nil {
		return "", err
	}
	if err = c.allowRateLimit(ctx, "genui.actor", c.rateLimitHash("genui.actor", actor)); err != nil {
		return "", err
	}
	view, err := c.GetMessageUI(ctx, actor, in.RoomID, in.EventID)
	if err != nil {
		return "", err
	}
	if view.ID == "" || view.ID != in.ViewID {
		return "", ErrUIActionUnavailable
	}
	var doc struct{ Root uiControl }
	if json.Unmarshal([]byte(view.Document), &doc) != nil {
		return "", ErrUIActionUnavailable
	}
	data, ok := doc.Root.enabled(in.ActionID)
	if !ok {
		return "", ErrUIActionUnavailable
	}
	author, _, err := c.interactionParties(ctx, actor, in.RoomID, view.EventID)
	if err != nil {
		return "", err
	}
	if err = c.allowRateLimit(ctx, "genui.recipient", c.rateLimitHash("genui.recipient", author)); err != nil {
		return "", err
	}
	identity, err := json.Marshal([]string{activation, in.RoomID, view.EventID, view.ID, in.ActionID})
	if err != nil {
		return "", err
	}
	id := c.runtimeTokenHash("genui.interaction.v1", string(identity))
	action := &rt.MessageUIInteractionRequestedEvent{
		InteractionId: id, RoomId: in.RoomID, MessageEventId: view.EventID,
		ViewId: view.ID, ActionId: in.ActionID, DataJson: data,
		Document: &api.GenUIDocument{Json: view.Document},
	}
	event := newPubSubEvent(actor, &pub.PubSubEvent{Event: &pub.PubSubEvent_MessageUiInteractionRequested{MessageUiInteractionRequested: action}})
	if err = publish(ctx, author, event); err != nil {
		c.logger.Warn("message UI interaction publication failed")
		return "", ErrUIActionDelivery
	}
	return id, nil
}
