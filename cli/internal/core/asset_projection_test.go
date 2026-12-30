package core

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

func TestAssetProjectionReadsCanonicalAndLegacyLifecycleEvents(t *testing.T) {
	projection := NewAssetProjection()

	created := testCoreAssetCreatedEvent("R-assets", "A-source", "video/mp4")
	if err := projection.Apply(created, 10); err != nil {
		t.Fatalf("Apply canonical asset created: %v", err)
	}
	if got, ok := projection.AssetCreation("A-source"); !ok || got.GetRoomId() != "R-assets" {
		t.Fatalf("AssetCreation = %+v, %v; want room R-assets", got, ok)
	}

	started := &evtv1.Event{
		Id: "E-started",
		Event: &evtv1.Event_AssetProcessingStarted{
			AssetProcessingStarted: &evtv1.AssetProcessingStartedEvent{AssetId: "A-source"},
		},
	}
	// The projector now subscribes to evt.asset.>, but Apply intentionally does
	// not care which subscribed lane produced the event. That keeps legacy
	// evt.room.*.asset_* histories and new evt.asset.* histories equivalent.
	if err := projection.Apply(started, 11); err != nil {
		t.Fatalf("Apply lifecycle event: %v", err)
	}
	if manifest, ok := projection.VideoAttachmentManifest("A-source"); !ok || manifest.Started == nil {
		t.Fatalf("VideoAttachmentManifest = %+v, %v; want started", manifest, ok)
	}
}

func TestAssetProjectionTerminalProcessingStateDoesNotRegress(t *testing.T) {
	projection := NewAssetProjection()
	if err := projection.Apply(testCoreAssetCreatedEvent("R-assets", "A-video", "video/mp4"), 1); err != nil {
		t.Fatalf("Apply asset created: %v", err)
	}
	if err := projection.Apply(&evtv1.Event{
		Id: "E-succeeded",
		Event: &evtv1.Event_AssetProcessingSucceeded{
			AssetProcessingSucceeded: &evtv1.AssetProcessingSucceededEvent{AssetId: "A-video"},
		},
	}, 2); err != nil {
		t.Fatalf("Apply succeeded: %v", err)
	}
	if err := projection.Apply(&evtv1.Event{
		Id: "E-failed",
		Event: &evtv1.Event_AssetProcessingFailed{
			AssetProcessingFailed: &evtv1.AssetProcessingFailedEvent{AssetId: "A-video"},
		},
	}, 3); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	manifest, ok := projection.VideoAttachmentManifest("A-video")
	if !ok || manifest.Succeeded == nil || manifest.Failed != nil {
		t.Fatalf("manifest = %#v, %v; want succeeded only", manifest, ok)
	}
}

func TestAssetProjectionDeletedAssetIgnoresLaterProcessing(t *testing.T) {
	projection := NewAssetProjection()
	if err := projection.Apply(testCoreAssetCreatedEvent("R-assets", "A-video", "video/mp4"), 1); err != nil {
		t.Fatalf("Apply asset created: %v", err)
	}
	if err := projection.Apply(&evtv1.Event{
		Id: "E-deleted",
		Event: &evtv1.Event_AssetDeleted{
			AssetDeleted: &evtv1.AssetDeletedEvent{AssetId: "A-video"},
		},
	}, 2); err != nil {
		t.Fatalf("Apply deleted: %v", err)
	}
	if !projection.AssetDeleted("A-video") {
		t.Fatal("AssetDeleted returned false after deletion event")
	}
	if err := projection.Apply(&evtv1.Event{
		Id: "E-stale-succeeded",
		Event: &evtv1.Event_AssetProcessingSucceeded{
			AssetProcessingSucceeded: &evtv1.AssetProcessingSucceededEvent{AssetId: "A-video"},
		},
	}, 3); err != nil {
		t.Fatalf("Apply stale succeeded: %v", err)
	}
	if manifest, ok := projection.VideoAttachmentManifest("A-video"); ok || manifest != nil {
		t.Fatalf("VideoAttachmentManifest after stale processing = %#v, %v; want none", manifest, ok)
	}
	if _, ok := projection.AssetCreation("A-video"); ok {
		t.Fatal("AssetCreation still present after deletion")
	}
}

func TestAssetProjectionOwnsMessageAssetReferences(t *testing.T) {
	projection := NewAssetProjection()
	bodyEvent := bodyEventWithAssets("E-body", "M1", "R1", "U1", "", []string{"A-video"}, 1)
	previewAssetID := "A-preview"
	bodyEvent.GetMessageBody().GetBody().LinkPreview = &evtv1.LinkPreview{ImageAssetId: &previewAssetID}
	if err := projection.Apply(bodyEvent, 1); err != nil {
		t.Fatalf("Apply message body: %v", err)
	}

	roomID, messageID, ok := projection.AssetMessageOwner("A-video")
	if !ok || roomID != "R1" || messageID != "M1" {
		t.Fatalf("AssetMessageOwner = %q, %q, %v; want R1, M1, true", roomID, messageID, ok)
	}
	owned := projection.MessageAssetsByAuthor("U1")
	if len(owned) != 1 || owned[0].AssetID != "A-video" {
		t.Fatalf("MessageAssetsByAuthor = %+v, want A-video", owned)
	}
	if !projection.IsPublicLinkPreviewAsset("A-preview") {
		t.Fatal("IsPublicLinkPreviewAsset returned false")
	}

	if err := projection.Apply(&evtv1.Event{
		Id: "E-deleted",
		Event: &evtv1.Event_AssetDeleted{
			AssetDeleted: &evtv1.AssetDeletedEvent{AssetId: "A-video"},
		},
	}, 2); err != nil {
		t.Fatalf("Apply asset deletion: %v", err)
	}
	roomID, messageID, ok = projection.AssetMessageOwner("A-video")
	if !ok || roomID != "R1" || messageID != "M1" {
		t.Fatalf("AssetMessageOwner after deletion = %q, %q, %v; want R1, M1, true", roomID, messageID, ok)
	}
}

func TestAssetProjectionUsesFirstDurableAssetAttachment(t *testing.T) {
	projection := NewAssetProjection()
	attached := &evtv1.Event{
		Id: "E-attached",
		Event: &evtv1.Event_AssetAttached{AssetAttached: &evtv1.AssetAttachedEvent{
			AssetId: "A-video", RoomId: "R1", MessageEventId: "M1", UserId: "U1",
		}},
	}
	if err := projection.Apply(attached, 1); err != nil {
		t.Fatalf("Apply asset attachment: %v", err)
	}
	if err := projection.Apply(&evtv1.Event{
		Id: "E-alias",
		Event: &evtv1.Event_AssetAttached{AssetAttached: &evtv1.AssetAttachedEvent{
			AssetId: "A-video", RoomId: "R1", MessageEventId: "M2", UserId: "U2",
		}},
	}, 2); err != nil {
		t.Fatalf("Apply duplicate asset attachment: %v", err)
	}

	owner, ok := projection.assetMessageAttachment("A-video")
	if !ok || owner.roomID != "R1" || owner.messageEventID != "M1" || owner.authorID != "U1" {
		t.Fatalf("asset attachment = %+v, %v; want first attachment", owner, ok)
	}
}

func TestAssetProjectionRestoresFirstOwnerAfterDeletion(t *testing.T) {
	p := NewAssetProjection()
	applyAll(t, p, []*evtv1.Event{
		{Id: "attach", Event: &evtv1.Event_AssetAttached{AssetAttached: &evtv1.AssetAttachedEvent{
			AssetId: "A2", RoomId: "R1", MessageEventId: "M1", UserId: "U1",
		}}},
		{Id: "delete", Event: &evtv1.Event_AssetDeleted{AssetDeleted: &evtv1.AssetDeletedEvent{AssetId: "A2"}}},
		bodyEventWithAssets("body", "M2", "R2", "U2", "", []string{"A1", "A2"}, 3),
	})
	p.CompleteStartupReplay()
	data, err := p.Snapshot()
	require.NoError(t, err)
	restored := NewAssetProjection()
	require.NoError(t, restored.Restore(data))
	for _, projection := range []*AssetProjection{p, restored} {
		require.True(t, projection.AssetDeleted("A2")) // No room was declared.
		require.Equal(t, []MessageAssetRef{{AssetID: "A2", RoomID: "R1", MessageEventID: "M1"}}, projection.MessageAssetsByAuthor("U1"))
		require.Equal(t, []MessageAssetRef{{AssetID: "A1", RoomID: "R2", MessageEventID: "M2"}}, projection.MessageAssetsByAuthor("U2"))
		require.NoError(t, projection.Apply(testCoreAssetCreatedEvent("R3", "A2", "image/png"), 4))
		require.False(t, projection.AssetDeleted("A2"))
		require.NoError(t, projection.Apply(bodyEventWithAssets("alias", "M3", "R3", "U3", "", []string{"A2"}, 5), 5))
		require.Nil(t, projection.MessageAssetsByAuthor("U3"))
		owner, ok := projection.assetMessageAttachment("A2")
		require.True(t, ok)
		require.Equal(t, assetMessageRef{roomID: "R1", messageEventID: "M1", authorID: "U1"}, owner)
	}
}

func TestAssetProjectionRejectsDuplicateOwnerWithoutReplacingIndex(t *testing.T) {
	p := NewAssetProjection()
	applyAll(t, p, []*evtv1.Event{bodyEventWithAssets("body", "M", "R", "U", "", []string{"A"}, 1)})
	data, err := proto.Marshal(&projectionv1.AssetProjectionSnapshot{
		MessageOwners: []*projectionv1.AssetMessageOwnerSnapshot{
			{AssetId: "B", RoomId: "R", MessageEventId: "M1", AuthorId: "U1"},
			{AssetId: "B", RoomId: "R", MessageEventId: "M2", AuthorId: "U2"},
		},
	})
	require.NoError(t, err)
	require.ErrorContains(t, p.Restore(data), "repeats message owner")
	require.Nil(t, p.MessageAssetsByAuthor("U1"))
	require.Equal(t, []MessageAssetRef{{AssetID: "A", RoomID: "R", MessageEventID: "M"}}, p.MessageAssetsByAuthor("U"))
}

func TestAssetProjectionLegacyOwnershipRejectsDifferentUploader(t *testing.T) {
	projection := NewAssetProjection()
	created := testCoreAssetCreatedEvent("R1", "A-video", "video/mp4")
	created.GetAssetCreated().UserId = "U1"
	if err := projection.Apply(created, 1); err != nil {
		t.Fatalf("Apply asset creation: %v", err)
	}
	if err := projection.Apply(bodyEventWithAssets("E-alias", "M-alias", "R1", "U2", "", []string{"A-video"}, 2), 2); err != nil {
		t.Fatalf("Apply attacker alias: %v", err)
	}
	if _, _, ok := projection.AssetMessageOwner("A-video"); ok {
		t.Fatal("different uploader became legacy asset owner")
	}
	if err := projection.Apply(bodyEventWithAssets("E-owner", "M-owner", "R1", "U1", "", []string{"A-video"}, 3), 3); err != nil {
		t.Fatalf("Apply uploader message: %v", err)
	}
	roomID, messageID, ok := projection.AssetMessageOwner("A-video")
	if !ok || roomID != "R1" || messageID != "M-owner" {
		t.Fatalf("legacy owner = %q, %q, %v; want uploader message", roomID, messageID, ok)
	}
}

func TestAssetProjectionRejectsMismatchedMessageBodyEnvelope(t *testing.T) {
	projection := NewAssetProjection()
	bodyEvent := bodyEventWithAssets("E-envelope", "M1", "R1", "U1", "", []string{"A-video"}, 1)
	body := bodyEvent.GetMessageBody().GetBody()
	body.BodyEventId = "E-different"
	previewAssetID := "A-preview"
	body.LinkPreview = &evtv1.LinkPreview{ImageAssetId: &previewAssetID}

	if err := projection.Apply(bodyEvent, 1); err != nil {
		t.Fatalf("Apply mismatched message body: %v", err)
	}
	if roomID, messageID, ok := projection.AssetMessageOwner("A-video"); ok {
		t.Fatalf("AssetMessageOwner = %q, %q, true; want unattached", roomID, messageID)
	}
	if projection.IsPublicLinkPreviewAsset(previewAssetID) {
		t.Fatal("mismatched message body classified link-preview asset as public")
	}
}

func TestAssetProjectionVideoManifestTerminalStateDoesNotRegress(t *testing.T) {
	projection := NewAssetProjection()
	processed := &evtv1.Event{
		Id: "E-video-ok",
		Event: &evtv1.Event_AssetProcessingSucceeded{
			AssetProcessingSucceeded: &evtv1.AssetProcessingSucceededEvent{
				AssetId: "A-video",
				Video: &evtv1.AssetProcessedVideo{
					DurationMs: 1200,
					Variants: []*evtv1.AssetVideoVariant{{
						Quality: "480p",
						AssetId: "A-video-480",
					}},
				},
			},
		},
	}
	failed := &evtv1.Event{
		Id: "E-video-fail",
		Event: &evtv1.Event_AssetProcessingFailed{
			AssetProcessingFailed: &evtv1.AssetProcessingFailedEvent{
				AssetId:     "A-video",
				FailureCode: evtv1.AssetProcessingFailureCode_ASSET_PROCESSING_FAILURE_CODE_SOURCE_MISSING,
			},
		},
	}

	applyAll(t, projection, []*evtv1.Event{attachmentDeclaredEvent("R1", "A-video", "video/mp4"), processed, failed})
	manifest, ok := projection.VideoAttachmentManifest("A-video")
	if !ok || manifest.Succeeded == nil {
		t.Fatalf("VideoAttachmentManifest = %#v, want original processed manifest", manifest)
	}
	manifest.Succeeded.GetVideo().Variants[0].Quality = "mutated"
	again, _ := projection.VideoAttachmentManifest("A-video")
	if again.Succeeded.GetVideo().Variants[0].Quality != "480p" {
		t.Error("VideoAttachmentManifest should return clones")
	}
}

func TestAssetProjectionAssetStateIsConsistentAndDetached(t *testing.T) {
	projection := NewAssetProjection()
	created := attachmentDeclaredEvent("R1", "A-video", "video/mp4")
	created.GetAssetCreated().GetAsset().Filename = "clip.mp4"
	processed := &evtv1.Event{
		Id: "E-video-ok",
		Event: &evtv1.Event_AssetProcessingSucceeded{
			AssetProcessingSucceeded: &evtv1.AssetProcessingSucceededEvent{
				AssetId: "A-video",
				Video: &evtv1.AssetProcessedVideo{
					Variants: []*evtv1.AssetVideoVariant{{
						Quality: "480p",
						AssetId: "A-video-480",
					}},
				},
			},
		},
	}
	applyAll(t, projection, []*evtv1.Event{created, processed})

	state := projection.AssetState("A-video")
	if state.Creation == nil || state.RoomID != "R1" || state.VideoManifest == nil || state.VideoManifest.Succeeded == nil || state.Deleted {
		t.Fatalf("AssetState = %#v, want declared processed asset in R1", state)
	}
	state.Creation.GetAsset().Filename = "mutated"
	state.VideoManifest.Succeeded.GetVideo().Variants[0].Quality = "mutated"

	again := projection.AssetState("A-video")
	if again.Creation.GetAsset().GetFilename() != "clip.mp4" {
		t.Error("AssetState creation was not detached")
	}
	if again.VideoManifest.Succeeded.GetVideo().Variants[0].GetQuality() != "480p" {
		t.Error("AssetState manifest was not detached")
	}

	if err := projection.Apply(&evtv1.Event{
		Id: "E-deleted",
		Event: &evtv1.Event_AssetDeleted{
			AssetDeleted: &evtv1.AssetDeletedEvent{AssetId: "A-video"},
		},
	}, 3); err != nil {
		t.Fatalf("Apply deleted: %v", err)
	}
	deleted := projection.AssetState("A-video")
	if !deleted.Deleted || deleted.RoomID != "R1" || deleted.Creation != nil || deleted.VideoManifest != nil {
		t.Fatalf("AssetState after deletion = %#v, want room-scoped tombstone", deleted)
	}
}

func TestAssetModelUnmanifestedVideoAttachmentsUsesAssetOwnershipAndTimelineTombstones(t *testing.T) {
	assets := NewAssetProjection()
	timeline := NewRoomTimelineProjection()
	core := &ChattoCore{
		roomModel: newTestRoomModel(t, nil, nil, nil, nil, timeline, nil, nil, nil, nil, nil),
	}
	model := newTestAssetModel(t, core, assets, nil)
	post := postedEvent(postedOpts{envelopeID: "M1", roomID: "R1", actorID: "U1", at: 1})
	body := bodyEventWithAssets("E-body", "M1", "R1", "U1", "", []string{"A-video"}, 2)
	applyAll(t, assets, []*evtv1.Event{body, attachmentDeclaredEvent("R1", "A-video", "video/mp4")})
	applyAll(t, timeline, []*evtv1.Event{post, body})

	got := model.UnmanifestedVideoAttachments()
	if len(got) != 1 || got[0].Attachment.GetId() != "A-video" {
		t.Fatalf("UnmanifestedVideoAttachments = %+v, want A-video", got)
	}

	retract := &evtv1.Event{
		Id: "E-retract",
		Event: &evtv1.Event_MessageRetracted{
			MessageRetracted: &evtv1.MessageRetractedEvent{RoomId: "R1", EventId: "M1"},
		},
	}
	if err := timeline.Apply(retract, 3); err != nil {
		t.Fatalf("Apply retract: %v", err)
	}
	if got := model.UnmanifestedVideoAttachments(); len(got) != 0 {
		t.Fatalf("UnmanifestedVideoAttachments after retract = %+v, want none", got)
	}
}

func TestAssetProjectionRoomIDCycleGuardDoesNotHang(t *testing.T) {
	projection := NewAssetProjection()
	cyclicAsset := func(id, parentID string) *evtv1.Event {
		return &evtv1.Event{
			Id: "E-" + id,
			Event: &evtv1.Event_AssetCreated{
				AssetCreated: &evtv1.AssetCreatedEvent{
					Asset:         &evtv1.AssetRecord{Id: id},
					ParentAssetId: parentID,
				},
			},
		}
	}
	applyAll(t, projection, []*evtv1.Event{cyclicAsset("A", "B"), cyclicAsset("B", "A")})
	if roomID, ok := projection.AssetRoomID("A"); ok || roomID != "" {
		t.Fatalf("AssetRoomID for cyclic parents = %q, %v; want empty, false", roomID, ok)
	}
}

func TestAssetAggregateSubjectHelpers(t *testing.T) {
	subject := evtstream.AssetAggregate("A-123").Subject(evtstream.EventAssetCreated)
	assetID, ok := evtstream.ParseAssetSubject(subject)
	if !ok {
		t.Fatalf("ParseAssetSubject(%q) failed", subject)
	}
	if assetID != "A-123" {
		t.Fatalf("ParseAssetSubject = %q; want A-123", assetID)
	}
	if got := evtstream.AssetSubjectFilter(); got != "evt.asset.>" {
		t.Fatalf("AssetSubjectFilter = %q, want evt.asset.>", got)
	}
}

func TestAssetProjectionApplyDoesNotMutateInputEvents(t *testing.T) {
	projection := NewAssetProjection()
	created := testCoreAssetCreatedEvent("R-assets", "A-source", "video/mp4")
	started := testCoreAssetProcessingStartedEvent("E-start-source", "A-source")
	assertApplyDoesNotMutateEvent(t, projection, created, 1)
	assertApplyDoesNotMutateEvent(t, projection, started, 2)
}

func testCoreAssetCreatedEvent(roomID, attachmentID, contentType string) *evtv1.Event {
	return &evtv1.Event{
		Id: "E-created-" + attachmentID,
		Event: &evtv1.Event_AssetCreated{
			AssetCreated: &evtv1.AssetCreatedEvent{
				OriginalBinaryAvailable: true,
				Asset: &evtv1.AssetRecord{
					Id:          attachmentID,
					ContentType: contentType,
				},
				RoomId: roomID,
			},
		},
	}
}

func testCoreAssetProcessingStartedEvent(eventID, assetID string) *evtv1.Event {
	return &evtv1.Event{
		Id: eventID,
		Event: &evtv1.Event_AssetProcessingStarted{
			AssetProcessingStarted: &evtv1.AssetProcessingStartedEvent{AssetId: assetID},
		},
	}
}

func TestPendingUploadsAfterReplayAndRestore(t *testing.T) {
	now := time.Now()
	create := func(id string, at time.Time) *evtv1.Event {
		event := testCoreAssetCreatedEvent("room", id, "text/plain")
		event.GetAssetCreated().PendingExpiresAt = timestamppb.New(at)
		return event
	}
	attach := func(id string) *evtv1.Event {
		return &evtv1.Event{Id: "attach-" + id, Event: &evtv1.Event_AssetAttached{AssetAttached: &evtv1.AssetAttachedEvent{
			RoomId: "room", MessageEventId: "msg", AssetId: id, UserId: "user",
		}}}
	}
	p := NewAssetProjection()
	applyAll(t, p, []*evtv1.Event{
		create("expired", now), create("open", now.Add(time.Hour)),
		create("owned", now), attach("owned"),
		attach("early"), create("early", now),
		create("legacy", now), bodyEventWithAssets("body", "msg", "room", "user", "", []string{"legacy"}, 7),
		create("deleted", now), {Id: "delete", Event: &evtv1.Event_AssetDeleted{AssetDeleted: &evtv1.AssetDeletedEvent{AssetId: "deleted"}}},
		testCoreAssetCreatedEvent("room", "permanent", "text/plain"),
	})
	p.CompleteStartupReplay()
	data, err := p.Snapshot()
	require.NoError(t, err)
	restored := NewAssetProjection()
	require.NoError(t, restored.Apply(create("stale", now), 1))
	require.NoError(t, restored.Restore(data))
	for _, projection := range []*AssetProjection{p, restored} {
		expired := projection.PendingExpiredAssets(now)
		require.Len(t, expired, 1)
		require.Equal(t, "expired", expired[0].GetAsset().GetId())
		require.Len(t, projection.PendingExpiredAssets(now.Add(time.Hour)), 2)
		require.NoError(t, projection.Apply(attach("open"), 12))
		require.Len(t, projection.PendingExpiredAssets(now.Add(time.Hour)), 1)
	}
}

// BenchmarkPendingUploadScan measures an idle pass after all uploads have
// been attached. Every original upload deadline has passed.
func BenchmarkPendingUploadScan(b *testing.B) {
	for _, count := range []int{1000, 100000} {
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			now := time.Now()
			p := NewAssetProjection()
			for i := range count {
				id := "asset-" + strconv.Itoa(i)
				created := testCoreAssetCreatedEvent("room", id, "text/plain")
				created.GetAssetCreated().PendingExpiresAt = timestamppb.New(now)
				if err := p.Apply(created, uint64(2*i+1)); err != nil {
					b.Fatal(err)
				}
				attached := &evtv1.Event{Id: "attach-" + id, Event: &evtv1.Event_AssetAttached{AssetAttached: &evtv1.AssetAttachedEvent{
					AssetId: id, RoomId: "room", MessageEventId: "msg-" + id, UserId: "user",
				}}}
				if err := p.Apply(attached, uint64(2*i+2)); err != nil {
					b.Fatal(err)
				}
			}
			p.CompleteStartupReplay()
			b.ReportAllocs()
			for b.Loop() {
				if got := p.PendingExpiredAssets(now); len(got) != 0 {
					b.Fatal("attached upload selected for cleanup")
				}
			}
		})
	}
}
