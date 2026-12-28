// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	jobv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/job/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil/fakes3"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

// directUploadEnv is a server that permits direct uploads to a fake S3 server.
type directUploadEnv struct {
	t      *testing.T
	ctx    context.Context
	core   *ChattoCore
	s3     *fakes3.Server
	userID string
	roomID string
	// content needs three parts, so the fake server returns two part pages.
	content []byte
}

func newDirectUploadEnv(t *testing.T) *directUploadEnv {
	t.Helper()
	server := fakes3.NewServer(t)
	core, _, _, _, _ := setupTestCoreOnFakeS3(t, server, "tenant/chatto")
	core.config.Assets.S3.DirectUploads = true
	core.config.Assets.MaxUploadSize = config.ByteSize(64 << 20)
	// The fake server has no TLS.
	core.s3Client.https = true
	ctx := testContext(t)
	user, err := core.CreateUser(ctx, SystemActorID, "direct-upload", "Direct Upload", "password")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "direct-upload", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	content := bytes.Repeat([]byte("chatto direct upload "), 17<<20/21+1)
	return &directUploadEnv{t: t, ctx: ctx, core: core, s3: server, userID: user.Id, roomID: room.Id, content: content}
}

func (e *directUploadEnv) input() AssetUploadCreateInput {
	sum := sha256.Sum256(e.content)
	return AssetUploadCreateInput{
		ActorID: e.userID, RoomID: e.roomID, Filename: "clip.mp4", ContentType: "video/mp4",
		Size: int64(len(e.content)), SHA256: hex.EncodeToString(sum[:]), AllowDirect: true,
	}
}

func (e *directUploadEnv) create() *AssetUploadSession {
	e.t.Helper()
	upload, err := e.core.AssetUploads().CreateUpload(e.ctx, e.input())
	require.NoError(e.t, err)
	require.NotNil(e.t, upload.Direct)
	return upload
}

// send puts the given parts through signed URLs, as a client does.
func (e *directUploadEnv) send(upload *AssetUploadSession, numbers ...int32) {
	e.t.Helper()
	urls, err := e.core.AssetUploads().CreateUploadPartURLs(e.ctx, e.userID, upload.UploadID, numbers)
	require.NoError(e.t, err)
	for _, part := range urls {
		start := int64(part.PartNumber-1) * upload.Direct.PartSize
		req, err := http.NewRequestWithContext(e.ctx, http.MethodPut, part.URL, bytes.NewReader(e.content[start:start+part.Size]))
		require.NoError(e.t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(e.t, err)
		resp.Body.Close()
		require.Equal(e.t, http.StatusOK, resp.StatusCode)
	}
}

func (e *directUploadEnv) complete(ctx context.Context, upload *AssetUploadSession) (*AssetUploadSession, error) {
	session, _, err := e.core.AssetUploads().CompleteUpload(ctx, AssetUploadCompleteInput{ActorID: e.userID, UploadID: upload.UploadID})
	return session, err
}

func (e *directUploadEnv) check(upload *AssetUploadSession) error {
	e.t.Helper()
	payload, err := proto.Marshal(&jobv1.DirectUploadCheck{AssetId: upload.Direct.AssetID, Bucket: upload.Direct.S3.Bucket, ObjectKey: upload.Direct.S3.Key})
	require.NoError(e.t, err)
	return e.core.assetUploadModel.checkDirectUpload(e.ctx, payload)
}

func (e *directUploadEnv) stored(upload *AssetUploadSession) bool {
	_, _, ok := e.s3.Object("test-bucket", "tenant/chatto/attachments/"+upload.Direct.AssetID)
	return ok
}

func TestDirectUploadStoresAsset(t *testing.T) {
	e := newDirectUploadEnv(t)
	upload := e.create()
	require.EqualValues(t, 3, upload.Direct.PartCount)
	require.Zero(t, upload.MaxChunkSize)
	require.Empty(t, upload.AssetID)
	require.WithinDuration(t, time.Now().Add(24*time.Hour), upload.ExpiresAt, time.Minute)

	job, err := e.core.jobs.Get(e.ctx, jobqueue.ID(jobTypeDirectUploadCheck, upload.Direct.AssetID))
	require.NoError(t, err)
	require.Equal(t, jobTypeDirectUploadCheck, job.Type)

	urls, err := e.core.AssetUploads().CreateUploadPartURLs(e.ctx, e.userID, upload.UploadID, []int32{3})
	require.NoError(t, err)
	require.Equal(t, int64(len(e.content))-2*upload.Direct.PartSize, urls[0].Size)
	signed, err := url.Parse(urls[0].URL)
	require.NoError(t, err)
	require.Equal(t, "content-length;host", signed.Query().Get("X-Amz-SignedHeaders"))
	require.Equal(t, "900", signed.Query().Get("X-Amz-Expires"))

	_, err = e.complete(e.ctx, upload)
	require.ErrorIs(t, err, ErrInvalidArgument)
	e.send(upload, 3, 1)
	_, err = e.complete(e.ctx, upload)
	require.ErrorIs(t, err, ErrInvalidArgument, "part 2 is missing")
	e.send(upload, 2, 3)

	completed, err := e.complete(e.ctx, upload)
	require.NoError(t, err)
	require.Equal(t, upload.Direct.AssetID, completed.AssetID)
	body, contentType, ok := e.s3.Object("test-bucket", "tenant/chatto/attachments/"+completed.AssetID)
	require.True(t, ok)
	require.True(t, bytes.Equal(e.content, body))
	require.Equal(t, "video/mp4", contentType)

	created, ok := e.core.assetModel.AssetCreation(completed.AssetID)
	require.True(t, ok)
	require.Empty(t, created.GetSha256(), "the server did not verify the digest")
	require.Equal(t, "attachments/"+completed.AssetID, created.GetAsset().GetS3().GetKey())
	require.NotNil(t, created.GetPendingExpiresAt())

	again, err := e.complete(e.ctx, upload)
	require.NoError(t, err)
	require.Equal(t, completed.AssetID, again.AssetID)
	require.NoError(t, e.check(upload))
	require.True(t, e.stored(upload), "the check must keep a recorded asset")
}

func TestDirectUploadRouteSelection(t *testing.T) {
	e := newDirectUploadEnv(t)
	tests := map[string]func(*AssetUploadCreateInput){
		"no offer":      func(in *AssetUploadCreateInput) { in.AllowDirect = false },
		"image":         func(in *AssetUploadCreateInput) { in.ContentType = "image/png" },
		"PDF":           func(in *AssetUploadCreateInput) { in.ContentType = "application/pdf" },
		"plain text":    func(in *AssetUploadCreateInput) { in.ContentType = "Text/Plain; charset=utf-8" },
		"one chunk":     func(in *AssetUploadCreateInput) { in.Size = DefaultAssetUploadChunkSize },
		"operator":      func(in *AssetUploadCreateInput) { in.Operator = true },
		"disabled":      func(*AssetUploadCreateInput) { e.core.config.Assets.S3.DirectUploads = false },
		"NATS":          func(*AssetUploadCreateInput) { e.core.config.Assets.StorageBackend = config.StorageBackendNATS },
		"no HTTPS":      func(*AssetUploadCreateInput) { e.core.s3Client.https = false },
		"start denied":  func(*AssetUploadCreateInput) { e.deny(http.MethodPost, "uploads") },
		"listing fails": func(*AssetUploadCreateInput) { e.deny(http.MethodGet, "uploadId") },
		"check denied":  func(*AssetUploadCreateInput) { e.deny(http.MethodGet, "uploads") },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(func() {
				e.core.config.Assets.S3.DirectUploads = true
				e.core.config.Assets.StorageBackend = config.StorageBackendS3
				e.core.s3Client.https = true
				e.s3.SetFault(nil)
			})
			input := e.input()
			change(&input)
			jobs := e.checkJobs()
			upload, err := e.core.AssetUploads().CreateUpload(e.ctx, input)
			require.NoError(t, err)
			require.Nil(t, upload.Direct)
			require.EqualValues(t, DefaultAssetUploadChunkSize, upload.MaxChunkSize)
			require.WithinDuration(t, time.Now().Add(defaultAssetUploadSessionTTL), upload.ExpiresAt, time.Minute)
			require.Zero(t, e.s3.MultipartUploads())
			if name == "check denied" {
				require.Equal(t, jobs, e.checkJobs(), "a job without the permission would retry forever")
			}
		})
	}
}

// checkJobs returns the number of stored facts of check jobs.
func (e *directUploadEnv) checkJobs() (facts uint64) {
	e.t.Helper()
	for _, subject := range e.core.jobs.FilterSubjects(jobTypeDirectUploadCheck) {
		info, err := e.core.storage.jobsStream.Info(e.ctx, jetstream.WithSubjectFilter(subject))
		require.NoError(e.t, err)
		facts += uint64(len(info.State.Subjects))
	}
	return facts
}

func (e *directUploadEnv) deny(method, queryKey string) {
	e.s3.SetFault(func(r *http.Request) string {
		if r.Method == method && r.URL.Query().Has(queryKey) {
			return "AccessDenied"
		}
		return ""
	})
}

func TestDirectUploadChecksAccessAndRoute(t *testing.T) {
	e := newDirectUploadEnv(t)
	uploads := e.core.AssetUploads()
	direct := e.create()
	sum := sha256.Sum256([]byte("x"))
	_, err := uploads.UploadChunk(e.ctx, AssetUploadChunkInput{ActorID: e.userID, UploadID: direct.UploadID, Content: []byte("x"), ChunkSHA256: hex.EncodeToString(sum[:])})
	require.ErrorIs(t, err, ErrUploadRouteMismatch)
	for _, number := range []int32{0, 4} {
		_, err = uploads.CreateUploadPartURLs(e.ctx, e.userID, direct.UploadID, []int32{number})
		require.ErrorIs(t, err, ErrInvalidArgument)
	}
	_, err = uploads.CreateUploadPartURLs(e.ctx, "another-user", direct.UploadID, []int32{1})
	require.ErrorIs(t, err, ErrPermissionDenied)

	input := e.input()
	input.AllowDirect = false
	chunked, err := uploads.CreateUpload(e.ctx, input)
	require.NoError(t, err)
	_, err = uploads.CreateUploadPartURLs(e.ctx, e.userID, chunked.UploadID, []int32{1})
	require.ErrorIs(t, err, ErrUploadRouteMismatch)

	e.send(direct, 1, 2, 3)
	require.NoError(t, e.core.DenyRoomPermission(e.ctx, SystemActorID, e.roomID, RoleEveryone, PermMessageAttach))
	_, err = uploads.CreateUploadPartURLs(e.ctx, e.userID, direct.UploadID, []int32{1})
	require.ErrorIs(t, err, ErrPermissionDenied)
	_, err = e.complete(e.ctx, direct)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.False(t, e.stored(direct))
}

// loseAssetCreatedAck stores an asset creation fact and then fails, as a lost
// acknowledgement does.
type loseAssetCreatedAck struct{ jetstream.JetStream }

func (js *loseAssetCreatedAck) Publish(ctx context.Context, subject string, data []byte, opts ...jetstream.PublishOpt) (*jetstream.PubAck, error) {
	ack, err := js.JetStream.Publish(ctx, subject, data, opts...)
	if err == nil && strings.HasSuffix(subject, "."+evtstream.EventAssetCreated) {
		return nil, context.DeadlineExceeded
	}
	return ack, err
}

func (e *directUploadEnv) assetFacts(upload *AssetUploadSession) (facts uint64) {
	e.t.Helper()
	info, err := e.core.storage.serverEvtStream.Info(e.ctx, jetstream.WithSubjectFilter(evtstream.AssetAggregate(upload.Direct.AssetID).AllEventsFilter()))
	require.NoError(e.t, err)
	for _, count := range info.State.Subjects {
		facts += count
	}
	return facts
}

func TestDirectUploadCompletionCanRepeat(t *testing.T) {
	e := newDirectUploadEnv(t)
	publisher := e.core.EventPublisher

	t.Run("stopped before the record", func(t *testing.T) {
		upload := e.create()
		e.send(upload, 1, 2, 3)
		ctx, cancel := context.WithCancel(e.ctx)
		defer cancel()
		e.core.EventPublisher = evtstream.NewPublisher(&cancelOnAssetCreated{JetStream: e.core.js, cancel: cancel}, e.core.storage.serverEvtStream, testCoreLogger())
		_, err := e.complete(ctx, upload)
		e.core.EventPublisher = publisher
		require.ErrorIs(t, err, context.Canceled)
		require.True(t, e.stored(upload), "a failed completion must keep the object")
		_, err = e.complete(e.ctx, upload)
		require.NoError(t, err)
	})

	t.Run("acknowledgement lost", func(t *testing.T) {
		upload := e.create()
		e.send(upload, 1, 2, 3)
		e.core.EventPublisher = evtstream.NewPublisher(&loseAssetCreatedAck{e.core.js}, e.core.storage.serverEvtStream, testCoreLogger())
		_, err := e.complete(e.ctx, upload)
		e.core.EventPublisher = publisher
		require.Error(t, err)
		completed, err := e.complete(e.ctx, upload)
		require.NoError(t, err)
		require.Equal(t, upload.Direct.AssetID, completed.AssetID)
		require.EqualValues(t, 1, e.assetFacts(upload))
	})

	t.Run("acknowledgement lost, then deleted", func(t *testing.T) {
		upload := e.create()
		e.send(upload, 1, 2, 3)
		e.core.EventPublisher = evtstream.NewPublisher(&loseAssetCreatedAck{e.core.js}, e.core.storage.serverEvtStream, testCoreLogger())
		_, err := e.complete(e.ctx, upload)
		e.core.EventPublisher = publisher
		require.Error(t, err)
		require.True(t, e.stored(upload))

		require.NoError(t, e.core.assetModel.waitForAssetsCurrent(e.ctx))
		deleted, err := e.core.assetModel.RecordExpiredPendingAssetDeleted(e.ctx, e.roomID, upload.Direct.AssetID, time.Now().Add(48*time.Hour))
		require.NoError(t, err)
		require.True(t, deleted)
		_, err = e.complete(e.ctx, upload)
		require.Error(t, err)
		_, live := e.core.assetModel.AssetCreation(upload.Direct.AssetID)
		require.False(t, live, "a late retry must not restore a deleted asset")
	})

	t.Run("concurrent", func(t *testing.T) {
		upload := e.create()
		e.send(upload, 1, 2, 3)
		errs := make([]error, 4)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Go(func() { _, errs[i] = e.complete(e.ctx, upload) })
		}
		wg.Wait()
		for _, err := range errs {
			require.NoError(t, err)
		}
		require.EqualValues(t, 1, e.assetFacts(upload))
	})
}

func TestDirectUploadRejectsChangedStorage(t *testing.T) {
	e := newDirectUploadEnv(t)
	upload := e.create()
	e.send(upload, 1, 2, 3)
	client, assets := e.core.s3Client, &e.core.config.Assets
	original, originalBackend := *client, assets.StorageBackend
	for name, change := range map[string]func(){
		"bucket":  func() { client.bucket = "another-bucket" },
		"prefix":  func() { client.pathPrefix = "moved" },
		"HTTP":    func() { client.https = false },
		"backend": func() { assets.StorageBackend = config.StorageBackendNATS },
	} {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(func() { *client, assets.StorageBackend = original, originalBackend })
			change()
			_, err := e.core.AssetUploads().CreateUploadPartURLs(e.ctx, e.userID, upload.UploadID, []int32{1})
			require.ErrorIs(t, err, ErrInvalidArgument)
			_, err = e.complete(e.ctx, upload)
			require.ErrorIs(t, err, ErrInvalidArgument)
			require.Zero(t, e.assetFacts(upload))
		})
	}
	_, err := e.complete(e.ctx, upload)
	require.NoError(t, err)
}

func TestMultipartErrorOmitsUploadID(t *testing.T) {
	e := newDirectUploadEnv(t)
	upload := e.create()
	e.s3.Close()
	err := e.core.s3Client.abortMultipartUpload(e.ctx, upload.Direct.S3)
	require.ErrorContains(t, err, "abort multipart upload")
	require.NotContains(t, err.Error(), upload.Direct.S3.UploadID)
}

func TestDirectUploadCheckRemovesAbandonedData(t *testing.T) {
	e := newDirectUploadEnv(t)

	unfinished := e.create()
	e.send(unfinished, 1)
	other := e.create()
	require.NoError(t, e.check(unfinished))
	require.Equal(t, 1, e.s3.MultipartUploads(), "the check must keep other uploads")
	require.NoError(t, e.check(unfinished), "the check can repeat")

	// The process stopped after S3 completed the object.
	e.send(other, 1, 2, 3)
	require.NoError(t, e.core.s3Client.finishMultipartUpload(e.ctx, other.Direct.S3, other.Size))
	require.True(t, e.stored(other))
	// The job uses its own key, not the current prefix.
	e.core.s3Client.pathPrefix = "moved"
	require.NoError(t, e.check(other))
	require.False(t, e.stored(other))
	e.core.s3Client.pathPrefix = "tenant/chatto"

	cancelled := e.create()
	_, err := e.core.AssetUploads().CancelUpload(e.ctx, AssetUploadCancelInput{ActorID: e.userID, UploadID: cancelled.UploadID})
	require.NoError(t, err)
	require.Zero(t, e.s3.MultipartUploads())

	var failure *jobqueue.Failure
	for _, check := range []*jobv1.DirectUploadCheck{{}, {AssetId: "a", Bucket: "b", ObjectKey: "attachments/other"}} {
		payload, err := proto.Marshal(check)
		require.NoError(t, err)
		require.ErrorAs(t, e.core.assetUploadModel.checkDirectUpload(e.ctx, payload), &failure)
		require.True(t, failure.Permanent)
	}
}

func TestDirectPartSizeObeysS3Limits(t *testing.T) {
	for _, size := range []int64{DefaultAssetUploadChunkSize + 1, directUploadPartSize * s3MaxParts, directUploadPartSize*s3MaxParts + 1, 5 << 40} {
		part := directPartSize(size)
		require.GreaterOrEqual(t, part, int64(5<<20))
		require.LessOrEqual(t, (size+part-1)/part, int64(s3MaxParts))
	}
}
