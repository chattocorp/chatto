package notificationstream

import (
	"testing"

	"github.com/chattocorp/chatto/cli/internal/testutil/inventorydoc"
)

// TestInventoryNotificationSubjects checks that the subject inventory lists
// every subject of the NOTIFICATIONS stream.
func TestInventoryNotificationSubjects(t *testing.T) {
	var items []inventorydoc.Item
	for _, subject := range Subjects() {
		items = append(items, inventorydoc.Item{Key: subject})
	}
	inventorydoc.Check(t, inventorydoc.List{File: "subjects-and-events.md", Name: "notification-subjects"}, items)
}
