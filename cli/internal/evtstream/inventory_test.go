package evtstream

import (
	"strings"
	"testing"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil/inventorydoc"
)

// TestInventoryEVTEvents checks that the subject inventory has one entry for
// each durable event: the subject token of EventTypeOf and the payload type.
func TestInventoryEVTEvents(t *testing.T) {
	variants := (&evtv1.Event{}).ProtoReflect().Descriptor().Oneofs().ByName("event").Fields()
	var items []inventorydoc.Item
	for i := range variants.Len() {
		variant := variants.Get(i)
		event := &evtv1.Event{}
		message := event.ProtoReflect()
		message.Set(variant, message.NewField(variant))
		token := EventTypeOf(event)
		if token == "" {
			// A variant without a subject token cannot be published.
			continue
		}
		items = append(items, inventorydoc.Item{
			Key:   token,
			Facts: []string{"`" + string(variant.Message().Name()) + "`"},
		})
	}
	inventorydoc.Check(t, inventorydoc.List{
		File: "subjects-and-events.md",
		Name: "evt-events",
		// An entry gives the full subject pattern. Its last token is the event type.
		KeyOf: func(subject string) string { return subject[strings.LastIndex(subject, ".")+1:] },
	}, items)
}
