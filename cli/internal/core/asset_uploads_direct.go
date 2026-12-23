// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	jobv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/job/v1"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
	"google.golang.org/protobuf/proto"
)

// jobTypeDirectUploadCheck removes the S3 data of a direct upload that did not
// become an asset (ADR-138).
const jobTypeDirectUploadCheck = "direct_upload_check"

const (
	// directUploadSessionTTL is fixed at creation. No request extends it.
	directUploadSessionTTL = 24 * time.Hour
	// directUploadCheckDelay leaves time after the session expiry for the last
	// completion and the last signed URL.
	directUploadCheckDelay      = directUploadSessionTTL + time.Hour
	directUploadStartTimeout    = 10 * time.Second
	directUploadAbortTimeout    = 5 * time.Second
	directUploadCompleteTimeout = 2 * time.Minute
	directUploadURLTTL          = 15 * time.Minute
	// directUploadPartSize is the part size of files that fit into s3MaxParts
	// parts of this size. A failed part restarts, so parts stay small.
	directUploadPartSize = 8 << 20
)

// AssetUploadDirect holds the parameters of the direct route to S3. A session
// keeps them, so a configuration change affects only new sessions.
type AssetUploadDirect struct {
	// AssetID is allocated at creation, because the object key contains it. The
	// asset exists only after completion.
	AssetID string `json:"asset_id"`
	// PartSize is the size of each part except the last.
	PartSize int64 `json:"part_size"`
	// PartCount is the number of parts. Part numbers start at 1.
	PartCount int32          `json:"part_count"`
	S3        s3MultipartRef `json:"s3"`
}

// AssetUploadPartURL is a signed URL for one PUT request. It is a bearer
// capability; do not log it.
type AssetUploadPartURL struct {
	PartNumber int32
	URL        string
	Size       int64
	ExpiresAt  time.Time
}

// canUploadDirectly checks the conditions that do not need a request to S3.
// Chatto inspects images, so they always use the chunked route.
func (m *AssetUploadModel) canUploadDirectly(session *AssetUploadSession) bool {
	return !session.Operator &&
		m.core.config.Assets.S3.DirectUploads &&
		m.core.ShouldUseS3() &&
		m.core.s3Client.https &&
		session.Size > DefaultAssetUploadChunkSize &&
		!strings.HasPrefix(session.ContentType, "image/")
}

// startDirectUpload changes a new session to the direct route. If S3 does not
// permit an operation that completion or the later check needs, the session
// stays chunked. Otherwise the check would fail a day later.
func (m *AssetUploadModel) startDirectUpload(ctx context.Context, session *AssetUploadSession, now time.Time) error {
	client := m.core.s3Client
	assetID := NewAssetID()
	bucket, key := client.Bucket(), client.physicalKey(S3KeyAttachment(assetID))
	payload, err := proto.Marshal(&jobv1.DirectUploadCheck{AssetId: assetID, Bucket: bucket, ObjectKey: key})
	if err != nil {
		return err
	}
	// Accept the job first. After a crash, nothing else refers to the upload.
	if err := m.core.jobs.Enqueue(ctx, jobqueue.Spec{
		ID: jobqueue.ID(jobTypeDirectUploadCheck, assetID), Type: jobTypeDirectUploadCheck, Payload: payload,
		MaxAttempts: jobqueue.UnlimitedAttempts, RetryDelay: assetCleanupRetryDelay, NotBefore: now.Add(directUploadCheckDelay),
	}); err != nil {
		return fmt.Errorf("schedule direct upload check: %w", err)
	}

	startCtx, cancel := context.WithTimeout(ctx, directUploadStartTimeout)
	defer cancel()
	ref, err := client.createMultipartUpload(startCtx, bucket, key, session.ContentType)
	if err == nil {
		if _, err = client.listParts(startCtx, ref); err == nil {
			_, err = client.multipartUploadsForKey(startCtx, bucket, key)
		}
		if err != nil {
			abortCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), directUploadAbortTimeout)
			_ = client.abortMultipartUpload(abortCtx, ref)
			cancel()
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		m.core.logger.Warn("S3 did not accept a direct upload; using chunks", "error", err)
		return nil
	}
	partSize := directPartSize(session.Size)
	session.Direct = &AssetUploadDirect{
		AssetID: assetID, PartSize: partSize, PartCount: int32((session.Size + partSize - 1) / partSize), S3: ref,
	}
	session.MaxChunkSize = 0
	session.ExpiresAt = now.Add(directUploadSessionTTL)
	return nil
}

// directPartSize returns the smallest multiple of directUploadPartSize that
// needs at most s3MaxParts parts.
func directPartSize(size int64) int64 {
	const maxFile = int64(directUploadPartSize) * s3MaxParts
	return directUploadPartSize * max(1, (size+maxFile-1)/maxFile)
}

// CreateUploadPartURLs signs URLs for parts of an open direct upload. It checks
// the session owner and the attachment permission again.
func (m *AssetUploadModel) CreateUploadPartURLs(ctx context.Context, actorID, uploadID string, partNumbers []int32) ([]AssetUploadPartURL, error) {
	session, _, err := m.loadUpload(ctx, uploadID)
	if err != nil {
		return nil, err
	}
	if !uploadSessionMatches(session, actorID, false) {
		return nil, ErrPermissionDenied
	}
	direct := session.Direct
	if direct == nil {
		return nil, ErrUploadRouteMismatch
	}
	if session.Status != AssetUploadStatusOpen {
		return nil, invalidArgument("upload is not open")
	}
	for _, number := range partNumbers {
		if number < 1 || number > direct.PartCount {
			return nil, invalidArgument("part number is out of range")
		}
	}
	if err := m.authorizeUpload(ctx, actorID, session.RoomID); err != nil {
		return nil, err
	}
	client, err := m.core.configuredS3()
	if err != nil {
		return nil, err
	}
	urls := make([]AssetUploadPartURL, len(partNumbers))
	for i, number := range partNumbers {
		size := min(direct.PartSize, session.Size-int64(number-1)*direct.PartSize)
		expiresAt := time.Now().Add(directUploadURLTTL)
		url, err := client.presignPartURL(ctx, direct.S3, number, size, directUploadURLTTL)
		if err != nil {
			return nil, err
		}
		urls[i] = AssetUploadPartURL{PartNumber: number, URL: url, Size: size, ExpiresAt: expiresAt}
	}
	return urls, nil
}

// completeDirectUpload completes the S3 upload and records the pending asset.
// Each step is safe to repeat. It never deletes the object, because an error
// does not prove that the asset was not recorded; the check job removes it.
func (m *AssetUploadModel) completeDirectUpload(ctx context.Context, session *AssetUploadSession, revision uint64) (*AssetUploadSession, *evtv1.Attachment, error) {
	ctx, cancel := context.WithTimeout(ctx, directUploadCompleteTimeout)
	defer cancel()
	if err := m.authorizeUpload(ctx, session.ActorID, session.RoomID); err != nil {
		return nil, nil, err
	}
	client, err := m.core.configuredS3()
	if err != nil {
		return nil, nil, err
	}
	direct := session.Direct
	objectKey := S3KeyAttachment(direct.AssetID)
	if client.Bucket() != direct.S3.Bucket || client.physicalKey(objectKey) != direct.S3.Key {
		// Chatto reads assets only from the configured bucket and prefix, so an
		// asset at the former location would not be readable.
		return nil, nil, invalidArgument("storage configuration changed during the upload")
	}
	if err := client.finishMultipartUpload(ctx, direct.S3, session.Size); err != nil {
		return nil, nil, err
	}
	attachment := &evtv1.Attachment{
		Id: direct.AssetID, RoomId: session.RoomID, Filename: session.Filename, ContentType: session.ContentType, Size: session.Size,
		Storage: &evtv1.DeprecatedAsset{Asset: &evtv1.DeprecatedAsset_S3{S3: &evtv1.S3Asset{Key: objectKey, Bucket: new(direct.S3.Bucket)}}},
	}
	// Chatto did not verify the declared digest, so the record omits it.
	created, err := m.core.assetModel.recordDirectUploadAsset(ctx, session.ActorID, session.RoomID, attachment, assetCreatedMetadata{
		pendingExpiresAt:     time.Now().Add(defaultPendingAttachmentAssetTTL),
		needsVideoProcessing: m.core.VideoUploadsEnabled && AttachmentNeedsVideoProcessing(attachment, false),
	})
	if err != nil {
		return nil, nil, err
	}
	session.Status = AssetUploadStatusCompleted
	session.AssetID = direct.AssetID
	session.ExpiresAt = created.GetPendingExpiresAt().AsTime()
	if err := m.updateUpload(ctx, session, revision); err != nil {
		if !jetstreamutil.IsSequenceConflict(err) {
			return nil, nil, err
		}
		// A concurrent completion can have stored the same result.
		current, _, loadErr := m.loadUpload(ctx, session.UploadID)
		if loadErr != nil {
			return nil, nil, loadErr
		}
		if current.Status != AssetUploadStatusCompleted {
			return nil, nil, err
		}
		session = current
	}
	return m.completedUpload(session)
}

// finishMultipartUpload completes a multipart upload whose stored parts are
// contiguous and have the declared total size. It succeeds if an earlier call
// already created the object with that size.
func (s *S3Client) finishMultipartUpload(ctx context.Context, ref s3MultipartRef, size int64) error {
	var lastErr error
	for range 3 {
		parts, err := s.listParts(ctx, ref)
		if isNoSuchUploadError(err) {
			stored, err := s.statPhysicalObject(ctx, ref.Bucket, ref.Key)
			if IsNoSuchKeyError(err) || (err == nil && stored != size) {
				return invalidArgument("upload is incomplete")
			}
			return err
		}
		if err != nil {
			return err
		}
		var total int64
		for i, part := range parts {
			if part.Number != int32(i+1) {
				return invalidArgument("upload is incomplete")
			}
			total += part.Size
		}
		if total != size {
			return invalidArgument("upload is incomplete")
		}
		lastErr = s.completeMultipartUpload(ctx, ref, parts)
		// A part can be replaced after the listing, and another completion can
		// finish first. List again in both cases.
		if lastErr == nil || (!isInvalidPartError(lastErr) && !isNoSuchUploadError(lastErr)) {
			return lastErr
		}
	}
	return lastErr
}

// abortDirectUpload releases the stored parts early. The check job is
// responsible for complete removal, so a failure is only logged.
func (m *AssetUploadModel) abortDirectUpload(ctx context.Context, session *AssetUploadSession) {
	if session.Direct == nil {
		return
	}
	client, err := m.core.configuredS3()
	if err == nil {
		err = client.abortMultipartUpload(ctx, session.Direct.S3)
	}
	if err != nil {
		m.core.logger.Warn("Failed to abort direct upload", "upload_id", session.UploadID, "error", err)
	}
}

// checkDirectUpload runs after the session and all signed URLs expired. It
// removes unfinished parts. It also removes the object if no asset fact exists;
// otherwise normal asset deletion owns the object.
func (m *AssetUploadModel) checkDirectUpload(ctx context.Context, payload []byte) error {
	var check jobv1.DirectUploadCheck
	if err := proto.Unmarshal(payload, &check); err != nil || check.AssetId == "" || check.Bucket == "" ||
		!strings.HasSuffix("/"+check.ObjectKey, "/"+S3KeyAttachment(check.AssetId)) {
		return &jobqueue.Failure{Category: "invalid_payload", Permanent: true}
	}
	client, err := m.core.configuredS3()
	if err != nil {
		return err
	}
	uploads, err := client.multipartUploadsForKey(ctx, check.Bucket, check.ObjectKey)
	if err != nil {
		return err
	}
	for _, ref := range uploads {
		if err := client.abortMultipartUpload(ctx, ref); err != nil {
			return err
		}
		parts, err := client.listParts(ctx, ref)
		if err != nil && !isNoSuchUploadError(err) {
			return err
		}
		if len(parts) > 0 {
			// The abort missed a part. The next attempt aborts again.
			return errors.New("multipart upload still has parts")
		}
	}
	recorded, err := m.core.assetModel.assetRecorded(ctx, check.AssetId)
	if err != nil || recorded {
		return err
	}
	return client.deletePhysicalObject(ctx, check.Bucket, check.ObjectKey)
}
