// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/events"
)

// Exercise the production registrations and subject routing without starting
// consumers. The two logs have independent sequences and share an ID table.
func TestProjectionSnapshotsMatchReplay(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	logger := testCoreLogger()
	infra, err := initializeCoreInfrastructure(testContext(t), nc, testCoreConfig(), logger)
	require.NoError(t, err)
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	now := fixedTime(500)
	fresh := func(t *testing.T) *coreProjections {
		t.Helper()
		deps := *infra
		deps.dekResolver = newUnwrappedDEKResolver(staticProjectionKeyWrapper{key: key}, staticProjectionDEKStore{})
		p, err := initializeCoreProjections(testContext(t), &deps, logger)
		require.NoError(t, err)
		p.notifications.Projection().now = func() time.Time { return now }
		return p
	}
	history, cuts := snapshotHistory(t, &messageContentKey{key: key, epoch: 1, purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII})
	notifications := snapshotNotifications(now)
	checkSnapshotHistory(t, history, notifications)
	apply := func(t *testing.T, p *coreProjections, from, to snapshotCut) {
		t.Helper()
		for i := from.evt; i < to.evt; i++ {
			entry := history[i]
			change, err := p.contentView.PrepareSubject(proto.CloneOf(entry.Event), entry.Subject, uint64(i+1))
			require.NoError(t, err, "event %d (%s)", i+1, entry.Subject)
			change.Commit()
		}
		p.contentView.CompleteStartupReplay()
		for i := from.notifications; i < to.notifications; i++ {
			require.NoError(t, p.notifications.Projection().Apply(proto.CloneOf(notifications[i]), uint64(i+1)))
		}
	}
	end := snapshotCut{len(history), len(notifications)}
	full := fresh(t)
	apply(t, full, snapshotCut{}, end)
	for _, cut := range append(cuts, end) {
		t.Run(fmt.Sprintf("after_%d", cut.evt), func(t *testing.T) {
			prefix := fresh(t)
			apply(t, prefix, snapshotCut{}, cut)
			components, err := prefix.contentView.SnapshotComponents()
			require.NoError(t, err)
			payload, err := prefix.notifications.Projection().Snapshot()
			require.NoError(t, err)
			resumed := fresh(t)
			require.NoError(t, resumed.contentView.RestoreComponents(components))
			require.NoError(t, resumed.notifications.Projection().Restore(payload))
			// Compare before later updates or removals can hide lost state.
			compareProjectionReplay(t, prefix, resumed, now)
			apply(t, resumed, cut, end)
			compareProjectionReplay(t, full, resumed, now)
		})
	}
}

func compareProjectionReplay(t *testing.T, want, got *coreProjections, now time.Time) {
	t.Helper()
	snapshot := func(p *coreProjections) []events.ProjectionSnapshotComponent {
		components, err := p.contentView.SnapshotComponents()
		require.NoError(t, err)
		return components
	}
	before, after := snapshot(want), snapshot(got)
	require.Len(t, after, len(before))
	a, b := projectionReadDigest(t, want, now), projectionReadDigest(t, got, now)
	for i, c := range before {
		if !reflect.DeepEqual(c, after[i]) {
			t.Errorf("%s snapshot differs", c.Key)
		}
		switch c.Key {
		case "room_timeline", "threads", "reactions", "content_keys", "notification_decisions":
			continue // These share the existing compact projections digest.
		}
		if _, ok := a[c.Key]; !ok {
			t.Errorf("add read coverage for %s", c.Key)
		}
	}
	for key, v := range a {
		if !reflect.DeepEqual(v, b[key]) {
			t.Errorf("%s reads differ", key)
		}
	}
	x, err := want.notifications.Projection().Snapshot()
	require.NoError(t, err)
	y, err := got.notifications.Projection().Snapshot()
	require.NoError(t, err)
	if !bytes.Equal(x, y) {
		t.Error("notifications snapshot differs")
	}
}

// Compare values only. Raw models include locks, resolver caches, table
// slots and intern handles that can differ even when every read agrees.
// Never print the values on failure.
func projectionReadDigest(t *testing.T, p *coreProjections, now time.Time) map[string][]any {
	t.Helper()
	d := map[string][]any{}
	add := func(key string, values ...any) {
		for _, v := range values {
			if m, ok := v.(proto.Message); ok {
				data, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
				require.NoError(t, err)
				v = data
			}
			d[key] = append(d[key], v)
		}
	}
	rooms, groups, rbac := p.roomDirectory.Projection(), p.roomGroupLayout.Projection(), p.rbac.Projection()
	assets, users, invitations := p.assets.Projection(), p.users.Projection(), p.roomInvitations.Projection()
	config := NewConfigModel(nil, p.serverConfig)
	compact := compactProjections{
		timeline: p.roomTimeline.Projection(), threads: p.threads.Projection(), reactions: p.reactions.Projection(), contentKeys: p.contentKeys.Projection(),
		decisions: &decisionTestView{view: p.contentView, NotificationSourceProjection: p.notificationDecisions.Projection(), rooms: rooms, groups: groups, config: p.serverConfig.Projection(), rbac: rbac},
	}
	h := &compactHistory{rooms: []string{"R1", "R2"}, users: []string{"U1", "U2", "B1"}, messages: []string{"M1", "M2", "M3", "M4"}, roots: map[string][]string{"R1": {"M1"}, "R2": {"M3"}}, emojis: []string{"wave"}, now: 500}
	add("compact projections", compact.digest(t, h))
	settings, present := config.userSettings("U1")
	server := &p.serverConfig.Projection().server
	add("server_config", p.serverConfig.Projection().deletedUsers, config.GetServerConfig(), config.ListNeighbors(), server.logo, server.banner, server.emojis.rows["X1"],
		settings, present, config.notificationServerModes("U1"), config.notificationRoomGroupModes("U1", "G1"))
	add("room_group_layout", groups.Groups.Snapshot("G1"), groups.Layout.Order(), groups.Groups.GroupForRoom("R1"), groups.Groups.GroupForSidebarLink("L1"))
	add("rbac", rbac.ListRoles(), rbac.Decisions(), rbac.Assignments(), rbac.GetRoleUsers("reviewer"))
	add("room_invitations", invitations.all())
	add("mentionables", mentionableHandles(p.mentionables.Projection()))
	add("room_directory", rooms.Bans.deletedUsers)
	for _, roomID := range h.rooms {
		room, ok := rooms.Catalog.Get(roomID)
		members := rooms.Membership.Members(roomID)
		slices.Sort(members)
		add("room_directory", room, ok, members, rooms.Bans.ActiveRoomBans(roomID, now))
		for _, userID := range h.users {
			add("room_directory", rooms.Membership.historyCutoff(roomID, userID))
		}
		add("call_state", p.callState.Projection().RoomSnapshot(roomID))
		add("room_invitations", invitations.pendingInRoom(roomID, now))
	}
	for _, id := range h.users {
		u, ok, err := users.GetContext(t.Context(), id)
		require.NoError(t, err)
		emails, err := users.VerifiedEmailsContext(t.Context(), id)
		require.NoError(t, err)
		add("users", u, ok, users.LoginChangedAt(id), emails, users.BotIDsOwnedBy(id), users.KeyShreddingRequested(id))
		add("assets", assets.MessageAssetsByAuthor(id))
	}
	for _, handle := range []string{"u1", "u2", "b1", "updated", "reviewer"} {
		add("mentionables", p.mentionables.Projection().Availability(handle, nil))
		add("users", users.LoginExists(handle))
	}
	for _, id := range []string{"A1", "A2"} {
		add("assets", assets.AssetState(id), assets.AssetSubtreeIDs(id))
	}
	notes := p.notifications.Projection()
	add("notifications", notes.pendingPhysicalDeletes(now))
	for _, id := range []string{"N1", "N2"} {
		n, ok := notes.occurrence("U1", id, now)
		add("notifications", n, ok)
	}
	return d
}

func snapshotNotifications(now time.Time) []*notificationv1.NotificationEvent {
	expires := now.Add(time.Hour)
	signal := func(id, source string) *notificationv1.NotificationEvent {
		return notificationSignalledEvent("signal-"+id, &notificationv1.NotificationOccurrence{
			Id: id, RecipientId: "U1", SourceEventId: source, SourceCreatedAt: timestamp(now), ActorId: "U2",
			Signal: testNotificationSignal(notificationTestSignalDirectMention, "R1", source), AlertExpiresAt: timestamp(now.Add(time.Minute)),
		}, expires)
	}
	return []*notificationv1.NotificationEvent{
		signal("N1", "M1"), signal("N2", "M2"),
		{Id: "resolve", RecipientId: "U1", NotificationId: "N1", ExpiresAt: timestamp(expires), Event: &notificationv1.NotificationEvent_AlertResolved{AlertResolved: &notificationv1.NotificationAlertResolved{Delivered: true}}},
		{Id: "read", RecipientId: "U1", NotificationId: "N1", ExpiresAt: timestamp(expires), Event: &notificationv1.NotificationEvent_Read{Read: &notificationv1.NotificationRead{}}},
		{Id: "remove", RecipientId: "U1", NotificationId: "N2", ExpiresAt: timestamp(expires), Event: &notificationv1.NotificationEvent_Removed{Removed: &notificationv1.NotificationRemoved{SignalStreamSequence: 2}}},
	}
}

type snapshotCut struct{ evt, notifications int }

// snapshotHistory puts a cutoff before each set of changes that replaces
// earlier state. Only the encrypted bytes vary between runs.
func snapshotHistory(t *testing.T, key *messageContentKey) ([]evtstream.BatchEntry, []snapshotCut) {
	t.Helper()
	var history []evtstream.BatchEntry
	var cuts []snapshotCut
	emit := func(agg evtstream.Aggregate, id, actor string, event *evtv1.Event) {
		event.Id = id
		event.ActorId = actor
		event.CreatedAt = timestamp(fixedTime(len(history) + 1))
		history = append(history, evtstream.BatchEntry{Subject: agg.SubjectFor(event), Event: event})
	}
	// Wrap payloads in the EVT oneof so each fixture names its type once.
	variants := (&evtv1.Event{}).ProtoReflect().Descriptor().Oneofs().ByName("event").Fields()
	fields := map[protoreflect.FullName]protoreflect.FieldDescriptor{}
	for i := range variants.Len() {
		f := variants.Get(i)
		fields[f.Message().FullName()] = f
	}
	on := func(agg evtstream.Aggregate) func(proto.Message) {
		return func(payload proto.Message) {
			event := &evtv1.Event{}
			m := payload.ProtoReflect()
			event.ProtoReflect().Set(fields[m.Descriptor().FullName()], protoreflect.ValueOfMessage(m))
			emit(agg, fmt.Sprintf("E%d", len(history)+1), "U1", event)
		}
	}

	for _, id := range []string{"U1", "U2", "B1"} {
		agg := evtstream.UserAggregate(id)
		on(agg)(&evtv1.UserDEKGeneratedEvent{UserId: id, Epoch: 1, Purpose: key.purpose, ContentKeyRef: "dek." + id})
		created := accountCreated(t, key, "create-"+id, id, id, id)
		if id == "B1" {
			created.GetUserAccountCreated().IsBot = true
			created.GetUserAccountCreated().BotOwnerUserId = "U2"
		}
		emit(agg, "create-"+id, id, created)
	}
	u := evtstream.UserAggregate("U1")
	user := on(u)
	keyName, keyErr := encryptUserPIIStringWithDEK(key, "key-created", "U1", evtstream.EventPersonalAPIKeyCreated, personalNameField, "fixture")
	require.NoError(t, keyErr)
	emit(u, "key-created", "U1", &evtv1.Event{Event: &evtv1.Event_PersonalApiKeyCreated{PersonalApiKeyCreated: &evtv1.PersonalApiKeyCreatedEvent{
		UserId: "U1", KeyId: "K1", Verifier: make([]byte, 32), EncryptedName: keyName,
	}}})
	user(&evtv1.UserServerPreferencesChangedEvent{UserId: "U1", Preferences: &evtv1.ServerUserPreferences{Timezone: new("UTC")}})
	user(&evtv1.UserAvatarSetEvent{UserId: "U1", Avatar: &evtv1.DeprecatedAsset{Asset: &evtv1.DeprecatedAsset_Nats{Nats: &evtv1.NATSAsset{Key: "avatar"}}}})
	user(&evtv1.UserCustomStatusSetEvent{UserId: "U1", Status: &evtv1.CustomUserStatus{Emoji: "wave"}})
	user(&evtv1.UserLoginCooldownStartedEvent{UserId: "U1"})
	addEmail := func(id, address string) {
		email, err := encryptUserPIIStringWithDEK(key, id, "U1", evtstream.EventUserVerifiedEmailAdded, "email", address)
		require.NoError(t, err)
		emit(u, id, "U1", &evtv1.Event{Event: &evtv1.Event_UserVerifiedEmailAdded{UserVerifiedEmailAdded: &evtv1.UserVerifiedEmailAddedEvent{UserId: "U1", EncryptedEmail: email}}})
	}
	addEmail("mail", "fixture")
	addEmail("secondary", "second@example.com")
	user(&evtv1.UserPrimaryEmailChangedEvent{UserId: "U1", VerifiedEmailEventId: "mail"})

	config := on(evtstream.ConfigSubjectAggregate(ConfigSubjectServer))
	config(&evtv1.ServerNameChangedEvent{Name: "Test"})
	config(&evtv1.ServerDescriptionChangedEvent{Description: "Description"})
	config(&evtv1.ServerWelcomeMessageChangedEvent{WelcomeMessage: "Welcome"})
	config(&evtv1.ServerMotdChangedEvent{Motd: "Message"})
	config(&evtv1.ServerBlockedUsernamesChangedEvent{BlockedUsernames: "reserved"})
	config(&evtv1.ServerRegistrationAdmissionChangedEvent{Admission: evtv1.RegistrationAdmission_REGISTRATION_ADMISSION_INVITE_ONLY})
	config(&evtv1.ServerLogoSetEvent{Asset: &evtv1.AssetRecord{Id: "logo"}})
	config(&evtv1.ServerBannerSetEvent{Asset: &evtv1.AssetRecord{Id: "banner"}})
	config(&evtv1.ServerNeighborCreatedEvent{NeighborId: "N", Origin: "https://one.invalid"})
	config(&evtv1.ServerNeighborOriginChangedEvent{NeighborId: "N", Origin: "https://two.invalid"})
	config(&evtv1.ServerNeighborTestimonialChangedEvent{NeighborId: "N"})
	images := &evtv1.CustomEmojiImages{Image: &evtv1.AssetRecord{Id: "image"}}
	config(&evtv1.CustomEmojiCreatedEvent{EmojiId: "X1", Name: "fixture", Images: images, CreatorId: "U1"})
	settings := on(evtstream.ConfigSubjectAggregate("U1"))
	settings(&evtv1.UserTimezoneChangedEvent{UserId: "U1", Timezone: "Etc/UTC"})
	settings(&evtv1.UserTimezoneSharingChangedEvent{UserId: "U1", ShareTimezone: true})
	settings(&evtv1.UserTimeFormatChangedEvent{UserId: "U1", TimeFormat: evtv1.TimeFormat_TIME_FORMAT_24H})
	modes := &evtv1.NotificationDeliveryModes{RoomMessages: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE.Enum()}
	settings(&evtv1.UserNotificationPolicyChangedEvent{UserId: "U1", Overrides: modes})
	cuts = append(cuts, snapshotCut{len(history), 1})
	user(&evtv1.PersonalApiKeyRevokedEvent{UserId: "U1", KeyId: "K1"})
	user(&evtv1.UserVerifiedEmailRemovedEvent{UserId: "U1", VerifiedEmailEventId: "secondary", EmailHash: emailHash("second@example.com")})

	emit(u, "rename", "U1", loginChanged(t, key, "rename", "U1", "updated"))
	emit(u, "display", "U1", displayNameChanged(t, key, "display", "U1", "updated"))
	bio, err := encryptUserPIIStringWithDEK(key, "bio", "U1", evtstream.EventUserBioChanged, "bio", "fixture")
	require.NoError(t, err)
	emit(u, "bio", "U1", &evtv1.Event{Event: &evtv1.Event_UserBioChanged{UserBioChanged: &evtv1.UserBioChangedEvent{UserId: "U1", EncryptedBio: bio}}})
	on(evtstream.UserAggregate("B1"))(&evtv1.BotOwnerReassignedEvent{UserId: "B1", PreviousOwnerUserId: "U2", OwnerUserId: "U1"})
	config(&evtv1.CustomEmojiImageReplacedEvent{EmojiId: "X1", Name: "fixture", Retired: images, Images: &evtv1.CustomEmojiImages{Image: &evtv1.AssetRecord{Id: "replacement"}}})

	rbac := on(evtstream.RBACServerAggregate())
	rbac(&evtv1.RbacRoleCreatedEvent{RoleName: "reviewer", DisplayName: "Review"})
	rbac(&evtv1.RbacRoleDisplayNameChangedEvent{RoleName: "reviewer", DisplayName: "Reviewer"})
	rbac(&evtv1.RbacRoleDescriptionChangedEvent{RoleName: "reviewer", Description: "Test role"})
	rbac(&evtv1.RbacRolePingableChangedEvent{RoleName: "reviewer", Pingable: true})
	rbac(&evtv1.RbacRoleProtectionChangedEvent{RoleName: "reviewer", RequiresShieldMode: true})
	rbac(&evtv1.RbacRolesReorderedEvent{RoleNames: []string{"reviewer"}})
	rbac(&evtv1.RbacRoleAssignedEvent{RoleName: "reviewer", UserId: "U1"})
	rbac(rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermMessageRead))
	rbac(rbacUserPermissionDeniedEvent(ScopeServer, "", "U2", PermMessagePost))

	r := evtstream.RoomAggregate("R1")
	room := on(r)
	room(&evtv1.RoomCreatedEvent{RoomId: "R1", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL, Name: "test"})
	room(&evtv1.RoomUpdatedEvent{RoomId: "R1", Name: "channel", Purpose: new("discussion")})
	room(&evtv1.RoomSlowModeChangedEvent{RoomId: "R1", SlowModeSeconds: 15, ThreadSlowModeSeconds: new(uint32(0))})
	room(&evtv1.RoomThreadingModeChangedEvent{RoomId: "R1", ThreadingMode: evtv1.RoomThreadingMode_ROOM_THREADING_MODE_ENABLED})
	room(&evtv1.RoomDefaultChangedEvent{RoomId: "R1", DefaultRoom: true})
	room(&evtv1.RoomMembershipEventsVisibilityChangedEvent{RoomId: "R1", ShowMembershipEvents: true})
	room(&evtv1.RoomNoticeChangedEvent{RoomId: "R1", Body: "Notice", Announced: true})
	room(&evtv1.UserJoinedRoomEvent{RoomId: "R1"})
	room(&evtv1.RoomInvitationCreatedEvent{RoomId: "R1", InvitationId: "I1", RecipientId: "U2", ExpiresAt: timestamp(fixedTime(1000))})
	room(&evtv1.RoomMemberBannedEvent{RoomId: "R1", UserId: "B1", Reason: "fixture"})
	r2 := evtstream.RoomAggregate("R2")
	other := on(r2)
	other(&evtv1.RoomCreatedEvent{RoomId: "R2", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL, Name: "other"})
	other(&evtv1.RoomUniversalChangedEvent{RoomId: "R2", Universal: true})
	other(&evtv1.RoomFormatChangedEvent{RoomId: "R2", Format: evtv1.RoomFormat_ROOM_FORMAT_CALL})
	other(&evtv1.RoomArchivedEvent{RoomId: "R2"})

	group := on(evtstream.GroupAggregate("G1"))
	group(&evtv1.RoomGroupCreatedEvent{GroupId: "G1", Name: "Group"})
	group(&evtv1.RoomGroupUpdatedEvent{GroupId: "G1", Name: "Updated"})
	group(&evtv1.RoomAddedToGroupEvent{GroupId: "G1", RoomId: "R1"})
	group(&evtv1.RoomsInGroupReorderedEvent{GroupId: "G1", RoomIds: []string{"R1"}})
	group(&evtv1.SidebarLinkAddedToGroupEvent{GroupId: "G1", LinkId: "L1", Label: "Link", Url: "/one"})
	group(&evtv1.SidebarLinkUpdatedEvent{GroupId: "G1", LinkId: "L1", Label: "Updated", Url: "/two"})
	group(&evtv1.SidebarGroupEntriesReorderedEvent{GroupId: "G1", Entries: []*evtv1.SidebarGroupEntry{{Kind: evtv1.SidebarGroupEntry_SIDEBAR_LINK, Id: "L1"}, {Kind: evtv1.SidebarGroupEntry_ROOM, Id: "R1"}}})
	on(evtstream.LayoutAggregate())(&evtv1.RoomGroupsReorderedEvent{GroupIds: []string{"G1"}})
	settings(&evtv1.UserRoomGroupNotificationPolicyChangedEvent{UserId: "U1", RoomGroupId: "G1", Overrides: modes})
	cuts = append(cuts, snapshotCut{len(history), 2})

	other(&evtv1.RoomUnarchivedEvent{RoomId: "R2"})
	emit(r2, "M3", "U2", postedEvent(postedOpts{roomID: "R2"}))
	emit(r2, "M4", "U1", postedEvent(postedOpts{roomID: "R2", inThread: "M3"}))
	other(&evtv1.ThreadFollowedEvent{RoomId: "R2", ThreadRootEventId: "M3", UserId: "U1"})
	room(&evtv1.RoomInvitationDeclinedEvent{RoomId: "R1", InvitationId: "I1", SenderId: "U1", RecipientId: "U2"})
	room(&evtv1.RoomInvitationCreatedEvent{RoomId: "R1", InvitationId: "I2", RecipientId: "U2", ExpiresAt: timestamp(fixedTime(1200))})
	room(&evtv1.RoomInvitationAcceptedEvent{RoomId: "R1", InvitationId: "I2", SenderId: "U1", RecipientId: "U2"})
	emit(r, "join", "U2", joinedEvent("join", "R1", "U2", 0))
	room(&evtv1.CallStartedEvent{RoomId: "R1", CallId: "C1", E2EeKeyRef: "call-key"})
	room(&evtv1.CallParticipantJoinedEvent{RoomId: "R1", CallId: "C1"})

	asset := on(evtstream.AssetAggregate("A1"))
	asset(&evtv1.AssetCreatedEvent{Asset: &evtv1.AssetRecord{Id: "A1", ContentType: "video/mp4"}, RoomId: "R1", NeedsVideoProcessing: true})
	asset(&evtv1.AssetAttachedEvent{AssetId: "A1", RoomId: "R1", MessageEventId: "M1", UserId: "U1"})
	asset(&evtv1.AssetProcessingStartedEvent{AssetId: "A1", MessageEventId: "M1"})
	on(evtstream.AssetAggregate("A2"))(&evtv1.AssetCreatedEvent{Asset: &evtv1.AssetRecord{Id: "A2"}, RoomId: "R1", ParentAssetId: "A1"})

	emit(r, "M1", "U1", postedEvent(postedOpts{roomID: "R1"}))
	emit(r, "body", "U1", bodyEventWithAssets("body", "M1", "R1", "U1", "ciphertext", []string{"A1"}, 0))
	room(&evtv1.ThreadCreatedEvent{RoomId: "R1", ThreadRootEventId: "M1"})
	room(&evtv1.ThreadFollowedEvent{RoomId: "R1", ThreadRootEventId: "M1", UserId: "U1"})
	emit(r, "M2", "U2", postedEvent(postedOpts{roomID: "R1", inThread: "M1", inReplyTo: "M1"}))
	room(&evtv1.ReactionAddedEvent{RoomId: "R1", MessageEventId: "M2", Emoji: "wave"})
	room(&evtv1.MessagePinnedEvent{RoomId: "R1", MessageEventId: "M1"})
	cuts = append(cuts, snapshotCut{len(history), 4})

	room(&evtv1.ReactionRemovedEvent{RoomId: "R1", MessageEventId: "M2", Emoji: "wave"})
	room(&evtv1.MessageUnpinnedEvent{RoomId: "R1", MessageEventId: "M1"})
	room(&evtv1.ThreadUnfollowedEvent{RoomId: "R1", ThreadRootEventId: "M1", UserId: "U1"})
	room(&evtv1.MessageEditedEvent{RoomId: "R1", EventId: "M1"})
	room(&evtv1.MessageRetractedEvent{RoomId: "R1", EventId: "M2"})
	room(&evtv1.CallParticipantLeftEvent{RoomId: "R1", CallId: "C1"})
	room(&evtv1.CallEndedEvent{RoomId: "R1", CallId: "C1"})

	asset(&evtv1.AssetProcessingFailedEvent{AssetId: "A1", MessageEventId: "M1"})
	asset(&evtv1.AssetProcessingStartedEvent{AssetId: "A1", MessageEventId: "M1"})
	asset(&evtv1.AssetProcessingSucceededEvent{AssetId: "A1", MessageEventId: "M1", Video: &evtv1.AssetProcessedVideo{Width: 640, Height: 480}})
	on(evtstream.AssetAggregate("A2"))(&evtv1.AssetDeletedEvent{AssetId: "A2"})
	room(&evtv1.RoomMemberUnbannedEvent{RoomId: "R1", UserId: "B1"})
	room(&evtv1.RoomMemberAddedEvent{RoomId: "R1", UserId: "B1"})
	room(&evtv1.RoomMemberRemovedEvent{RoomId: "R1", UserId: "B1"})
	emit(r, "left", "U2", leftEvent("left", "R1", "U2", 0))
	other(&evtv1.RoomDeletedEvent{RoomId: "R2"})
	group(&evtv1.SidebarLinkRemovedFromGroupEvent{GroupId: "G1", LinkId: "L1"})
	group(&evtv1.RoomRemovedFromGroupEvent{GroupId: "G1", RoomId: "R1"})
	group(&evtv1.RoomGroupDeletedEvent{GroupId: "G1"})

	rbac(rbacUserPermissionClearedEvent(ScopeServer, "", "U2", PermMessagePost))
	rbac(&evtv1.RbacRoleRevokedEvent{RoleName: "reviewer", UserId: "U1"})
	rbac(&evtv1.RbacRoleDeletedEvent{RoleName: "reviewer"})
	settings(&evtv1.UserTimezoneClearedEvent{UserId: "U1"})
	settings(&evtv1.UserTimeFormatClearedEvent{UserId: "U1"})
	config(&evtv1.ServerLogoClearedEvent{})
	config(&evtv1.ServerBannerClearedEvent{})
	config(&evtv1.ServerNeighborDeletedEvent{NeighborId: "N"})
	config(&evtv1.CustomEmojiDeletedEvent{EmojiId: "X1", Name: "fixture"})
	user(&evtv1.UserCustomStatusClearedEvent{UserId: "U1"})
	user(&evtv1.UserAvatarClearedEvent{UserId: "U1"})
	user(&evtv1.UserLoginCooldownClearedEvent{UserId: "U1"})
	second := on(evtstream.UserAggregate("U2"))
	second(&evtv1.UserAccountDeactivationChangedEvent{UserId: "U2", Deactivated: true})
	second(&evtv1.UserAccountDeletedEvent{UserId: "U2"})
	second(&evtv1.UserKeyShreddingRequestedEvent{UserId: "U2", EraseAt: timestamp(fixedTime(300))})
	second(&evtv1.UserKeyShreddedEvent{UserId: "U2"})
	return history, cuts
}

// Subjects such as evt.room.> can hide missing event types. Check the
// oneofs instead. Each new variant needs a fixture or an explicit exclusion.
func checkSnapshotHistory(t *testing.T, history []evtstream.BatchEntry, notifications []*notificationv1.NotificationEvent) {
	t.Helper()
	content := (&evtv1.Event{}).ProtoReflect().Descriptor().Oneofs().ByName("event")
	notes := (&notificationv1.NotificationEvent{}).ProtoReflect().Descriptor().Oneofs().ByName("event")
	seen := map[protoreflect.FullName]bool{}
	for _, entry := range history {
		seen[entry.Event.ProtoReflect().WhichOneof(content).FullName()] = true
	}
	for _, n := range notifications {
		seen[n.ProtoReflect().WhichOneof(notes).FullName()] = true
	}
	for _, variants := range []protoreflect.OneofDescriptor{content, notes} {
		for i := range variants.Fields().Len() {
			field := variants.Fields().Get(i)
			if seen[field.FullName()] {
				continue
			}
			if variants == content {
				switch field.Name() {
				// Other projections, setup, audit and retired facts.
				case "server_setup_offered", "server_initialized", "import_progressed", "operator_operation_completed", "server_member_deleted",
					"user_server_notification_level_set", "user_server_notification_level_cleared", "user_room_notification_level_set", "user_room_notification_level_cleared",
					"user_password_hash_changed", "user_oidc_subject_linked", "user_external_identity_linked", "user_external_identity_unlinked",
					"bot_api_key_created", "bot_api_key_rotated", "bot_incoming_webhook_rotated", "bot_incoming_webhook_revoked", "bot_incoming_webhook_created", "bot_api_key_added", "bot_api_key_revoked", "user_sessions_revoked",
					"authorization_fence_advanced", "moderation_case_changed", "registration_verification_code_issued", "email_verification_code_issued",
					"password_reset_link_issued", "account_deletion_confirmation_issued", "password_reset_completed", "login_succeeded", "login_failed", "logout_succeeded",
					"auth_code_issued", "auth_code_exchange_succeeded", "auth_code_exchange_failed", "bearer_token_issued", "bearer_token_revoked",
					"oauth_consent_granted", "oauth_consent_denied", "oauth_client_authorization_recorded", "oauth_client_policy_changed", "oauth_scoped_consent_granted", "oauth_scoped_consent_denied",
					"privileged_mode_activated", "privileged_mode_deactivated", "invitation_created", "invitation_redeemed", "invitation_revoked",
					"bot_outbound_webhook_configured", "bot_outbound_webhook_updated", "bot_outbound_webhook_revoked":
					continue
				}
			}
			t.Errorf("snapshot history does not cover %s", field.FullName())
		}
	}
}
