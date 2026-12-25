// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// s3MaxParts is the S3 limit for the parts of one multipart upload.
const s3MaxParts = 10_000

// s3MultipartRef identifies one S3 multipart upload. It holds the physical key,
// so later calls do not depend on the configured path prefix.
type s3MultipartRef struct {
	Bucket   string `json:"bucket"`
	Key      string `json:"key"`
	UploadID string `json:"upload_id"`
}

func (s *S3Client) createMultipartUpload(ctx context.Context, bucket, physicalKey, contentType string) (s3MultipartRef, error) {
	out, err := s.client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket: aws.String(bucket), Key: aws.String(physicalKey), ContentType: aws.String(contentType),
	})
	if err != nil {
		return s3MultipartRef{}, multipartError("create multipart upload", err)
	}
	return s3MultipartRef{Bucket: bucket, Key: physicalKey, UploadID: aws.ToString(out.UploadId)}, nil
}

// listParts returns all stored parts in the order of their numbers.
func (s *S3Client) listParts(ctx context.Context, ref s3MultipartRef) ([]types.Part, error) {
	var parts []types.Part
	pages := s3.NewListPartsPaginator(s.client, &s3.ListPartsInput{
		Bucket: aws.String(ref.Bucket), Key: aws.String(ref.Key), UploadId: aws.String(ref.UploadID),
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, multipartError("list multipart upload parts", err)
		}
		parts = append(parts, page.Parts...)
	}
	return parts, nil
}

// finishMultipartUpload completes a multipart upload in the configured bucket
// and prefix. The stored parts must be contiguous and have the declared total
// size. It succeeds if an earlier call already created the object with that size.
func (s *S3Client) finishMultipartUpload(ctx context.Context, ref s3MultipartRef, size int64) error {
	var lastErr error
	for range 3 {
		parts, err := s.listParts(ctx, ref)
		if isNoSuchUploadError(err) {
			stored, err := s.StatObject(ctx, s.logicalKey(ref.Key))
			if IsNoSuchKeyError(err) || (err == nil && stored.Size != size) {
				return invalidArgument("upload is incomplete")
			}
			return err
		}
		if err != nil {
			return err
		}
		var total int64
		completed := make([]types.CompletedPart, len(parts))
		for i, part := range parts {
			if aws.ToInt32(part.PartNumber) != int32(i+1) {
				return invalidArgument("upload is incomplete")
			}
			total += aws.ToInt64(part.Size)
			completed[i] = types.CompletedPart{PartNumber: part.PartNumber, ETag: part.ETag}
		}
		if total != size {
			return invalidArgument("upload is incomplete")
		}
		_, err = s.client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
			Bucket: aws.String(ref.Bucket), Key: aws.String(ref.Key), UploadId: aws.String(ref.UploadID),
			MultipartUpload: &types.CompletedMultipartUpload{Parts: completed},
		})
		if err == nil {
			return nil
		}
		lastErr = multipartError("complete multipart upload", err)
		// A part can be replaced after the listing, and another completion can
		// finish first. List again in both cases.
		if !hasS3ErrorCode(err, "InvalidPart") && !isNoSuchUploadError(err) {
			return lastErr
		}
	}
	return lastErr
}

// abortMultipartUpload deletes the stored parts. S3 can keep a part that was in
// transfer during the call, so callers that must reclaim all storage check the
// part list and abort again. A missing upload is not an error.
func (s *S3Client) abortMultipartUpload(ctx context.Context, ref s3MultipartRef) error {
	_, err := s.client.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{
		Bucket: aws.String(ref.Bucket), Key: aws.String(ref.Key), UploadId: aws.String(ref.UploadID),
	})
	if err != nil && !isNoSuchUploadError(err) {
		return multipartError("abort multipart upload", err)
	}
	return nil
}

// multipartUploadsForKey returns the unfinished multipart uploads of exactly
// one physical key.
func (s *S3Client) multipartUploadsForKey(ctx context.Context, bucket, physicalKey string) ([]s3MultipartRef, error) {
	var refs []s3MultipartRef
	pages := s3.NewListMultipartUploadsPaginator(s.client, &s3.ListMultipartUploadsInput{
		Bucket: aws.String(bucket), Prefix: aws.String(physicalKey),
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, multipartError("list multipart uploads", err)
		}
		for _, upload := range page.Uploads {
			if aws.ToString(upload.Key) == physicalKey {
				refs = append(refs, s3MultipartRef{Bucket: bucket, Key: physicalKey, UploadID: aws.ToString(upload.UploadId)})
			}
		}
	}
	return refs, nil
}

// presignPartURL returns a URL for one PUT request with exactly size bytes. The
// URL is a bearer capability; do not log it.
func (s *S3Client) presignPartURL(ctx context.Context, ref s3MultipartRef, number int32, size int64, expiry time.Duration) (string, error) {
	resp, err := s.presign.PresignUploadPart(ctx, &s3.UploadPartInput{
		Bucket: aws.String(ref.Bucket), Key: aws.String(ref.Key), UploadId: aws.String(ref.UploadID),
		PartNumber: aws.Int32(number), ContentLength: aws.Int64(size),
	}, func(opts *s3.PresignOptions) {
		opts.Expires = expiry
	})
	if err != nil {
		return "", fmt.Errorf("sign part URL: %w", err)
	}
	return resp.URL, nil
}

// multipartError names the operation. It removes the request URL from a
// transport error, because its query contains the upload ID.
func multipartError(operation string, err error) error {
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		err = urlErr.Err
	}
	return fmt.Errorf("%s: %w", operation, err)
}

func isNoSuchUploadError(err error) bool { return hasS3ErrorCode(err, "NoSuchUpload") }

func hasS3ErrorCode(err error, code string) bool {
	apiErr, ok := errors.AsType[smithy.APIError](err)
	return ok && apiErr.ErrorCode() == code
}
