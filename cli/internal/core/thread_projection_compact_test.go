package core

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

func TestThreadProjection_ParticipantPreviewKeepsFirstReplyOrder(t *testing.T) {
	p := NewThreadProjection()
	events := []*evtv1.Event{postedEvent(postedOpts{envelopeID: "ROOT", roomID: "R1", actorID: "U-ROOT", at: 1})}
	var authors []string
	for i := range maxThreadParticipants + 10 {
		author := fmt.Sprintf("U%03d", i)
		authors = append(authors, author)
		events = append(events, postedEvent(postedOpts{envelopeID: "REPLY-" + author, roomID: "R1", actorID: author, inThread: "ROOT", at: 2 + i}))
	}
	// A second reply by the first author keeps that author after a retraction.
	events = append(events, postedEvent(postedOpts{envelopeID: "REPLY-AGAIN", roomID: "R1", actorID: authors[0], inThread: "ROOT", at: 100}))
	applyAll(t, p, events)

	root, _ := p.eventIDs.Lookup("ROOT")
	if p.summaryByThread[root].participantIndex == nil {
		t.Fatalf("summary with %d authors has no participant index", len(authors))
	}
	metadata := p.ThreadMetadata("ROOT", "")
	if !slices.Equal(metadata.ParticipantIDs, authors[:maxThreadParticipants]) || metadata.ParticipantCount != len(authors) {
		t.Fatalf("preview=%v count=%d; want first %d authors and %d", metadata.ParticipantIDs, metadata.ParticipantCount, maxThreadParticipants, len(authors))
	}

	retractions := []*evtv1.Event{
		retractedEvent("RETRACT-FIRST", "REPLY-"+authors[0], "R1", "MOD", "", 200),
		retractedEvent("RETRACT-SECOND", "REPLY-"+authors[1], "R1", "MOD", "", 201),
	}
	for i, event := range retractions {
		if err := p.Apply(event, uint64(len(events)+i+1)); err != nil {
			t.Fatal(err)
		}
	}
	// The preview follows first visible replies, so the first author moves to
	// the position of their remaining reply.
	metadata = p.ThreadMetadata("ROOT", "")
	want := authors[2 : maxThreadParticipants+2]
	if !slices.Equal(metadata.ParticipantIDs, want) || metadata.ParticipantCount != len(authors)-1 || metadata.ReplyCount != len(authors)-1 {
		t.Fatalf("after retractions preview=%v count=%d replies=%d; want %v, %d, %d", metadata.ParticipantIDs, metadata.ParticipantCount, metadata.ReplyCount, want, len(authors)-1, len(authors)-1)
	}
	if got := p.ParticipantIDs("ROOT", ""); len(got) != len(authors)-1 || slices.Contains(got, authors[1]) || got[len(got)-1] != authors[0] {
		t.Fatalf("ParticipantIDs = %v, want all authors except %s", got, authors[1])
	}
}

// TestThreadProjection_FollowReadsAreSortedByID checks that follow reads do not
// depend on follow order, which a snapshot restore does not keep.
func TestThreadProjection_FollowReadsAreSortedByID(t *testing.T) {
	p := NewThreadProjection()
	for i, event := range []*evtv1.Event{
		threadFollowSnapshotTestEvent("F0", "R1", "ROOT", "U4", true),
		threadFollowSnapshotTestEvent("F1", "R1", "ROOT", "U2", true),
		threadFollowSnapshotTestEvent("F3", "R1", "ROOT-2", "U1", true),
		threadFollowSnapshotTestEvent("F2", "R1", "ROOT", "U1", true),
		threadFollowSnapshotTestEvent("F4", "R1", "ROOT", "U2", false),
		threadFollowSnapshotTestEvent("F5", "R1", "ROOT", "U2", true),
		threadFollowSnapshotTestEvent("F6", "R1", "ROOT-3", "U3", false),
	} {
		if err := p.Apply(event, uint64(i+1)); err != nil {
			t.Fatal(err)
		}
	}
	if got := p.ThreadFollowers("R1", "ROOT"); !slices.Equal(got, []string{"U1", "U2", "U4"}) {
		t.Fatalf("ThreadFollowers = %v, want [U1 U2 U4]", got)
	}
	if got := p.FollowedThreadsForUser("U1"); !slices.Equal(got, []threadFollowRef{{roomID: "R1", threadRootEventID: "ROOT"}, {roomID: "R1", threadRootEventID: "ROOT-2"}}) {
		t.Fatalf("FollowedThreadsForUser(U1) = %v", got)
	}
	for _, check := range []struct {
		user, root string
		want       ThreadFollowState
	}{
		{"U2", "ROOT", ThreadFollowStateFollowing},
		{"U3", "ROOT-3", ThreadFollowStateUnfollowed},
		{"U3", "ROOT", ThreadFollowStateNone},
		{"U-UNKNOWN", "ROOT", ThreadFollowStateNone},
	} {
		if got := p.FollowState(check.user, "R1", check.root); got != check.want {
			t.Fatalf("FollowState(%s, %s) = %q, want %q", check.user, check.root, got, check.want)
		}
	}
	if got := p.FollowedThreadsForUser("U3"); got != nil {
		t.Fatalf("FollowedThreadsForUser(U3) = %v, want nil", got)
	}
}

func TestThreadProjection_AdminEstimateCountsFollowTableOnce(t *testing.T) {
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		threadFollowSnapshotTestEvent("A", "R", "X", "U", true),
		threadFollowSnapshotTestEvent("B", "R", "X", "V", true),
		threadFollowSnapshotTestEvent("C", "R", "Y", "U", true),
		threadFollowSnapshotTestEvent("D", "R", "Y", "V", false),
	})
	p.CompleteStartupReplay()

	entries, total, metrics := p.adminProjectionEstimate()
	followBytes := p.follows.EstimatedBytes()
	for _, want := range []ProjectionAdminMetric{
		{Name: "follow_states", Value: 4, Bytes: followBytes},
		{Name: "follower_refs", Value: 3},
		{Name: "followed_thread_refs", Value: 3},
	} {
		if got := projectionMetricByName(metrics, want.Name); got == nil || *got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
	wantBytes := followBytes + p.principalIDs.EstimatedBytes() + p.eventIDs.EstimatedBytes()
	if entries != 4 || total < wantBytes {
		t.Fatalf("got %d entries and %d bytes, want 4 entries and at least %d bytes", entries, total, wantBytes)
	}
}

func TestThreadProjection_AnyRoomFollow(t *testing.T) {
	p := NewThreadProjection()
	applyAll(t, p, []*evtv1.Event{
		threadFollowSnapshotTestEvent("A", "R", "X", "U", true),
		threadFollowSnapshotTestEvent("B", "R", "Y", "U", true),
		threadFollowSnapshotTestEvent("C", "R", "Z", "U", true),
		threadFollowSnapshotTestEvent("D", "R", "Z", "U", false),
		threadFollowSnapshotTestEvent("E", "S", "W", "U", true),
		threadFollowSnapshotTestEvent("F", "R", "V", "OTHER", true),
	})
	var seen []uint64
	if p.anyRoomFollow("U", "R", func(_ eventHandle, since uint64) bool {
		seen = append(seen, since)
		return false
	}) {
		t.Fatal("matched when the predicate rejected every follow")
	}
	slices.Sort(seen)
	if !slices.Equal(seen, []uint64{1, 2}) {
		t.Fatalf("follow starts = %v, want [1 2]", seen)
	}
	calls := 0
	match := func(eventHandle, uint64) bool { calls++; return true }
	if !p.anyRoomFollow("U", "R", match) || calls != 1 {
		t.Fatalf("expected one match, got %d calls", calls)
	}
	principals, events := p.principalIDs.Len(), p.eventIDs.Len()

	if p.anyRoomFollow("U", "unknown", match) || p.anyRoomFollow("unknown", "R", match) || p.followsBefore("U", "R", "unknown", 99) || p.FollowState("U", "unknown", "X") != ThreadFollowStateNone {
		t.Fatal("unknown ID matched a follow")
	}
	if principals != p.principalIDs.Len() || events != p.eventIDs.Len() {
		t.Fatal("follow read interned an unknown ID")
	}
}

func TestThreadProjectionSnapshotRestoreRejectsInconsistentReplies(t *testing.T) {
	source := NewThreadProjection()
	applyAll(t, source, []*evtv1.Event{
		roomCreatedTimelineEvent("ROOM", "R1", "one", 1),
		postedEvent(postedOpts{envelopeID: "ROOT", roomID: "R1", actorID: "U1", at: 1}),
		postedEvent(postedOpts{envelopeID: "REPLY", roomID: "R1", actorID: "U2", inThread: "ROOT", at: 2}),
	})
	data, err := source.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*projectionv1.ThreadProjectionSnapshot)
		want   string
	}{
		{"missing owner", func(s *projectionv1.ThreadProjectionSnapshot) {
			s.Threads[0].RoomId = ""
		}, "incomplete thread identity"},
		{"wrong owner", func(s *projectionv1.ThreadProjectionSnapshot) {
			s.Threads[0].RoomId = "R2"
		}, "inconsistent root"},
		{"wrong reply root", func(s *projectionv1.ThreadProjectionSnapshot) {
			s.Threads[0].RootEventId = "OTHER"
		}, "inconsistent reply"},
		{"repeated reply", func(s *projectionv1.ThreadProjectionSnapshot) {
			s.Threads = append(s.Threads, &projectionv1.ThreadSnapshot{RootEventId: "OTHER", RoomId: "R1", Entries: s.Threads[0].Entries})
		}, "repeats timeline entry"},
		{"invalid timestamp", func(s *projectionv1.ThreadProjectionSnapshot) {
			s.Threads[0].Entries[0].CreatedAt = &timestamppb.Timestamp{Nanos: -1}
		}, "timestamp"},
		{"unordered replies", func(s *projectionv1.ThreadProjectionSnapshot) {
			thread := s.Threads[0]
			thread.Entries = append(thread.Entries, &projectionv1.ThreadTimelineEntrySnapshot{EventId: "OTHER", StreamSequence: 1})
		}, "unordered replies"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var snapshot projectionv1.ThreadProjectionSnapshot
			if err := proto.Unmarshal(data, &snapshot); err != nil {
				t.Fatal(err)
			}
			tc.mutate(&snapshot)
			mutated, err := proto.Marshal(&snapshot)
			if err != nil {
				t.Fatal(err)
			}
			target := NewThreadProjection()
			applyAll(t, target, []*evtv1.Event{threadFollowSnapshotTestEvent("FOLLOW", "R1", "ROOT", "U1", true)})
			err = target.Restore(mutated)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Restore error = %v, want %q", err, tc.want)
			}
			if got := target.FollowState("U1", "R1", "ROOT"); got != ThreadFollowStateFollowing || target.ReplyCount("ROOT") != 0 {
				t.Fatalf("failed restore changed state: follow=%q replies=%d", got, target.ReplyCount("ROOT"))
			}
		})
	}
}

// A badge lookup can exhaust one room without finding an unread reply.
// Keep the queried room known even when the user has no follows there.
func BenchmarkThreadAnyRoomFollow(b *testing.B) {
	for _, count := range []int{100, 5_000, 50_000} {
		p := NewThreadProjection()
		for i := range count {
			p.setThreadFollowStateLocked("user", fmt.Sprintf("room%d", i%100), fmt.Sprintf("root%d", i), ThreadFollowStateFollowing, uint64(i+1))
		}
		p.principalIDs.Intern("empty")
		p.CompleteStartupReplay()
		for _, room := range []string{"empty", "room0"} {
			b.Run(fmt.Sprintf("%d/%s", count, room), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if p.anyRoomFollow("user", room, func(eventHandle, uint64) bool { return false }) {
						b.Fatal("unexpected match")
					}
				}
			})
		}
	}
}
