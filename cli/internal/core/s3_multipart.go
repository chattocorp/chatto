// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// s3MaxParts is the S3 limit for the parts of one multipart upload.
const (
	s3MaxParts = 10_000
)

// s3MultipartRef identifies one S3 multipart upload. It holds the physical key,
// so later calls do not depend on the configured path prefix.
type s3MultipartRef struct {
	Bucket   string `json:"bucket"`
	Key      string `json:"key"`
	UploadID string `json:"upload_id"`
}

// s3Part is one stored part of a multipart upload.
type s3Part struct {
	Number int32
	Size   int64
	ETag   string
}

func (s *S3Client) createMultipartUpload(ctx context.Context, bucket, physicalKey, contentType string) (s3MultipartRef, error) {
	out, err := s.client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket: aws.String(bucket), Key: aws.String(physicalKey), ContentType: aws.String(contentType),
	})
	if err != nil {
		return s3MultipartRef{}, fmt.Errorf("create multipart upload: %w", err)
	}
	return s3MultipartRef{Bucket: bucket, Key: physicalKey, UploadID: aws.ToString(out.UploadId)}, nil
}

// listParts returns all stored parts in the order of their numbers.
func (s *S3Client) listParts(ctx context.Context, ref s3MultipartRef) ([]s3Part, error) {
	var parts []s3Part
	pages := s3.NewListPartsPaginator(s.client, &s3.ListPartsInput{
		Bucket: aws.String(ref.Bucket), Key: aws.String(ref.Key), UploadId: aws.String(ref.UploadID),
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list multipart upload parts: %w", err)
		}
		for _, part := range page.Parts {
			parts = append(parts, s3Part{Number: aws.ToInt32(part.PartNumber), Size: aws.ToInt64(part.Size), ETag: aws.ToString(part.ETag)})
		}
	}
	return parts, nil
}

func (s *S3Client) completeMultipartUpload(ctx context.Context, ref s3MultipartRef, parts []s3Part) error {
	completed := make([]types.CompletedPart, len(parts))
	for i, part := range parts {
		completed[i] = types.CompletedPart{PartNumber: aws.Int32(part.Number), ETag: aws.String(part.ETag)}
	}
	_, err := s.client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket: aws.String(ref.Bucket), Key: aws.String(ref.Key), UploadId: aws.String(ref.UploadID),
		MultipartUpload: &types.CompletedMultipartUpload{Parts: completed},
	})
	if err != nil {
		return fmt.Errorf("complete multipart upload: %w", err)
	}
	return nil
}

// abortMultipartUpload deletes the stored parts. S3 can keep a part that was in
// transfer during the call, so callers that must reclaim all storage check the
// part list and abort again. A missing upload is not an error.
func (s *S3Client) abortMultipartUpload(ctx context.Context, ref s3MultipartRef) error {
	_, err := s.client.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{
		Bucket: aws.String(ref.Bucket), Key: aws.String(ref.Key), UploadId: aws.String(ref.UploadID),
	})
	if err != nil && !isNoSuchUploadError(err) {
		return fmt.Errorf("abort multipart upload: %w", err)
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
			return nil, fmt.Errorf("list multipart uploads: %w", err)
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

func (s *S3Client) statPhysicalObject(ctx context.Context, bucket, physicalKey string) (int64, error) {
	stat, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(physicalKey)})
	if err != nil {
		return 0, fmt.Errorf("stat object: %w", err)
	}
	return aws.ToInt64(stat.ContentLength), nil
}

func (s *S3Client) deletePhysicalObject(ctx context.Context, bucket, physicalKey string) error {
	if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(physicalKey)}); err != nil {
		return fmt.Errorf("delete object: %w", err)
	}
	return nil
}

func isNoSuchUploadError(err error) bool { return hasS3ErrorCode(err, "NoSuchUpload") }

// isInvalidPartError reports that a part changed after the caller listed it.
func isInvalidPartError(err error) bool { return hasS3ErrorCode(err, "InvalidPart") }

func hasS3ErrorCode(err error, code string) bool {
	apiErr, ok := errors.AsType[smithy.APIError](err)
	return ok && apiErr.ErrorCode() == code
}
