package core

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/stretchr/testify/require"
)

func TestThreadProjectionHistoricalImportRetainsMessageIndexWithoutInteraction(t *testing.T) {
	p := NewThreadProjection()
	if err := p.Apply(roomCreatedEvent("ROOM", "", "", evtv1.RoomKind_ROOM_KIND_CHANNEL), 1); err != nil {
		t.Fatal(err)
	}
	imported := newEvent(SystemActorID, &evtv1.Event{Id: "IMPORTED", Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{
		RoomId: "ROOM", AuthorId: "AUTHOR", HistoricalImport: true,
	}}})
	if err := p.Apply(imported, 2); err != nil {
		t.Fatal(err)
	}
	rootID, ok := p.ThreadRootForMessage("ROOM", imported.Id)
	if !ok || rootID != imported.Id {
		t.Fatalf("thread root = (%q, %t)", rootID, ok)
	}
	if p.HasInteraction("AUTHOR", "ROOM", imported.Id) {
		t.Fatal("import created an author interaction")
	}
	reply := newEvent(SystemActorID, &evtv1.Event{Id: "REPLY", Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{
		RoomId: "ROOM", AuthorId: "REACTOR", InThread: imported.Id, HistoricalImport: true,
	}}})
	require.NoError(t, p.Apply(reply, 3))
	require.Equal(t, 1, p.ThreadMetadata(imported.Id, "").ReplyCount)
	require.Equal(t, []string{"REACTOR"}, p.ParticipantIDs(imported.Id, ""))
	require.False(t, p.HasInteraction("REACTOR", "ROOM", imported.Id))
	snapshot, err := p.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := NewThreadProjection()
	if err := restored.Restore(snapshot); err != nil {
		t.Fatal(err)
	}
	rootID, ok = restored.ThreadRootForMessage("ROOM", imported.Id)
	if !ok || rootID != imported.Id || restored.HasInteraction("AUTHOR", "ROOM", imported.Id) {
		t.Fatal("snapshot changed historical thread state")
	}
	require.Equal(t, p.ThreadMetadata(imported.Id, ""), restored.ThreadMetadata(imported.Id, ""))
	require.False(t, restored.HasInteraction("REACTOR", "ROOM", imported.Id))
	require.Empty(t, restored.ThreadFollowers("ROOM", imported.Id))
}

func TestThreadProjectionDMReceivedInteractions(t *testing.T) {
	joined := func(id, userID string) *evtv1.Event {
		return &evtv1.Event{Id: id, ActorId: userID, Event: &evtv1.Event_UserJoinedRoom{
			UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: "DM"},
		}}
	}
	left := &evtv1.Event{Id: "LEFT", ActorId: "RECIPIENT", Event: &evtv1.Event_UserLeftRoom{
		UserLeftRoom: &evtv1.UserLeftRoomEvent{RoomId: "DM"},
	}}
	steps := []struct {
		event *evtv1.Event
		check func(*ThreadProjection)
	}{
		{event: roomCreatedEvent("DM", "", "", evtv1.RoomKind_ROOM_KIND_DM)},
		{event: joined("JOIN", "RECIPIENT"), check: func(p *ThreadProjection) {
			require.False(t, p.HasInteraction("RECIPIENT", "DM", "ROOT"))
		}},
		{event: postedEvent(postedOpts{envelopeID: "ROOT", roomID: "DM", actorID: "AUTHOR"}), check: func(p *ThreadProjection) {
			require.True(t, p.HasInteraction("RECIPIENT", "DM", "ROOT"))
			require.False(t, p.HasInteraction("OUTSIDER", "DM", "ROOT"))
		}},
		{event: left},
		{event: postedEvent(postedOpts{envelopeID: "ABSENT", roomID: "DM", actorID: "AUTHOR"}), check: func(p *ThreadProjection) {
			require.False(t, p.HasInteraction("RECIPIENT", "DM", "ABSENT"))
			require.True(t, p.HasInteraction("RECIPIENT", "DM", "ROOT"))
		}},
		{event: joined("REJOIN", "RECIPIENT"), check: func(p *ThreadProjection) {
			require.False(t, p.HasInteraction("RECIPIENT", "DM", "ABSENT"))
		}},
		{event: postedEvent(postedOpts{envelopeID: "REPLY", roomID: "DM", actorID: "AUTHOR", inThread: "ABSENT"}), check: func(p *ThreadProjection) {
			require.True(t, p.HasInteraction("RECIPIENT", "DM", "ABSENT"))
		}},
		{event: editedEvent("EDIT", "REPLY", "DM", "AUTHOR", "edited", 8)},
		{event: retractedEvent("RETRACT", "REPLY", "DM", "AUTHOR", "removed", 9), check: func(p *ThreadProjection) {
			require.True(t, p.HasInteraction("RECIPIENT", "DM", "ABSENT"))
		}},
		{event: &evtv1.Event{Id: "BAN", Event: &evtv1.Event_RoomMemberBanned{
			RoomMemberBanned: &evtv1.RoomMemberBannedEvent{RoomId: "DM", UserId: "RECIPIENT"},
		}}},
		{event: postedEvent(postedOpts{envelopeID: "BANNED", roomID: "DM", actorID: "AUTHOR"}), check: func(p *ThreadProjection) {
			require.False(t, p.HasInteraction("RECIPIENT", "DM", "BANNED"))
		}},
	}
	full, restored := NewThreadProjection(), NewThreadProjection()
	for i, step := range steps {
		for _, p := range []*ThreadProjection{full, restored} {
			require.NoError(t, p.Apply(step.event, uint64(i+1)))
			if step.check != nil {
				step.check(p)
			}
		}
		data, err := restored.Snapshot()
		require.NoError(t, err)
		restored = NewThreadProjection()
		require.NoError(t, restored.Restore(data))
		want, err := full.Snapshot()
		require.NoError(t, err)
		got, err := restored.Snapshot()
		require.NoError(t, err)
		require.Equal(t, want, got, "snapshot and tail replay at step %d", i)
	}
}

func TestThreadProjectionSnapshotRoundTripAndTailReplay(t *testing.T) {
	full := NewThreadProjection()
	eventsBefore := []*evtv1.Event{
		roomCreatedTimelineEvent("ROOM", "R1", "room", 1),
		postedEvent(postedOpts{
			envelopeID: "ROOT", eventID: "ROOT", roomID: "R1", actorID: "U1", at: 2,
			mentions: []*evtv1.MessageMention{directThreadMention("U2")},
		}),
		threadCreatedEvent("THREAD", "R1", "ROOT", "U1", 1),
		postedEvent(postedOpts{envelopeID: "REPLY-1", eventID: "REPLY-1", roomID: "R1", actorID: "U2", inThread: "ROOT", at: 2}),
		postedEvent(postedOpts{envelopeID: "REPLY-2", eventID: "REPLY-2", roomID: "R1", actorID: "U3", inThread: "ROOT", at: 3}),
		threadFollowSnapshotTestEvent("FOLLOW", "R1", "ROOT", "U2", true),
		retractedEvent("RETRACT", "REPLY-2", "R1", "U3", "removed", 5),
		userKeyShreddedSnapshotTestEvent("SHRED", "U3"),
	}
	applyAll(t, full, eventsBefore)
	// Historical duplicate IDs activate the replay guard's compatibility mode,
	// which must survive snapshot restore for first-event-wins behavior.
	if err := full.Apply(eventsBefore[3], 9); err != nil {
		t.Fatal(err)
	}
	full.CompleteStartupReplay()

	first, err := full.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	second, err := full.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("Thread snapshot encoding is not deterministic")
	}

	restored := NewThreadProjection()
	if err := restored.Restore(first); err != nil {
		t.Fatal(err)
	}
	restoredBytes, err := restored.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, restoredBytes) {
		t.Fatal("restored canonical Thread state differs from captured state")
	}

	tail := postedEvent(postedOpts{
		envelopeID: "REPLY-3", eventID: "REPLY-3", roomID: "R1", actorID: "U4", inThread: "ROOT", at: 8,
		mentions: []*evtv1.MessageMention{directThreadMention("U2"), directThreadMention("U4")},
	})
	if err := full.Apply(tail, 10); err != nil {
		t.Fatal(err)
	}
	if err := restored.Apply(tail, 10); err != nil {
		t.Fatal(err)
	}
	fullBytes, _ := full.Snapshot()
	restoredBytes, _ = restored.Snapshot()
	if !bytes.Equal(fullBytes, restoredBytes) {
		t.Fatal("snapshot plus tail differs from full projection state")
	}
	if got := restored.ReplyCount("ROOT"); got != 2 {
		t.Fatalf("ReplyCount after restore and tail = %d, want 2", got)
	}
	if got := restored.FollowState("U2", "R1", "ROOT"); got != ThreadFollowStateFollowing {
		t.Fatalf("FollowState after restore = %q", got)
	}
	if !restored.HasInteraction("U2", "R1", "ROOT") {
		t.Fatal("U2 interaction missing after restore and tail")
	}
}

func TestThreadProjectionSnapshotContractID(t *testing.T) {
	if got := NewThreadProjection().SnapshotContractID(); !strings.HasPrefix(got, "v4-") {
		t.Fatalf("SnapshotContractID() = %q, want v4 schema contract", got)
	}
}

func TestThreadProjectionSnapshotRestoreFailureIsTransactional(t *testing.T) {
	p := NewThreadProjection()
	if err := p.Apply(threadFollowSnapshotTestEvent("FOLLOW", "R1", "ROOT", "U1", true), 1); err != nil {
		t.Fatal(err)
	}
	if err := p.Restore([]byte("not protobuf")); err == nil {
		t.Fatal("Restore accepted malformed snapshot")
	}
	if got := p.FollowState("U1", "R1", "ROOT"); got != ThreadFollowStateFollowing {
		t.Fatalf("canonical follow state after failed restore = %q", got)
	}
}

func threadFollowSnapshotTestEvent(id, roomID, rootID, userID string, following bool) *evtv1.Event {
	if following {
		return &evtv1.Event{Id: id, Event: &evtv1.Event_ThreadFollowed{ThreadFollowed: &evtv1.ThreadFollowedEvent{RoomId: roomID, ThreadRootEventId: rootID, UserId: userID}}}
	}
	return &evtv1.Event{Id: id, Event: &evtv1.Event_ThreadUnfollowed{ThreadUnfollowed: &evtv1.ThreadUnfollowedEvent{RoomId: roomID, ThreadRootEventId: rootID, UserId: userID}}}
}

func userKeyShreddedSnapshotTestEvent(id, userID string) *evtv1.Event {
	return &evtv1.Event{Id: id, Event: &evtv1.Event_UserKeyShredded{UserKeyShredded: &evtv1.UserKeyShreddedEvent{UserId: userID}}}
}

// =============================================================================
// ThreadProjection
// =============================================================================

func threadEventIDs(entries []ThreadTimelineEntry) []string {
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.EventID)
	}
	return out
}

func TestThreadProjection_Empty(t *testing.T) {
	p := NewThreadProjection()
	if got := p.ThreadEvents("ROOT"); got != nil {
		t.Errorf("ThreadEvents on empty = %v, want nil", got)
	}
	if got := p.ReplyCount("ROOT"); got != 0 {
		t.Errorf("ReplyCount on empty = %d, want 0", got)
	}
	if got := p.ThreadCount(); got != 0 {
		t.Errorf("ThreadCount on empty = %d, want 0", got)
	}
}

func directThreadMention(userID string) *evtv1.MessageMention {
	return &evtv1.MessageMention{UserId: userID, Cause: &evtv1.MessageMention_Direct{Direct: &evtv1.DirectUserMention{}}}
}

func TestThreadProjection_DerivesInteractionRelationshipsFromTypedMessageFacts(t *testing.T) {
	p := NewThreadProjection()
	root := postedEvent(postedOpts{
		envelopeID: "ROOT", roomID: "R1", actorID: "AUTHOR", at: 2,
		mentionedUserIDs: []string{"LEGACY"},
		mentions: []*evtv1.MessageMention{
			directThreadMention("DIRECT"),
			directThreadMention("AUTHOR"),
			{UserId: "ROLE", Cause: &evtv1.MessageMention_Role{Role: &evtv1.RoleMessageMention{RoleName: "helper"}}},
			{UserId: "HERE", Cause: &evtv1.MessageMention_Here{Here: &evtv1.HereMessageMention{}}},
			{UserId: "ALL", Cause: &evtv1.MessageMention_All{All: &evtv1.AllMessageMention{}}},
		},
	})
	reply := postedEvent(postedOpts{
		envelopeID: "REPLY", roomID: "R1", actorID: "REPLIER", inThread: "ROOT", at: 3,
		mentions: []*evtv1.MessageMention{directThreadMention("DIRECT"), directThreadMention("REPLY-MENTION")},
	})
	echo := postedEvent(postedOpts{
		envelopeID: "ECHO", roomID: "R1", actorID: "ECHO-AUTHOR", echoOfEventID: "REPLY",
		echoFromThreadRootEventID: "ROOT", at: 4, mentions: []*evtv1.MessageMention{directThreadMention("ECHO-MENTION")},
	})
	partialEcho := postedEvent(postedOpts{
		envelopeID: "PARTIAL-ECHO", roomID: "R1", actorID: "PARTIAL-ECHO-AUTHOR",
		echoFromThreadRootEventID: "ROOT", at: 4, mentions: []*evtv1.MessageMention{directThreadMention("PARTIAL-ECHO-MENTION")},
	})
	applyAll(t, p, []*evtv1.Event{
		roomCreatedTimelineEvent("ROOM", "R1", "room", 1), root, reply, echo, partialEcho,
		editedEvent("EDIT", "REPLY", "R1", "REPLIER", "edited", 5),
		retractedEvent("RETRACT", "REPLY", "R1", "REPLIER", "removed", 6),
		roomCreatedEvent("DM1", "", "", evtv1.RoomKind_ROOM_KIND_DM),
		postedEvent(postedOpts{envelopeID: "DM-MESSAGE", roomID: "DM1", actorID: "DM-AUTHOR", at: 8, mentions: []*evtv1.MessageMention{directThreadMention("DM-MENTION")}}),
	})

	for _, userID := range []string{"AUTHOR", "DIRECT", "REPLY-MENTION"} {
		if !p.HasInteraction(userID, "R1", "ROOT") {
			t.Errorf("HasInteraction(%s) = false, want true", userID)
		}
	}
	for _, userID := range []string{"LEGACY", "ROLE", "HERE", "ALL", "REPLIER", "ECHO-AUTHOR", "ECHO-MENTION", "PARTIAL-ECHO-AUTHOR", "PARTIAL-ECHO-MENTION"} {
		if p.HasInteraction(userID, "R1", "ROOT") || p.HasInteraction(userID, "DM1", "DM-MESSAGE") {
			t.Errorf("unexpected interaction for %s", userID)
		}
	}
	for _, userID := range []string{"DM-AUTHOR", "DM-MENTION"} {
		if !p.HasInteraction(userID, "DM1", "DM-MESSAGE") {
			t.Errorf("DM HasInteraction(%s) = false, want true", userID)
		}
	}
	for eventID, wantRoot := range map[string]string{"ROOT": "ROOT", "REPLY": "ROOT", "ECHO": "ROOT", "PARTIAL-ECHO": "ROOT"} {
		if got, ok := p.ThreadRootForMessage("R1", eventID); !ok || got != wantRoot {
			t.Errorf("ThreadRootForMessage(%s) = %q, %v; want %q, true", eventID, got, ok, wantRoot)
		}
	}
}

func TestThreadProjection_RepeatedInteractionCausesShareOneRelationship(t *testing.T) {
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		roomCreatedTimelineEvent("ROOM", "R1", "room", 1),
		postedEvent(postedOpts{envelopeID: "ROOT", roomID: "R1", actorID: "AUTHOR", at: 2, mentions: []*evtv1.MessageMention{directThreadMention("TARGET")}}),
		postedEvent(postedOpts{envelopeID: "MENTION-Z", roomID: "R1", actorID: "AUTHOR", inThread: "ROOT", at: 3, mentions: []*evtv1.MessageMention{directThreadMention("TARGET")}}),
		postedEvent(postedOpts{envelopeID: "MENTION-A", roomID: "R1", actorID: "AUTHOR", inThread: "ROOT", at: 3, mentions: []*evtv1.MessageMention{directThreadMention("TARGET")}}),
	})

	if !p.HasInteraction("TARGET", "R1", "ROOT") {
		t.Fatal("TARGET interaction missing")
	}
	// AUTHOR's root authorship and TARGET's three mentions are two relationships.
	if got := len(p.interactions); got != 2 {
		t.Fatalf("interactions = %d, want 2", got)
	}
}

func TestThreadProjection_RootMessageNotStored(t *testing.T) {
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-ROOT", eventID: "ROOT", roomID: "R1", actorID: "U1", at: 1}),
	})

	if got := p.ThreadCount(); got != 0 {
		t.Errorf("Root message should not create a thread, got ThreadCount=%d", got)
	}
	if got := p.ThreadEvents("ROOT"); got != nil {
		t.Errorf("ThreadEvents(ROOT) should be empty for a thread with no replies, got %d entries", len(got))
	}
}

func TestThreadProjection_ThreadCreatedInitializesEmptyThread(t *testing.T) {
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		threadCreatedEvent("ENV-THREAD", "R1", "ROOT", "U1", 1),
	})

	if !p.ThreadExists("ROOT") {
		t.Fatal("ThreadExists(ROOT) = false, want true")
	}
	if got := p.ThreadCount(); got != 1 {
		t.Errorf("ThreadCount = %d, want 1", got)
	}
	if got := p.ReplyCount("ROOT"); got != 0 {
		t.Errorf("ReplyCount = %d, want 0", got)
	}
	if got := p.ThreadEvents("ROOT"); got != nil {
		t.Errorf("ThreadEvents(ROOT) = %v, want nil before replies", got)
	}
}

func TestThreadProjection_RepliesAppended(t *testing.T) {
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-ROOT", eventID: "ROOT", roomID: "R1", actorID: "U1", at: 1}),
		postedEvent(postedOpts{envelopeID: "ENV-R1", eventID: "REPLY1", roomID: "R1", actorID: "U2", inThread: "ROOT", inReplyTo: "ROOT", body: "first", at: 2}),
		postedEvent(postedOpts{envelopeID: "ENV-R2", eventID: "REPLY2", roomID: "R1", actorID: "U3", inThread: "ROOT", inReplyTo: "REPLY1", body: "second", at: 3}),
	})

	entries := p.ThreadEvents("ROOT")
	if len(entries) != 2 {
		t.Fatalf("ThreadEvents(ROOT) len = %d, want 2", len(entries))
	}
	if entries[0].EventID != "ENV-R1" || entries[1].EventID != "ENV-R2" {
		t.Errorf("ThreadEvents order = %v, want [ENV-R1, ENV-R2]", threadEventIDs(entries))
	}
	if got := p.ReplyCount("ROOT"); got != 2 {
		t.Errorf("ReplyCount = %d, want 2", got)
	}
	metadata := p.ThreadMetadata("ROOT", "")
	if metadata.ReplyCount != 2 {
		t.Errorf("ThreadMetadata ReplyCount = %d, want 2", metadata.ReplyCount)
	}
	if metadata.LastReplyAt == nil {
		t.Fatal("ThreadMetadata LastReplyAt is nil")
	}
	if got, want := *metadata.LastReplyAt, fixedTime(3); !got.Equal(want) {
		t.Errorf("ThreadMetadata LastReplyAt = %v, want %v", got, want)
	}
	if got, want := metadata.LatestReplyEventID, "ENV-R2"; got != want {
		t.Errorf("ThreadMetadata LatestReplyEventID = %q, want %q", got, want)
	}
	if !slices.Equal(metadata.ParticipantIDs, []string{"U2", "U3"}) {
		t.Errorf("ThreadMetadata ParticipantIDs = %v, want [U2 U3]", metadata.ParticipantIDs)
	}
}

func TestThreadProjection_LatestReplyUsesStreamOrderDespiteClockSkew(t *testing.T) {
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-R1", eventID: "REPLY1", roomID: "R1", actorID: "U1", inThread: "ROOT", at: 3}),
		postedEvent(postedOpts{envelopeID: "ENV-R2", eventID: "REPLY2", roomID: "R1", actorID: "U2", inThread: "ROOT", at: 2}),
	})

	metadata := p.ThreadMetadata("ROOT", "")
	if got, want := metadata.LatestReplyEventID, "ENV-R2"; got != want {
		t.Fatalf("LatestReplyEventID = %q, want stream-latest %q", got, want)
	}
	if metadata.LastReplyAt == nil || !metadata.LastReplyAt.Equal(fixedTime(2)) {
		t.Fatalf("LastReplyAt = %v, want stream-latest time %v", metadata.LastReplyAt, fixedTime(2))
	}
}

func TestThreadProjection_LatestReplyRetainsZeroTimestampEvent(t *testing.T) {
	p := NewThreadProjection()
	first := postedEvent(postedOpts{envelopeID: "ENV-R1", eventID: "REPLY1", roomID: "R1", actorID: "U1", inThread: "ROOT", at: 1})
	latest := postedEvent(postedOpts{envelopeID: "ENV-R2", eventID: "REPLY2", roomID: "R1", actorID: "U2", inThread: "ROOT", at: 2})
	latest.CreatedAt = nil
	applyAll(t, p, []*evtv1.Event{first, latest})

	metadata := p.ThreadMetadata("ROOT", "")
	if got, want := metadata.LatestReplyEventID, "ENV-R2"; got != want {
		t.Fatalf("LatestReplyEventID = %q, want stream-latest %q", got, want)
	}
	if metadata.LastReplyAt != nil {
		t.Fatalf("LastReplyAt = %v, want nil for zero-timestamp latest reply", metadata.LastReplyAt)
	}
}

func TestThreadProjection_ApplyDoesNotMutateInputEvent(t *testing.T) {
	p := NewThreadProjection()
	reply := postedEvent(postedOpts{envelopeID: "ENV-R1", eventID: "REPLY1", roomID: "R1", actorID: "U2", inThread: "ROOT", inReplyTo: "ROOT", at: 1})
	assertApplyDoesNotMutateEvent(t, p, reply, 1)

	entries := p.ThreadEvents("ROOT")
	if len(entries) != 1 {
		t.Fatalf("ThreadEvents(ROOT) len = %d, want 1", len(entries))
	}
	if got := entries[0].EventID; got != "ENV-R1" {
		t.Fatalf("reply id = %q, want ENV-R1", got)
	}
	if got := entries[0].StreamSeq; got != 1 {
		t.Fatalf("reply stream seq = %d, want 1", got)
	}
}

func TestThreadProjection_ReplyWithLegacyEmptyPayloadEventID(t *testing.T) {
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ROOT", eventID: "ROOT", roomID: "R1", actorID: "U1", at: 1}),
		postedEvent(postedOpts{envelopeID: "REPLY1", roomID: "R1", actorID: "U2", inThread: "ROOT", body: "legacy reply", at: 2}),
		editedEvent("EDIT-REPLY1", "REPLY1", "R1", "U2", "edited legacy reply", 3),
	})

	entries := p.ThreadEvents("ROOT")
	if len(entries) != 1 {
		t.Fatalf("ThreadEvents(ROOT) len = %d, want 1 reply ref", len(entries))
	}
	if got := p.ReplyCount("ROOT"); got != 1 {
		t.Errorf("ReplyCount = %d, want 1", got)
	}
	if got := len(p.replayGuard.retainedEventIDs()); got != 2 {
		t.Errorf("appliedEventIDs = %d, want 2 to confirm edit routed through envelope-id fallback", got)
	}
}

func TestThreadProjection_EditOfReplyDoesNotAddThreadRow(t *testing.T) {
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-ROOT", eventID: "ROOT", roomID: "R1", actorID: "U1", at: 1}),
		postedEvent(postedOpts{envelopeID: "ENV-R1", eventID: "REPLY1", roomID: "R1", actorID: "U2", inThread: "ROOT", inReplyTo: "ROOT", body: "original", at: 2}),
		editedEvent("ENV-EDIT-R1", "ENV-R1", "R1", "U2", "edited", 3),
	})

	entries := p.ThreadEvents("ROOT")
	if len(entries) != 1 {
		t.Fatalf("expected only the reply row after edit, got %d entries", len(entries))
	}
	// Reply count counts MessagePostedEvent only.
	if got := p.ReplyCount("ROOT"); got != 1 {
		t.Errorf("ReplyCount after edit = %d, want 1 (edits don't bump)", got)
	}
}

func TestThreadProjection_RetractOfReplyFoldsIntoSummary(t *testing.T) {
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-ROOT", eventID: "ROOT", roomID: "R1", actorID: "U1", at: 1}),
		postedEvent(postedOpts{envelopeID: "ENV-R1", eventID: "REPLY1", roomID: "R1", actorID: "U2", inThread: "ROOT", inReplyTo: "ROOT", at: 2}),
		retractedEvent("ENV-RETRACT-R1", "ENV-R1", "R1", "MOD", "spam", 3),
	})

	entries := p.ThreadEvents("ROOT")
	if len(entries) != 1 {
		t.Fatalf("expected only the reply row after retract, got %d entries", len(entries))
	}
	if got := p.ReplyCount("ROOT"); got != 0 {
		t.Errorf("ReplyCount after retract = %d, want 0", got)
	}
	metadata := p.ThreadMetadata("ROOT", "")
	if metadata.ReplyCount != 0 {
		t.Errorf("ThreadMetadata ReplyCount after retract = %d, want 0", metadata.ReplyCount)
	}
	if metadata.LastReplyAt != nil {
		t.Errorf("ThreadMetadata LastReplyAt after retract = %v, want nil", metadata.LastReplyAt)
	}
}

func TestThreadProjection_EditOfRootMessageNotInThreadBucket(t *testing.T) {
	// Root message edits/retracts are room-timeline concerns, not
	// thread-projection ones. Confirm they don't leak into the thread.
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-ROOT", eventID: "ROOT", roomID: "R1", actorID: "U1", at: 1}),
		postedEvent(postedOpts{envelopeID: "ENV-R1", eventID: "REPLY1", roomID: "R1", actorID: "U2", inThread: "ROOT", inReplyTo: "ROOT", at: 2}),
		editedEvent("ENV-EDIT-ROOT", "ROOT", "R1", "U1", "edited root", 3), // targets ROOT, not REPLY1
	})

	entries := p.ThreadEvents("ROOT")
	if len(entries) != 1 {
		t.Fatalf("expected only the reply, got %d entries", len(entries))
	}
	if entries[0].EventID != "ENV-R1" {
		t.Errorf("entry = %q, want ENV-R1", entries[0].EventID)
	}
}

func TestThreadProjection_OutOfOrderEditDropped(t *testing.T) {
	// Edit arrives before the reply post. Without messageToThread
	// mapping, the edit doesn't know which thread it belongs to and is
	// silently dropped.
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		editedEvent("ENV-EDIT", "REPLY1", "R1", "U2", "edited", 1),
	})
	if got := p.ThreadCount(); got != 0 {
		t.Errorf("Out-of-order edit shouldn't create a thread, got ThreadCount=%d", got)
	}
}

func TestThreadProjection_MultipleThreadsIsolated(t *testing.T) {
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-T1A", eventID: "T1A", roomID: "R1", actorID: "U1", inThread: "T1", inReplyTo: "T1", at: 1}),
		postedEvent(postedOpts{envelopeID: "ENV-T2A", eventID: "T2A", roomID: "R1", actorID: "U1", inThread: "T2", inReplyTo: "T2", at: 2}),
		postedEvent(postedOpts{envelopeID: "ENV-T1B", eventID: "T1B", roomID: "R1", actorID: "U2", inThread: "T1", inReplyTo: "T1A", at: 3}),
	})

	if got := p.ReplyCount("T1"); got != 2 {
		t.Errorf("T1 reply count = %d, want 2", got)
	}
	if got := p.ReplyCount("T2"); got != 1 {
		t.Errorf("T2 reply count = %d, want 1", got)
	}
	if got := p.ThreadCount(); got != 2 {
		t.Errorf("ThreadCount = %d, want 2", got)
	}
}

func TestThreadProjection_MetadataRecomputesWhenLatestReplyRetracted(t *testing.T) {
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-R1", eventID: "REPLY1", roomID: "R1", actorID: "U1", inThread: "ROOT", inReplyTo: "ROOT", at: 2}),
		postedEvent(postedOpts{envelopeID: "ENV-R2", eventID: "REPLY2", roomID: "R1", actorID: "U2", inThread: "ROOT", inReplyTo: "REPLY1", at: 3}),
		retractedEvent("ENV-RETRACT-R2", "ENV-R2", "R1", "MOD", "spam", 4),
	})

	metadata := p.ThreadMetadata("ROOT", "")
	if metadata.ReplyCount != 1 {
		t.Fatalf("ReplyCount = %d, want 1", metadata.ReplyCount)
	}
	if metadata.LastReplyAt == nil {
		t.Fatal("LastReplyAt is nil")
	}
	if got, want := *metadata.LastReplyAt, fixedTime(2); !got.Equal(want) {
		t.Errorf("LastReplyAt = %v, want %v", got, want)
	}
	if got, want := metadata.LatestReplyEventID, "ENV-R1"; got != want {
		t.Errorf("LatestReplyEventID = %q, want %q", got, want)
	}
	if !slices.Equal(metadata.ParticipantIDs, []string{"U1"}) {
		t.Errorf("ParticipantIDs = %v, want [U1]", metadata.ParticipantIDs)
	}
}

func TestThreadProjection_Idempotency(t *testing.T) {
	p := NewThreadProjection()
	reply := postedEvent(postedOpts{envelopeID: "ENV-R1", eventID: "REPLY1", roomID: "R1", actorID: "U2", inThread: "ROOT", inReplyTo: "ROOT", at: 1})
	if err := p.Apply(reply, 1); err != nil {
		t.Fatalf("first Apply: %v", err)
	}
	if err := p.Apply(reply, 1); err != nil {
		t.Fatalf("second Apply: %v", err)
	}
	p.CompleteStartupReplay()
	if err := p.Apply(reply, 1); err != nil {
		t.Fatalf("Apply duplicate after replay: %v", err)
	}
	if got := p.ReplyCount("ROOT"); got != 1 {
		t.Errorf("duplicate Apply doubled ReplyCount: %d, want 1", got)
	}
	if got := len(p.ThreadEvents("ROOT")); got != 1 {
		t.Errorf("duplicate Apply doubled ThreadEvents: %d, want 1", got)
	}
	if got := len(p.replayGuard.retainedEventIDs()); got != 1 {
		t.Errorf("duplicate replay retained event IDs = %d, want 1", got)
	}
}

func TestThreadProjection_IdempotencyDoesNotIndexIgnoredRoomEvents(t *testing.T) {
	p := NewThreadProjection()
	root := postedEvent(postedOpts{envelopeID: "ENV-ROOT", eventID: "ROOT", roomID: "R1", actorID: "U1", at: 1})
	if err := p.Apply(root, 1); err != nil {
		t.Fatalf("first root Apply: %v", err)
	}
	if err := p.Apply(root, 1); err != nil {
		t.Fatalf("second root Apply: %v", err)
	}
	if got := len(p.replayGuard.retainedEventIDs()); got != 0 {
		t.Fatalf("ignored root events populated appliedEventIDs with %d entries, want 0", got)
	}

	reply := postedEvent(postedOpts{envelopeID: "ENV-ROOT", eventID: "REPLY1", roomID: "R1", actorID: "U2", inThread: "ROOT", inReplyTo: "ROOT", at: 2})
	if err := p.Apply(reply, 2); err != nil {
		t.Fatalf("reply Apply after ignored same-id root: %v", err)
	}
	if got := p.ReplyCount("ROOT"); got != 1 {
		t.Fatalf("ReplyCount = %d, want 1", got)
	}
	if got := len(p.replayGuard.retainedEventIDs()); got != 1 {
		t.Fatalf("appliedEventIDs after relevant event = %d, want 1", got)
	}
}

func TestThreadProjection_ThreadFollowEventsUpdateIndexes(t *testing.T) {
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		{
			Id:      "FOLLOW-U1",
			ActorId: "U1",
			Event: &evtv1.Event_ThreadFollowed{
				ThreadFollowed: &evtv1.ThreadFollowedEvent{
					RoomId:            "R1",
					ThreadRootEventId: "ROOT",
					UserId:            "U1",
					Source:            evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_MANUAL,
				},
			},
		},
		{
			Id:      "FOLLOW-U2",
			ActorId: "U2",
			Event: &evtv1.Event_ThreadFollowed{
				ThreadFollowed: &evtv1.ThreadFollowedEvent{
					RoomId:            "R1",
					ThreadRootEventId: "ROOT",
					UserId:            "U2",
					Source:            evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_DIRECT_MENTION,
				},
			},
		},
	})

	if got := p.FollowState("U1", "R1", "ROOT"); got != ThreadFollowStateFollowing {
		t.Fatalf("FollowState(U1) = %q, want following", got)
	}
	if got := p.FollowState("U2", "R1", "ROOT"); got != ThreadFollowStateFollowing {
		t.Fatalf("FollowState(U2) = %q, want following", got)
	}
	followers := p.ThreadFollowers("R1", "ROOT")
	slices.Sort(followers)
	if !slices.Equal(followers, []string{"U1", "U2"}) {
		t.Fatalf("ThreadFollowers = %v, want [U1 U2]", followers)
	}
	followed := p.FollowedThreadsForUser("U1")
	if len(followed) != 1 || followed[0].roomID != "R1" || followed[0].threadRootEventID != "ROOT" {
		t.Fatalf("FollowedThreadsForUser(U1) = %#v, want R1/ROOT", followed)
	}

	applyAll(t, p, []*evtv1.Event{
		{
			Id:      "UNFOLLOW-U1",
			ActorId: "U1",
			Event: &evtv1.Event_ThreadUnfollowed{
				ThreadUnfollowed: &evtv1.ThreadUnfollowedEvent{
					RoomId:            "R1",
					ThreadRootEventId: "ROOT",
					UserId:            "U1",
				},
			},
		},
	})

	if got := p.FollowState("U1", "R1", "ROOT"); got != ThreadFollowStateUnfollowed {
		t.Fatalf("FollowState(U1) after unfollow = %q, want unfollowed", got)
	}
	followers = p.ThreadFollowers("R1", "ROOT")
	if !slices.Equal(followers, []string{"U2"}) {
		t.Fatalf("ThreadFollowers after unfollow = %v, want [U2]", followers)
	}
	if followed := p.FollowedThreadsForUser("U1"); len(followed) != 0 {
		t.Fatalf("FollowedThreadsForUser(U1) after unfollow = %#v, want empty", followed)
	}
}

func TestThreadProjection_SubjectFilter(t *testing.T) {
	subjects := NewThreadProjection().Subjects()
	want := map[string]bool{
		evtstream.RoomEventTypeFilter(evtstream.EventRoomCreated):               true,
		evtstream.RoomEventTypeFilter(evtstream.EventRoomDeleted):               true,
		evtstream.RoomEventTypeFilter(evtstream.EventThreadCreated):             true,
		evtstream.RoomEventTypeFilter(evtstream.EventThreadFollowed):            true,
		evtstream.RoomEventTypeFilter(evtstream.EventThreadUnfollowed):          true,
		evtstream.RoomEventTypeFilter(evtstream.EventUserJoinedRoom):            true,
		evtstream.RoomEventTypeFilter(evtstream.EventUserLeftRoom):              true,
		evtstream.RoomEventTypeFilter(evtstream.EventRoomMemberBanned):          true,
		evtstream.RoomEventTypeFilter(evtstream.EventMessagePosted):             true,
		evtstream.RoomEventTypeFilter(evtstream.EventMessageEdited):             true,
		evtstream.RoomEventTypeFilter(evtstream.EventMessageRetracted):          true,
		evtstream.UserEventTypeFilter(evtstream.EventUserKeyShreddingRequested): true,
		evtstream.UserEventTypeFilter(evtstream.EventUserKeyShredded):           true,
	}
	if len(subjects) != len(want) {
		t.Fatalf("expected %d subject filters, got %d", len(want), len(subjects))
	}
	for subject := range want {
		if !slices.Contains(subjects, subject) {
			t.Errorf("missing subject filter %q", subject)
		}
	}
	if slices.Contains(subjects, evtstream.UserSubjectFilter()) {
		t.Errorf("unexpected broad user subject filter %q", evtstream.UserSubjectFilter())
	}
	if slices.Contains(subjects, evtstream.RoomSubjectFilter()) {
		t.Errorf("unexpected broad room subject filter %q", evtstream.RoomSubjectFilter())
	}
}

func TestThreadParticipantsExceedPreviewAndSurviveRestore(t *testing.T) {
	p := NewThreadProjection()
	events := []*evtv1.Event{
		roomCreatedTimelineEvent("ROOM", "R1", "room", 1),
		postedEvent(postedOpts{envelopeID: "ROOT", eventID: "ROOT", roomID: "R1", actorID: "AUTHOR", at: 2}),
		threadCreatedEvent("THREAD", "R1", "ROOT", "AUTHOR", 1),
	}
	for i := range 60 {
		id := fmt.Sprintf("REPLY-%02d", i)
		events = append(events, postedEvent(postedOpts{envelopeID: id, eventID: id, roomID: "R1", actorID: fmt.Sprintf("U%02d", i), inThread: "ROOT", at: i + 3}))
	}
	applyAll(t, p, events)
	if got := len(p.ParticipantIDs("ROOT", "")); got != 60 {
		t.Fatalf("participants = %d, want 60", got)
	}
	if got := p.ThreadMetadata("ROOT", ""); got.ParticipantCount != 60 || len(got.ParticipantIDs) != 50 {
		t.Fatalf("metadata count=%d preview=%d", got.ParticipantCount, len(got.ParticipantIDs))
	}
	snapshot, err := p.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := NewThreadProjection()
	if err := restored.Restore(snapshot); err != nil {
		t.Fatal(err)
	}
	if got := len(restored.ParticipantIDs("ROOT", "")); got != 60 {
		t.Fatalf("restored participants = %d, want 60", got)
	}
	if err := restored.Apply(retractedEvent("RETRACT", "REPLY-59", "R1", "U59", "removed", 70), 64); err != nil {
		t.Fatal(err)
	}
	if err := restored.Apply(userKeyShreddedSnapshotTestEvent("SHRED", "U58"), 65); err != nil {
		t.Fatal(err)
	}
	ids := restored.ParticipantIDs("ROOT", "")
	if len(ids) != 58 || slices.Contains(ids, "U59") || slices.Contains(ids, "U58") || slices.Contains(ids, "AUTHOR") {
		t.Fatalf("participants after removal = %v", ids)
	}
	if restored.ThreadMetadata("ROOT", "").ParticipantCount != 58 {
		t.Fatal("participant count did not follow removals")
	}
}

func TestThreadProjection_InteractionRequiresMatchingRoom(t *testing.T) {
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		roomCreatedTimelineEvent("ROOM-1", "R1", "one", 1),
		roomCreatedTimelineEvent("ROOM-2", "R2", "two", 2),
		postedEvent(postedOpts{envelopeID: "ROOT", roomID: "R1", actorID: "AUTHOR", at: 3}),
	})

	require.True(t, p.HasInteraction("AUTHOR", "R1", "ROOT"))
	require.False(t, p.HasInteraction("AUTHOR", "R2", "ROOT"))
	require.False(t, p.HasInteraction("AUTHOR", "UNKNOWN-ROOM", "ROOT"))
	_, ok := p.ThreadRootForMessage("R2", "ROOT")
	require.False(t, ok)
}

func TestThreadProjection_RoomDeletionClearsThreadState(t *testing.T) {
	p := NewThreadProjection()
	deleted := roomDeletedEvent("R1")
	deleted.Id = "DELETE"
	applyAll(t, p, []*evtv1.Event{
		roomCreatedTimelineEvent("ROOM-1", "R1", "one", 1),
		roomCreatedTimelineEvent("ROOM-2", "R2", "two", 2),
		postedEvent(postedOpts{envelopeID: "ROOT-1", roomID: "R1", actorID: "AUTHOR", at: 3}),
		postedEvent(postedOpts{envelopeID: "ROOT-2", roomID: "R2", actorID: "AUTHOR", at: 4}),
		threadCreatedEvent("EMPTY", "R1", "EMPTY-ROOT", "AUTHOR", 5),
		postedEvent(postedOpts{envelopeID: "REPLY", roomID: "R1", actorID: "MEMBER", inThread: "ROOT-1", at: 6}),
		postedEvent(postedOpts{envelopeID: "OTHER", roomID: "R2", actorID: "MEMBER", inThread: "ROOT-2", at: 7}),
		threadFollowSnapshotTestEvent("FOLLOW", "R1", "ROOT-1", "MEMBER", true),
		threadFollowSnapshotTestEvent("OPT-OUT", "R1", "ROOT-1", "AUTHOR", false),
		threadFollowSnapshotTestEvent("KEEP", "R2", "ROOT-2", "MEMBER", true),
		deleted,
	})

	require.Equal(t, []threadFollowRef{{roomID: "R2", threadRootEventID: "ROOT-2"}}, p.FollowedThreadsForUser("MEMBER"))
	require.Empty(t, p.ThreadFollowers("R1", "ROOT-1"))
	require.Equal(t, ThreadFollowStateNone, p.FollowState("AUTHOR", "R1", "ROOT-1"))
	require.False(t, p.ThreadExists("EMPTY-ROOT"))
	require.False(t, p.ThreadExists("ROOT-1"))
	require.Empty(t, p.ThreadEvents("ROOT-1"))
	require.Empty(t, p.ParticipantIDs("ROOT-1", ""))
	require.False(t, p.ThreadMetadata("ROOT-1", "").Exists)
	require.Equal(t, []string{"MEMBER"}, p.ParticipantIDs("ROOT-2", ""))
	require.Len(t, p.replyRoots, 1)
	require.False(t, p.HasInteraction("AUTHOR", "R1", "ROOT-1"))
	_, ok := p.ThreadRootForMessage("R1", "ROOT-1")
	require.False(t, ok)
	require.True(t, p.HasInteraction("AUTHOR", "R2", "ROOT-2"))
	root, ok := p.ThreadRootForMessage("R2", "ROOT-2")
	require.True(t, ok)
	require.Equal(t, "ROOT-2", root)

	snapshot, err := p.Snapshot()
	require.NoError(t, err)
	restored := NewThreadProjection()
	require.NoError(t, restored.Restore(snapshot))
	require.False(t, restored.HasInteraction("AUTHOR", "R1", "ROOT-1"))
	require.True(t, restored.HasInteraction("AUTHOR", "R2", "ROOT-2"))
}

// These counts are used by projection tests and the replay digest.
func (p *ThreadProjection) ReplyCount(rootID string) int {
	return p.ThreadMetadata(rootID, "").ReplyCount
}

func (p *ThreadProjection) ThreadCount() int {
	p.RLock()
	defer p.RUnlock()
	return len(p.byThread)
}

func (p *ThreadProjection) Stats() (threads, entries, replies int) {
	p.RLock()
	defer p.RUnlock()
	for _, rows := range p.byThread {
		entries += len(rows)
	}
	return len(p.byThread), entries, len(p.replyRoots)
}

func TestThreadProjectionRoomDeletionAfterRestore(t *testing.T) {
	for _, kind := range []evtv1.RoomKind{evtv1.RoomKind_ROOM_KIND_DM, evtv1.RoomKind_ROOM_KIND_UNSPECIFIED} {
		t.Run(kind.String(), func(t *testing.T) {
			p := NewThreadProjection()
			applyAll(t, p, []*evtv1.Event{
				roomCreatedEvent("R", "", "", kind),
				joinedEvent("JOIN", "R", "USER", 2),
				postedEvent(postedOpts{envelopeID: "ROOT", roomID: "R", actorID: "AUTHOR", at: 3}),
				postedEvent(postedOpts{envelopeID: "REPLY", roomID: "R", actorID: "USER", inThread: "ROOT", at: 4}),
				retractedEvent("REMOVE", "REPLY", "R", "USER", "", 5),
				threadFollowSnapshotTestEvent("FOLLOW", "R", "ROOT", "USER", true),
			})
			data, err := p.Snapshot()
			require.NoError(t, err)
			restored := NewThreadProjection()
			require.NoError(t, restored.Restore(data))
			match := func(eventHandle, uint64) bool { return true }
			require.True(t, restored.anyRoomFollow("USER", "R", match))
			require.True(t, restored.ThreadExists("ROOT"))
			require.NoError(t, restored.Apply(roomDeletedEvent("R"), 7))
			require.False(t, restored.anyRoomFollow("USER", "R", match))
			require.False(t, restored.ThreadExists("ROOT"))
			require.Empty(t, restored.dmRooms)
			require.Empty(t, restored.replyRoots)
			require.Empty(t, restored.interactions)
			require.Zero(t, restored.follows.Len())
			_, ok := restored.ThreadRootForMessage("R", "REPLY")
			require.False(t, ok)
		})
	}
}

func TestThreadProjectionSnapshotHistoricalRoots(t *testing.T) {
	for _, root := range []string{"ECHO", "REPLY"} {
		t.Run(root, func(t *testing.T) {
			p := NewThreadProjection()
			applyAll(t, p, []*evtv1.Event{
				roomCreatedTimelineEvent("ROOM", "R", "one", 1),
				postedEvent(postedOpts{envelopeID: "ROOT", roomID: "R", actorID: "U1", at: 2}),
				postedEvent(postedOpts{envelopeID: "REPLY", roomID: "R", actorID: "U2", inThread: "ROOT", at: 3}),
				postedEvent(postedOpts{envelopeID: "ECHO", roomID: "R", actorID: "U2", echoOfEventID: "REPLY", echoFromThreadRootEventID: "ROOT", at: 4}),
				threadCreatedEvent("THREAD", "R", root, "U3", 5),
				postedEvent(postedOpts{envelopeID: "NESTED", roomID: "R", actorID: "U3", inThread: root, at: 6,
					mentions: []*evtv1.MessageMention{directThreadMention("U4")}}),
			})
			p.CompleteStartupReplay()
			data, err := p.Snapshot()
			require.NoError(t, err)
			restored := NewThreadProjection()
			require.NoError(t, restored.Restore(data))
			again, err := restored.Snapshot()
			require.NoError(t, err)
			require.Equal(t, data, again)

			for _, id := range []string{"ROOT", root} {
				require.Equal(t, p.ThreadEvents(id), restored.ThreadEvents(id))
				require.Equal(t, p.ThreadMetadata(id, ""), restored.ThreadMetadata(id, ""))
				require.Equal(t, p.ParticipantIDs(id, ""), restored.ParticipantIDs(id, ""))
			}
			for id, want := range map[string]string{"REPLY": "ROOT", "ECHO": "ROOT", "NESTED": root} {
				got, ok := restored.ThreadRootForMessage("R", id)
				require.True(t, ok)
				require.Equal(t, want, got)
			}
			require.True(t, restored.HasInteraction("U4", "R", root))
			require.NoError(t, restored.Apply(roomDeletedEvent("R"), 7))
			require.Zero(t, restored.ThreadCount())
			require.Empty(t, restored.replyRoots)
			require.False(t, restored.HasInteraction("U4", "R", root))
			_, ok := restored.ThreadRootForMessage("R", root)
			require.False(t, ok)
		})
	}
}

func TestThreadProjectionSnapshotPreservesAppliedReplyOrder(t *testing.T) {
	p := NewThreadProjection()
	post := func(id, root string, seq uint64) {
		t.Helper()
		require.NoError(t, p.Apply(postedEvent(postedOpts{envelopeID: id, roomID: "R", actorID: "U", inThread: root}), seq))
	}
	// Startup deduplicates by ID and keeps replies in application order.
	post("FIRST", "Z", 2)
	post("SECOND", "Z", 1)
	p.CompleteStartupReplay()
	// Live delivery deduplicates by sequence. Root A sorts before Z in the
	// snapshot, but a retraction of FIRST must still target its later post.
	post("FIRST", "A", 3)
	data, err := p.Snapshot()
	require.NoError(t, err)
	restored := NewThreadProjection()
	require.NoError(t, restored.Restore(data))
	require.Equal(t, p.ThreadEvents("Z"), restored.ThreadEvents("Z"))
	require.NoError(t, restored.Apply(retractedEvent("REMOVE", "FIRST", "R", "U", "", 4), 4))
	require.Equal(t, 2, restored.ReplyCount("Z"))
	require.Zero(t, restored.ReplyCount("A"))
}
