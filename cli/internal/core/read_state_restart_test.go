package core

import (
	"testing"
	"time"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/stretchr/testify/require"
)

// A fresh core must finish a read whose durable boundary was saved before
// the process stopped, without clearing activity beyond that boundary.
func TestNotificationReadRepairAfterCoreRestart(t *testing.T) {
	for _, tc := range []struct {
		name           string
		thread, shared bool
	}{
		{name: "room"},
		{name: "thread", thread: true},
		{name: "room via shared marker", shared: true},
		{name: "thread via shared marker", thread: true, shared: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := testContext(t)
			ns, _ := testutil.StartNATS(t)
			firstNC := newReplicaConn(t, ns)
			first, err := NewChattoCore(ctx, firstNC, testCoreConfig())
			require.NoError(t, err)
			stop := startSnapshotTestCore(t, first)
			t.Cleanup(stop)
			room, err := first.CreateRoom(ctx, SystemActorID, KindChannel, "", "Read recovery", "")
			require.NoError(t, err)
			poster, err := first.CreateUser(ctx, SystemActorID, "poster", "Poster", "password123")
			require.NoError(t, err)
			reader, err := first.CreateUser(ctx, SystemActorID, "reader", "Reader", "password123")
			require.NoError(t, err)
			for _, id := range []string{poster.Id, reader.Id} {
				_, err := first.JoinRoom(ctx, id, KindChannel, id, room.Id)
				require.NoError(t, err)
			}
			root, err := first.PostMessage(ctx, KindChannel, room.Id, poster.Id, "root", nil, "", "", nil, false)
			require.NoError(t, err)
			threadID := ""
			if tc.thread {
				threadID = root.Id
			}
			create := func(body string) (*evtv1.Event, *notificationv1.NotificationOccurrence) {
				t.Helper()
				event, err := first.PostMessage(ctx, KindChannel, room.Id, poster.Id, body, nil, threadID, "", nil, false)
				require.NoError(t, err)
				entry, ok := first.roomModel.timelineEntry(event.Id)
				require.True(t, ok)
				signal := testNotificationSignal(notificationTestSignalDirectMention, room.Id, event.Id)
				if tc.thread {
					signal.GetDirectMentionReceived().Message.ThreadRootEventId = new(threadID)
				}
				occurrence, _, err := first.NotificationOccurrences().Create(ctx, CreateNotificationOccurrenceInput{
					RecipientID: reader.Id, ActorID: poster.Id, SourceEventID: event.Id,
					SourceCreated: event.CreatedAt.AsTime(), SourceStreamSequence: entry.StreamSeq,
					Signal: signal, Mode: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
					AttentionLevel: notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT,
				})
				require.NoError(t, err)
				return event, occurrence
			}
			covered, coveredOccurrence := create("seen before interruption")
			_, newerOccurrence := create("not seen")
			scope := threadID
			if tc.shared {
				scope = roomAndThreadsScope
			}
			_, err = first.readStateModel.advanceReadMarker(ctx, reader.Id, room.Id, scope, covered.Id)
			require.NoError(t, err)
			entry, ok := first.roomModel.timelineEntry(covered.Id)
			require.True(t, ok)
			stop()
			// Install exactly the durable half of the handshake while all workers
			// are stopped. No live watcher can repair it before the restart.
			_, err = first.storage.runtimeStateKV.Put(ctx, notificationReadBoundaryKey(reader.Id, room.Id, scope),
				encodeNotificationReadBoundary(notificationReadBoundary{targetSequence: entry.StreamSeq}))
			require.NoError(t, err)
			stored, err := first.NotificationOccurrences().Get(ctx, reader.Id, coveredOccurrence.Id)
			require.NoError(t, err)
			require.False(t, stored.GetRead())

			// Close the connection of the stopped core, as a process exit does.
			firstNC.Close()
			second, err := NewChattoCore(ctx, newReplicaConn(t, ns), first.config)
			require.NoError(t, err)
			stopSecond := startSnapshotTestCore(t, second)
			defer stopSecond()
			require.Eventually(t, func() bool {
				stored, err := second.NotificationOccurrences().Get(ctx, reader.Id, coveredOccurrence.Id)
				return err == nil && stored.GetRead()
			}, 5*time.Second, 10*time.Millisecond)
			stored, err = second.NotificationOccurrences().Get(ctx, reader.Id, newerOccurrence.Id)
			require.NoError(t, err)
			require.False(t, stored.GetRead(), "recovery must preserve newer unread activity")
			if tc.thread {
				marker, err := second.ReadState().GetThreadReadMarker(ctx, reader.Id, room.Id, threadID)
				require.NoError(t, err)
				require.NotNil(t, marker)
				require.Equal(t, covered.Id, marker.EventID)
			} else {
				marker, _, err := second.readStateModel.PeekLastReadEventID(ctx, reader.Id, room.Id)
				require.NoError(t, err)
				require.Equal(t, covered.Id, marker)
			}
			repaired, err := second.NotificationOccurrences().reconcileCoveredUnread(ctx)
			require.NoError(t, err)
			require.Zero(t, repaired, "recovery must be idempotent")
		})
	}
}
