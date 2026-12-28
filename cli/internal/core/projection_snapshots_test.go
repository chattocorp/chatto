package core

import (
	"bytes"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"

	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

type snapshotProjection interface {
	SnapshotContractID() string
	Snapshot() ([]byte, error)
	Restore([]byte) error
}

func TestCurrentProjectionSnapshotCodecsContainOnlyCurrentState(t *testing.T) {
	assets := NewAssetProjection()
	assets.messageOwners.insert("A1", "R1", "M1", "U1")
	assetPayload, err := assets.Snapshot()
	require.NoError(t, err)
	assetSnapshot := &projectionv1.AssetProjectionSnapshot{}
	require.NoError(t, proto.Unmarshal(assetPayload, assetSnapshot))
	require.Len(t, assetSnapshot.GetMessageOwners(), 1)
	require.Equal(t, "A1", assetSnapshot.GetMessageOwners()[0].GetAssetId())
	ownerFields := (&projectionv1.AssetMessageOwnerSnapshot{}).ProtoReflect().Descriptor().Fields()
	require.Equal(t, "author_id", string(ownerFields.ByNumber(protoreflect.FieldNumber(4)).Name()))

	timeline := NewRoomTimelineProjection()
	timeline.replayGuard.highestSeq = 41
	timeline.replayGuard.completeReplay()
	timeline.pinnedMessagesByRoom["R1"] = map[string]PinnedMessageState{
		"M1": {PinEventID: "P1", PinSequence: 40, RoomID: "R1", MessageEventID: "M1"},
	}
	timeline.latestPinByRoom["R1"] = latestRoomPinState{PinEventID: "P1", PinSequence: 40}
	timelinePayload, err := timeline.Snapshot()
	require.NoError(t, err)
	timelineSnapshot := &projectionv1.RoomTimelineProjectionSnapshot{}
	require.NoError(t, proto.Unmarshal(timelinePayload, timelineSnapshot))
	require.Equal(t, uint64(41), timelineSnapshot.GetReplayGuard().GetHighestSequence())
	require.Len(t, timelineSnapshot.GetPinnedMessages(), 1)
	require.Equal(t, "M1", timelineSnapshot.GetPinnedMessages()[0].GetMessageEventId())
	require.Len(t, timelineSnapshot.GetLatestRoomPins(), 1)
	require.Equal(t, "P1", timelineSnapshot.GetLatestRoomPins()[0].GetPinEventId())
	timelineFields := timelineSnapshot.ProtoReflect().Descriptor().Fields()
	require.Equal(t, "replay_guard", string(timelineFields.ByNumber(protoreflect.FieldNumber(8)).Name()))
	require.Equal(t, "pinned_messages", string(timelineFields.ByNumber(protoreflect.FieldNumber(9)).Name()))
	require.Equal(t, "latest_room_pins", string(timelineFields.ByNumber(protoreflect.FieldNumber(10)).Name()))
}

func TestProjectionSnapshotContractsIncludeCurrentSchema(t *testing.T) {
	tests := []struct {
		contract  string
		semantics string
		message   proto.Message
	}{
		{assetSnapshotContractID, "v3", &projectionv1.AssetProjectionSnapshot{}},
		{callStateSnapshotContractID, "v2", &projectionv1.CallStateProjectionSnapshot{}},
		{configSnapshotContractID, "v4", &projectionv1.ConfigProjectionSnapshot{}},
		{contentKeySnapshotContractID, "v1", &projectionv1.ContentKeyProjectionSnapshot{}},
		{mentionablesSnapshotContractID, "v3", &projectionv1.MentionablesProjectionSnapshot{}},
		{notificationDecisionSnapshotContractID, "v9", &projectionv1.NotificationDecisionProjectionSnapshot{}},
		{notificationSnapshotContractID, "v2", &projectionv1.NotificationProjectionSnapshot{}},
		{rbacSnapshotContractID, "v2", &projectionv1.RBACProjectionSnapshot{}},
		{reactionSnapshotContractID, "v3", &projectionv1.ReactionProjectionSnapshot{}},
		{roomInvitationSnapshotContractID, "v1", &projectionv1.RoomInvitationProjectionSnapshot{}},
		{roomDirectorySnapshotContractID, "v6", &projectionv1.RoomDirectoryProjectionSnapshot{}},
		{roomGroupLayoutSnapshotContractID, "v2", &projectionv1.RoomGroupLayoutProjectionSnapshot{}},
		{roomTimelineSnapshotContractID, "v14", &projectionv1.RoomTimelineProjectionSnapshot{}},
		{threadSnapshotContractID, "v4", &projectionv1.ThreadProjectionSnapshot{}},
		{userSnapshotContractID, "v6", &projectionv1.UserProfileProjectionSnapshot{}},
	}
	for _, tt := range tests {
		require.Equal(t, snapshotContractID(tt.semantics, tt.message), tt.contract)
		require.LessOrEqual(t, len(tt.contract), 64)
	}
}

// A dependency on the EVT envelope invalidates the entire cohort when
// any unrelated event changes (ADR-050, ADR-088). Check every payload,
// including future components, independently of the contract list above.
func TestProjectionSnapshotsDoNotReachEventEnvelope(t *testing.T) {
	envelope := (&evtv1.Event{}).ProtoReflect().Descriptor().FullName()
	seen := map[protoreflect.FullName]bool{}
	var visit func(protoreflect.MessageDescriptor)
	visit = func(message protoreflect.MessageDescriptor) {
		if seen[message.FullName()] {
			return
		}
		seen[message.FullName()] = true
		fields := message.Fields()
		for i := range fields.Len() {
			field := fields.Get(i)
			if child := field.Message(); child != nil {
				if child.FullName() == envelope {
					t.Errorf("%s reaches the full EVT envelope", field.FullName())
					continue
				}
				visit(child)
			}
		}
	}
	messages := projectionv1.File_chatto_core_projection_v1_projection_snapshots_proto.Messages()
	for i := range messages.Len() {
		visit(messages.Get(i))
	}
}

func TestPrivacyBoundaryProjectionContractsRejectPreRequestSnapshots(t *testing.T) {
	tests := []struct {
		current string
		old     string
	}{
		{userSnapshotContractID, snapshotContractID("v2", &projectionv1.UserProfileProjectionSnapshot{})},
		{userSnapshotContractID, snapshotContractID("v3", &projectionv1.UserProfileProjectionSnapshot{})},
		{userSnapshotContractID, snapshotContractID("v4", &projectionv1.UserProfileProjectionSnapshot{})},
		{mentionablesSnapshotContractID, snapshotContractID("v1", &projectionv1.MentionablesProjectionSnapshot{})},
		{roomTimelineSnapshotContractID, snapshotContractID("v13", &projectionv1.RoomTimelineProjectionSnapshot{})},
		{roomTimelineSnapshotContractID, snapshotContractID("v12", &projectionv1.RoomTimelineProjectionSnapshot{})},
		{roomTimelineSnapshotContractID, snapshotContractID("v5", &projectionv1.RoomTimelineProjectionSnapshot{})},
		{roomTimelineSnapshotContractID, snapshotContractID("v6", &projectionv1.RoomTimelineProjectionSnapshot{})},
		{threadSnapshotContractID, snapshotContractID("v1", &projectionv1.ThreadProjectionSnapshot{})},
		{threadSnapshotContractID, snapshotContractID("v2", &projectionv1.ThreadProjectionSnapshot{})},
		{threadSnapshotContractID, snapshotContractID("v3", &projectionv1.ThreadProjectionSnapshot{})},
		{rbacSnapshotContractID, snapshotContractID("v1", &projectionv1.RBACProjectionSnapshot{})},
	}
	for _, tt := range tests {
		require.NotEqual(t, tt.old, tt.current)
	}
}

func TestProjectionSnapshotSchemaFingerprintIncludesReferencedType(t *testing.T) {
	fingerprint := func(thirdFieldType string) string {
		t.Helper()
		optional := descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL
		messageType := descriptorpb.FieldDescriptorProto_TYPE_MESSAGE
		field := func(name string, number int32, typeName string) *descriptorpb.FieldDescriptorProto {
			return &descriptorpb.FieldDescriptorProto{
				Name:     new(name),
				Number:   new(number),
				Label:    &optional,
				Type:     &messageType,
				TypeName: new(typeName),
			}
		}
		file, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{
			Name:    new("snapshot_fingerprint_test.proto"),
			Package: new("snapshot_fingerprint_test"),
			Syntax:  new("proto3"),
			MessageType: []*descriptorpb.DescriptorProto{
				{Name: new("A"), Field: []*descriptorpb.FieldDescriptorProto{{
					Name: new("value"), Number: proto.Int32(1), Label: &optional,
					Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
				}}},
				{Name: new("B"), Field: []*descriptorpb.FieldDescriptorProto{{
					Name: new("value"), Number: proto.Int32(1), Label: &optional,
					Type: descriptorpb.FieldDescriptorProto_TYPE_INT64.Enum(),
				}}},
				{
					Name: new("Root"),
					Field: []*descriptorpb.FieldDescriptorProto{
						field("a", 1, ".snapshot_fingerprint_test.A"),
						field("b", 2, ".snapshot_fingerprint_test.B"),
						field("choice", 3, thirdFieldType),
					},
				},
			},
		}, nil)
		require.NoError(t, err)
		return snapshotSchemaFingerprint(file.Messages().ByName("Root"))
	}

	withA := fingerprint(".snapshot_fingerprint_test.A")
	withB := fingerprint(".snapshot_fingerprint_test.B")
	require.NotEqual(t, withA, withB)
}

func TestMentionablesSnapshotRetainsEncryptedSourceWithoutPlaintextHandle(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	newProjection := func() *MentionablesProjection {
		return NewMentionablesProjection(staticProjectionKeyWrapper{key: key}, staticProjectionDEKStore{})
	}
	p := newProjection()
	dek := &evtv1.Event{Id: "K1", Event: &evtv1.Event_UserDekGenerated{UserDekGenerated: &evtv1.UserDEKGeneratedEvent{UserId: "U1", Epoch: 1, Purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, ContentKeyRef: "dek.test"}}}
	require.NoError(t, p.Apply(dek, 1))
	contentKey := &messageContentKey{epoch: 1, purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, key: key}
	created := userEvent("E1", time.Unix(1_700_000_000, 0), accountCreated(t, contentKey, "E1", "U1", "SecretLogin", "Secret Name"))
	require.NoError(t, p.Apply(created, 2))

	payload, err := p.Snapshot()
	require.NoError(t, err)
	require.NotContains(t, string(payload), "SecretLogin")
	require.NotContains(t, string(payload), "Secret Name")
	require.False(t, bytes.Contains(payload, created.GetUserAccountCreated().GetEncryptedDisplayName().GetEncryptedValue()))

	restored := newProjection()
	require.NoError(t, restored.Restore(payload))
	availability := restored.Availability("secretlogin", nil)
	require.False(t, availability.Available)
	require.Equal(t, mentionableOwnerUser, availability.OwnerKind)
	require.Equal(t, "U1", availability.OwnerID)
}

func TestRoomDirectorySnapshotPreservesUnknownThreadingMode(t *testing.T) {
	const unknownMode = evtv1.RoomThreadingMode(99)
	projection := NewRoomDirectoryProjection()
	require.NoError(t, projection.Catalog.Apply(&evtv1.Event{Event: &evtv1.Event_RoomCreated{
		RoomCreated: &evtv1.RoomCreatedEvent{
			RoomId: "R1", Name: "future-threading", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL,
			ThreadingMode: unknownMode,
		},
	}}, 1))

	room, ok := projection.Catalog.Get("R1")
	require.True(t, ok)
	require.Equal(t, evtv1.RoomThreadingMode_ROOM_THREADING_MODE_DISABLED, room.GetThreadingMode())

	payload, err := projection.Snapshot()
	require.NoError(t, err)
	assertRawMode := func(snapshotBytes []byte) {
		t.Helper()
		snapshot := &projectionv1.RoomDirectoryProjectionSnapshot{}
		require.NoError(t, proto.Unmarshal(snapshotBytes, snapshot))
		require.Len(t, snapshot.GetRooms(), 1)
		require.Equal(t, unknownMode, snapshot.GetRooms()[0].GetThreadingMode())
	}
	assertRawMode(payload)

	restored := NewRoomDirectoryProjection()
	require.NoError(t, restored.Restore(payload))
	restoredRoom, ok := restored.Catalog.Get("R1")
	require.True(t, ok)
	require.Equal(t, evtv1.RoomThreadingMode_ROOM_THREADING_MODE_DISABLED, restoredRoom.GetThreadingMode())
	roundTrip, err := restored.Snapshot()
	require.NoError(t, err)
	assertRawMode(roundTrip)
}

func TestRoomDirectorySnapshotPreservesThreadSlowModePresence(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		p := NewRoomDirectoryProjection()
		require.NoError(t, p.Catalog.Apply(&evtv1.Event{Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{
			RoomId: "R", Name: "slow-mode", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL,
		}}}, 1))
		event := roomSlowModeChangedEvent("R", 30)
		if explicit {
			event.GetRoomSlowModeChanged().ThreadSlowModeSeconds = new(uint32(0))
		}
		require.NoError(t, p.Catalog.Apply(event, 2))
		data, err := p.Snapshot()
		require.NoError(t, err)
		restored := NewRoomDirectoryProjection()
		require.NoError(t, restored.Restore(data))
		room, ok := restored.Catalog.Get("R")
		require.True(t, ok)
		require.Equal(t, explicit, room.ThreadSlowModeSeconds != nil)
		if explicit {
			require.Zero(t, EffectiveThreadSlowModeSeconds(room))
		} else {
			require.Equal(t, uint32(30), EffectiveThreadSlowModeSeconds(room))
		}
	}
}

func TestRoomGroupSnapshotLinkOrderDoesNotChangeLayout(t *testing.T) {
	original := NewRoomGroupLayoutProjection()
	original.Layout.groupIDs = []string{"G1"}
	original.Groups.groups["G1"] = &roomGroupEntry{
		name: "Lobby", roomIDs: []string{"R1"},
		entries: []*evtv1.SidebarGroupEntry{
			{Kind: evtv1.SidebarGroupEntry_SIDEBAR_LINK, Id: "L2"},
			{Kind: evtv1.SidebarGroupEntry_ROOM, Id: "R1"},
			{Kind: evtv1.SidebarGroupEntry_SIDEBAR_LINK, Id: "L1"},
		},
		links: map[string]*readmodel.SidebarLink{
			"L1": {Id: "L1", Label: "First", Url: "/first"},
			"L2": {Id: "L2", Label: "Second", Url: "/second"},
			// Retained links need not occur in the display entries.
			"L3": {Id: "L3", Label: "Orphan", Url: "/orphan"},
		},
	}
	want, ok := original.Groups.Get("G1")
	require.True(t, ok)
	payload, err := original.Snapshot()
	require.NoError(t, err)
	snapshot := &projectionv1.RoomGroupLayoutProjectionSnapshot{}
	require.NoError(t, proto.Unmarshal(payload, snapshot))
	links := snapshot.Groups[0].Group.SidebarLinks
	require.Len(t, links, 3)
	require.Equal(t, []string{"L1", "L2", "L3"}, []string{links[0].Id, links[1].Id, links[2].Id})

	for _, previousOrder := range []bool{false, true} {
		if previousOrder {
			// Older snapshots stored link payloads in display order, then orphans.
			links[0], links[1] = links[1], links[0]
		}
		encoded, err := proto.Marshal(snapshot)
		require.NoError(t, err)
		restored := NewRoomGroupLayoutProjection()
		require.NoError(t, restored.Restore(encoded))
		got, ok := restored.Groups.Get("G1")
		require.True(t, ok)
		require.Equal(t, want, got)
		require.Equal(t, original.Layout.groupIDs, restored.Layout.groupIDs)
		canonical, err := restored.Snapshot()
		require.NoError(t, err)
		require.Equal(t, payload, canonical)
	}
}

func TestProjectionSnapshotsRoundTripTransactionally(t *testing.T) {
	now := time.Unix(1_700_000_000, 123).UTC()
	tests := []struct {
		name string
		new  func() snapshotProjection
		seed func(snapshotProjection)
	}{
		{"room_directory", func() snapshotProjection { return NewRoomDirectoryProjection() }, func(raw snapshotProjection) {
			p := raw.(*RoomDirectoryProjection)
			p.Catalog.rooms["R1"] = &roomCatalogEntry{name: "General", purpose: "Imported purpose", kind: evtv1.RoomKind_ROOM_KIND_CHANNEL, universal: true}
			p.Catalog.rooms["R2"] = &roomCatalogEntry{name: "Private", kind: evtv1.RoomKind_ROOM_KIND_CHANNEL, private: true}
			p.Catalog.seq = 41
			p.Membership.addLocked("R1", "U1", 0)
			p.Membership.addLocked("R2", "U2", 40)
			expires := now.Add(time.Hour)
			p.Bans.rows.Put(RoomBan{EventID: "B1", RoomID: "R1", UserID: "U2", ModeratorID: "U1", Reason: "spam", CreatedAt: now, ExpiresAt: &expires})
			p.Bans.deletedUsers["U3"] = struct{}{}
		}},
		{"server_config", func() snapshotProjection { return NewConfigProjection() }, func(raw snapshotProjection) {
			p := raw.(*ConfigProjection)
			blocked := "admin"
			timezone := "Europe/Berlin"
			format := evtv1.TimeFormat_TIME_FORMAT_24H
			p.server.serverName = "Chatto"
			p.server.blockedUsernames = &blocked
			p.users["U1"] = &userConfigState{
				timezone: &timezone, timeFormat: &format, shareTimezone: true,
				serverModes: &evtv1.NotificationDeliveryModes{Reactions: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION.Enum()},
				roomModesByRoom: map[string]*evtv1.NotificationDeliveryModes{
					"R1": {DirectMentions: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION.Enum()},
				},
				roomGroupModesByGroup: map[string]*evtv1.NotificationDeliveryModes{
					"G1": {Reactions: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF.Enum()},
				},
			}
		}},
		{"room_group_layout", func() snapshotProjection { return NewRoomGroupLayoutProjection() }, func(raw snapshotProjection) {
			p := raw.(*RoomGroupLayoutProjection)
			p.Groups.groups["G1"] = &roomGroupEntry{name: "Lobby", roomIDs: []string{"R1"}, entries: []*evtv1.SidebarGroupEntry{{Kind: evtv1.SidebarGroupEntry_ROOM, Id: "R1"}}, links: map[string]*readmodel.SidebarLink{"L1": {Id: "L1", Label: "Docs", Url: "https://example.test"}}}
			p.Groups.seq = 42
			p.Layout.groupIDs = []string{"G1"}
		}},
		{"notification_decisions", func() snapshotProjection { return newDecisionTestView(nil).NotificationSourceProjection }, func(raw snapshotProjection) {
			p := raw.(*NotificationSourceProjection)
			event := &evtv1.Event{Id: "R1-created", Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: "R1", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL, Universal: true}}}
			if err := p.Apply(event, 41); err != nil {
				t.Fatal(err)
			}
		}},
		{"notifications", func() snapshotProjection {
			p := NewNotificationProjection(nil)
			p.now = func() time.Time { return now }
			return p
		}, func(raw snapshotProjection) {
			p := raw.(*NotificationProjection)
			expiresAt := now.Add(time.Hour)
			occurrence := &notificationv1.NotificationOccurrence{
				Id:                         "N1",
				RecipientId:                "U1",
				SourceEventId:              "E1",
				SourceCreatedAt:            timestamppb.New(now),
				Signal:                     testNotificationSignal(notificationTestSignalReply, "R1", "E1"),
				ExpiresAt:                  timestamppb.New(expiresAt),
				NotificationStreamSequence: 41,
			}
			p.addLocked(occurrence)
			p.tombstones["N2"] = notificationProjectionTombstone{recipientID: "U1", expiresAt: expiresAt, signalSequence: 42}
		}},
		{"room_timeline", func() snapshotProjection { return NewRoomTimelineProjection() }, func(raw snapshotProjection) {
			p := raw.(*RoomTimelineProjection)
			bodyEvent := &evtv1.Event{Id: "BODY1", CreatedAt: timestamppb.New(now), Event: &evtv1.Event_MessageBody{MessageBody: &evtv1.MessageBodyEvent{RoomId: "R1", EventId: "M1", Body: &evtv1.MessageBody{AuthorId: "U1", BodyEventId: "BODY1", EncryptionVersion: 2, ContentKeyEpoch: 1, EncryptedBody: []byte("ciphertext"), EncryptionNonce: bytes.Repeat([]byte{1}, 24)}}}}
			posted := &evtv1.Event{Id: "M1", ActorId: "U1", CreatedAt: timestamppb.New(now), Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1"}}}
			if err := p.Apply(bodyEvent, 40); err != nil {
				t.Fatal(err)
			}
			if err := p.Apply(posted, 41); err != nil {
				t.Fatal(err)
			}
			p.CompleteStartupReplay()
		}},
		{"threads", func() snapshotProjection { return NewThreadProjection() }, func(raw snapshotProjection) {
			p := raw.(*ThreadProjection)
			for i, event := range []*evtv1.Event{
				{Id: "ROOM", Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: "R1", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL}}},
				postedEvent(postedOpts{envelopeID: "ROOT", roomID: "R1", actorID: "U1", at: 1}),
				postedEvent(postedOpts{envelopeID: "REPLY", roomID: "R1", actorID: "U2", inThread: "ROOT", at: 2}),
				threadFollowSnapshotTestEvent("FOLLOW", "R1", "ROOT", "U2", true),
				{Id: "TITLE1", Event: &evtv1.Event_ThreadTitleChanged{ThreadTitleChanged: &evtv1.ThreadTitleChangedEvent{RoomId: "R1", ThreadRootEventId: "ROOT", KeyOwnerId: "U1", Title: &evtv1.EncryptedThreadTitle{EncryptionVersion: 2, ContentKeyEpoch: 1, EncryptedTitle: []byte("ciphertext")}}}},
				{Id: "TITLE2", Event: &evtv1.Event_ThreadTitleChanged{ThreadTitleChanged: &evtv1.ThreadTitleChangedEvent{RoomId: "R1", ThreadRootEventId: "ROOT", KeyOwnerId: "U1", Title: &evtv1.EncryptedThreadTitle{EncryptionVersion: 2, ContentKeyEpoch: 1, EncryptedTitle: []byte("ciphertext2")}}}},
			} {
				if err := p.Apply(event, uint64(36+i)); err != nil {
					t.Fatal(err)
				}
			}
			p.CompleteStartupReplay()
		}},
		{"call_state", func() snapshotProjection { return NewCallStateProjection() }, func(raw snapshotProjection) {
			p := raw.(*CallStateProjection)
			p.roomSeq["R1"] = 41
			p.activeCalls["R1"] = CallSession{CallID: "C1", E2EEKeyRef: "K1", StartedAt: now.Unix(), Source: evtv1.CallParticipantEventSource_CALL_PARTICIPANT_EVENT_SOURCE_USER}
			p.participants.Put(callParticipantRow{"R1", CallParticipant{UserID: "U1", CallID: "C1", JoinedAt: now.Unix()}})
		}},
		{"assets", func() snapshotProjection { return NewAssetProjection() }, func(raw snapshotProjection) {
			p := raw.(*AssetProjection)
			p.assetCreations["A1"] = &evtv1.AssetCreatedEvent{Asset: &evtv1.AssetRecord{Id: "A1"}}
			p.assetChildren["A1"] = []string{"A2"}
			p.videoManifests["A1"] = &VideoAttachmentManifest{Started: &evtv1.AssetProcessingStartedEvent{AssetId: "A1"}}
			p.deletedAssets["A3"] = "R1"
			p.messageOwners.insert("A1", "R1", "M1", "U1")
			p.messageOwners.insert("A3", "R1", "M1", "U1")
			p.publicLinkPreviewAssets["A4"] = struct{}{}
			p.replayGuard.highestSeq = 41
			p.replayGuard.completeReplay()
		}},
		{"reactions", func() snapshotProjection { return NewReactionProjection() }, func(raw snapshotProjection) {
			p := raw.(*ReactionProjection)
			message := p.messages.Intern("M1")
			p.byMessage[message] = []reactionProjectionEntry{{addedAtNanos: now.UnixNano(), emoji: p.ids.Intern("+1"), user: p.ids.Intern("U1"), source: "E-reaction"}}
			p.echoOriginal[p.messages.Intern("M2")] = message
			p.replayGuard.highestSeq = 41
			p.replayGuard.completeReplay()
		}},
		{"content_keys", func() snapshotProjection { return NewContentKeyProjection() }, func(raw snapshotProjection) {
			p := raw.(*ContentKeyProjection)
			p.applyDEKGeneratedLocked(&evtv1.UserDEKGeneratedEvent{UserId: "U1", Purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, Epoch: 1, ContentKeyRef: "user.U1.pii.1", WrappingKeyRef: "user.U1"})
			p.replayGuard.highestSeq = 41
			p.replayGuard.completeReplay()
		}},
		{"rbac", func() snapshotProjection { return NewRBACProjection() }, func(raw snapshotProjection) {
			p := raw.(*RBACProjection)
			p.roles["member"] = &readmodel.Role{Name: "member", DisplayName: "Member"}
			p.applyRoleAssigned("U1", "member", "")
			p.applyRoleAssigned("U1", "moderator", "company")
			p.decisions[rbacDecisionKey{scope: ScopeServer, subjectKind: evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_ROLE, subject: "member", permission: PermMessagePost}] = DecisionAllow
			p.decisions[rbacDecisionKey{scope: ScopeDM, subjectKind: evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_ROLE, subject: "member", permission: PermMessageRead}] = DecisionDeny
			p.replayGuard.highestSeq = 41
			p.replayGuard.completeReplay()
		}},
		{"mentionables", func() snapshotProjection { return newMentionablesProjectionWithDEKResolver(nil) }, func(raw snapshotProjection) {
			p := raw.(*MentionablesProjection)
			p.addOwner("moderator", mentionableOwner{kind: mentionableOwnerRole, id: "moderator"})
		}},
		{"users", func() snapshotProjection { return NewUserProjection(nil, nil) }, func(raw snapshotProjection) {
			p := raw.(*UserProjection)
			p.users["U1"] = &projectedUser{user: &readmodel.User{Id: "U1", CreatedAt: timestamppb.New(now)}, deleted: true, verifiedEmail: make(map[string]projectedVerifiedEmail)}
			p.replayGuard.highestSeq = 41
			p.replayGuard.completeReplay()
		}},
	}

	expectedContractPrefix := map[string]string{
		"room_directory": "v6-", "server_config": "v4-", "room_group_layout": "v2-",
		"notification_decisions": "v9-", "notifications": "v2-",
		"room_timeline": "v14-", "threads": "v4-", "call_state": "v2-", "assets": "v3-", "reactions": "v3-",
		"content_keys": "v1-", "rbac": "v2-", "mentionables": "v3-", "users": "v6-",
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			original := tt.new()
			tt.seed(original)
			payload, err := original.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			if len(payload) == 0 {
				t.Fatal("empty snapshot payload")
			}
			restored := tt.new()
			if err := restored.Restore(payload); err != nil {
				t.Fatalf("Restore: %v", err)
			}
			roundTrip, err := restored.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(roundTrip, payload) {
				t.Fatalf("round-trip snapshot differs\n got %x\nwant %x", roundTrip, payload)
			}
			if err := restored.Restore([]byte{0xff}); err == nil {
				t.Fatal("malformed snapshot restored successfully")
			}
			afterFailure, err := restored.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(afterFailure, payload) {
				t.Fatal("failed restore mutated projection state")
			}
			if err := restored.Restore(nil); err != nil {
				t.Fatalf("cold restore: %v", err)
			}
			empty, err := restored.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			fresh, err := tt.new().Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(empty, fresh) {
				t.Fatal("cold restore did not reset projection")
			}
			id := original.SnapshotContractID()
			if !strings.HasPrefix(id, expectedContractPrefix[tt.name]) {
				t.Fatalf("contract ID = %q, want prefix %q", id, expectedContractPrefix[tt.name])
			}
		})
	}
}

func TestSnapshotInsertUniqueKeepsFirstValue(t *testing.T) {
	seq := make(map[string]uint64)
	require.True(t, insertUnique(seq, "room", uint64(0)))
	require.False(t, insertUnique(seq, "room", uint64(1)))
	require.Equal(t, uint64(0), seq["room"])
}

func TestProjectionRestoreRejectsEmptyAndRepeatedKeys(t *testing.T) {
	assets := NewAssetProjection()
	assets.publicLinkPreviewAssets["old"] = struct{}{}
	calls := NewCallStateProjection()
	calls.roomSeq["old"] = 1
	config := NewConfigProjection()
	config.server.serverName = "old"
	contentKeys := NewContentKeyProjection()
	contentKeys.shreddedUsers["old"] = struct{}{}
	mentionables := NewMentionablesProjection(nil, nil)
	mentionables.addOwner("old", mentionableOwner{kind: mentionableOwnerRole, id: "old"})
	rbac := NewRBACProjection()
	rbac.roles["old"] = &readmodel.Role{Name: "old"}
	reactions := NewReactionProjection()
	reactions.replayGuard.highestSeq = 1
	layout := NewRoomGroupLayoutProjection()
	layout.Layout.groupIDs = []string{"old"}
	timeline := NewRoomTimelineProjection()
	timeline.replayGuard.highestSeq = 1
	threads := NewThreadProjection()
	threads.channelRooms["old"] = struct{}{}

	// Each snapshot contains a valid key followed by an empty or repeated key.
	for _, tc := range []struct {
		name            string
		target          snapshotProjection
		snapshot        func(string) proto.Message
		empty, repeated string
	}{
		{"replay guard", assets, func(id string) proto.Message {
			return &projectionv1.AssetProjectionSnapshot{ReplayGuard: &projectionv1.ProjectionReplayGuardSnapshot{CompatibilityMode: true, EventIds: []string{"x", id}}}
		}, "asset snapshot replay guard: snapshot replay guard has an empty event ID", `asset snapshot replay guard: snapshot replay guard repeats event ID "x"`},
		{"asset", assets, func(id string) proto.Message {
			return &projectionv1.AssetProjectionSnapshot{Creations: []*evtv1.AssetCreatedEvent{
				{Asset: &evtv1.AssetRecord{Id: "x"}}, {Asset: &evtv1.AssetRecord{Id: id}},
			}}
		}, "asset snapshot has creation without asset ID", `asset snapshot repeats asset "x"`},
		{"child", assets, func(id string) proto.Message {
			return &projectionv1.AssetProjectionSnapshot{Children: []*projectionv1.AssetChildrenSnapshot{{ParentAssetId: "P", ChildAssetIds: []string{"x", id}}}}
		}, "asset snapshot has empty child ID", `asset snapshot repeats child "x"`},
		{"public link preview", assets, func(id string) proto.Message {
			return &projectionv1.AssetProjectionSnapshot{PublicLinkPreviewAssetIds: []string{"x", id}}
		}, "asset snapshot has empty public link preview asset ID", `asset snapshot repeats public link preview asset "x"`},
		{"call room", calls, func(id string) proto.Message {
			return &projectionv1.CallStateProjectionSnapshot{Rooms: []*projectionv1.CallRoomStateSnapshot{{RoomId: "x"}, {RoomId: id}}}
		}, "call state snapshot has empty room ID", `call state snapshot repeats room "x"`},
		{"group preferences", config, func(id string) proto.Message {
			return &projectionv1.ConfigProjectionSnapshot{Users: []*projectionv1.UserConfigSnapshot{{
				UserId: "U", RoomGroupNotificationModes: []*projectionv1.RoomGroupNotificationModesSnapshot{{RoomGroupId: "x"}, {RoomGroupId: id}},
			}}}
		}, "config snapshot has empty notification preference room group ID", "config snapshot repeats room group notification preferences"},
		{"room preferences", config, func(id string) proto.Message {
			return &projectionv1.ConfigProjectionSnapshot{Users: []*projectionv1.UserConfigSnapshot{{
				UserId: "U", RoomNotificationModes: []*projectionv1.RoomNotificationModesSnapshot{{RoomId: "x"}, {RoomId: id}},
			}}}
		}, "config snapshot has empty notification preference room ID", "config snapshot repeats room notification preferences"},
		{"content key shredded user", contentKeys, func(id string) proto.Message {
			return &projectionv1.ContentKeyProjectionSnapshot{ShreddedUserIds: []string{"x", id}}
		}, "content key snapshot has empty shredded user id", `content key snapshot repeats shredded user "x"`},
		{"mentionable role", mentionables, func(id string) proto.Message {
			return &projectionv1.MentionablesProjectionSnapshot{RoleNames: []string{"x", id}}
		}, "mentionables snapshot has empty role name", `mentionables snapshot repeats role "x"`},
		{"role", rbac, func(id string) proto.Message {
			return &projectionv1.RBACProjectionSnapshot{Roles: []*projectionv1.RoleSnapshot{{Name: "x"}, {Name: id}}}
		}, "RBAC snapshot has empty role name", `RBAC snapshot repeats role "x"`},
		{"decision", rbac, func(id string) proto.Message {
			decision := func(room string) *projectionv1.RBACDecisionSnapshot {
				return &projectionv1.RBACDecisionSnapshot{Scope: string(ScopeRoom), ScopeId: room, SubjectKind: rbacUserSubject, Subject: "U", Permission: "message.post", Decision: string(DecisionAllow)}
			}
			return &projectionv1.RBACProjectionSnapshot{Decisions: []*projectionv1.RBACDecisionSnapshot{decision("x"), decision(id)}}
		}, "RBAC snapshot has empty scoped object ID", "RBAC snapshot repeats decision"},
		{"emoji", reactions, func(id string) proto.Message {
			return &projectionv1.ReactionProjectionSnapshot{Messages: []*projectionv1.MessageReactionsSnapshot{{
				MessageEventId: "M", Emojis: []*projectionv1.EmojiReactionsSnapshot{{Emoji: "x"}, {Emoji: id}},
			}}}
		}, "reaction snapshot has empty emoji", "reaction snapshot repeats emoji"},
		{"echo mapping", reactions, func(id string) proto.Message {
			return &projectionv1.ReactionProjectionSnapshot{EchoOriginals: []*projectionv1.StringStringSnapshot{{Key: "x", Value: "M"}, {Key: id, Value: "M"}}}
		}, "reaction snapshot has invalid string mapping", "reaction snapshot repeats string mapping"},
		{"sidebar link", layout, func(id string) proto.Message {
			group := &projectionv1.RoomGroupSnapshot{Id: "G", SidebarLinks: []*projectionv1.SidebarLinkSnapshot{{Id: "x"}, {Id: id}}}
			return &projectionv1.RoomGroupLayoutProjectionSnapshot{Groups: []*projectionv1.RoomGroupStateSnapshot{{Group: group}}}
		}, `room group layout snapshot has empty link ID in group "G"`, `room group layout snapshot repeats link "x"`},
		{"layout group", layout, func(id string) proto.Message {
			return &projectionv1.RoomGroupLayoutProjectionSnapshot{GroupIds: []string{"x", id}}
		}, "room group layout snapshot has empty layout group ID", `room group layout snapshot repeats layout group "x"`},
		{"retraction", timeline, func(id string) proto.Message {
			return &projectionv1.RoomTimelineProjectionSnapshot{RetractedEventIds: []string{"x", id}}
		}, "room timeline retracted IDs: empty set value", `room timeline retracted IDs: repeated set value "x"`},
		{"hidden echo", timeline, func(id string) proto.Message {
			return &projectionv1.RoomTimelineProjectionSnapshot{HiddenEchoEventIds: []string{"x", id}}
		}, "room timeline hidden echoes: empty set value", `room timeline hidden echoes: repeated set value "x"`},
		{"timeline shredded user", timeline, func(id string) proto.Message {
			return &projectionv1.RoomTimelineProjectionSnapshot{ShreddedUserIds: []string{"x", id}}
		}, "room timeline shredded users: empty set value", `room timeline shredded users: repeated set value "x"`},
		{"channel", threads, func(id string) proto.Message {
			return &projectionv1.ThreadProjectionSnapshot{ChannelRoomIds: []string{"x", id}}
		}, "Thread projection snapshot has empty channel room id", `Thread projection snapshot repeats channel room "x"`},
		{"DM member", threads, func(id string) proto.Message {
			return &projectionv1.ThreadProjectionSnapshot{DirectMessageRooms: []*projectionv1.RoomMembershipSnapshot{{RoomId: "R", UserIds: []string{"x", id}}}}
		}, "Thread projection snapshot has empty DM member id", "Thread projection snapshot repeats DM member"},
		{"thread entry", threads, func(id string) proto.Message {
			return &projectionv1.ThreadProjectionSnapshot{Threads: []*projectionv1.ThreadSnapshot{{
				RoomId: "R", RootEventId: "T", Entries: []*projectionv1.ThreadTimelineEntrySnapshot{{EventId: "x", StreamSequence: 1}, {EventId: id, StreamSequence: 2}},
			}}}
		}, `Thread projection snapshot has invalid entry in thread "T"`, `Thread projection snapshot repeats timeline entry "x"`},
		{"thread shredded user", threads, func(id string) proto.Message {
			return &projectionv1.ThreadProjectionSnapshot{ShreddedUserIds: []string{"x", id}}
		}, "Thread projection snapshot has empty shredded user id", `Thread projection snapshot repeats shredded user "x"`},
		{"interaction", threads, func(id string) proto.Message {
			return &projectionv1.ThreadProjectionSnapshot{
				ChannelRoomIds: []string{"R"},
				Messages:       []*projectionv1.ThreadMessageSnapshot{{RoomId: "R", EventId: "T", ThreadRootEventId: "T"}},
				Interactions:   []*projectionv1.ThreadInteractionSnapshot{{RoomId: "R", ThreadRootEventId: "T", UserId: "x"}, {RoomId: "R", ThreadRootEventId: "T", UserId: id}},
			}
		}, "Thread projection snapshot has incomplete interaction identity", "Thread projection snapshot repeats interaction"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, err := tc.target.Snapshot()
			require.NoError(t, err)
			check := func(id, want string) {
				t.Helper()
				data, err := proto.Marshal(tc.snapshot(id))
				require.NoError(t, err)
				require.EqualError(t, tc.target.Restore(data), want)
				after, err := tc.target.Snapshot()
				require.NoError(t, err)
				require.Equal(t, before, after)
			}
			check("", tc.empty)
			check("x", tc.repeated)
		})
	}
}

func TestCallSnapshotRestoresNotificationEligibility(t *testing.T) {
	p := NewCallStateProjection()
	for i, event := range []*evtv1.Event{
		callStartedTimelineEvent("start", "room", "host", "call", 1),
		callParticipantJoinedTimelineEvent("host-join", "room", "host", "call", 2),
		callParticipantJoinedTimelineEvent("guest-join", "room", "guest", "call", 3),
		callParticipantLeftTimelineEvent("guest-leave", "room", "guest", "call", 4),
	} {
		if err := p.Apply(event, uint64(41+i)); err != nil {
			t.Fatal(err)
		}
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := NewCallStateProjection()
	if err := restored.Restore(data); err != nil {
		t.Fatal(err)
	}
	call := restored.RoomSnapshot("room").Call
	if call.StartSequence != 41 {
		t.Fatalf("restored call started at sequence %d", call.StartSequence)
	}
	if bytes.Contains(data, []byte("guest")) {
		t.Fatal("snapshot retained the departed participant")
	}
	participants := restored.Participants("room")
	if len(participants) != 1 || participants[0].UserID != "host" {
		t.Fatalf("restored participants = %v", participants)
	}
}

func TestThreadRestoreRejectsInvalidFollowSequence(t *testing.T) {
	for _, row := range []*projectionv1.ThreadFollowSnapshot{
		{RoomId: "R", ThreadRootEventId: "T", UserId: "U", State: string(ThreadFollowStateFollowing)},
		{RoomId: "R", ThreadRootEventId: "T", UserId: "U", State: string(ThreadFollowStateUnfollowed), Sequence: 1},
	} {
		data, err := proto.Marshal(&projectionv1.ThreadProjectionSnapshot{Follows: []*projectionv1.ThreadFollowSnapshot{row}})
		require.NoError(t, err)
		require.ErrorContains(t, NewThreadProjection().Restore(data), "invalid follow sequence")
	}
}

func TestBadgeSourceSnapshotValidation(t *testing.T) {
	require.LessOrEqual(t, unsafe.Sizeof(timelineRow{}), uintptr(48))
	for _, row := range []*projectionv1.NotificationBadgeSourceSnapshot{
		{EventId: "", Sequence: 2, CreatedAtUnixNanos: 2},
		{EventId: "b", Sequence: 2},
		{EventId: "b", Sequence: 1, CreatedAtUnixNanos: 2},
	} {
		snapshot := &projectionv1.NotificationBadgeSourcesSnapshot{Lists: []*projectionv1.NotificationBadgeListSnapshot{{RoomId: "R", Sources: []*projectionv1.NotificationBadgeSourceSnapshot{{EventId: "a", Sequence: 1, CreatedAtUnixNanos: 1}, row}}}}
		_, err := restoreNotificationBadgeSources(snapshot, NewRoomTimelineProjection())
		require.Error(t, err)
	}
}

func TestCallSnapshotCountsParticipantsWithoutSession(t *testing.T) {
	p := NewCallStateProjection()
	joined := callParticipantJoinedTimelineEvent("join", "a", "u", "", 1)
	joined.GetVoiceCallParticipantJoined().Source = evtv1.CallParticipantEventSource_CALL_PARTICIPANT_EVENT_SOURCE_LIVEKIT
	repeat := callParticipantJoinedTimelineEvent("repeat", "a", "u", "", 2)
	repeat.CreatedAt = nil
	for i, event := range []*evtv1.Event{
		joined, repeat,
		callParticipantJoinedTimelineEvent("other", "b", "u", "", 3),
		callParticipantJoinedTimelineEvent("second", "a", "v", "", 4),
	} {
		require.NoError(t, p.Apply(event, uint64(i+1)))
	}
	data, err := p.Snapshot()
	require.NoError(t, err)
	restored := NewCallStateProjection()
	require.NoError(t, restored.Restore(data))
	room, total := restored.admissionSnapshot("a")
	require.Equal(t, 3, total)
	require.Equal(t, CallSession{}, room.Call)
	require.Len(t, room.Participants, 2)
	require.Equal(t, CallParticipant{UserID: "u", JoinedAt: fixedTime(1).Unix(), Source: joined.GetVoiceCallParticipantJoined().GetSource()}, room.Participants[0])

	require.NoError(t, restored.Apply(callStartedTimelineEvent("start", "a", "u", "call", 5), 5))
	require.Nil(t, restored.Participants("a"))
	require.Equal(t, []string{"b"}, restored.ActiveRoomIDs())
	require.NoError(t, restored.Apply(callParticipantJoinedTimelineEvent("join-again", "a", "u", "call", 6), 6))
	require.NoError(t, restored.Apply(callParticipantLeftTimelineEvent("left", "a", "u", "call", 7), 7))
	room, total = restored.admissionSnapshot("a")
	require.Equal(t, 1, total)
	require.Nil(t, room.Participants)
	require.Equal(t, "call", room.Call.CallID)
}
