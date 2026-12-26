package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"strings"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/assets"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/nats-io/nats.go/jetstream"
)

func TestAssetUploadUsesOneLimitForAllFileTypes(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := core.CreateUser(ctx, SystemActorID, "upload-limit", "Upload Limit", "password")
	if err != nil {
		t.Fatal(err)
	}
	room, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "upload-limit", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
		t.Fatal(err)
	}
	// The same valid image bytes also exercise image completion, which must
	// use the limit advertised at upload creation.
	var imageBytes bytes.Buffer
	if err := gif.Encode(&imageBytes, image.NewPaletted(image.Rect(0, 0, 1, 1), color.Palette{color.Black, color.White}), nil); err != nil {
		t.Fatal(err)
	}
	content := imageBytes.Bytes()
	limit := int64(len(content))
	core.config.Assets.MaxUploadSize = config.ByteSize(limit)
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	for _, contentType := range []string{"image/gif", "video/mp4", "application/octet-stream"} {
		t.Run(contentType, func(t *testing.T) {
			input := AssetUploadCreateInput{ActorID: user.Id, RoomID: room.Id, Filename: "attachment", ContentType: contentType, Size: limit, SHA256: hash}
			upload, err := core.AssetUploads().CreateUpload(ctx, input)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := core.AssetUploads().UploadChunk(ctx, AssetUploadChunkInput{ActorID: user.Id, UploadID: upload.UploadID, Content: content, ChunkSHA256: hash}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := core.AssetUploads().CompleteUpload(ctx, AssetUploadCompleteInput{ActorID: user.Id, UploadID: upload.UploadID}); err != nil {
				t.Fatal(err)
			}
			input.Size++
			input.RoomID = "missing-room"
			if _, err := core.AssetUploads().CreateUpload(ctx, input); !errors.Is(err, ErrInvalidArgument) || !strings.Contains(err.Error(), "maximum size") {
				t.Fatalf("oversized upload = %v, want size rejection before room lookup", err)
			}
		})
	}
}

// cancelOnAssetCreated ends the request when it publishes an asset creation
// fact, as a client disconnect does, and records the subject of that fact.
type cancelOnAssetCreated struct {
	jetstream.JetStream
	cancel  context.CancelFunc
	subject string
}

func (js *cancelOnAssetCreated) Publish(ctx context.Context, subject string, data []byte, opts ...jetstream.PublishOpt) (*jetstream.PubAck, error) {
	if strings.HasSuffix(subject, "."+evtstream.EventAssetCreated) {
		js.subject = subject
		js.cancel()
		return nil, ctx.Err()
	}
	return js.JetStream.Publish(ctx, subject, data, opts...)
}

func TestAssetUploadCancelledCompletionDeletesUnrecordedBinary(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := core.CreateUser(ctx, SystemActorID, "cancelled-completion", "Cancelled Completion", "password")
	if err != nil {
		t.Fatal(err)
	}
	room, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "cancelled-completion", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
		t.Fatal(err)
	}
	content := []byte("content")
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	upload, err := core.AssetUploads().CreateUpload(ctx, AssetUploadCreateInput{
		ActorID: user.Id, RoomID: room.Id, Filename: "file.txt", ContentType: "text/plain", Size: int64(len(content)), SHA256: hash,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.AssetUploads().UploadChunk(ctx, AssetUploadChunkInput{ActorID: user.Id, UploadID: upload.UploadID, Content: content, ChunkSHA256: hash}); err != nil {
		t.Fatal(err)
	}

	publisher := core.EventPublisher
	requestCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	js := &cancelOnAssetCreated{JetStream: core.js, cancel: cancel}
	core.EventPublisher = evtstream.NewPublisher(js, core.storage.serverEvtStream, testCoreLogger())
	complete := AssetUploadCompleteInput{ActorID: user.Id, UploadID: upload.UploadID}
	_, _, err = core.AssetUploads().CompleteUpload(requestCtx, complete)
	core.EventPublisher = publisher
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("CompleteUpload = %v, want context.Canceled", err)
	}

	subject := strings.Split(js.subject, ".")
	if len(subject) != 4 {
		t.Fatalf("asset creation subject = %q", js.subject)
	}
	if _, err := core.storage.serverAssets.GetInfo(ctx, subject[2]); !errors.Is(err, jetstream.ErrObjectNotFound) {
		t.Fatalf("unrecorded binary lookup = %v, want ErrObjectNotFound", err)
	}
	if _, _, err := core.AssetUploads().CompleteUpload(ctx, complete); err != nil {
		t.Fatalf("retry after cancelled completion: %v", err)
	}
}

func TestAssetUploadCleanupDeletesExpiredUnclaimedPendingAsset(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, SystemActorID, "expired-pending-asset", "Expired Pending Asset", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	room, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "expired-pending-assets", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom: %v", err)
	}

	content := []byte("pending asset content")
	attachment, err := core.mediaModel.uploadAttachmentBinary(ctx, room.Id, "pending.txt", "text/plain", bytes.NewReader(content))
	if err != nil {
		t.Fatalf("uploadAttachmentBinary: %v", err)
	}
	sum := sha256.Sum256(content)
	if err := core.assetModel.RecordUploadedPendingAttachmentAsset(ctx, user.Id, room.Id, attachment, hex.EncodeToString(sum[:]), time.Now().Add(-time.Minute), false); err != nil {
		t.Fatalf("RecordUploadedPendingAttachmentAsset: %v", err)
	}

	if _, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "", []string{attachment.Id}, "", "", nil, false); err == nil {
		t.Fatal("PostMessage with expired pending asset succeeded")
	}
	if err := core.AssetUploads().CleanupExpired(ctx); err != nil {
		t.Fatalf("CleanupExpired: %v", err)
	}
	if _, ok := core.assetModel.AssetCreation(attachment.Id); ok {
		t.Fatal("expired pending asset still projected after cleanup")
	}
	if _, _, err := core.GetAttachmentReader(ctx, attachment); err == nil {
		t.Fatal("expired pending attachment binary still readable after cleanup")
	}
}

func TestAssetUploadStaleChunkUpdateDoesNotDeleteCommittedChunk(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, SystemActorID, "stale-upload-chunk", "Stale Upload Chunk", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	room, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "stale-upload-chunks", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom: %v", err)
	}

	content := []byte("chunk content")
	sum := sha256.Sum256(content)
	upload, err := core.AssetUploads().CreateUpload(ctx, AssetUploadCreateInput{
		ActorID:     user.Id,
		RoomID:      room.Id,
		Filename:    "chunk.txt",
		ContentType: "text/plain",
		Size:        int64(len(content)),
		SHA256:      hex.EncodeToString(sum[:]),
	})
	if err != nil {
		t.Fatalf("CreateUpload: %v", err)
	}
	staleSession, staleRevision, err := core.AssetUploads().loadUpload(ctx, upload.UploadID)
	if err != nil {
		t.Fatalf("loadUpload: %v", err)
	}

	committed, err := core.AssetUploads().UploadChunk(ctx, AssetUploadChunkInput{
		ActorID:     user.Id,
		UploadID:    upload.UploadID,
		Offset:      0,
		Content:     content,
		ChunkSHA256: hex.EncodeToString(sum[:]),
	})
	if err != nil {
		t.Fatalf("UploadChunk: %v", err)
	}
	if len(committed.ChunkKeys) != 1 {
		t.Fatalf("committed chunk key count = %d, want 1", len(committed.ChunkKeys))
	}

	loserKey := assetUploadTempObjectKey(upload.UploadID, 0)
	if loserKey == committed.ChunkKeys[0] {
		t.Fatal("upload chunk temp keys are deterministic across attempts")
	}
	if _, err := core.storage.serverAssets.Put(ctx, jetstream.ObjectMeta{Name: loserKey}, bytes.NewReader(content)); err != nil {
		t.Fatalf("store loser chunk: %v", err)
	}
	staleSession.ChunkKeys = append(staleSession.ChunkKeys, loserKey)
	staleSession.CommittedOffset = int64(len(content))
	if err := core.AssetUploads().updateUpload(ctx, staleSession, staleRevision); err == nil {
		t.Fatal("stale upload update succeeded")
	}
	if err := core.storage.serverAssets.Delete(ctx, loserKey); err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
		t.Fatalf("delete loser chunk: %v", err)
	}

	obj, err := core.storage.serverAssets.Get(ctx, committed.ChunkKeys[0])
	if err != nil {
		t.Fatalf("committed chunk was deleted by stale retry cleanup: %v", err)
	}
	if err := obj.Close(); err != nil {
		t.Fatalf("close committed chunk: %v", err)
	}

	completed, attachment, err := core.AssetUploads().CompleteUpload(ctx, AssetUploadCompleteInput{
		ActorID:  user.Id,
		UploadID: upload.UploadID,
	})
	if err != nil {
		t.Fatalf("CompleteUpload: %v", err)
	}
	if completed.Status != AssetUploadStatusCompleted {
		t.Fatalf("completed status = %q, want %q", completed.Status, AssetUploadStatusCompleted)
	}
	if attachment == nil || attachment.GetId() == "" {
		t.Fatal("CompleteUpload did not return an attachment")
	}
}

// A slow upload stays valid while chunks arrive, and the orphan sweep keeps the
// chunks of an open session regardless of their age.
func TestAssetUploadChunkExtendsSessionAndKeepsOldChunks(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	uploads := core.AssetUploads()

	user, err := core.CreateUser(ctx, SystemActorID, "slow-upload", "Slow Upload", "password")
	if err != nil {
		t.Fatal(err)
	}
	room, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "slow-upload", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
		t.Fatal(err)
	}

	hash := func(content []byte) string {
		sum := sha256.Sum256(content)
		return hex.EncodeToString(sum[:])
	}
	first, second := []byte("first "), []byte("second")
	content := append(bytes.Clone(first), second...)
	upload, err := uploads.CreateUpload(ctx, AssetUploadCreateInput{
		ActorID: user.Id, RoomID: room.Id, Filename: "slow.txt", ContentType: "text/plain",
		Size: int64(len(content)), SHA256: hash(content),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Put the session close to its expiry, as after a long first chunk.
	session, revision, err := uploads.loadUpload(ctx, upload.UploadID)
	if err != nil {
		t.Fatal(err)
	}
	session.ExpiresAt = time.Now().Add(time.Minute)
	if err := uploads.updateUpload(ctx, session, revision); err != nil {
		t.Fatal(err)
	}
	committed, err := uploads.UploadChunk(ctx, AssetUploadChunkInput{
		ActorID: user.Id, UploadID: upload.UploadID, Content: first, ChunkSHA256: hash(first),
	})
	if err != nil {
		t.Fatal(err)
	}
	if remaining := time.Until(committed.ExpiresAt); remaining < defaultAssetUploadSessionTTL-time.Minute {
		t.Fatalf("session expires in %v after a chunk, want approximately %v", remaining, defaultAssetUploadSessionTTL)
	}

	orphanKey := assetUploadTempObjectKey(NewAssetID(), 0)
	if _, err := core.storage.serverAssets.PutBytes(ctx, orphanKey, first); err != nil {
		t.Fatal(err)
	}
	sweepTime := time.Now().Add(assetUploadOrphanChunkMaxAge + time.Minute)
	if err := uploads.cleanupOrphanUploadChunks(ctx, sweepTime); err != nil {
		t.Fatal(err)
	}
	if _, err := core.storage.serverAssets.GetInfo(ctx, orphanKey); !errors.Is(err, jetstream.ErrObjectNotFound) {
		t.Fatalf("orphan chunk after sweep: %v, want not found", err)
	}

	if _, err := uploads.UploadChunk(ctx, AssetUploadChunkInput{
		ActorID: user.Id, UploadID: upload.UploadID, Offset: int64(len(first)), Content: second, ChunkSHA256: hash(second),
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := uploads.CompleteUpload(ctx, AssetUploadCompleteInput{ActorID: user.Id, UploadID: upload.UploadID}); err != nil {
		t.Fatalf("complete slow upload after sweep: %v", err)
	}
}

func TestAssetUploadAnimatedGIFVideoProcessingLimits(t *testing.T) {
	for _, tt := range []struct {
		name         string
		width        int
		height       int
		frames       int
		videoEnabled bool
		wantError    bool
	}{
		{name: "at image frame limit", width: 2, height: 2, frames: assets.MaxAnimatedImageFrames, videoEnabled: true},
		{name: "above image frame limit", width: 2, height: 2, frames: assets.MaxAnimatedImageFrames + 1, videoEnabled: true},
		{name: "above image frame limit without video", width: 2, height: 2, frames: assets.MaxAnimatedImageFrames + 1, wantError: true},
		{name: "above image cumulative pixel limit", width: 1024, height: 1024, frames: 96, videoEnabled: true},
		{name: "above image cumulative pixel limit without video", width: 1024, height: 1024, frames: 96, wantError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			core, _ := newTestCore(t)
			core.VideoUploadsEnabled = tt.videoEnabled
			startCoreServices(t, core)
			ctx := testContext(t)

			user, err := core.CreateUser(ctx, SystemActorID, "large-gif-upload", "Large GIF Upload", "password")
			if err != nil {
				t.Fatalf("CreateUser: %v", err)
			}
			room, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "large-gif-uploads", "")
			if err != nil {
				t.Fatalf("CreateRoom: %v", err)
			}
			if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
				t.Fatalf("JoinRoom: %v", err)
			}

			// Reuse two frames to keep fixture memory below the tested decode budget.
			palette := color.Palette{color.Black, color.White}
			frame1 := image.NewPaletted(image.Rect(0, 0, tt.width, tt.height), palette)
			frame2 := image.NewPaletted(image.Rect(0, 0, tt.width, tt.height), palette)
			frame2.SetColorIndex(tt.width-1, tt.height-1, 1)
			animation := &gif.GIF{
				Image: make([]*image.Paletted, tt.frames),
				Delay: make([]int, tt.frames),
			}
			for i := range tt.frames {
				animation.Image[i] = frame1
				if i%2 != 0 {
					animation.Image[i] = frame2
				}
				animation.Delay[i] = 10
			}
			var buf bytes.Buffer
			if err := gif.EncodeAll(&buf, animation); err != nil {
				t.Fatalf("EncodeAll animated GIF: %v", err)
			}
			content := buf.Bytes()
			sum := sha256.Sum256(content)
			hash := hex.EncodeToString(sum[:])
			upload, err := core.AssetUploads().CreateUpload(ctx, AssetUploadCreateInput{
				ActorID:     user.Id,
				RoomID:      room.Id,
				Filename:    "animated.gif",
				ContentType: "image/gif",
				Size:        int64(len(content)),
				SHA256:      hash,
			})
			if err != nil {
				t.Fatalf("CreateUpload: %v", err)
			}
			if _, err := core.AssetUploads().UploadChunk(ctx, AssetUploadChunkInput{
				ActorID:     user.Id,
				UploadID:    upload.UploadID,
				Offset:      0,
				Content:     content,
				ChunkSHA256: hash,
			}); err != nil {
				t.Fatalf("UploadChunk: %v", err)
			}

			completed, attachment, err := core.AssetUploads().CompleteUpload(ctx, AssetUploadCompleteInput{
				ActorID:  user.Id,
				UploadID: upload.UploadID,
			})
			if tt.wantError {
				if err == nil || !strings.Contains(err.Error(), "animated image exceeds supported frame limits") {
					t.Fatalf("CompleteUpload = %v, want animation limit rejection", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("CompleteUpload with %d GIF frames and video enabled: %v", tt.frames, err)
			}
			if completed.Status != AssetUploadStatusCompleted {
				t.Fatalf("completed status = %q, want %q", completed.Status, AssetUploadStatusCompleted)
			}
			if attachment == nil || attachment.GetId() == "" {
				t.Fatal("CompleteUpload did not return an attachment")
			}
			if attachment.GetWidth() != int32(tt.width) || attachment.GetHeight() != int32(tt.height) {
				t.Fatalf("attachment dimensions = %dx%d, want %dx%d", attachment.GetWidth(), attachment.GetHeight(), tt.width, tt.height)
			}
			declared, ok := core.assetModel.AssetCreation(attachment.GetId())
			if !ok {
				t.Fatalf("AssetCreation(%q) missing", attachment.GetId())
			}
			if !declared.GetNeedsVideoProcessing() {
				t.Fatal("animated GIF upload did not request video processing")
			}
		})
	}
}

func TestAssetUploadAnimatedGIFDoesNotRequestVideoProcessingWhenDisabled(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, SystemActorID, "disabled-gif-upload", "Disabled GIF Upload", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	room, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "disabled-gif-uploads", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom: %v", err)
	}

	content := testAnimatedGIF(t)
	sum := sha256.Sum256(content)
	upload, err := core.AssetUploads().CreateUpload(ctx, AssetUploadCreateInput{
		ActorID:     user.Id,
		RoomID:      room.Id,
		Filename:    "animated.gif",
		ContentType: "image/gif",
		Size:        int64(len(content)),
		SHA256:      hex.EncodeToString(sum[:]),
	})
	if err != nil {
		t.Fatalf("CreateUpload: %v", err)
	}
	if _, err := core.AssetUploads().UploadChunk(ctx, AssetUploadChunkInput{
		ActorID:     user.Id,
		UploadID:    upload.UploadID,
		Offset:      0,
		Content:     content,
		ChunkSHA256: hex.EncodeToString(sum[:]),
	}); err != nil {
		t.Fatalf("UploadChunk: %v", err)
	}
	_, attachment, err := core.AssetUploads().CompleteUpload(ctx, AssetUploadCompleteInput{
		ActorID:  user.Id,
		UploadID: upload.UploadID,
	})
	if err != nil {
		t.Fatalf("CompleteUpload: %v", err)
	}
	declared, ok := core.assetModel.AssetCreation(attachment.GetId())
	if !ok {
		t.Fatalf("AssetCreation(%q) missing", attachment.GetId())
	}
	if declared.GetNeedsVideoProcessing() {
		t.Fatal("animated GIF upload persisted needs_video_processing while video is disabled")
	}

	if _, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "gif", []string{attachment.GetId()}, "", "", nil, false); err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	if manifest, ok := core.assetModel.VideoAttachmentManifest(attachment.GetId()); ok && manifest != nil && manifest.Started != nil {
		t.Fatalf("video processing manifest was started while disabled: %+v", manifest)
	}
}

func TestAssetUploadRenamedAnimatedGIF(t *testing.T) {
	core, _ := newTestCore(t)
	core.VideoUploadsEnabled = true
	data := testAnimatedGIF(t)
	session := &AssetUploadSession{
		RoomID: "room", Filename: "renamed.png", ContentType: "image/png", Size: int64(len(data)),
	}
	attachment, animated, err := core.AssetUploads().storeCompletedUpload(testContext(t), session, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if attachment.GetContentType() != "image/gif" || !animated {
		t.Fatal("renamed GIF must keep its detected type and animation")
	}
}

func TestCheckedDocumentType(t *testing.T) {
	const plain = "text/plain; charset=utf-8"
	for _, tc := range []struct{ name, declared, data, want string }{
		{"empty text", plain, "", plain},
		{"Latin-1", "text/plain", "caf\xe9", "text/plain"},
		{"UTF-16", "text/plain", "\xff\xfeA\x00", "text/plain"},
		{"PDF with leading space", "application/pdf", " \n%PDF-1.6", "application/pdf"},
		{"text starting with BM", plain, "BMW service notes", plain},
		{"text starting with ID3", plain, "ID3 tags explained", plain},
		{"markup as text", plain, "<!-- todo -->", plain},
		{"UTF-8 BOM", plain, "\xef\xbb\xbfnotes", plain},
		{"embedded PDF marker", "application/pdf", "notes about %PDF-1.6", FallbackContentType},
		{"empty PDF", "application/pdf", "", FallbackContentType},
		{"binary", plain, "a\x00b", FallbackContentType},
		{"bounded prefix", plain, strings.Repeat("a", 512) + "\x00", plain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := strings.NewReader(tc.data)
			got, err := checkedDocumentType(reader, tc.declared)
			if err != nil || got != tc.want {
				t.Fatalf("checkedDocumentType = %q, %v; want %q", got, err, tc.want)
			}
			if reader.Size()-int64(reader.Len()) > 512 {
				t.Fatal("read beyond the inspection limit")
			}
		})
	}
}

func testAnimatedGIF(t *testing.T) []byte {
	t.Helper()
	palette := color.Palette{color.Black, color.White}
	frame1 := image.NewPaletted(image.Rect(0, 0, 2, 2), palette)
	frame2 := image.NewPaletted(image.Rect(0, 0, 2, 2), palette)
	frame2.SetColorIndex(1, 1, 1)
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{frame1, frame2},
		Delay: []int{10, 10},
	}); err != nil {
		t.Fatalf("EncodeAll animated GIF: %v", err)
	}
	return buf.Bytes()
}
