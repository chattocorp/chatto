package core

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
)

func TestNotificationDecisionUsesCurrentPolicyAfterSourceEvent(t *testing.T) {
	p := newDecisionTestView(nil)
	const (
		roomID      = "R1"
		recipientID = "U1"
	)
	roomScope := roomID
	source := &evtv1.Event{
		Id: "source", ActorId: "U2", CreatedAt: timestamppb.Now(),
		Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{
			RoomId: roomID, InThread: "root",
			Mentions: []*evtv1.MessageMention{{
				UserId: recipientID,
				Cause:  &evtv1.MessageMention_Direct{Direct: &evtv1.DirectUserMention{}},
			}},
		}},
	}
	events := []*evtv1.Event{
		{Id: "user", Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: recipientID}}},
		{Id: "room", Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: roomID, Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL}}},
		{Id: "read", Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermMessageRead)}},
		{Id: "join", ActorId: recipientID, Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: roomID}}},
		{Id: "notify", Event: &evtv1.Event_UserNotificationPolicyChanged{UserNotificationPolicyChanged: &evtv1.UserNotificationPolicyChangedEvent{
			UserId: recipientID, RoomId: &roomScope, Overrides: &evtv1.NotificationDeliveryModes{DirectMentions: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION.Enum()},
		}}},
		source,
		{Id: "off", Event: &evtv1.Event_UserNotificationPolicyChanged{UserNotificationPolicyChanged: &evtv1.UserNotificationPolicyChangedEvent{
			UserId: recipientID, RoomId: &roomScope, Overrides: &evtv1.NotificationDeliveryModes{DirectMentions: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF.Enum()},
		}}},
	}
	applyNotificationDecisionEvents(t, p, events)

	var decisions []notificationRecipientDecision
	if err := p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
		decisions = buildMessageNotificationDecisions(snapshot, source, 6, "")
		return nil
	}); err != nil {
		t.Fatalf("withCurrent: %v", err)
	}
	if len(decisions) != 0 {
		t.Fatalf("decisions = %+v, want current Off policy to suppress the source", decisions)
	}
}

func TestNotificationDecisionRequiresMembershipSinceBeforeTheSource(t *testing.T) {
	p := newDecisionTestView(nil)
	const (
		roomID    = "R1"
		memberID  = "member"
		oldID     = "old-member"
		newID     = "new-member"
		invitedID = "late-invitee"
	)
	source := &evtv1.Event{Id: "source", ActorId: "author", CreatedAt: timestamppb.Now(), Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: roomID}}}
	events := []*evtv1.Event{
		{Id: "room", Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: roomID, Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL}}},
		{Id: "read", Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermMessageRead)}},
		{Id: "member-user", Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: memberID}}},
		{Id: "member-join", ActorId: memberID, Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: roomID}}},
		{Id: "old-user", Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: oldID}}},
		{Id: "new-user", Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: newID}}},
		{Id: "old-join", ActorId: oldID, Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: roomID}}},
		source,
		{Id: "old-leave", ActorId: oldID, Event: &evtv1.Event_UserLeftRoom{UserLeftRoom: &evtv1.UserLeftRoomEvent{RoomId: roomID}}},
		{Id: "new-join", ActorId: newID, Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: roomID}}},
		// The invited member can also read the source, but it predates their join.
		{Id: "invited-user", Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: invitedID}}},
		{Id: "invited-join", ActorId: invitedID, Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: roomID, HistoryCutoffSeq: 4}}},
	}
	applyNotificationDecisionEvents(t, p, events)

	var decisions []notificationRecipientDecision
	if err := p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
		decisions = buildMessageNotificationDecisions(snapshot, source, 8, "")
		return nil
	}); err != nil {
		t.Fatalf("withCurrent: %v", err)
	}
	if len(decisions) != 1 || decisions[0].recipientID != memberID || notificationSignalIdentity(decisions[0].signal) != string(notificationTestSignalRoomMessage) {
		t.Fatalf("decisions = %+v, want only %q", decisions, memberID)
	}
}

func TestRestrictedMembershipNotificationDecisions(t *testing.T) {
	f := newBadgeTestFixture(t)
	react := func(target string) uint64 {
		return f.apply(&evtv1.Event{ActorId: "U2", Event: &evtv1.Event_ReactionAdded{
			ReactionAdded: &evtv1.ReactionAddedEvent{RoomId: "R1", MessageEventId: target, Emoji: "star"},
		}})
	}
	f.post("earlier", "U1", "")
	cutoff := f.apply(leaveEvent("R1", "U1"))
	f.post("pending", "U2", "")
	earlierReaction := react("earlier")
	join := joinEvent("R1", "U1")
	join.GetUserJoinedRoom().HistoryCutoffSeq = cutoff
	f.apply(join)
	require.False(t, f.unread("U1", ""), "a message before the join gives no badge")

	f.post("current", "U1", "")
	currentReaction := react("current")
	mode := evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION
	f.setMode("U1", &evtv1.NotificationDeliveryModes{RoomMessages: mode.Enum()})
	post := &evtv1.Event{Id: "after", ActorId: "U2", Event: &evtv1.Event_MessagePosted{
		MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1"},
	}}
	after := f.apply(post)
	require.NoError(t, f.p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
		require.False(t, snapshot.canNotifyReaction("U1", "U2", "R1", earlierReaction))
		require.True(t, snapshot.canNotifyReaction("U1", "U2", "R1", currentReaction))
		decisions := buildMessageNotificationDecisions(snapshot, post, after, "")
		require.Len(t, decisions, 1)
		require.Equal(t, "U1", decisions[0].recipientID)
		require.Equal(t, mode, decisions[0].mode)
		require.Equal(t, string(notificationTestSignalRoomMessage), notificationSignalIdentity(decisions[0].signal))
		return nil
	}))
}

func TestLegacyMessageMentionIDsDoNotGuessRichMentionCause(t *testing.T) {
	p := newDecisionTestView(nil)
	const (
		roomID      = "R1"
		recipientID = "U1"
	)
	source := &evtv1.Event{
		Id: "source", ActorId: "U2", CreatedAt: timestamppb.Now(),
		Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: roomID, MentionedUserIds: []string{recipientID}}},
	}
	applyNotificationDecisionEvents(t, p, []*evtv1.Event{
		{Id: "user", Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: recipientID}}},
		{Id: "room", Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: roomID, Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL}}},
		{Id: "read", Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermMessageRead)}},
		{Id: "join", ActorId: recipientID, Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: roomID}}},
		source,
	})

	var decisions []notificationRecipientDecision
	if err := p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
		decisions = buildMessageNotificationDecisions(snapshot, source, 5, "")
		return nil
	}); err != nil {
		t.Fatalf("withCurrent: %v", err)
	}
	if len(decisions) != 1 || notificationSignalIdentity(decisions[0].signal) != string(notificationTestSignalRoomMessage) {
		t.Fatalf("legacy decisions = %+v, want only room-message cause", decisions)
	}
}

func TestDirectMentionAllowsCurrentInteractionScopedVisibility(t *testing.T) {
	p := newDecisionTestView(nil)
	const (
		roomID      = "R1"
		recipientID = "U1"
	)
	source := &evtv1.Event{
		Id: "source", ActorId: "U2", CreatedAt: timestamppb.Now(),
		Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{
			RoomId: roomID,
			Mentions: []*evtv1.MessageMention{{
				UserId: recipientID,
				Cause:  &evtv1.MessageMention_Direct{Direct: &evtv1.DirectUserMention{}},
			}},
		}},
	}
	applyNotificationDecisionEvents(t, p, []*evtv1.Event{
		{Id: "user", Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: recipientID}}},
		{Id: "room", Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: roomID, Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL}}},
		{Id: "interaction-read", Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacUserPermissionGrantedEvent(ScopeRoom, roomID, recipientID, PermMessageReadInteractions)}},
		{Id: "join", ActorId: recipientID, Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: roomID}}},
		source,
	})

	var decisions []notificationRecipientDecision
	if err := p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
		decisions = buildMessageNotificationDecisions(snapshot, source, 5, "")
		return nil
	}); err != nil {
		t.Fatalf("withCurrent: %v", err)
	}
	if len(decisions) != 1 || decisions[0].recipientID != recipientID || notificationSignalIdentity(decisions[0].signal) != string(notificationTestSignalDirectMention) {
		t.Fatalf("interaction-scoped decisions = %+v, want direct mention for %s", decisions, recipientID)
	}
}

func TestThreadMessageDoesNotProduceRoomMessageSignal(t *testing.T) {
	p := newDecisionTestView(nil)
	source := &evtv1.Event{Id: "reply", ActorId: "author", CreatedAt: timestamppb.Now(), Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1", InThread: "root"}}}
	applyNotificationDecisionEvents(t, p, []*evtv1.Event{
		{Id: "user", Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: "recipient"}}},
		{Id: "room", Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: "R1", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL}}},
		{Id: "read", Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermMessageRead)}},
		{Id: "join", ActorId: "recipient", Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: "R1"}}},
		source,
	})

	var decisions []notificationRecipientDecision
	if err := p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
		decisions = buildMessageNotificationDecisions(snapshot, source, 5, "")
		return nil
	}); err != nil {
		t.Fatalf("withCurrent: %v", err)
	}
	if len(decisions) != 0 {
		t.Fatalf("thread decisions = %+v, want no room-message output", decisions)
	}
}

func TestNotificationDecisionSnapshotRestoresCurrentState(t *testing.T) {
	p := newDecisionTestView(nil)
	applyNotificationDecisionEvents(t, p, []*evtv1.Event{
		{Id: "user", Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: "U1"}}},
		{Id: "room", Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: "R1", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL}}},
		{Id: "join", ActorId: "U1", Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: "R1"}}},
	})
	data, err := p.view.SnapshotComponents()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := newDecisionTestView(nil)
	if err := restored.view.RestoreComponents(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if err := restored.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
		if !snapshot.membershipExists("U1", "R1") {
			t.Fatal("restored current state does not contain membership")
		}
		return nil
	}); err != nil {
		t.Fatalf("withCurrent: %v", err)
	}
}

func TestNotificationOccurrenceInputRetainsRoleMentionNames(t *testing.T) {
	source := &evtv1.Event{Id: "source", ActorId: "actor", CreatedAt: timestamppb.Now()}
	message := &notificationv1.NotificationMessageReference{RoomId: "room", EventId: "source"}
	inputs := newNotificationOccurrenceInputs(source, []notificationRecipientDecision{{
		recipientID: "recipient",
		signal: &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_RoleMentionReceived{RoleMentionReceived: &notificationv1.RoleMentionReceived{
			Message: message, RoleNames: []string{"moderator", "staff"},
		}}},
		mode: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
	}})
	if len(inputs) != 1 {
		t.Fatalf("inputs = %d, want 1", len(inputs))
	}
	got := inputs[0].Signal.GetRoleMentionReceived().GetRoleNames()
	if !slices.Equal(got, []string{"moderator", "staff"}) {
		t.Fatalf("role names = %v, want source role handles", got)
	}
}

func applyNotificationDecisionEvents(t *testing.T, projection *decisionTestView, events []*evtv1.Event) {
	t.Helper()
	for index, event := range events {
		if err := projection.Apply(event, uint64(index+1)); err != nil {
			t.Fatalf("Apply sequence %d: %v", index+1, err)
		}
	}
}

// Notification delivery is not bound to a privileged session, so owners get
// the same visibility as any other member.
func TestNotificationDecisionDoesNotApplyOwnerOverride(t *testing.T) {
	p := newDecisionTestView(nil)
	const (
		roomID   = "R1"
		ownerID  = "U-owner"
		memberID = "U-member"
	)
	source := &evtv1.Event{Id: "source", ActorId: "author", CreatedAt: timestamppb.Now(), Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: roomID}}}
	applyNotificationDecisionEvents(t, p, []*evtv1.Event{
		{Id: "room", Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: roomID, Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL}}},
		{Id: "read", Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermMessageRead)}},
		{Id: "room-deny", Event: &evtv1.Event_RbacPermissionDenied{RbacPermissionDenied: rbacRolePermissionDeniedEvent(ScopeRoom, roomID, RoleEveryone, PermMessageRead)}},
		{Id: "owner-user", Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: ownerID}}},
		{Id: "member-user", Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: memberID}}},
		{Id: "member-allow", Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacUserPermissionGrantedEvent(ScopeRoom, roomID, memberID, PermMessageRead)}},
		{Id: "owner-role", Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: ownerID, RoleName: RoleOwner}}},
		{Id: "owner-join", ActorId: ownerID, Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: roomID}}},
		{Id: "member-join", ActorId: memberID, Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: roomID}}},
		source,
	})

	var decisions []notificationRecipientDecision
	if err := p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
		decisions = buildMessageNotificationDecisions(snapshot, source, 10, "")
		return nil
	}); err != nil {
		t.Fatalf("withCurrent: %v", err)
	}
	if len(decisions) != 1 || decisions[0].recipientID != memberID {
		t.Fatalf("decisions = %+v, want only member %q", decisions, memberID)
	}
}

// The materializer can evaluate a thread reply after the projection has
// applied later facts, such as the automatic follows that the reply caused and
// further replies. The decisions for the reply must not depend on that.
func TestThreadReplyDecisionsDoNotDependOnLaterFacts(t *testing.T) {
	const (
		rootAuthor = "author"
		follower   = "follower"
		mentioned  = "mentioned"
		poster     = "poster"
	)
	posted := func(id, actorID, threadRootID string, mentions ...string) *evtv1.Event {
		message := &evtv1.MessagePostedEvent{RoomId: "R1", InThread: threadRootID}
		for _, userID := range mentions {
			message.Mentions = append(message.Mentions, &evtv1.MessageMention{UserId: userID, Cause: &evtv1.MessageMention_Direct{Direct: &evtv1.DirectUserMention{}}})
		}
		return &evtv1.Event{Id: id, ActorId: actorID, CreatedAt: timestamppb.Now(), Event: &evtv1.Event_MessagePosted{MessagePosted: message}}
	}
	follow := func(userID string) *evtv1.Event {
		return &evtv1.Event{Id: "follow-" + userID, Event: &evtv1.Event_ThreadFollowed{ThreadFollowed: &evtv1.ThreadFollowedEvent{RoomId: "R1", ThreadRootEventId: "root", UserId: userID}}}
	}
	source := posted("reply", poster, "root", mentioned)
	history := []*evtv1.Event{
		{Id: "room", Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: "R1", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL}}},
		{Id: "read", Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermMessageRead)}},
	}
	for _, userID := range []string{rootAuthor, follower, mentioned, poster} {
		history = append(history,
			&evtv1.Event{Id: "user-" + userID, Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: userID}}},
			&evtv1.Event{Id: "join-" + userID, ActorId: userID, Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: "R1"}}},
		)
	}
	history = append(history, posted("root", rootAuthor, ""), follow(follower), source)
	// PostMessage follows the thread for the mentioned user and the root
	// author after the first reply commits.
	later := []*evtv1.Event{follow(mentioned), follow(rootAuthor), posted("reply-2", poster, "root")}
	unfollowed := &evtv1.Event{Id: "unfollow-author", Event: &evtv1.Event_ThreadUnfollowed{ThreadUnfollowed: &evtv1.ThreadUnfollowedEvent{RoomId: "R1", ThreadRootEventId: "root", UserId: rootAuthor}}}

	want := []string{
		follower + "/followed_thread_activity",
		mentioned + "/direct_mention_received",
		rootAuthor + "/followed_thread_activity",
	}
	for _, tc := range []struct {
		name  string
		later []*evtv1.Event
		want  []string
	}{
		{name: "projection at the reply", want: want},
		{name: "projection after a later reply", later: later[2:], want: want},
		{name: "projection after later follows and replies", later: later, want: want},
		{name: "root author unfollowed later", later: append(slices.Clone(later), unfollowed), want: want[:2]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newDecisionTestView(nil)
			applyNotificationDecisionEvents(t, p, append(slices.Clone(history), tc.later...))
			var got []string
			if err := p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
				for _, decision := range buildMessageNotificationDecisions(snapshot, source, uint64(len(history)), "") {
					got = append(got, decision.recipientID+"/"+notificationSignalIdentity(decision.signal))
				}
				return nil
			}); err != nil {
				t.Fatalf("withCurrent: %v", err)
			}
			slices.Sort(got)
			wantSorted := slices.Sorted(slices.Values(tc.want))
			if !slices.Equal(got, wantSorted) {
				t.Fatalf("decisions = %v, want %v", got, wantSorted)
			}
		})
	}
}

// Compare the same message at each later decision point, including events
// outside the old notification projector's filter.
func TestNotificationDecisionContentViewParity(t *testing.T) {
	at := time.Unix(1700000000, 0).UTC()
	replica := newDecisionTestView(nil)
	shared := newDecisionTestView(nil)
	join := func() *evtv1.Event {
		return &evtv1.Event{ActorId: "U1", Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: "R1"}}}
	}
	post := func(id string) *evtv1.Event {
		return &evtv1.Event{Id: id, ActorId: "U2", Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1", AuthorId: "U2"}}}
	}
	first, second := post("first"), post("second")
	mode := evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION
	history := []*evtv1.Event{
		{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: "U1"}}},
		{Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: "R1", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL, Private: true}}},
		{Event: &evtv1.Event_RoomGroupCreated{RoomGroupCreated: &evtv1.RoomGroupCreatedEvent{GroupId: "G1"}}},
		{Event: &evtv1.Event_RoomAddedToGroup{RoomAddedToGroup: &evtv1.RoomAddedToGroupEvent{GroupId: "G1", RoomId: "R1"}}},
		{Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermMessageRead)}},
		join(),
		{Event: &evtv1.Event_UserNotificationPolicyChanged{UserNotificationPolicyChanged: &evtv1.UserNotificationPolicyChangedEvent{UserId: "U1", RoomId: new("R1"), Overrides: &evtv1.NotificationDeliveryModes{RoomMessages: mode.Enum()}}}},
		first,
		{Event: &evtv1.Event_RoomUpdated{RoomUpdated: &evtv1.RoomUpdatedEvent{RoomId: "R1", Name: "updated"}}},
		{ActorId: "U1", Event: &evtv1.Event_UserLeftRoom{UserLeftRoom: &evtv1.UserLeftRoomEvent{RoomId: "R1"}}},
		join(), second,
		{Event: &evtv1.Event_RbacPermissionDenied{RbacPermissionDenied: rbacRolePermissionDeniedEvent(ScopeRoom, "R1", RoleEveryone, PermMessageRead)}},
		{Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeRoom, "R1", RoleEveryone, PermMessageRead)}},
		{Event: &evtv1.Event_RoomMemberBanned{RoomMemberBanned: &evtv1.RoomMemberBannedEvent{RoomId: "R1", UserId: "U1", Reason: "test"}}},
		{Event: &evtv1.Event_RoomMemberUnbanned{RoomMemberUnbanned: &evtv1.RoomMemberUnbannedEvent{RoomId: "R1", UserId: "U1"}}},
		join(),
	}
	var sources []*evtv1.Event
	member := false
	var positions []uint64
	for i, event := range history {
		seq := uint64(i + 1)
		event.CreatedAt = timestamppb.New(at)
		if event.GetId() == "" {
			event.Id = fmt.Sprintf("fixture-%d", seq)
		}
		aggregate := evtstream.RoomAggregate("R1")
		switch event.GetEvent().(type) {
		case *evtv1.Event_UserAccountCreated:
			aggregate = evtstream.UserAggregate("U1")
		case *evtv1.Event_RoomGroupCreated, *evtv1.Event_RoomAddedToGroup:
			aggregate = evtstream.GroupAggregate("G1")
		case *evtv1.Event_UserNotificationPolicyChanged:
			aggregate = evtstream.ConfigSubjectAggregate("U1")
		case *evtv1.Event_RbacPermissionGranted, *evtv1.Event_RbacPermissionDenied:
			aggregate = evtstream.RBACServerAggregate()
		}
		switch event.GetEvent().(type) {
		case *evtv1.Event_UserJoinedRoom:
			member = true
		case *evtv1.Event_UserLeftRoom, *evtv1.Event_RoomMemberBanned:
			member = false
		}
		subject := aggregate.SubjectFor(event)
		for _, p := range []*decisionTestView{shared, replica} {
			mutation, err := p.view.PrepareSubject(event, subject, seq)
			require.NoError(t, err)
			mutation.Commit()
		}
		if event == first {
			data, err := shared.view.SnapshotComponents()
			require.NoError(t, err)
			replica = newDecisionTestView(nil)
			require.NoError(t, replica.view.RestoreComponents(data))
		}
		if event.GetMessagePosted() != nil {
			sources = append(sources, event)
			positions = append(positions, seq)
		}
		for j, source := range sources {
			type result struct {
				visible    bool
				badge      bool
				rooms      []string
				recipients []notificationRecipientDecision
			}
			read := func(p *decisionTestView) (out result) {
				require.NoError(t, p.withCurrent(at, func(s *notificationDecisionSnapshot) error {
					out.badge = s.hasBadgeAttention(badgeQuery{userID: "U1", roomID: "R1", now: at})
					out.rooms = s.badgeRoomsForUser("U1")
					out.visible = s.notificationVisibilityExists("U1", "R1")
					out.recipients = buildMessageNotificationDecisions(s, source, positions[j], "")
					return nil
				}))
				return
			}
			want := read(replica)
			require.Equal(t, want, read(shared), "sequence %d, source %s", seq, source.Id)
			require.False(t, want.badge, "in-app mode does not produce Badge attention")
			if member {
				require.Equal(t, []string{"R1"}, want.rooms)
			} else {
				require.Empty(t, want.rooms)
			}
			require.Equal(t, member && event.GetRbacPermissionDenied() == nil, want.visible)
			// Updating metadata leaves the first message eligible. Restoring
			// read access only revives the message from the current membership.
			eligible := event == source || source == first && event.GetRoomUpdated() != nil || source == second && event.GetRbacPermissionGranted() != nil
			if !eligible {
				require.Empty(t, want.recipients, "sequence %d, source %s", seq, source.Id)
			} else {
				require.Len(t, want.recipients, 1)
				require.Equal(t, "U1", want.recipients[0].recipientID)
				require.Equal(t, mode, want.recipients[0].mode)
				require.Equal(t, string(notificationTestSignalRoomMessage), notificationSignalIdentity(want.recipients[0].signal))
			}
		}
	}
}

// decisionTestView drives the notification subset of the content view without
// a running projector. Tests commit and read on the same goroutine.
type decisionTestView struct {
	view *ServerContentView
	*NotificationSourceProjection
	rooms  *RoomDirectoryProjection
	groups *RoomGroupLayoutProjection
	config *ConfigProjection
	rbac   *RBACProjection
}

func newDecisionTestView(ids *eventIDTable) *decisionTestView {
	if ids == nil {
		ids = newEventIDTable()
	}
	p := &decisionTestView{
		NotificationSourceProjection: newNotificationSourceProjection(newThreadProjection(ids), newRoomTimelineProjection(ids)),
		rooms:                        NewRoomDirectoryProjection(),
		groups:                       NewRoomGroupLayoutProjection(),
		config:                       NewConfigProjection(),
		rbac:                         NewRBACProjection(),
	}
	p.view = newServerContentView(
		newServerContentComponent("rooms", p.rooms, p.rooms),
		newInfallibleServerContentComponent("groups", p.groups, p.groups.Apply),
		newInfallibleServerContentComponent("config", p.config, p.config.Apply),
		newInfallibleServerContentComponent("rbac", p.rbac, p.rbac.Apply),
		newInfallibleServerContentComponent("notification_decisions", p.NotificationSourceProjection, p.NotificationSourceProjection.Apply),
		newInfallibleServerContentComponent("threads", p.threads, p.threads.Apply),
		newInfallibleServerContentComponent("timeline", p.timeline, p.timeline.Apply))
	return p
}

func (p *decisionTestView) Apply(event *evtv1.Event, seq uint64) error {
	// Timeline snapshots require the envelope ID that EVT supplies in production.
	if event.GetId() == "" {
		event.Id = fmt.Sprintf("fixture-%d", seq)
	}
	m, err := p.view.Prepare(event, seq)
	if err != nil {
		return err
	}
	m.Commit()
	return nil
}

func (p *decisionTestView) withCurrent(at time.Time, read func(*notificationDecisionSnapshot) error) error {
	return read(&notificationDecisionSnapshot{rooms: p.rooms, groups: p.groups, config: p.config, rbac: p.rbac, threads: p.threads, badges: p.badges, at: at})
}

func TestUniversalNotificationMembersAfterAccountDeletion(t *testing.T) {
	p := newDecisionTestView(nil)
	applyNotificationDecisionEvents(t, p, []*evtv1.Event{
		{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: "U1"}}},
		{Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: "R1", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL, Universal: true}}},
		{Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermRoomJoin)}},
	})
	check := func(expected ...string) {
		t.Helper()
		require.NoError(t, p.withCurrent(time.Unix(1700000000, 0), func(s *notificationDecisionSnapshot) error {
			require.ElementsMatch(t, expected, s.roomCandidates("R1"))
			return nil
		}))
	}
	check("U1")
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: "U1"}}}, 4))
	check()
	data, err := p.view.SnapshotComponents()
	require.NoError(t, err)
	p = newDecisionTestView(nil)
	require.NoError(t, p.view.RestoreComponents(data))
	check()
}

// Keep the entire evaluation on a single snapshot for projection tests.
func buildMessageNotificationDecisions(s *notificationDecisionSnapshot, source *evtv1.Event, seq uint64, parent string) []notificationRecipientDecision {
	read := notificationRead(func(decide func(*notificationDecisionSnapshot)) error {
		decide(s)
		return nil
	})
	decisions, _ := read.messageDecisions(source, seq, parent)
	return decisions
}
