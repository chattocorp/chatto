package core

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

func TestReactionProjection_AddRemoveAndBatch(t *testing.T) {
	p := NewReactionProjection()

	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("E1", "M1", "U2", "heart", 2))
	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("E2", "M1", "U1", "heart", 3))
	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("E3", "M1", "U3", "thumbsup", 1))
	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("E4", "M2", "U1", "tada", 4))

	if !p.HasReaction("M1", "heart", "U1") {
		t.Fatal("expected U1 heart reaction on M1")
	}

	summaries := p.Reactions("M1")
	if len(summaries) != 2 {
		t.Fatalf("Reactions(M1) len = %d, want 2", len(summaries))
	}
	if summaries[0].Emoji != "thumbsup" {
		t.Fatalf("first summary emoji = %q, want thumbsup", summaries[0].Emoji)
	}
	if summaries[1].Emoji != "heart" {
		t.Fatalf("second summary emoji = %q, want heart", summaries[1].Emoji)
	}
	if got := summaries[1].UserIDs; len(got) != 2 || got[0] != "U1" || got[1] != "U2" {
		t.Fatalf("heart users = %v, want [U1 U2]", got)
	}

	batch := p.ReactionsBatch([]string{"M1", "M2", "M3"})
	if len(batch["M1"]) != 2 {
		t.Fatalf("batch[M1] len = %d, want 2", len(batch["M1"]))
	}
	if len(batch["M2"]) != 1 || batch["M2"][0].Emoji != "tada" {
		t.Fatalf("batch[M2] = %+v, want tada", batch["M2"])
	}
	if _, ok := batch["M3"]; ok {
		t.Fatalf("batch contains M3 with no reactions: %+v", batch["M3"])
	}

	applyReactionProjectionEvent(t, p, reactionRemovedProjectionEvent("E5", "M1", "U1", "heart"))
	if p.HasReaction("M1", "heart", "U1") {
		t.Fatal("expected removed U1 heart reaction")
	}
	if p.HasReaction("M1", "heart", "U2") == false {
		t.Fatal("expected U2 heart reaction to remain")
	}
}

func TestReactionProjection_IgnoresDuplicateEventID(t *testing.T) {
	p := NewReactionProjection()

	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("E1", "M1", "U1", "heart", 1))
	applyReactionProjectionEvent(t, p, reactionRemovedProjectionEvent("E1", "M1", "U1", "heart"))

	if !p.HasReaction("M1", "heart", "U1") {
		t.Fatal("duplicate event id should have been ignored")
	}
}

func TestReactionProjection_CanonicalizesEchoReactionReplay(t *testing.T) {
	p := NewReactionProjection()

	applyReactionProjectionEvent(t, p, messagePostedProjectionEvent("M1", ""))
	applyReactionProjectionEvent(t, p, messagePostedProjectionEvent("ECHO1", "M1"))
	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("R1", "ECHO1", "U1", "thumbsup", 1))
	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("R2", "M1", "U1", "thumbsup", 2))
	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("R3", "M1", "U2", "heart", 3))

	if !p.HasReaction("M1", "thumbsup", "U1") {
		t.Fatal("expected echo-keyed add to appear on original")
	}
	if !p.HasReaction("ECHO1", "thumbsup", "U1") {
		t.Fatal("expected echo reads to resolve to original reaction state")
	}

	summaries := p.Reactions("M1")
	if len(summaries) != 2 {
		t.Fatalf("Reactions(M1) len = %d, want 2", len(summaries))
	}
	for _, summary := range summaries {
		if summary.Emoji == "thumbsup" && len(summary.UserIDs) != 1 {
			t.Fatalf("thumbsup users = %v, want duplicate collapsed to one user", summary.UserIDs)
		}
	}

	batch := p.ReactionsBatch([]string{"M1", "ECHO1"})
	if len(batch["M1"]) != 2 || len(batch["ECHO1"]) != 2 {
		t.Fatalf("batch = %+v, want original and echo keys hydrated", batch)
	}

	applyReactionProjectionEvent(t, p, reactionRemovedProjectionEvent("R4", "ECHO1", "U1", "thumbsup"))
	if p.HasReaction("M1", "thumbsup", "U1") {
		t.Fatal("expected echo-keyed remove to remove original reaction")
	}
	if p.HasReaction("ECHO1", "thumbsup", "U1") {
		t.Fatal("expected echo reads to reflect removed original reaction")
	}
	if !p.HasReaction("M1", "heart", "U2") {
		t.Fatal("expected unrelated original reaction to remain")
	}
}

func TestReactionProjection_MutationSnapshotCountsUserReactionsOnCanonicalMessage(t *testing.T) {
	p := NewReactionProjection()

	applyReactionProjectionEvent(t, p, messagePostedProjectionEvent("M1", ""))
	applyReactionProjectionEvent(t, p, messagePostedProjectionEvent("ECHO1", "M1"))
	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("R1", "M1", "U1", "heart", 1))
	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("R2", "ECHO1", "U1", "thumbsup", 2))
	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("R3", "M1", "U2", "tada", 3))
	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("R4", "M2", "U1", "rocket", 4))

	snapshot := p.ReactionMutationSnapshot("ECHO1", "fire", "U1")
	if snapshot.Exists {
		t.Fatal("fire reaction unexpectedly exists")
	}
	if snapshot.UserReactionCount != 2 {
		t.Fatalf("U1 canonical-message reaction count = %d, want 2", snapshot.UserReactionCount)
	}

	existing := p.ReactionMutationSnapshot("M1", "heart", "U1")
	if !existing.Exists || existing.UserReactionCount != 2 {
		t.Fatalf("existing reaction snapshot = %+v, want exists with count 2", existing)
	}
	if got := p.ReactionMutationSnapshot("M1", "fire", "U2").UserReactionCount; got != 1 {
		t.Fatalf("U2 M1 reaction count = %d, want 1", got)
	}
	if got := p.ReactionMutationSnapshot("M2", "fire", "U1").UserReactionCount; got != 1 {
		t.Fatalf("U1 M2 reaction count = %d, want 1", got)
	}
}

func TestRoomLayoutProjection_ReorderCloneAndIgnore(t *testing.T) {
	p := NewRoomLayoutProjection()

	if got := p.Order(); len(got) != 0 {
		t.Fatalf("fresh order = %v, want empty", got)
	}

	if err := p.Apply(&evtv1.Event{Event: &evtv1.Event_RoomGroupsReordered{
		RoomGroupsReordered: &evtv1.RoomGroupsReorderedEvent{GroupIds: []string{"G1", "G2"}},
	}}, 1); err != nil {
		t.Fatalf("apply reorder: %v", err)
	}

	order := p.Order()
	if len(order) != 2 || order[0] != "G1" || order[1] != "G2" {
		t.Fatalf("order = %v, want [G1 G2]", order)
	}
	order[0] = "mutated"
	if got := p.Order(); got[0] != "G1" {
		t.Fatalf("projection order mutated through returned slice: %v", got)
	}

	if err := p.Apply(&evtv1.Event{Event: &evtv1.Event_RoomGroupCreated{
		RoomGroupCreated: &evtv1.RoomGroupCreatedEvent{GroupId: "G3"},
	}}, 2); err != nil {
		t.Fatalf("apply unrelated event: %v", err)
	}
	if got := p.Order(); len(got) != 2 || got[0] != "G1" || got[1] != "G2" {
		t.Fatalf("order after unrelated event = %v, want [G1 G2]", got)
	}
}

func messagePostedProjectionEvent(id, echoOfEventID string) *evtv1.Event {
	return &evtv1.Event{
		Id: id,
		Event: &evtv1.Event_MessagePosted{
			MessagePosted: &evtv1.MessagePostedEvent{
				RoomId:        "R1",
				EchoOfEventId: echoOfEventID,
			},
		},
	}
}

func TestReactionProjection_ToggleDoesNotGrowIDTable(t *testing.T) {
	p := NewReactionProjection()
	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("ADD-0", "M1", "U1", "heart", 1))
	applyReactionProjectionEvent(t, p, reactionRemovedProjectionEvent("REMOVE-0", "M1", "U1", "heart"))
	interned := p.ids.Len() + p.messages.Len()

	for i := 1; i <= 10; i++ {
		applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent(fmt.Sprintf("ADD-%d", i), "M1", "U1", "heart", i))
		applyReactionProjectionEvent(t, p, reactionRemovedProjectionEvent(fmt.Sprintf("REMOVE-%d", i), "M1", "U1", "heart"))
	}

	if got := p.ids.Len() + p.messages.Len(); got != interned {
		t.Fatalf("interned IDs after toggles = %d, want %d", got, interned)
	}
}

func TestReactionProjection_KeepsReactionsSortedAcrossRemoval(t *testing.T) {
	p := NewReactionProjection()
	for i, reaction := range []struct{ user, emoji string }{
		{"U3", "tada"}, {"U1", "heart"}, {"U2", "tada"}, {"U2", "heart"}, {"U1", "tada"},
	} {
		applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent(fmt.Sprintf("E%d", i), "M1", reaction.user, reaction.emoji, i+1))
	}
	applyReactionProjectionEvent(t, p, reactionRemovedProjectionEvent("REMOVE", "M1", "U2", "tada"))

	summaries := p.Reactions("M1")
	if len(summaries) != 2 || summaries[0].Emoji != "tada" || summaries[1].Emoji != "heart" {
		t.Fatalf("summaries = %+v, want tada then heart", summaries)
	}
	if got := summaries[0].UserIDs; len(got) != 2 || got[0] != "U1" || got[1] != "U3" {
		t.Fatalf("tada users = %v, want [U1 U3]", got)
	}
	if got := p.ReactionMutationSnapshot("M1", "heart", "U2"); !got.Exists || got.UserReactionCount != 1 || got.SourceEventID != "E3" {
		t.Fatalf("U2 heart snapshot = %+v, want existing E3 with one reaction", got)
	}
}

func reactionAddedProjectionEvent(id, messageID, actorID, emoji string, second int) *evtv1.Event {
	return &evtv1.Event{
		Id:        id,
		ActorId:   actorID,
		CreatedAt: timestamppb.New(time.Date(2026, 5, 26, 12, 0, second, 0, time.UTC)),
		Event: &evtv1.Event_ReactionAdded{
			ReactionAdded: &evtv1.ReactionAddedEvent{
				RoomId:         "R1",
				MessageEventId: messageID,
				Emoji:          emoji,
			},
		},
	}
}

func reactionRemovedProjectionEvent(id, messageID, actorID, emoji string) *evtv1.Event {
	return &evtv1.Event{
		Id:      id,
		ActorId: actorID,
		Event: &evtv1.Event_ReactionRemoved{
			ReactionRemoved: &evtv1.ReactionRemovedEvent{
				RoomId:         "R1",
				MessageEventId: messageID,
				Emoji:          emoji,
			},
		},
	}
}

func applyReactionProjectionEvent(t *testing.T, p *ReactionProjection, event *evtv1.Event) {
	t.Helper()
	if err := p.Apply(event, 0); err != nil {
		t.Fatalf("apply event: %v", err)
	}
}

// A v2 snapshot can contain ownership indexes that newer readers no longer need.
// Restoring it must preserve reactions, echo identity, and replay deduplication.
func TestReactionProjection_LegacySnapshotAndTailReplay(t *testing.T) {
	live := NewReactionProjection()
	prefix := []*evtv1.Event{
		messagePostedProjectionEvent("M1", ""),
		messagePostedProjectionEvent("ECHO1", "M1"),
		reactionAddedProjectionEvent("A1", "ECHO1", "U1", "heart", 1),
		reactionAddedProjectionEvent("A1", "ECHO1", "U1", "heart", 1), // Historical duplicate enables compatibility mode.
	}
	for i, event := range prefix {
		require.NoError(t, live.Apply(event, uint64(i+1)))
	}
	data, err := live.Snapshot()
	require.NoError(t, err)
	legacy := &projectionv1.ReactionProjectionSnapshot{}
	require.NoError(t, proto.Unmarshal(data, legacy))
	legacy.RoomSequences = []*projectionv1.StringUint64Snapshot{{Key: "R1", Value: 4}}
	legacy.MessageRooms = []*projectionv1.StringStringSnapshot{{Key: "M1", Value: "R1"}, {Key: "ECHO1", Value: "R1"}}
	legacy.AssetRooms = []*projectionv1.StringStringSnapshot{{Key: "asset", Value: "R1"}}
	data, err = proto.Marshal(legacy)
	require.NoError(t, err)
	restored := NewReactionProjection()
	require.NoError(t, restored.Restore(data))
	check := func() {
		for _, id := range []string{"M1", "ECHO1"} {
			require.Equal(t, live.Reactions(id), restored.Reactions(id))
			require.Equal(t, live.ReactionMutationSnapshot(id, "heart", "U1"), restored.ReactionMutationSnapshot(id, "heart", "U1"))
		}
	}
	check()
	tail := []*evtv1.Event{
		reactionRemovedProjectionEvent("D1", "ECHO1", "U1", "heart"),
		prefix[2], // A duplicate historical add must not undo the removal.
		{Event: &evtv1.Event_AssetProcessingStarted{AssetProcessingStarted: &evtv1.AssetProcessingStartedEvent{AssetId: "asset", MessageEventId: "M1"}}},
		reactionAddedProjectionEvent("A2", "M1", "U1", "heart", 2),
	}
	for i, event := range tail {
		require.NoError(t, live.Apply(event, uint64(i+5)))
		require.NoError(t, restored.Apply(event, uint64(i+5)))
		check()
		if i == 1 {
			require.False(t, restored.HasReaction("M1", "heart", "U1"))
		}
	}
	require.Equal(t, "A2", restored.ReactionMutationSnapshot("ECHO1", "heart", "U1").SourceEventID)
	data, err = restored.Snapshot()
	require.NoError(t, err)
	current := &projectionv1.ReactionProjectionSnapshot{}
	require.NoError(t, proto.Unmarshal(data, current))
	require.Empty(t, current.RoomSequences)
	require.Empty(t, current.MessageRooms)
	require.Empty(t, current.AssetRooms)
	require.NotEqual(t, snapshotContractID("v2", current), restored.SnapshotContractID())
	require.NoError(t, restored.Restore(data))
	check()
}

// Stats returns aggregate counts useful for import/rollout diagnostics.
func (p *ReactionProjection) Stats() (messages int, activeReactions int) {
	p.RLock()
	defer p.RUnlock()
	messages = len(p.byMessage)
	for _, reactions := range p.byMessage {
		activeReactions += len(reactions)
	}
	return messages, activeReactions
}

func (p *ReactionProjection) HasReaction(messageEventID, emoji, userID string) bool {
	return p.ReactionMutationSnapshot(messageEventID, emoji, userID).Exists
}

func TestReactionProjectionErasedActorsAcrossRestore(t *testing.T) {
	users := NewUserProjection(nil, nil)
	p := NewReactionProjection()
	p.actorErased = users.erased
	applyReactionProjectionEvent(t, p, messagePostedProjectionEvent("echo", "M"))
	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("A", "M", "removed", "heart", 1))
	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("B", "M", "other", "wave", 2))
	applyReactionProjectionEvent(t, p, reactionAddedProjectionEvent("C", "M", "other", "heart", 3))
	require.Equal(t, "heart", p.Reactions("M")[0].Emoji)
	require.NoError(t, users.Apply(&evtv1.Event{Id: "request", Event: &evtv1.Event_UserKeyShreddingRequested{
		UserKeyShreddingRequested: &evtv1.UserKeyShreddingRequestedEvent{UserId: "removed"},
	}}, 1))
	want := []ReactionSummary{{Emoji: "wave", UserIDs: []string{"other"}}, {Emoji: "heart", UserIDs: []string{"other"}}}
	require.Equal(t, want, p.Reactions("echo"))
	require.Empty(t, p.actorKeys("M", "removed"))
	require.Zero(t, p.ReactionMutationSnapshot("M", "heart", "removed"))

	reactionsData, err := p.Snapshot()
	require.NoError(t, err)
	usersData, err := users.Snapshot()
	require.NoError(t, err)
	restoredUsers := NewUserProjection(nil, nil)
	restored := NewReactionProjection()
	restored.actorErased = restoredUsers.erased
	require.NoError(t, restored.Restore(reactionsData))
	require.NoError(t, restoredUsers.Restore(usersData))
	require.Equal(t, want, restored.Reactions("M"))

	// A historical import can commit after the user was erased. Its actor
	// is the importer, while the payload identifies the original reactor.
	late := reactionAddedProjectionEvent("late", "only", "other", "heart", 4)
	late.GetReactionAdded().UserId = "removed"
	late.GetReactionAdded().HistoricalImport = true
	applyReactionProjectionEvent(t, restored, late)
	require.Empty(t, restored.ReactionsBatch([]string{"only"}))
	require.NoError(t, restoredUsers.Apply(&evtv1.Event{Id: "deleted", Event: &evtv1.Event_UserAccountDeleted{
		UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: "other"},
	}}, 2))
	require.Empty(t, restored.Reactions("echo"))
}
