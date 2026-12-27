package core

import (
	"slices"
	"sort"
	"strings"

	"google.golang.org/protobuf/proto"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
)

// notificationRecipientDecision is one processing-time policy result. A
// recipient can have several decisions for the same source fact because each
// rich notification signal remains independently addressable.
type notificationRecipientDecision struct {
	recipientID string
	signal      *notificationv1.NotificationSignal
	mode        evtv1.NotificationDeliveryMode
}

func notificationSignalForMention(mention *evtv1.MessageMention, message *notificationv1.NotificationMessageReference) *notificationv1.NotificationSignal {
	if mention == nil || message == nil {
		return nil
	}
	cloned := func() *notificationv1.NotificationMessageReference {
		return proto.Clone(message).(*notificationv1.NotificationMessageReference)
	}
	switch mention.GetCause().(type) {
	case *evtv1.MessageMention_Direct:
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_DirectMentionReceived{DirectMentionReceived: &notificationv1.DirectMentionReceived{Message: cloned()}}}
	case *evtv1.MessageMention_Role:
		roleNames := []string(nil)
		if role := mention.GetRole(); role.GetRoleName() != "" {
			roleNames = []string{role.GetRoleName()}
		}
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_RoleMentionReceived{RoleMentionReceived: &notificationv1.RoleMentionReceived{Message: cloned(), RoleNames: roleNames}}}
	case *evtv1.MessageMention_Here:
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_HereMentionReceived{HereMentionReceived: &notificationv1.HereMentionReceived{Message: cloned()}}}
	case *evtv1.MessageMention_All:
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_AllMentionReceived{AllMentionReceived: &notificationv1.AllMentionReceived{Message: cloned()}}}
	default:
		return nil
	}
}

func resolvedMessageMentions(resolution *RoomMentionResolution) []*evtv1.MessageMention {
	if resolution == nil {
		return nil
	}
	return cloneMessageMentions(resolution.Mentions)
}

func directMentionRecipients(mentions []*evtv1.MessageMention) []string {
	seen := make(map[string]struct{})
	for _, mention := range mentions {
		if _, direct := mention.GetCause().(*evtv1.MessageMention_Direct); direct && mention.GetUserId() != "" {
			seen[mention.GetUserId()] = struct{}{}
		}
	}
	result := make([]string, 0, len(seen))
	for userID := range seen {
		result = append(result, userID)
	}
	sort.Strings(result)
	return result
}

func sortedUniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value != "" {
			seen[value] = struct{}{}
		}
	}
	result := make([]string, 0, len(seen))
	for value := range seen {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

// predatesMembership reports whether the user's current membership of the room
// began after seq. A delayed worker can see a join, or a departure and a new
// join, before it processes an earlier message. That history can be readable,
// but it does not notify. Badge attention uses the same start.
//
// Implicit membership of a universal room has no start after a suspension or a
// loss of room.join, so a delayed source from before its end can notify.
func (s *notificationDecisionSnapshot) predatesMembership(userID, roomID string, seq uint64) bool {
	user, _ := s.badges.ids.Lookup(userID)
	room, _ := s.badges.ids.Lookup(roomID)
	return seq <= s.badgeMembershipStart(user, room, userID, roomID)
}

// canNotifyReaction checks the message author's eligibility at delivery time
// before applying their reaction notification preferences.
func (s *notificationDecisionSnapshot) canNotifyReaction(authorID, reactorID, roomID, thread string, seq uint64) bool {
	active := s.activeUser(authorID)
	return authorID != "" && active && authorID != reactorID &&
		s.notificationReadAccess(authorID, roomID, thread).broad &&
		!s.predatesMembership(authorID, roomID, seq)
}

// messageDecisions uses the first read only to discover candidates. The
// source fixes mentions and reply identity. All mutable causes and checks
// belong to the batch that decides for the recipient.
func (read notificationRead) messageDecisions(source *evtv1.Event, sourceSeq uint64, parentActorID string) ([]notificationRecipientDecision, error) {
	message := source.GetMessagePosted()
	if message == nil || message.GetEchoOfEventId() != "" {
		return nil, nil
	}
	roomID, thread := message.GetRoomId(), message.GetInThread()
	var ids []string
	if err := read(func(s *notificationDecisionSnapshot) {
		if thread == "" {
			ids = s.roomCandidates(roomID)
		} else {
			ids = s.threadCandidates(roomID, thread)
		}
	}); err != nil {
		return nil, err
	}

	reference := newNotificationMessageReference(roomID, source.GetId())
	if thread != "" {
		reference.ThreadRootEventId = &thread
	}
	targeted := messageTargetedSignals(message, reference, parentActorID)
	for id := range targeted {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	decisions := make([]notificationRecipientDecision, 0, len(ids))
	err := read.batches(len(ids), func(s *notificationDecisionSnapshot, start, end int) {
		kind, exists := s.roomKind(roomID)
		if !exists {
			return
		}
		if _, retracted, known := s.badges.timeline.LatestBodyReference(source.GetId()); known && retracted {
			decisions = nil
			return
		}
		base := s.messageActivitySignal(reference)
		for _, id := range ids[start:end] {
			if id == "" || id == source.GetActorId() || !s.activeUser(id) ||
				s.predatesMembership(id, roomID, sourceSeq) || !s.withinHistory(id, roomID, source.GetId()) {
				continue
			}
			root := thread
			if root == "" {
				root = source.GetId()
			}
			access := s.notificationReadAccess(id, roomID, root)
			if !access.broad && !access.interactions {
				continue
			}
			decide := func(signal *notificationv1.NotificationSignal) {
				// A direct mention creates its own interaction. A bot
				// can also follow that interaction for later replies (FDR-038).
				if !access.broad && signal.GetDirectMentionReceived() == nil {
					if _, bot := s.botOwner(id); !bot || signal.GetFollowedThreadActivity() == nil || !s.threads.HasInteraction(id, roomID, thread) {
						return
					}
				}
				mode := s.effectiveNotificationMode(id, roomID, kind, signal)
				if notificationModeProducesAttention(mode) {
					decisions = append(decisions, notificationRecipientDecision{recipientID: id, signal: signal, mode: mode})
				}
			}
			first := len(decisions)
			if thread == "" || s.followedThreadRecipient(id, source.GetId()) {
				decide(base)
			}
			for _, signal := range targeted[id] {
				decide(signal)
			}
			// Equal delivery modes use the first cause in stable identity order.
			slices.SortFunc(decisions[first:], func(a, b notificationRecipientDecision) int {
				return strings.Compare(notificationSignalIdentity(a.signal), notificationSignalIdentity(b.signal))
			})
		}
	})
	if err != nil {
		return nil, err
	}
	return decisions, nil
}

func messageTargetedSignals(message *evtv1.MessagePostedEvent, reference *notificationv1.NotificationMessageReference, parentActorID string) map[string]map[string]*notificationv1.NotificationSignal {
	// Only rich mentions identify a cause. Legacy flattened IDs cannot
	// distinguish a direct mention from a role, @here or @all.
	targeted := make(map[string]map[string]*notificationv1.NotificationSignal)
	add := func(id string, signal *notificationv1.NotificationSignal) {
		identity := notificationSignalIdentity(signal)
		if id == "" || identity == "" {
			return
		}
		if targeted[id] == nil {
			targeted[id] = make(map[string]*notificationv1.NotificationSignal)
		}
		if existing := targeted[id][identity]; existing != nil {
			if role := existing.GetRoleMentionReceived(); role != nil {
				role.RoleNames = sortedUniqueStrings(append(role.RoleNames, signal.GetRoleMentionReceived().GetRoleNames()...))
			}
			return
		}
		targeted[id][identity] = signal
	}
	for _, mention := range message.GetMentions() {
		add(mention.GetUserId(), notificationSignalForMention(mention, reference))
	}
	if message.GetInReplyTo() != "" {
		add(parentActorID, &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_ReplyReceived{ReplyReceived: &notificationv1.ReplyReceived{Message: reference}}})
	}
	return targeted
}

// The base signal is immutable. A private room can move into or out
// of a group between batches, changing its policy (ADR-134).
func (s *notificationDecisionSnapshot) messageActivitySignal(reference *notificationv1.NotificationMessageReference) *notificationv1.NotificationSignal {
	switch {
	case reference.GetThreadRootEventId() != "":
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_FollowedThreadActivity{FollowedThreadActivity: &notificationv1.FollowedThreadActivity{Message: reference}}}
	case s.rootMessagesAreDirect(reference.GetRoomId()):
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_DirectMessageReceived{DirectMessageReceived: &notificationv1.DirectMessageReceived{Message: reference}}}
	default:
		return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_RoomMessageReceived{RoomMessageReceived: &notificationv1.RoomMessageReceived{Message: reference}}}
	}
}

func (s *notificationDecisionSnapshot) withinHistory(userID, roomID, messageID string) bool {
	cutoff := s.rooms.Membership.historyCutoff(roomID, userID)
	if cutoff == 0 {
		return true
	}
	rootID, ok := s.threads.ThreadRootForMessage(roomID, messageID)
	return ok && s.badges.timeline.threadStartedAfter(roomID, rootID, cutoff)
}

func newNotificationOccurrenceInputs(
	source *evtv1.Event,
	decisions []notificationRecipientDecision,
) []CreateNotificationOccurrenceInput {
	if source == nil || source.GetCreatedAt() == nil {
		return nil
	}
	result := make([]CreateNotificationOccurrenceInput, 0, len(decisions))
	for _, decision := range decisions {
		signal := decision.signal
		if signal == nil {
			continue
		}
		attention := notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT
		if signal.GetReactionReceived() != nil {
			attention = notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_AMBIENT
		}
		result = append(result, CreateNotificationOccurrenceInput{
			RecipientID: decision.recipientID, SourceEventID: source.GetId(), SourceCreated: source.GetCreatedAt().AsTime(),
			ActorID: source.GetActorId(), Signal: signal, Mode: decision.mode, AttentionLevel: attention,
		})
	}
	return result
}
