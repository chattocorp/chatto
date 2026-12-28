package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// ReactionSummary represents aggregated reactions for a message.
type ReactionSummary struct {
	Emoji   string
	UserIDs []string
}

// GetReactions returns all reactions for a message, aggregated by emoji shortcode name.
// Returns a slice of ReactionSummary, each containing the shortcode name and list of user IDs.
// Results are ordered by the time each emoji was first added (earliest first).
func (c *ChattoCore) GetReactions(ctx context.Context, messageEventID string) ([]ReactionSummary, error) {
	messageEventID, _ = c.canonicalReactionMessageEventID("", messageEventID)
	return c.groupReactions(c.roomModel.reactionsForMessage(messageEventID)), nil
}

// GetReactionsBatch returns reactions for multiple messages in a single pass.
// Returns a map from messageEventID to sorted ReactionSummary slices.
func (c *ChattoCore) GetReactionsBatch(ctx context.Context, eventIDs []string) (map[string][]ReactionSummary, error) {
	if len(eventIDs) == 0 {
		return make(map[string][]ReactionSummary), nil
	}
	canonicalEventIDs := make([]string, 0, len(eventIDs))
	requestedByCanonical := make(map[string][]string, len(eventIDs))
	for _, eventID := range eventIDs {
		canonicalID, _ := c.canonicalReactionMessageEventID("", eventID)
		canonicalEventIDs = append(canonicalEventIDs, canonicalID)
		requestedByCanonical[canonicalID] = append(requestedByCanonical[canonicalID], eventID)
	}
	canonicalReactions := c.roomModel.reactionsBatch(canonicalEventIDs)
	result := make(map[string][]ReactionSummary, len(canonicalReactions))
	for canonicalID, summaries := range canonicalReactions {
		summaries = c.groupReactions(summaries)
		for _, requestedID := range requestedByCanonical[canonicalID] {
			result[requestedID] = summaries
		}
	}
	return result, nil
}

// CanonicalReactionMessageEventID returns the original thread reply event ID
// when messageEventID identifies a channel echo. Unknown IDs are returned
// unchanged so legacy callers get the same behavior as direct projection reads.
func (c *ChattoCore) CanonicalReactionMessageEventID(roomID, messageEventID string) string {
	canonicalID, err := c.canonicalReactionMessageEventID(roomID, messageEventID)
	if err != nil {
		return messageEventID
	}
	return canonicalID
}

// ChannelEchoEventID returns the visible room-timeline echo for an original
// thread reply. The boolean is false when the reply is not currently echoed.
func (c *ChattoCore) ChannelEchoEventID(messageEventID string) (string, bool) {
	if c == nil || !c.roomModel.hasTimeline() {
		return "", false
	}
	return c.roomModel.channelEchoEventID(messageEventID)
}

// LinkedChannelEchoEventID returns a linked non-hidden echo even after the
// canonical reply retraction has turned that echo into a tombstone.
func (c *ChattoCore) LinkedChannelEchoEventID(messageEventID string) (string, bool) {
	if c == nil || !c.roomModel.hasTimeline() {
		return "", false
	}
	return c.roomModel.linkedChannelEchoEventID(messageEventID)
}

// IsHiddenChannelEcho reports whether an echo row was directly retracted while
// its canonical thread reply remains visible. Such rows disappear from the
// room projection instead of rendering as deleted-message tombstones.
func (c *ChattoCore) IsHiddenChannelEcho(messageEventID string) bool {
	return c != nil && c.roomModel.hasTimeline() && c.roomModel.isHiddenEcho(messageEventID)
}

func (c *ChattoCore) canonicalReactionMessageEventID(roomID, messageEventID string) (string, error) {
	if strings.TrimSpace(messageEventID) == "" {
		return messageEventID, nil
	}
	if c == nil || !c.roomModel.hasTimeline() {
		return messageEventID, nil
	}
	entry, ok := c.roomModel.timelineEntry(messageEventID)
	if !ok || entry == nil || !entry.IsMessagePost() {
		return messageEventID, nil
	}
	if roomID != "" && entry.RoomID != roomID {
		return "", ErrMessageNotFound
	}
	if entry.EchoOfEventID == "" {
		return messageEventID, nil
	}
	originalID := entry.EchoOfEventID
	if roomID != "" {
		if originalEntry, ok := c.roomModel.timelineEntry(originalID); ok && originalEntry != nil && originalEntry.RoomID != roomID {
			return "", ErrMessageNotFound
		}
	}
	return originalID, nil
}

// ============================================================================
// Event Publishing
// ============================================================================

type reactionMutationExecutor interface {
	ExecuteMutation(
		context.Context,
		events.MutationBoundary,
		func(context.Context, events.MutationAttempt) ([]evtstream.MutationEntry, error),
	) (events.MutationResult, error)
}

func (s *ReactionModel) executeMutation(
	ctx context.Context,
	boundary events.MutationBoundary,
	decide func(context.Context, events.MutationAttempt) ([]evtstream.MutationEntry, error),
) (events.MutationResult, error) {
	executor := s.mutations
	if executor == nil {
		executor = s.core.EventPublisher
	}
	return executor.ExecuteMutation(ctx, boundary, decide)
}

func newReactionAddedEvent(userID, roomID, messageEventID, emoji string) *evtv1.Event {
	return newEvent(userID, &evtv1.Event{
		Event: &evtv1.Event_ReactionAdded{
			ReactionAdded: &evtv1.ReactionAddedEvent{
				RoomId:         roomID,
				MessageEventId: messageEventID,
				Emoji:          emoji,
			},
		},
	})
}

func newReactionRemovedEvent(userID, roomID, messageEventID, emoji string) *evtv1.Event {
	return newEvent(userID, &evtv1.Event{
		Event: &evtv1.Event_ReactionRemoved{
			ReactionRemoved: &evtv1.ReactionRemovedEvent{
				RoomId:         roomID,
				MessageEventId: messageEventID,
				Emoji:          emoji,
			},
		},
	})
}

// mutateAuthorizedReaction evaluates membership, message.react, room state,
// message identity, and reaction limits inside the room aggregate's mutation
// boundary. A concurrent room change makes JetStream reject the attempt and
// rerun the complete decision. Authorization from other aggregates is checked
// at request time and does not retroactively cancel a conflict-free attempt.
func (s *ReactionModel) mutateAuthorizedReaction(ctx context.Context, input ReactionMutationInput, add bool) (bool, error) {
	if err := validateReactionMutationInput(input); err != nil {
		return false, err
	}
	emojiName := input.Emoji
	agg := evtstream.RoomAggregate(input.RoomID)
	publishSubject := agg.Subject(evtstream.EventReactionRemoved)
	if add {
		publishSubject = agg.Subject(evtstream.EventReactionAdded)
	}
	// Keep the identity and timestamp of each fact stable across retries.
	var addition *evtv1.Event
	removals := map[string]*evtv1.Event{}
	committedKind := KindChannel
	committedMessageEventID := input.MessageEventID
	result, err := s.executeMutation(ctx, events.AtSubject(agg.AllEventsFilter()), func(ctx context.Context, _ events.MutationAttempt) ([]evtstream.MutationEntry, error) {
		kind, err := s.prepareAuthorizedReactionAttempt(ctx, input)
		if err != nil {
			return nil, err
		}
		if add {
			room, err := s.core.GetRoom(ctx, kind, input.RoomID)
			if err != nil {
				return nil, err
			}
			if room.Archived {
				return nil, ErrRoomArchived
			}
		}

		messageEventID, err := s.core.canonicalReactionMessageEventID(input.RoomID, input.MessageEventID)
		if err != nil {
			return nil, err
		}
		if _, _, _, err := s.core.configModel.prepareSubject(ctx, ConfigSubjectServer); err != nil {
			return nil, err
		}
		emojiName = input.Emoji
		if row := s.core.ResolveCustomEmoji(input.Emoji); row != nil {
			emojiName = row.Name
		} else if add {
			if _, err := resolveEmojiInput(input.Emoji); err != nil {
				return nil, err
			}
		}
		groups := map[string]bool{}
		var entries []evtstream.MutationEntry
		for _, key := range s.core.roomModel.reactions.Projection().actorKeys(messageEventID, input.ActorID) {
			group := s.core.ReactionGroup(key)
			groups[group] = true
			if !add && group == emojiName {
				if removals[key] == nil {
					removals[key] = newReactionRemovedEvent(input.ActorID, input.RoomID, messageEventID, key)
				}
				entries = append(entries, evtstream.MutationEntry{Subject: publishSubject, Event: removals[key]})
			}
		}
		if add {
			if groups[emojiName] {
				return nil, nil
			}
			if len(groups) >= MaxReactionsPerUserPerMessage {
				return nil, ErrReactionLimitExceeded
			}
			if addition == nil {
				addition = newReactionAddedEvent(input.ActorID, input.RoomID, messageEventID, emojiName)
			}
			addition.GetReactionAdded().Emoji = emojiName
			addition.GetReactionAdded().MessageEventId = messageEventID
			entries = append(entries, evtstream.MutationEntry{Subject: publishSubject, Event: addition})
		} else if len(entries) == 0 {
			return nil, nil
		}
		committedKind = kind
		committedMessageEventID = messageEventID
		target, err := s.core.GetRoomEventByEventID(ctx, kind, input.RoomID, messageEventID)
		if err != nil {
			return nil, fmt.Errorf("resolve reaction notification target: %w", err)
		}
		// An invitation has a timeline ID but cannot receive reactions or trigger
		// a reaction notification to its sender.
		if target == nil || target.GetRoomInvitationCreated() != nil {
			return nil, ErrNotFound
		}
		return entries, nil
	})
	if err != nil {
		if errors.Is(err, ErrInvalidArgument) {
			return false, err
		}
		verb := "remove"
		if add {
			verb = "add"
		}
		return false, fmt.Errorf("failed to %s reaction: %w", verb, err)
	}
	if !result.Committed {
		return false, nil
	}
	if len(result.Sequences) == 0 {
		return false, fmt.Errorf("reaction mutation committed without a sequence")
	}
	if err := s.core.roomModel.waitForReactions(ctx, events.SubjectPosition(publishSubject, result.Sequences[len(result.Sequences)-1])); err != nil {
		return false, fmt.Errorf("wait for reactions projection: %w", err)
	}
	action := "removed"
	if add {
		action = "added"
	}
	s.core.logger.Debug("Reaction "+action,
		"kind", committedKind,
		"room_id", input.RoomID,
		"message_event_id", committedMessageEventID,
		"emoji_name", emojiName,
		"user_id", input.ActorID,
		"mutation_attempts", result.Attempts,
		"mutation_conflicts", result.Conflicts,
	)
	return true, nil
}

// prepareAuthorizedReactionAttempt makes each projection read current to the
// authorization and room facts used by one mutation attempt before evaluating
// the authoritative operation-level gate.
func (s *ReactionModel) prepareAuthorizedReactionAttempt(ctx context.Context, input ReactionMutationInput) (RoomKind, error) {
	roomPosition, err := s.core.EventPublisher.LastSubjectPosition(ctx, evtstream.RoomAggregate(input.RoomID).AllEventsFilter())
	if err != nil {
		return KindChannel, fmt.Errorf("read room reaction tail: %w", err)
	}
	groupPosition, err := s.core.EventPublisher.LastSubjectPosition(ctx, evtstream.GroupSubjectFilter())
	if err != nil {
		return KindChannel, fmt.Errorf("read room-group authorization tail: %w", err)
	}
	rbacPosition, err := s.core.EventPublisher.LastSubjectPosition(ctx, evtstream.RBACSubjectFilter())
	if err != nil {
		return KindChannel, fmt.Errorf("read RBAC authorization tail: %w", err)
	}
	userPosition, err := s.core.EventPublisher.LastSubjectPosition(ctx, evtstream.UserAggregate(input.ActorID).AllEventsFilter())
	if err != nil {
		return KindChannel, fmt.Errorf("read actor authorization tail: %w", err)
	}

	if !roomPosition.IsZero() {
		if err := s.core.roomModel.waitForDirectory(ctx, roomPosition); err != nil {
			return KindChannel, fmt.Errorf("wait for room membership projection: %w", err)
		}
		if err := s.core.roomModel.waitForTimeline(ctx, roomPosition); err != nil {
			return KindChannel, fmt.Errorf("wait for room timeline projection: %w", err)
		}
		if err := s.core.roomModel.waitForReactions(ctx, roomPosition); err != nil {
			return KindChannel, fmt.Errorf("wait for reaction projection: %w", err)
		}
	}
	if err := s.core.roomModel.waitForGroupLayout(ctx, groupPosition); err != nil {
		return KindChannel, fmt.Errorf("wait for room-group authorization projection: %w", err)
	}
	if err := s.core.rbacModel.waitFor(ctx, rbacPosition); err != nil {
		return KindChannel, fmt.Errorf("wait for RBAC authorization projection: %w", err)
	}
	if err := s.core.userModel.waitForUsers(ctx, userPosition); err != nil {
		return KindChannel, fmt.Errorf("wait for actor authorization projection: %w", err)
	}
	return s.authorizeReaction(ctx, input)
}

// ReactionGroup preserves exact keys for unknown and built-in names.
func (c *ChattoCore) ReactionGroup(key string) string {
	if c == nil || c.configModel == nil {
		return key
	}
	p := c.configModel.config.Projection()
	p.RLock()
	defer p.RUnlock()
	return p.server.emojis.reactionGroup(key)
}

// The caller holds the projection read lock for the entire lookup or batch.
func (m *emojiCatalogue) reactionGroup(key string) string {
	if row := m.resolve(key); row != nil {
		return row.Name
	}
	return key
}

func (c *ChattoCore) groupReactions(raw []ReactionSummary) []ReactionSummary {
	if len(raw) == 0 || c.configModel == nil {
		return raw
	}
	p := c.configModel.config.Projection()
	p.RLock()
	defer p.RUnlock()
	if len(p.server.emojis.ids) == 0 {
		return raw
	}
	var out []ReactionSummary
	positions := map[string]int{}
	seen := map[string]map[string]bool{}
	for _, r := range raw {
		name := p.server.emojis.reactionGroup(r.Emoji)
		i, ok := positions[name]
		if !ok {
			i = len(out)
			positions[name] = i
			out = append(out, ReactionSummary{Emoji: name})
			seen[name] = map[string]bool{}
		}
		for _, actor := range r.UserIDs {
			if !seen[name][actor] {
				out[i].UserIDs = append(out[i].UserIDs, actor)
				seen[name][actor] = true
			}
		}
	}
	for _, group := range out {
		slices.Sort(group.UserIDs)
	}
	return out
}
