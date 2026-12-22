package core

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
)

func restartAssetModel(t *testing.T, core *ChattoCore) *AssetModel {
	t.Helper()
	return NewAssetModel(core, core.assetModel.assets)
}

func startAssetProjectionForCleanupTest(t *testing.T, model *AssetModel) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- model.assets.Projector().Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("asset projector shutdown: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("asset projector did not stop within timeout")
		}
	})

	startupCtx, startupCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer startupCancel()
	if err := model.assets.Projector().WaitForStartup(startupCtx); err != nil {
		t.Fatalf("asset projector startup: %v", err)
	}
}

// newManualAssetCleanupTestCore returns a core whose asset projection runs but
// whose durable cleanup worker does not. Tests that call
// consumeAssetCleanupForTest use it so that only the test cleans up. A running
// worker cleans up the same deletion facts at the same time: the test then
// cannot show that its own cleanup did the work, and the worker's object-store
// deletes can make the test's cache listing wait until the next consumer
// heartbeat (5 seconds).
func newManualAssetCleanupTestCore(t *testing.T) *ChattoCore {
	t.Helper()
	core, _ := newTestCore(t)
	startAssetProjectionForCleanupTest(t, core.assetModel)
	return core
}

func consumeAssetCleanupForTest(ctx context.Context, model *AssetModel) error {
	events, _, err := model.EventPublisher.SubjectEventsWithSubjectsAfter(ctx, evtstream.AssetEventTypeFilter(evtstream.EventAssetDeleted), 0)
	if err != nil {
		return err
	}
	var result error
	for _, event := range events {
		result = errors.Join(result, model.cleanupDeletedAsset(ctx, event))
	}
	return result
}

func TestAssetCleanupDeliveryWaitsForProjectionBoundary(t *testing.T) {
	core, _ := setupTestCore(t)
	model := restartAssetModel(t, core)
	boundaryErr := errors.New("projection still replaying")
	var waitedFor events.StreamPosition
	model.waitForAssetsOverride = func(_ context.Context, pos events.StreamPosition) error {
		waitedFor = pos
		return boundaryErr
	}
	event := newEvent(SystemActorID, &evtv1.Event{Event: &evtv1.Event_AssetDeleted{
		AssetDeleted: &evtv1.AssetDeletedEvent{AssetId: "A-replay-boundary"},
	}})
	data, err := proto.Marshal(event)
	if err != nil {
		t.Fatalf("marshal deletion event: %v", err)
	}
	subject := evtstream.AssetAggregate("A-replay-boundary").Subject(evtstream.EventAssetDeleted)
	err = model.processCleanupDelivery(testContext(t), events.DurableDelivery{
		Subject:        subject,
		Data:           data,
		StreamSequence: 123,
	})
	if !errors.Is(err, boundaryErr) {
		t.Fatalf("processCleanupDelivery error = %v, want projection boundary error", err)
	}
	if waitedFor != events.SubjectPosition(subject, 123) {
		t.Fatalf("projection boundary = %+v, want subject %q at seq 123", waitedFor, subject)
	}
}

func TestAssetCleanupReplaysDeletionAndIsIdempotent(t *testing.T) {
	core := newManualAssetCleanupTestCore(t)
	ctx := testContext(t)
	const roomID = "R-asset-cleanup-replay"
	attachment, err := core.mediaModel.UploadAttachment(ctx, SystemActorID, roomID, "replay.txt", "text/plain", bytes.NewReader([]byte("replay")))
	if err != nil {
		t.Fatalf("UploadAttachment: %v", err)
	}
	cacheKey := ImageCacheKey(AttachmentSignResource, attachment.GetId(), 32, 32, "cover")
	if err := core.mediaModel.StoreCachedResize(ctx, cacheKey, []byte("cached")); err != nil {
		t.Fatalf("StoreCachedResize: %v", err)
	}
	if err := core.assetModel.RecordAssetDeleted(ctx, SystemActorID, roomID, attachment.GetId()); err != nil {
		t.Fatalf("RecordAssetDeleted: %v", err)
	}

	restarted := restartAssetModel(t, core)
	if err := consumeAssetCleanupForTest(ctx, restarted); err != nil {
		t.Fatalf("consumeAssetCleanup after restart: %v", err)
	}
	if _, _, err := core.mediaModel.GetAttachmentReader(ctx, attachment); err == nil {
		t.Fatal("attachment remained readable after replayed cleanup")
	}
	if got, err := core.mediaModel.GetCachedResize(ctx, cacheKey); err != nil || got != nil {
		t.Fatalf("cached resize after replayed cleanup = %q, %v; want nil, nil", got, err)
	}

	secondRestart := restartAssetModel(t, core)
	if err := consumeAssetCleanupForTest(ctx, secondRestart); err != nil {
		t.Fatalf("idempotent cleanup after second restart: %v", err)
	}
}

func TestAssetCleanupReconcilesHLSChildrenMissedByOlderReplica(t *testing.T) {
	// Keep cleanup under test control: a running current-version worker can
	// reconcile the source deletion before we inspect the older replica's state.
	core := newManualAssetCleanupTestCore(t)
	ctx := testContext(t)
	const roomID = "R-hls-version-skew"
	original, err := core.mediaModel.UploadAttachment(ctx, SystemActorID, roomID, "clip.mp4", "video/mp4", bytes.NewReader([]byte("original")))
	if err != nil {
		t.Fatalf("UploadAttachment: %v", err)
	}
	uploadDerivative := func(filename, contentType string, role evtv1.AssetDerivativeRole) *evtv1.Attachment {
		t.Helper()
		attachment, err := core.mediaModel.UploadDerivativeAttachment(
			ctx,
			original.GetId(),
			role,
			roomID,
			filename,
			contentType,
			bytes.NewReader([]byte(filename)),
		)
		if err != nil {
			t.Fatalf("UploadDerivativeAttachment(%s): %v", filename, err)
		}
		return attachment
	}
	segment := uploadDerivative("480p-00000.ts", "video/mp2t", evtv1.AssetDerivativeRole_ASSET_DERIVATIVE_ROLE_HLS_MEDIA_SEGMENT)
	hls := &evtv1.AssetProcessedHLS{
		Renditions: []*evtv1.AssetHLSRendition{{
			Segments: []*evtv1.AssetHLSSegment{{AssetId: segment.GetId(), DurationMs: 2000}},
		}},
	}
	if err := core.assetModel.RecordAssetProcessedWithHLS(
		ctx,
		SystemActorID,
		roomID,
		"E-message",
		original.GetId(),
		2_000,
		320,
		240,
		nil,
		nil,
		hls,
	); err != nil {
		t.Fatalf("RecordAssetProcessedWithHLS: %v", err)
	}

	// Simulate an HLS-unaware replica: it tombstones only the source because
	// the additive HLS manifest field is unknown to its cleanup code.
	if err := core.assetModel.RecordAssetDeleted(ctx, SystemActorID, roomID, original.GetId()); err != nil {
		t.Fatalf("RecordAssetDeleted source: %v", err)
	}
	for _, derivative := range []*evtv1.Attachment{segment} {
		if _, ok := core.assetModel.AssetCreation(derivative.GetId()); !ok {
			t.Fatalf("HLS derivative %s was unexpectedly tombstoned before reconciliation", derivative.GetId())
		}
	}

	// A new-version durable cleanup consumer replays the source tombstone,
	// recovers HLS child IDs from the source aggregate, and deletes the children.
	if err := consumeAssetCleanupForTest(ctx, restartAssetModel(t, core)); err != nil {
		t.Fatalf("consumeAssetCleanup reconciliation: %v", err)
	}
	if err := consumeAssetCleanupForTest(ctx, restartAssetModel(t, core)); err != nil {
		t.Fatalf("consumeAssetCleanup child deletion: %v", err)
	}
	for _, derivative := range []*evtv1.Attachment{segment} {
		if _, ok := core.assetModel.AssetCreation(derivative.GetId()); ok {
			t.Fatalf("HLS derivative %s remained projected after reconciliation", derivative.GetId())
		}
		if _, _, err := core.mediaModel.GetAttachmentReader(ctx, derivative); err == nil {
			t.Fatalf("HLS derivative %s remained readable after reconciliation", derivative.GetId())
		}
	}
}

func TestAssetCleanupSkipsDeletionWithoutCanonicalCreationFact(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	appendAssetDeletionTestEvent(t, ctx, core, &evtv1.AssetDeletedEvent{AssetId: "A-historical"})

	restarted := restartAssetModel(t, core)
	if err := consumeAssetCleanupForTest(ctx, restarted); err != nil {
		t.Fatalf("consume historical deletion: %v", err)
	}
}

func TestAssetCleanupFailureDoesNotBlockLaterDeletion(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	badAsset := &evtv1.AssetRecord{
		Id:      "A-bad-s3",
		Storage: &evtv1.AssetRecord_S3{S3: &evtv1.S3Asset{Key: "unavailable"}},
	}
	appendAssetCreationTestEvent(t, ctx, core, badAsset)
	appendAssetDeletionTestEvent(t, ctx, core, &evtv1.AssetDeletedEvent{AssetId: badAsset.GetId()})

	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "asset-cleanup-independent", "Asset cleanup independent")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	attachment, err := core.mediaModel.UploadAttachment(ctx, SystemActorID, room.GetId(), "later.txt", "text/plain", bytes.NewReader([]byte("later")))
	if err != nil {
		t.Fatalf("UploadAttachment: %v", err)
	}
	if err := core.assetModel.RecordAssetDeleted(ctx, SystemActorID, room.GetId(), attachment.GetId()); err != nil {
		t.Fatalf("RecordAssetDeleted: %v", err)
	}

	restarted := restartAssetModel(t, core)
	if err := consumeAssetCleanupForTest(ctx, restarted); err == nil {
		t.Fatal("consumeAssetCleanup returned nil despite unavailable S3 deletion")
	}
	if _, _, err := core.mediaModel.GetAttachmentReader(ctx, attachment); err == nil {
		t.Fatal("later attachment remained readable after an earlier permanent failure")
	}
}

func TestAssetCleanupDoesNotDeleteUnrelatedAssetOrCache(t *testing.T) {
	core := newManualAssetCleanupTestCore(t)
	ctx := testContext(t)
	const roomID = "R-asset-cleanup-isolation"
	deletedAsset, err := core.mediaModel.UploadAttachment(ctx, SystemActorID, roomID, "deleted.txt", "text/plain", bytes.NewReader([]byte("deleted")))
	if err != nil {
		t.Fatalf("UploadAttachment deleted asset: %v", err)
	}
	survivingAsset, err := core.mediaModel.UploadAttachment(ctx, SystemActorID, roomID, "surviving.txt", "text/plain", bytes.NewReader([]byte("surviving")))
	if err != nil {
		t.Fatalf("UploadAttachment surviving asset: %v", err)
	}
	deletedCacheKey := ImageCacheKey(AttachmentSignResource, deletedAsset.GetId(), 32, 32, "cover")
	survivingCacheKey := ImageCacheKey(AttachmentSignResource, survivingAsset.GetId(), 32, 32, "cover")
	if err := core.mediaModel.StoreCachedResize(ctx, deletedCacheKey, []byte("deleted-cache")); err != nil {
		t.Fatalf("StoreCachedResize deleted asset: %v", err)
	}
	if err := core.mediaModel.StoreCachedResize(ctx, survivingCacheKey, []byte("surviving-cache")); err != nil {
		t.Fatalf("StoreCachedResize surviving asset: %v", err)
	}
	if err := core.assetModel.RecordAssetDeleted(ctx, SystemActorID, roomID, deletedAsset.GetId()); err != nil {
		t.Fatalf("RecordAssetDeleted: %v", err)
	}

	if err := consumeAssetCleanupForTest(ctx, restartAssetModel(t, core)); err != nil {
		t.Fatalf("consumeAssetCleanup: %v", err)
	}
	if _, _, err := core.mediaModel.GetAttachmentReader(ctx, deletedAsset); err == nil {
		t.Fatal("deleted asset remained readable")
	}
	if got, err := core.mediaModel.GetCachedResize(ctx, deletedCacheKey); err != nil || got != nil {
		t.Fatalf("deleted asset cache = %q, %v; want nil, nil", got, err)
	}
	if _, _, err := core.mediaModel.GetAttachmentReader(ctx, survivingAsset); err != nil {
		t.Fatalf("unrelated asset was not readable: %v", err)
	}
	if got, err := core.mediaModel.GetCachedResize(ctx, survivingCacheKey); err != nil || string(got) != "surviving-cache" {
		t.Fatalf("unrelated asset cache = %q, %v; want surviving-cache, nil", got, err)
	}
}

func TestAssetCleanupRejectsMismatchedCreationPayload(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	store, err := core.mediaModel.GetAttachmentsStore(ctx)
	if err != nil {
		t.Fatalf("GetAttachmentsStore: %v", err)
	}
	if _, err := store.PutBytes(ctx, "A-victim", []byte("victim")); err != nil {
		t.Fatalf("put victim object: %v", err)
	}
	appendAssetCreationTestEventOnAggregate(t, ctx, core, "A-deleted", &evtv1.AssetRecord{
		Id:      "A-victim",
		Storage: &evtv1.AssetRecord_Nats{Nats: &evtv1.NATSAsset{Key: "A-victim"}},
	})
	appendAssetDeletionTestEvent(t, ctx, core, &evtv1.AssetDeletedEvent{AssetId: "A-deleted"})

	if err := consumeAssetCleanupForTest(ctx, restartAssetModel(t, core)); err == nil {
		t.Fatal("consumeAssetCleanup returned nil for mismatched creation payload")
	}
	if got, err := store.GetBytes(ctx, "A-victim"); err != nil || string(got) != "victim" {
		t.Fatalf("victim object = %q, %v; want victim, nil", got, err)
	}
}

func TestAssetCleanupRejectsMismatchedDeletionSubject(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	store, err := core.mediaModel.GetAttachmentsStore(ctx)
	if err != nil {
		t.Fatalf("GetAttachmentsStore: %v", err)
	}
	if _, err := store.PutBytes(ctx, "A-victim", []byte("victim")); err != nil {
		t.Fatalf("put victim object: %v", err)
	}
	appendAssetCreationTestEvent(t, ctx, core, &evtv1.AssetRecord{
		Id:      "A-victim",
		Storage: &evtv1.AssetRecord_Nats{Nats: &evtv1.NATSAsset{Key: "A-victim"}},
	})
	appendAssetDeletionTestEventOnAggregate(t, ctx, core, "A-other", &evtv1.AssetDeletedEvent{AssetId: "A-victim"})

	if err := consumeAssetCleanupForTest(ctx, restartAssetModel(t, core)); err == nil {
		t.Fatal("consumeAssetCleanup returned nil for mismatched deletion subject")
	}
	if got, err := store.GetBytes(ctx, "A-victim"); err != nil || string(got) != "victim" {
		t.Fatalf("victim object = %q, %v; want victim, nil", got, err)
	}
}

func TestAssetCleanupRejectsNATSPointerToAnotherAsset(t *testing.T) {
	core, _ := setupTestCoreWithCache(t)
	ctx := testContext(t)
	store, err := core.mediaModel.GetAttachmentsStore(ctx)
	if err != nil {
		t.Fatalf("GetAttachmentsStore: %v", err)
	}
	if _, err := store.PutBytes(ctx, "A-victim", []byte("victim")); err != nil {
		t.Fatalf("put victim object: %v", err)
	}
	victimCacheKey := ImageCacheKey(AttachmentSignResource, "A-victim", 32, 32, "cover")
	if err := core.mediaModel.StoreCachedResize(ctx, victimCacheKey, []byte("victim-cache")); err != nil {
		t.Fatalf("StoreCachedResize victim: %v", err)
	}
	appendAssetCreationTestEvent(t, ctx, core, &evtv1.AssetRecord{
		Id:      "A-attacker",
		Storage: &evtv1.AssetRecord_Nats{Nats: &evtv1.NATSAsset{Key: "A-victim"}},
	})
	appendAssetDeletionTestEvent(t, ctx, core, &evtv1.AssetDeletedEvent{AssetId: "A-attacker"})

	if err := consumeAssetCleanupForTest(ctx, restartAssetModel(t, core)); err == nil {
		t.Fatal("consumeAssetCleanup returned nil for cross-asset NATS pointer")
	}
	if got, err := store.GetBytes(ctx, "A-victim"); err != nil || string(got) != "victim" {
		t.Fatalf("victim object = %q, %v; want victim, nil", got, err)
	}
	if got, err := core.mediaModel.GetCachedResize(ctx, victimCacheKey); err != nil || string(got) != "victim-cache" {
		t.Fatalf("victim cache = %q, %v; want victim-cache, nil", got, err)
	}
}

func TestAssetCleanupRejectsS3PointerToAnotherAsset(t *testing.T) {
	core, _, s3Client := setupTestCoreWithS3(t)
	ctx := testContext(t)
	victimKey := S3KeyAttachment("A-victim")
	if _, err := s3Client.PutObjectFromBytes(ctx, victimKey, []byte("victim"), "text/plain"); err != nil {
		t.Fatalf("put victim S3 object: %v", err)
	}
	appendAssetCreationTestEvent(t, ctx, core, &evtv1.AssetRecord{
		Id: "A-attacker",
		Storage: &evtv1.AssetRecord_S3{S3: &evtv1.S3Asset{
			Key:    victimKey,
			Bucket: new(s3Client.Bucket()),
		}},
	})
	appendAssetDeletionTestEvent(t, ctx, core, &evtv1.AssetDeletedEvent{AssetId: "A-attacker"})

	if err := consumeAssetCleanupForTest(ctx, restartAssetModel(t, core)); err == nil {
		t.Fatal("consumeAssetCleanup returned nil for cross-asset S3 pointer")
	}
	if _, err := s3Client.StatObject(ctx, victimKey); err != nil {
		t.Fatalf("victim S3 object was removed: %v", err)
	}
}

func TestAssetCleanupDeletesS3ObjectFromDurableFacts(t *testing.T) {
	core, _, s3Client := setupTestCoreWithS3(t)
	ctx := testContext(t)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "asset-cleanup-s3", "Asset cleanup S3")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	attachment, err := core.mediaModel.UploadAttachment(ctx, SystemActorID, room.GetId(), "s3.txt", "text/plain", bytes.NewReader([]byte("s3")))
	if err != nil {
		t.Fatalf("UploadAttachment: %v", err)
	}
	s3Key := attachment.GetStorage().GetS3().GetKey()
	if _, err := s3Client.StatObject(ctx, s3Key); err != nil {
		t.Fatalf("StatObject before cleanup: %v", err)
	}
	if err := core.assetModel.RecordAssetDeleted(ctx, SystemActorID, room.GetId(), attachment.GetId()); err != nil {
		t.Fatalf("RecordAssetDeleted: %v", err)
	}

	if err := consumeAssetCleanupForTest(ctx, restartAssetModel(t, core)); err != nil {
		t.Fatalf("consumeAssetCleanup: %v", err)
	}
	if _, err := s3Client.StatObject(ctx, s3Key); !IsNoSuchKeyError(err) {
		t.Fatalf("StatObject after cleanup = %v, want no-such-key", err)
	}
}

func TestAssetCleanupDurableConsumerProcessesAcrossReplicas(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	ctx := testContext(t)
	cfg := config.CoreConfig{
		SecretKey: "test-core-secret",
		Assets:    config.AssetsConfig{SigningSecret: "test-signing-secret"},
	}
	first, err := NewChattoCore(ctx, newReplicaConn(t, ns), cfg)
	if err != nil {
		t.Fatalf("first core: %v", err)
	}
	second, err := NewChattoCore(ctx, newReplicaConn(t, ns), cfg)
	if err != nil {
		t.Fatalf("second core: %v", err)
	}
	startAssetProjectionForCleanupTest(t, first.assetModel)
	startAssetProjectionForCleanupTest(t, second.assetModel)
	firstCtx, cancelFirst := context.WithCancel(context.Background())
	secondCtx, cancelSecond := context.WithCancel(context.Background())
	firstDone := make(chan error, 1)
	secondDone := make(chan error, 1)
	go func() { firstDone <- runWithEffectJobs(firstCtx, first, first.runEffectHandoff) }()
	go func() { secondDone <- runWithEffectJobs(secondCtx, second, second.runEffectHandoff) }()
	t.Cleanup(func() {
		cancelFirst()
		cancelSecond()
	})

	store, err := first.mediaModel.GetAttachmentsStore(ctx)
	if err != nil {
		t.Fatalf("GetAttachmentsStore: %v", err)
	}
	if _, err := store.PutBytes(ctx, "A-created-only", []byte("survivor")); err != nil {
		t.Fatalf("put created-only object: %v", err)
	}
	appendAssetCreationTestEvent(t, ctx, second, &evtv1.AssetRecord{
		Id:      "A-created-only",
		Storage: &evtv1.AssetRecord_Nats{Nats: &evtv1.NATSAsset{Key: "A-created-only"}},
	})
	appendNATSAssetDeletionTestFacts(t, ctx, second, store, "A-non-holder")
	waitForAssetObjectDeleted(t, ctx, store, "A-non-holder")

	cancelFirst()
	if err := <-firstDone; err != nil {
		t.Fatalf("first cleanup runner shutdown = %v", err)
	}
	appendNATSAssetDeletionTestFacts(t, ctx, first, store, "A-handover")
	waitForAssetObjectDeleted(t, ctx, store, "A-handover")
	if got, err := store.GetBytes(ctx, "A-created-only"); err != nil || string(got) != "survivor" {
		t.Fatalf("created-only object after restart and handover = %q, %v; want survivor, nil", got, err)
	}

	cancelSecond()
	if err := <-secondDone; err != nil {
		t.Fatalf("second cleanup runner shutdown = %v", err)
	}
}

func appendNATSAssetDeletionTestFacts(t *testing.T, ctx context.Context, core *ChattoCore, store jetstream.ObjectStore, assetID string) {
	t.Helper()
	if _, err := store.PutBytes(ctx, assetID, []byte(assetID)); err != nil {
		t.Fatalf("put asset object: %v", err)
	}
	appendAssetCreationTestEvent(t, ctx, core, &evtv1.AssetRecord{
		Id:      assetID,
		Storage: &evtv1.AssetRecord_Nats{Nats: &evtv1.NATSAsset{Key: assetID}},
	})
	appendAssetDeletionTestEvent(t, ctx, core, &evtv1.AssetDeletedEvent{AssetId: assetID})
}

// waitForAssetObjectDeleted polls object metadata, not content. A content read
// that runs during the deletion can read the metadata before the delete and
// then wait for chunks that the delete removes. That read stops only at the
// context deadline.
func waitForAssetObjectDeleted(t *testing.T, ctx context.Context, store jetstream.ObjectStore, assetID string) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		_, err := store.GetInfo(ctx, assetID)
		if errors.Is(err, jetstream.ErrObjectNotFound) {
			return
		}
		if err != nil {
			t.Fatalf("read asset %s metadata while waiting for deletion: %v", assetID, err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("wait for asset %s deletion: %v", assetID, ctx.Err())
		case <-ticker.C:
		}
	}
}

func appendAssetCreationTestEvent(t *testing.T, ctx context.Context, core *ChattoCore, asset *evtv1.AssetRecord) {
	t.Helper()
	appendAssetCreationTestEventOnAggregate(t, ctx, core, asset.GetId(), asset)
}

func appendAssetCreationTestEventOnAggregate(t *testing.T, ctx context.Context, core *ChattoCore, aggregateID string, asset *evtv1.AssetRecord) {
	t.Helper()
	event := newEvent(SystemActorID, &evtv1.Event{
		Event: &evtv1.Event_AssetCreated{AssetCreated: &evtv1.AssetCreatedEvent{Asset: asset}},
	})
	if _, err := core.EventPublisher.AppendEventually(ctx, evtstream.AssetAggregate(aggregateID).SubjectFor(event), event); err != nil {
		t.Fatalf("append asset creation event: %v", err)
	}
}

func appendAssetDeletionTestEvent(t *testing.T, ctx context.Context, core *ChattoCore, deleted *evtv1.AssetDeletedEvent) {
	t.Helper()
	appendAssetDeletionTestEventOnAggregate(t, ctx, core, deleted.GetAssetId(), deleted)
}

func appendAssetDeletionTestEventOnAggregate(t *testing.T, ctx context.Context, core *ChattoCore, aggregateID string, deleted *evtv1.AssetDeletedEvent) {
	t.Helper()
	event := newEvent(SystemActorID, &evtv1.Event{
		Event: &evtv1.Event_AssetDeleted{AssetDeleted: deleted},
	})
	if _, err := core.EventPublisher.AppendEventually(ctx, evtstream.AssetAggregate(aggregateID).SubjectFor(event), event); err != nil {
		t.Fatalf("append asset deletion event: %v", err)
	}
}

func TestAssetCleanupLegacyRoomCreation(t *testing.T) {
	c := newManualAssetCleanupTestCore(t)
	ctx := testContext(t)
	store, err := c.mediaModel.GetAttachmentsStore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const id = "A-historical"
	const room = "room-history"
	if _, err = store.PutBytes(ctx, id, []byte("historical")); err != nil {
		t.Fatal(err)
	}
	for _, assetID := range []string{id, "A-unrelated"} {
		asset := &evtv1.AssetRecord{Id: assetID, Storage: &evtv1.AssetRecord_Nats{Nats: &evtv1.NATSAsset{Key: assetID}}}
		e := newEvent(SystemActorID, &evtv1.Event{Event: &evtv1.Event_AssetCreated{AssetCreated: &evtv1.AssetCreatedEvent{RoomId: room, Asset: asset}}})
		if _, err = c.EventPublisher.AppendEventually(ctx, evtstream.RoomAggregate(room).SubjectFor(e), e); err != nil {
			t.Fatal(err)
		}
	}
	if err = c.assetModel.RecordAssetDeleted(ctx, SystemActorID, room, id); err != nil {
		t.Fatal(err)
	}
	created, err := c.assetModel.historicalAssetCreation(ctx, id)
	if err != nil || created.GetAsset().GetId() != id {
		t.Fatalf("legacy creation: %v", err)
	}
	if err = consumeAssetCleanupForTest(ctx, c.assetModel); err != nil {
		t.Fatal(err)
	}
	waitForAssetObjectDeleted(t, ctx, store, id)
}
