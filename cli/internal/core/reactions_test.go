package core

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/pkg/events"
)

var reactionLimitTestEmoji = []string{
	"100", "blush", "clap", "eyes", "fire", "heart", "heart_eyes", "kissing_heart", "laughing", "muscle",
	"ok_hand", "pray", "raised_hands", "rocket", "smile", "star", "tada", "thinking", "thumbsup", "wave", "wink", "joy",
}

func TestTimelineFacadesHandleUnavailableRoomTimeline(t *testing.T) {
	for name, core := range map[string]*ChattoCore{
		"nil core":          nil,
		"nil room model":    {},
		"nil room timeline": {roomModel: &RoomModel{}},
	} {
		t.Run(name, func(t *testing.T) {
			if echoID, ok := core.ChannelEchoEventID("M1"); ok || echoID != "" {
				t.Fatalf("ChannelEchoEventID = %q/%v, want empty/false", echoID, ok)
			}
			if echoID, ok := core.LinkedChannelEchoEventID("M1"); ok || echoID != "" {
				t.Fatalf("LinkedChannelEchoEventID = %q/%v, want empty/false", echoID, ok)
			}
			if core.IsHiddenChannelEcho("M1") {
				t.Fatal("IsHiddenChannelEcho = true, want false")
			}
			if got := core.CanonicalReactionMessageEventID("R1", "M1"); got != "M1" {
				t.Fatalf("CanonicalReactionMessageEventID = %q, want M1", got)
			}
		})
	}
}

func TestReactionModel_AddReactionWrite(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create user first (required for encryption key)
	user, err := core.CreateUser(ctx, "system", "testuser", "Test User", "password123")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// Create space and room
	room := mustCreateRoom(t, ctx, core, user.Id, KindChannel, "", "test-room", "Test room")

	// Join room before posting
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	otherUser, err := core.CreateUser(ctx, "system", "otheruser", "Other User", "password123")
	if err != nil {
		t.Fatalf("CreateUser other user failed: %v", err)
	}
	if _, err := core.JoinRoom(ctx, otherUser.Id, KindChannel, otherUser.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom other user failed: %v", err)
	}

	// Post a message to react to
	event, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Hello world", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage failed: %v", err)
	}
	eventID := event.Id

	t.Run("add new reaction", func(t *testing.T) {
		added, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "thumbsup"})
		if err != nil {
			t.Fatalf("AddReaction failed: %v", err)
		}
		if !added {
			t.Error("Expected reaction to be added (return true)")
		}
	})

	t.Run("add duplicate reaction returns false", func(t *testing.T) {
		// Try to add the same reaction again
		added, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "thumbsup"})
		if err != nil {
			t.Fatalf("AddReaction failed: %v", err)
		}
		if added {
			t.Error("Expected duplicate reaction to return false")
		}
	})

	t.Run("different users can add same emoji", func(t *testing.T) {
		added, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: otherUser.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "thumbsup"})
		if err != nil {
			t.Fatalf("AddReaction failed: %v", err)
		}
		if !added {
			t.Error("Expected different user's reaction to be added")
		}
	})

	t.Run("same user can add different emoji", func(t *testing.T) {
		added, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "heart"})
		if err != nil {
			t.Fatalf("AddReaction failed: %v", err)
		}
		if !added {
			t.Error("Expected different emoji reaction to be added")
		}
	})

	t.Run("add reaction with unicode emoji is rejected", func(t *testing.T) {
		_, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "🎉"})
		if err == nil {
			t.Error("Expected error when adding reaction with Unicode emoji")
		}
	})

	t.Run("add reaction with invalid input", func(t *testing.T) {
		_, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: ":invalid:"})
		if err == nil {
			t.Error("Expected error for invalid emoji input")
		}
	})
}

func TestReactionNotificationOccurrenceLifecycle(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := chattoCore.CreateUser(ctx, SystemActorID, "reaction-notification-author", "Reaction Author", "password123")
	if err != nil {
		t.Fatalf("CreateUser author: %v", err)
	}
	reactor, err := chattoCore.CreateUser(ctx, SystemActorID, "reaction-notification-reactor", "Reaction Reactor", "password123")
	if err != nil {
		t.Fatalf("CreateUser reactor: %v", err)
	}
	room, err := chattoCore.CreateRoom(ctx, author.Id, KindChannel, "", "reaction-notification-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	for _, userID := range []string{author.Id, reactor.Id} {
		if _, err := chattoCore.JoinRoom(ctx, userID, KindChannel, userID, room.Id); err != nil {
			t.Fatalf("JoinRoom %q: %v", userID, err)
		}
	}
	message, err := chattoCore.PostMessage(ctx, KindChannel, room.Id, author.Id, "react to this", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}

	added, err := chattoCore.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: reactor.Id, RoomID: room.Id, MessageEventID: message.Id, Emoji: "thumbsup"})
	if err != nil || !added {
		t.Fatalf("AddReaction = %v, %v", added, err)
	}
	occurrences := testNotificationOccurrences(t, chattoCore, author.Id)
	if len(occurrences) != 1 || !testOccurrenceHasKind(occurrences[0], notificationTestSignalReaction) {
		t.Fatalf("reaction occurrences = %+v, want one reaction occurrence", occurrences)
	}
	if NotificationOccurrenceMessageReference(occurrences[0]).GetEventId() != message.Id || occurrences[0].GetActorId() != reactor.Id || occurrences[0].GetSignal().GetReactionReceived().GetEmoji() != "thumbsup" {
		t.Fatalf("reaction occurrence = %+v, want message %q and actor %q", occurrences[0], message.Id, reactor.Id)
	}
	if got := occurrences[0].GetAttentionLevel(); got != notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_AMBIENT {
		t.Fatalf("reaction attention = %v, want AMBIENT", got)
	}

	removed, err := chattoCore.ReactionModel().RemoveReaction(ctx, ReactionMutationInput{ActorID: reactor.Id, RoomID: room.Id, MessageEventID: message.Id, Emoji: "thumbsup"})
	if err != nil || !removed {
		t.Fatalf("RemoveReaction = %v, %v", removed, err)
	}
	if occurrences := testNotificationOccurrences(t, chattoCore, author.Id); len(occurrences) != 0 {
		t.Fatalf("reaction occurrences after removal = %+v, want none", occurrences)
	}
}

func TestReactionModel_AddReactionConcurrentDuplicate(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, room, eventID := setupReactionTest(t, core, ctx)

	var addedCount atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			added, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "thumbsup"})
			if err != nil {
				t.Errorf("AddReaction failed: %v", err)
				return
			}
			if added {
				addedCount.Add(1)
			}
		})
	}
	wg.Wait()

	if got := addedCount.Load(); got != 1 {
		t.Fatalf("concurrent duplicate adds returned %d successes, want 1", got)
	}
	reactions, err := core.GetReactions(ctx, eventID)
	if err != nil {
		t.Fatalf("GetReactions failed: %v", err)
	}
	if len(reactions) != 1 || reactions[0].Emoji != "thumbsup" || len(reactions[0].UserIDs) != 1 || reactions[0].UserIDs[0] != user.Id {
		t.Fatalf("unexpected reactions after concurrent duplicate add: %+v", reactions)
	}
}

func TestReactionModel_AddReactionEnforcesPerUserMessageLimit(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	user, room, eventID := setupReactionTest(t, core, ctx)

	for _, emoji := range reactionLimitTestEmoji[:MaxReactionsPerUserPerMessage] {
		added, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: emoji})
		if err != nil || !added {
			t.Fatalf("add reaction %q: added=%v err=%v", emoji, added, err)
		}
	}

	duplicate, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: reactionLimitTestEmoji[0]})
	if err != nil || duplicate {
		t.Fatalf("duplicate at limit: added=%v err=%v, want false/nil", duplicate, err)
	}
	if _, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: reactionLimitTestEmoji[MaxReactionsPerUserPerMessage]}); !errors.Is(err, ErrReactionLimitExceeded) {
		t.Fatalf("reaction beyond limit error = %v, want ErrReactionLimitExceeded", err)
	}

	removed, err := core.ReactionModel().RemoveReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: reactionLimitTestEmoji[0]})
	if err != nil || !removed {
		t.Fatalf("remove reaction at limit: removed=%v err=%v", removed, err)
	}
	added, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: reactionLimitTestEmoji[MaxReactionsPerUserPerMessage]})
	if err != nil || !added {
		t.Fatalf("add reaction after freeing slot: added=%v err=%v", added, err)
	}
}

func TestReactionModel_AddReactionConcurrentFinalSlot(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	user, room, eventID := setupReactionTest(t, core, ctx)

	for _, emoji := range reactionLimitTestEmoji[:MaxReactionsPerUserPerMessage-1] {
		if added, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: emoji}); err != nil || !added {
			t.Fatalf("seed reaction %q: added=%v err=%v", emoji, added, err)
		}
	}

	type result struct {
		added bool
		err   error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for _, emoji := range reactionLimitTestEmoji[MaxReactionsPerUserPerMessage-1 : MaxReactionsPerUserPerMessage+1] {
		wg.Go(func() {
			added, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: emoji})
			results <- result{added: added, err: err}
		})
	}
	wg.Wait()
	close(results)

	var addedCount, limitCount int
	for got := range results {
		if got.added && got.err == nil {
			addedCount++
		} else if !got.added && errors.Is(got.err, ErrReactionLimitExceeded) {
			limitCount++
		} else {
			t.Fatalf("unexpected concurrent final-slot result: %+v", got)
		}
	}
	if addedCount != 1 || limitCount != 1 {
		t.Fatalf("final-slot results: added=%d limited=%d, want 1/1", addedCount, limitCount)
	}
}

func TestReactionModel_PreservesHistoricalReactionsAboveLimit(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	user, room, eventID := setupReactionTest(t, core, ctx)

	var lastPosition events.StreamPosition
	for _, emoji := range reactionLimitTestEmoji[:MaxReactionsPerUserPerMessage+1] {
		event := newReactionAddedEvent(user.Id, room.Id, eventID, emoji)
		subject := evtstream.RoomAggregate(room.Id).SubjectFor(event)
		seq, err := core.EventPublisher.AppendEventually(ctx, subject, event)
		if err != nil {
			t.Fatalf("append historical reaction %q: %v", emoji, err)
		}
		lastPosition = events.SubjectPosition(subject, seq)
	}
	if err := core.roomModel.waitForReactions(ctx, lastPosition); err != nil {
		t.Fatalf("wait for historical reactions: %v", err)
	}
	if got := core.roomModel.reactionMutationSnapshot(room.Id, eventID, "joy", user.Id).UserReactionCount; got != MaxReactionsPerUserPerMessage+1 {
		t.Fatalf("historical reaction count = %d, want %d", got, MaxReactionsPerUserPerMessage+1)
	}

	if _, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "joy"}); !errors.Is(err, ErrReactionLimitExceeded) {
		t.Fatalf("add above historical limit error = %v, want ErrReactionLimitExceeded", err)
	}
	for _, emoji := range reactionLimitTestEmoji[:2] {
		removed, err := core.ReactionModel().RemoveReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: emoji})
		if err != nil || !removed {
			t.Fatalf("remove historical reaction %q: removed=%v err=%v", emoji, removed, err)
		}
		if emoji == reactionLimitTestEmoji[0] {
			if _, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "joy"}); !errors.Is(err, ErrReactionLimitExceeded) {
				t.Fatalf("add at limit error = %v, want ErrReactionLimitExceeded", err)
			}
		}
	}
	added, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "joy"})
	if err != nil || !added {
		t.Fatalf("add after historical count fell below limit: added=%v err=%v", added, err)
	}
}

func TestReactionModel_RemoveReactionWrite(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create user first (required for encryption key)
	user, err := core.CreateUser(ctx, "system", "testuser", "Test User", "password123")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// Create space and room
	room := mustCreateRoom(t, ctx, core, user.Id, KindChannel, "", "test-room", "Test room")

	// Join room before posting
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	// Post a message
	event, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Hello world", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage failed: %v", err)
	}
	eventID := event.Id

	// Add a reaction first
	_, err = core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "thumbsup"})
	if err != nil {
		t.Fatalf("AddReaction failed: %v", err)
	}

	t.Run("remove existing reaction", func(t *testing.T) {
		removed, err := core.ReactionModel().RemoveReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "thumbsup"})
		if err != nil {
			t.Fatalf("RemoveReaction failed: %v", err)
		}
		if !removed {
			t.Error("Expected reaction to be removed (return true)")
		}
	})

	t.Run("remove non-existent reaction returns false", func(t *testing.T) {
		removed, err := core.ReactionModel().RemoveReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "thumbsup"})
		if err != nil {
			t.Fatalf("RemoveReaction failed: %v", err)
		}
		if removed {
			t.Error("Expected removing non-existent reaction to return false")
		}
	})

	t.Run("remove reaction that was never added", func(t *testing.T) {
		removed, err := core.ReactionModel().RemoveReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "tada"})
		if err != nil {
			t.Fatalf("RemoveReaction failed: %v", err)
		}
		if removed {
			t.Error("Expected removing never-added reaction to return false")
		}
	})

	t.Run("remove uses exact stored identity without converting unicode", func(t *testing.T) {
		removed, err := core.ReactionModel().RemoveReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "🚀"})
		if err != nil || removed {
			t.Errorf("unstored identity must be a no-op: %v, %v", removed, err)
		}
	})
}

func TestChattoCore_GetReactions(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create user first (required for encryption key)
	user, err := core.CreateUser(ctx, "system", "testuser", "Test User", "password123")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// Create space and room
	room := mustCreateRoom(t, ctx, core, user.Id, KindChannel, "", "test-room", "Test room")

	// Join room before posting
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	// Post a message
	event, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Hello world", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage failed: %v", err)
	}
	eventID := event.Id

	t.Run("empty reactions", func(t *testing.T) {
		reactions, err := core.GetReactions(ctx, eventID)
		if err != nil {
			t.Fatalf("GetReactions failed: %v", err)
		}
		if len(reactions) != 0 {
			t.Errorf("Expected 0 reactions, got %d", len(reactions))
		}
	})

	// Add some reactions
	user2 := joinedReactionTestUser(t, core, room.Id, "reactionuser2")
	addTestReaction(t, core, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "thumbsup"})
	addTestReaction(t, core, ReactionMutationInput{ActorID: user2, RoomID: room.Id, MessageEventID: eventID, Emoji: "thumbsup"})
	addTestReaction(t, core, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "heart"})

	t.Run("get aggregated reactions", func(t *testing.T) {
		reactions, err := core.GetReactions(ctx, eventID)
		if err != nil {
			t.Fatalf("GetReactions failed: %v", err)
		}
		if len(reactions) != 2 {
			t.Errorf("Expected 2 unique emoji, got %d", len(reactions))
		}

		// Find the thumbs up reaction (returned as shortcode names)
		var thumbsUp *ReactionSummary
		var heart *ReactionSummary
		for i := range reactions {
			if reactions[i].Emoji == "thumbsup" {
				thumbsUp = &reactions[i]
			}
			if reactions[i].Emoji == "heart" {
				heart = &reactions[i]
			}
		}

		if thumbsUp == nil {
			t.Fatal("Expected thumbs up reaction")
		}
		if len(thumbsUp.UserIDs) != 2 {
			t.Errorf("Expected 2 users for thumbs up, got %d", len(thumbsUp.UserIDs))
		}

		if heart == nil {
			t.Fatal("Expected heart reaction")
		}
		if len(heart.UserIDs) != 1 {
			t.Errorf("Expected 1 user for heart, got %d", len(heart.UserIDs))
		}
	})

	t.Run("reactions isolated to message", func(t *testing.T) {
		// Post another message
		event2, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Another message", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("post message: %v", err)
		}
		eventID2 := event2.Id

		// Check that the new message has no reactions
		reactions, err := core.GetReactions(ctx, eventID2)
		if err != nil {
			t.Fatalf("GetReactions failed: %v", err)
		}
		if len(reactions) != 0 {
			t.Errorf("Expected 0 reactions for new message, got %d", len(reactions))
		}
	})
}

func TestChattoCore_GetReactionsBatch(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, "system", "testuser", "Test User", "password123")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	room := mustCreateRoom(t, ctx, core, user.Id, KindChannel, "", "test-room", "Test room")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	// Post two messages
	event1, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Message 1", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("post message: %v", err)
	}
	event2, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Message 2", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("post message: %v", err)
	}

	// Add reactions to message 1
	user2 := joinedReactionTestUser(t, core, room.Id, "reactionuser2")
	addTestReaction(t, core, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: event1.Id, Emoji: "thumbsup"})
	addTestReaction(t, core, ReactionMutationInput{ActorID: user2, RoomID: room.Id, MessageEventID: event1.Id, Emoji: "heart"})

	// Add reaction to message 2
	addTestReaction(t, core, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: event2.Id, Emoji: "tada"})

	t.Run("batch fetch returns reactions for multiple messages", func(t *testing.T) {
		result, err := core.GetReactionsBatch(ctx, []string{event1.Id, event2.Id})
		if err != nil {
			t.Fatalf("GetReactionsBatch failed: %v", err)
		}

		// Message 1 should have 2 emoji types
		msg1Reactions := result[event1.Id]
		if len(msg1Reactions) != 2 {
			t.Errorf("Expected 2 reaction types for message 1, got %d", len(msg1Reactions))
		}

		// Message 2 should have 1 emoji type
		msg2Reactions := result[event2.Id]
		if len(msg2Reactions) != 1 {
			t.Errorf("Expected 1 reaction type for message 2, got %d", len(msg2Reactions))
		}
		if len(msg2Reactions) > 0 && msg2Reactions[0].Emoji != "tada" {
			t.Errorf("Expected tada emoji for message 2, got %q", msg2Reactions[0].Emoji)
		}
	})

	t.Run("batch fetch with no reactions returns empty map", func(t *testing.T) {
		event3, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Message 3", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("post message: %v", err)
		}
		result, err := core.GetReactionsBatch(ctx, []string{event3.Id})
		if err != nil {
			t.Fatalf("GetReactionsBatch failed: %v", err)
		}

		if len(result[event3.Id]) != 0 {
			t.Errorf("Expected 0 reactions for message 3, got %d", len(result[event3.Id]))
		}
	})

	t.Run("batch fetch with empty event IDs", func(t *testing.T) {
		result, err := core.GetReactionsBatch(ctx, []string{})
		if err != nil {
			t.Fatalf("GetReactionsBatch failed: %v", err)
		}
		if len(result) != 0 {
			t.Errorf("Expected empty result for empty event IDs, got %d entries", len(result))
		}
	})

	t.Run("batch fetch isolates reactions between messages", func(t *testing.T) {
		// Verify that message 2's reactions don't bleed into message 1 and vice versa
		result, err := core.GetReactionsBatch(ctx, []string{event1.Id, event2.Id})
		if err != nil {
			t.Fatalf("GetReactionsBatch failed: %v", err)
		}

		// Check message 1 doesn't have tada
		for _, r := range result[event1.Id] {
			if r.Emoji == "tada" {
				t.Error("Message 1 should not have tada reaction")
			}
		}

		// Check message 2 doesn't have thumbsup or heart
		for _, r := range result[event2.Id] {
			if r.Emoji == "thumbsup" || r.Emoji == "heart" {
				t.Errorf("Message 2 should not have %s reaction", r.Emoji)
			}
		}
	})
}

func TestReactionModel_EchoReactionsCanonicalizeToOriginal(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, "system", "testuser", "Test User", "password123")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	room := mustCreateRoom(t, ctx, core, user.Id, KindChannel, "", "test-room", "Test room")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	// Post a root message, then a thread reply with "also send to channel" to create an echo
	rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Root message", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage (root) failed: %v", err)
	}

	replyEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread reply", nil, rootEvent.Id, rootEvent.Id, nil, true)
	if err != nil {
		t.Fatalf("PostMessage (reply+echo) failed: %v", err)
	}

	// Find the echo event in the room events
	result, err := core.GetRoomEvents(ctx, KindChannel, room.Id, 50, nil)
	if err != nil {
		t.Fatalf("GetRoomEvents failed: %v", err)
	}

	var echoEventID string
	for _, ev := range result.Events {
		if msg := ev.GetMessagePosted(); msg != nil && msg.EchoOfEventId == replyEvent.Id {
			echoEventID = ev.Id
			break
		}
	}
	if echoEventID == "" {
		t.Fatal("Echo event not found in room events")
	}

	added, err := core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: echoEventID, Emoji: "thumbsup"})
	if err != nil {
		t.Fatalf("AddReaction on echo failed: %v", err)
	}
	if !added {
		t.Fatal("AddReaction on echo added = false, want true")
	}

	reactions, err := core.GetReactions(ctx, replyEvent.Id)
	if err != nil {
		t.Fatalf("GetReactions on original failed: %v", err)
	}
	if len(reactions) != 1 || reactions[0].Emoji != "thumbsup" || len(reactions[0].UserIDs) != 1 || reactions[0].UserIDs[0] != user.Id {
		t.Fatalf("original reactions = %+v, want thumbsup by user", reactions)
	}

	echoReactions, err := core.GetReactions(ctx, echoEventID)
	if err != nil {
		t.Fatalf("GetReactions on echo failed: %v", err)
	}
	if len(echoReactions) != 1 || echoReactions[0].Emoji != "thumbsup" || len(echoReactions[0].UserIDs) != 1 || echoReactions[0].UserIDs[0] != user.Id {
		t.Fatalf("echo reactions = %+v, want same thumbsup by user", echoReactions)
	}

	batch, err := core.GetReactionsBatch(ctx, []string{replyEvent.Id, echoEventID})
	if err != nil {
		t.Fatalf("GetReactionsBatch failed: %v", err)
	}
	if len(batch[replyEvent.Id]) != 1 || len(batch[echoEventID]) != 1 || batch[replyEvent.Id][0].Emoji != batch[echoEventID][0].Emoji {
		t.Fatalf("batch reactions = %+v, want matching original and echo entries", batch)
	}

	added, err = core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: replyEvent.Id, Emoji: "thumbsup"})
	if err != nil {
		t.Fatalf("duplicate AddReaction via original failed: %v", err)
	}
	if added {
		t.Fatal("duplicate AddReaction via original added = true, want false")
	}

	removed, err := core.ReactionModel().RemoveReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: echoEventID, Emoji: "thumbsup"})
	if err != nil {
		t.Fatalf("RemoveReaction via echo failed: %v", err)
	}
	if !removed {
		t.Fatal("RemoveReaction via echo removed = false, want true")
	}

	reactions, err = core.GetReactions(ctx, replyEvent.Id)
	if err != nil {
		t.Fatalf("GetReactions after remove failed: %v", err)
	}
	if len(reactions) != 0 {
		t.Fatalf("original reactions after remove = %+v, want none", reactions)
	}
}

func TestEmoji(t *testing.T) {
	t.Run("IsValidUnicodeEmoji accepts one complete emoji", func(t *testing.T) {
		valid := []string{"🌿", "👍", "🇩🇪", "👨‍👩‍👧‍👦", "👍🏽", "👩🏾‍⚕️", "✌🏿", "👩🏻‍🤝‍👨🏿"}
		for _, emoji := range valid {
			if !IsValidUnicodeEmoji(emoji) {
				t.Errorf("IsValidUnicodeEmoji(%q) = false, want true", emoji)
			}
		}
	})

	t.Run("IsValidUnicodeEmoji rejects text and multiple emoji", func(t *testing.T) {
		invalid := []string{"", "e", "hello", "🌿🌿", "🌿 status", "❤️🏽", "👩‍⚕️🏽", "👍🏽🏾"}
		for _, emoji := range invalid {
			if IsValidUnicodeEmoji(emoji) {
				t.Errorf("IsValidUnicodeEmoji(%q) = true, want false", emoji)
			}
		}
	})

	t.Run("resolveEmojiInput accepts shortcode names", func(t *testing.T) {
		name, err := resolveEmojiInput("thumbsup")
		if err != nil {
			t.Fatalf("resolveEmojiInput failed: %v", err)
		}
		if name != "thumbsup" {
			t.Errorf("Expected 'thumbsup', got %q", name)
		}
	})

	t.Run("resolveEmojiInput rejects unicode emoji", func(t *testing.T) {
		_, err := resolveEmojiInput("👍")
		if err == nil {
			t.Error("Expected error when passing Unicode emoji to resolveEmojiInput")
		}
	})

	t.Run("resolveEmojiInput rejects invalid input", func(t *testing.T) {
		for _, input := range []string{"", ":heart:", "two words", " foo", "foo.", "foo/bar", "é", "<img>", strings.Repeat("a", 129), "heart::skin-tone-4", "wave::skin-tone-1", "wave::skin-tone-7", "wave::skin-tone-4::skin-tone-5", "custom::skin-tone-4"} {
			if _, err := resolveEmojiInput(input); err == nil {
				t.Errorf("Expected error for invalid input %q", input)
			}
		}
	})

	t.Run("resolveEmojiInput rejects unknown and case-mismatched names", func(t *testing.T) {
		for _, input := range []string{"face_with_tears_of_joy", "Party_Parrot", "custom-party", "Thumbsup", strings.Repeat("a", 128)} {
			if _, err := resolveEmojiInput(input); err == nil || err.Error() != "unsupported emoji" {
				t.Errorf("resolveEmojiInput(%q) error = %v, want unsupported emoji", input, err)
			}
			if got, err := resolveReactionName(input); err != nil || got != input {
				t.Errorf("resolveReactionName(%q) = %q, %v", input, got, err)
			}
		}
	})

	t.Run("resolveEmojiInput preserves supported names", func(t *testing.T) {
		for _, input := range []string{"joy", "+1", "thumbsup", "thumbsup::skin-tone-4", "+1::skin-tone-4", "woman_health_worker::skin-tone-2", "couple::skin-tone-2-6"} {
			name, err := resolveEmojiInput(input)
			if err != nil || name != input {
				t.Errorf("resolveEmojiInput(%q) = %q, %v", input, name, err)
			}
		}
		for name := range emojiNameToUnicode {
			if got, err := resolveEmojiInput(name); err != nil || got != name {
				t.Errorf("previously supported name rejected: %q", name)
			}
		}
	})
}

func TestHistoricalReactionCanBeReadAndRemoved(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	user, room, messageID := setupReactionTest(t, c, ctx)
	const historicalName = "couple::skin-tone-2::skin-tone-6"
	input := ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: messageID, Emoji: historicalName}
	if _, err := c.ReactionModel().AddReaction(ctx, input); err == nil {
		t.Fatal("current writes must reject the historical syntax")
	}
	// Replay the exact stored name; do not change current write validation.
	event := newReactionAddedEvent(user.Id, room.Id, messageID, historicalName)
	subject := evtstream.RoomAggregate(room.Id).SubjectFor(event)
	seq, err := c.EventPublisher.AppendEventually(ctx, subject, event)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.roomModel.waitForReactions(ctx, events.SubjectPosition(subject, seq)); err != nil {
		t.Fatal(err)
	}
	page, err := c.RoomTimelineReads().ListReactionUsers(ctx, user.Id, room.Id, messageID, historicalName, 50, 0)
	if err != nil || len(page.UserIDs) != 1 || page.UserIDs[0] != user.Id || page.TotalCount != 1 {
		t.Fatalf("historical reaction users: %v, %v", page, err)
	}
	page, err = c.RoomTimelineReads().ListReactionUsers(ctx, user.Id, room.Id, messageID, "couple::skin-tone-2-6", 50, 0)
	if err != nil || page.TotalCount != 0 {
		t.Fatalf("lookup must not merge distinct names: %v, %v", page, err)
	}
	if _, err := c.RoomTimelineReads().ListReactionUsers(ctx, user.Id, room.Id, messageID, "heart::skin-tone-4", 50, 0); err == nil {
		t.Fatal("unstored invalid names must still be rejected")
	}
	other, err := c.CreateUser(ctx, SystemActorID, "other-reactor", "Other", "password123")
	if err != nil {
		t.Fatal(err)
	}
	otherInput := input
	otherInput.ActorID = other.Id
	if _, err := c.ReactionModel().RemoveReaction(ctx, otherInput); err == nil {
		t.Fatal("historical names must not bypass room authorization")
	}
	if _, err := c.JoinRoom(ctx, other.Id, KindChannel, other.Id, room.Id); err != nil {
		t.Fatal(err)
	}
	if removed, err := c.ReactionModel().RemoveReaction(ctx, otherInput); err != nil || removed {
		t.Fatalf("another member must not remove the original actor's reaction: %v, %v", removed, err)
	}
	for i := range 2 {
		removed, err := c.ReactionModel().RemoveReaction(ctx, input)
		if err != nil || removed != (i == 0) {
			t.Fatalf("historical removal attempt %d: %v, %v", i, removed, err)
		}
	}
	if reactions, err := c.GetReactions(ctx, messageID); err != nil || len(reactions) != 0 {
		t.Fatalf("historical reaction remains after removal: %v, %v", reactions, err)
	}
	if _, err := c.ReactionModel().AddReaction(ctx, input); err == nil {
		t.Fatal("removing historical data must not permit adding it again")
	}
}

func TestUnknownReactionRoundTrip(t *testing.T) {
	for _, name := range []string{"Party_Parrot", "face_with_tears_of_joy", "thumbsup::skin-tone-4", "woman_health_worker::skin-tone-2", "couple::skin-tone-2-6"} {
		t.Run(name, func(t *testing.T) {
			testReactionNameRoundTrip(t, name)
		})
	}
}

func testReactionNameRoundTrip(t *testing.T, name string) {
	t.Helper()
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	user, room, messageID := setupReactionTest(t, c, ctx)
	input := ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: messageID, Emoji: name}
	for i := range 2 {
		added, err := c.ImportHistoricalReaction(ctx, HistoricalReactionInput{RoomID: room.Id, MessageEventID: messageID, UserID: user.Id, Emoji: name})
		if err != nil || added != (i == 0) {
			t.Fatalf("add attempt %d: %v, %v", i, added, err)
		}
	}
	reactions, err := c.GetReactions(ctx, messageID)
	if err != nil || len(reactions) != 1 || reactions[0].Emoji != input.Emoji {
		t.Fatalf("reaction name round trip: %v, %v", reactions, err)
	}
	page, err := c.RoomTimelineReads().ListReactionUsers(ctx, user.Id, room.Id, messageID, input.Emoji, 50, 0)
	if err != nil || len(page.UserIDs) != 1 || page.UserIDs[0] != user.Id {
		t.Fatalf("reaction users: %v, %v", page, err)
	}
	for i := range 2 {
		removed, err := c.ReactionModel().RemoveReaction(ctx, input)
		if err != nil || removed != (i == 0) {
			t.Fatalf("remove attempt %d: %v, %v", i, removed, err)
		}
	}
}

func setupReactionTest(t *testing.T, core *ChattoCore, ctx context.Context) (*readmodel.User, *readmodel.Room, string) {
	t.Helper()
	user, err := core.CreateUser(ctx, "system", "testuser", "Test User", "password123")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	room, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "test-room", "Test room")
	if err != nil {
		t.Fatalf("CreateRoom failed: %v", err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom failed: %v", err)
	}
	event, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Hello world", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage failed: %v", err)
	}
	return user, room, event.Id
}

// joinedReactionTestUser creates a user that joins roomID and returns its ID.
func joinedReactionTestUser(t *testing.T, core *ChattoCore, roomID, login string) string {
	t.Helper()
	ctx := testContext(t)
	user, err := core.CreateUser(ctx, SystemActorID, login, login, "password123")
	if err != nil {
		t.Fatalf("CreateUser %q: %v", login, err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, roomID); err != nil {
		t.Fatalf("JoinRoom %q: %v", login, err)
	}
	return user.Id
}

// addTestReaction adds a reaction through the production path and fails the
// test unless the reaction is new.
func addTestReaction(t *testing.T, core *ChattoCore, input ReactionMutationInput) {
	t.Helper()
	added, err := core.ReactionModel().AddReaction(testContext(t), input)
	if err != nil || !added {
		t.Fatalf("AddReaction(%+v) = %v, %v", input, added, err)
	}
}
