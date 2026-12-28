package core

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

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
	Submission                                        *api.MessageUISubmission
}

// Only decode the component tree of a validated document. Never search inside
// opaque action data, and preserve its original number and string encodings.
type uiControl struct {
	Type, ID, Name       string
	Children             []uiControl
	Options              []uiOption
	Disabled, Required   bool
	MinLength, MaxLength float64
	Action               *struct {
		ID     string
		Data   json.RawMessage
		Submit bool
	}
}

type uiOption struct{ Value string }

func (n *uiControl) enabled(id string, form *uiControl) (*uiControl, *uiControl) {
	if n.Type == "form" {
		form = n
	}
	if n.Action != nil && n.Action.ID == id && !n.Disabled {
		return n, form
	}
	for i := range n.Children {
		if button, owner := n.Children[i].enabled(id, form); button != nil {
			return button, owner
		}
	}
	return nil, nil
}

// Match the visible character rule for labels in schema/genui/v1.
var visibleFormText = regexp.MustCompile(`[^\x00-\x20\x7f-\x{a0}\x{1680}\x{2000}-\x{200d}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`)

func (n *uiControl) accepts(values map[string]string) bool {
	if (n.Type == "choice" || n.Type == "checkbox") && !n.Disabled {
		value, ok := values[n.Name]
		if !ok || (value == "" && n.Required) {
			return false
		}
		if value != "" {
			if n.Type == "checkbox" && value != "true" {
				return false
			}
			if n.Type == "choice" && !slices.Contains(n.Options, uiOption{Value: value}) {
				return false
			}
		}
		delete(values, n.Name)
	}
	if (n.Type == "input" || n.Type == "textarea") && !n.Disabled {
		value, ok := values[n.Name]
		if !ok || strings.ContainsRune(value, '\r') || (n.Type == "input" && strings.ContainsRune(value, '\n')) {
			return false
		}
		delete(values, n.Name)
		limit := n.MaxLength
		if limit == 0 {
			limit = 8000
			if n.Type == "input" {
				limit = 1024
			}
		}
		size := float64(utf8.RuneCountInString(value))
		if size > limit || (value != "" && size < n.MinLength) || (n.Required && !visibleFormText.MatchString(value)) {
			return false
		}
	}
	for i := range n.Children {
		if !n.Children[i].accepts(values) {
			return false
		}
	}
	return true
}

// Copy only the declared fields. Never forward unknown protobuf fields.
func (n *uiControl) submission(input *api.MessageUISubmission) (*rt.MessageUIFormSubmission, error) {
	invalid := invalidArgument("invalid form submission")
	if n == nil || input == nil || len(input.Fields) > 32 {
		return nil, invalid
	}
	values := make(map[string]string, len(input.Fields))
	remaining := 32768
	for _, f := range input.Fields {
		if f == nil {
			return nil, invalid
		}
		remaining -= len(f.Name) + len(f.Value)
		if _, duplicate := values[f.Name]; remaining < 0 || duplicate || !utf8.ValidString(f.Value) {
			return nil, invalid
		}
		values[f.Name] = f.Value
	}
	if !n.accepts(values) || len(values) != 0 {
		return nil, invalid
	}
	result := &rt.MessageUIFormSubmission{FormId: n.ID}
	for _, f := range input.Fields {
		result.Fields = append(result.Fields, &api.MessageUIFieldValue{Name: f.Name, Value: f.Value})
	}
	slices.SortFunc(result.Fields, func(a, b *api.MessageUIFieldValue) int { return strings.Compare(a.Name, b.Name) })
	return result, nil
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
	if entry.EventID != id {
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
	button, form := doc.Root.enabled(in.ActionID, nil)
	if button == nil {
		return "", ErrUIActionUnavailable
	}
	var submission *rt.MessageUIFormSubmission
	if button.Action.Submit {
		submission, err = form.submission(in.Submission)
		if err != nil {
			return "", err
		}
	} else if in.Submission != nil {
		return "", invalidArgument("unexpected form submission")
	}
	var data *string
	if button.Action.Data != nil {
		data = new(string(button.Action.Data))
	}
	author, _, err := c.interactionParties(ctx, actor, in.RoomID, view.EventID)
	if err != nil {
		return "", err
	}
	if err = c.allowRateLimit(ctx, "genui.recipient", c.rateLimitHash("genui.recipient", author)); err != nil {
		return "", err
	}
	scope := "genui.interaction.v1"
	parts := []string{activation, in.RoomID, view.EventID, view.ID, in.ActionID}
	if submission != nil {
		scope = "genui.submission.v1"
		parts = append(parts, submission.FormId)
		for _, field := range submission.Fields {
			parts = append(parts, field.Name, field.Value)
		}
	}
	identity, err := json.Marshal(parts)
	if err != nil {
		return "", err
	}
	id := c.runtimeTokenHash(scope, string(identity))
	action := &rt.MessageUIInteractionRequestedEvent{
		InteractionId: id, RoomId: in.RoomID, MessageEventId: view.EventID,
		ActionId: in.ActionID, DataJson: data, Submission: submission,
		View: &api.MessageUIView{Id: view.ID, Document: &api.GenUIDocument{Json: view.Document}},
	}
	event := newPubSubEvent(actor, &pub.PubSubEvent{Event: &pub.PubSubEvent_MessageUiInteractionRequested{MessageUiInteractionRequested: action}})
	if err = publish(ctx, author, event); err != nil {
		c.logger.Warn("message UI interaction publication failed")
		return "", ErrUIActionDelivery
	}
	return id, nil
}
