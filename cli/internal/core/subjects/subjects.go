// Package subjects builds the NATS Core subjects of pubsub events. These
// events do not go through JetStream. Each subject carries one PubSubEvent
// envelope under the `live.sync.` root.
package subjects

import "fmt"

// LiveSyncUserEvent returns the pubsub subject for a specific user.
// Pattern: `live.sync.user.{userId}.{eventType}`.
func LiveSyncUserEvent(userID, eventType string) string {
	return fmt.Sprintf("live.sync.user.%s.%s", userID, eventType)
}

// LiveSyncRoomEvent returns the pubsub subject for a room event.
// Pattern: `live.sync.room.{kind}.{roomId}.{eventType}`.
func LiveSyncRoomEvent(kind, roomID, eventType string) string {
	return fmt.Sprintf("live.sync.room.%s.%s.%s", kind, roomID, eventType)
}
