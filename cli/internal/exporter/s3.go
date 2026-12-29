package exporter

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	"github.com/charmbracelet/log"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/projectionsnapshot"
)

type s3Scanner struct {
	client     *s3.Client
	logger     *log.Logger
	bucket     string
	pathPrefix string
	timeout    time.Duration

	mu    sync.RWMutex
	stats s3Stats
}

// s3Inventory is one complete listing. Snapshot totals include only keys in
// the private snapshot namespace, without reading payloads or object metadata.
type s3Inventory struct {
	objects, bytes                 int64
	snapshotObjects, snapshotBytes int64
}

// Each refresh replaces both listings. A nil listing is unavailable, while
// a successful empty listing reports zero. Only the last success time carries over.
type s3Stats struct {
	current, allVersions   *s3Inventory
	lastRefreshUnixSeconds int64
	lastSuccessUnixSeconds int64
	lastDurationSeconds    float64
}

func (s s3Stats) complete() bool {
	return s.current != nil && s.allVersions != nil
}

func newS3Scanner(assets config.AssetsConfig, timeout time.Duration, logger *log.Logger) (*s3Scanner, error) {
	if assets.StorageBackend != config.StorageBackendS3 {
		return nil, nil
	}
	cfg := assets.S3
	if cfg.Endpoint == "" || cfg.Bucket == "" {
		return nil, nil
	}
	cfg.NormalizePathPrefix()
	if err := cfg.ValidatePathPrefix(); err != nil {
		return nil, err
	}

	region := cfg.Region
	if region == "" {
		region = "us-east-1"
	}
	client := s3.New(s3.Options{
		Credentials:                credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		Region:                     region,
		BaseEndpoint:               aws.String(cfg.EndpointURL()),
		UsePathStyle:               cfg.UsePathStyleForEndpoint(),
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
	})
	return &s3Scanner{
		client:     client,
		bucket:     cfg.Bucket,
		pathPrefix: listPrefix(cfg.PathPrefix),
		timeout:    timeout,
		logger:     logger,
	}, nil
}

func listPrefix(pathPrefix string) string {
	pathPrefix = strings.Trim(pathPrefix, "/")
	if pathPrefix == "" {
		return ""
	}
	return pathPrefix + "/"
}

func (s *s3Scanner) run(ctx context.Context, interval time.Duration) {
	if s == nil {
		return
	}
	s.refresh(ctx)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.refresh(ctx)
		}
	}
}

func (s *s3Scanner) refresh(parent context.Context) {
	if s == nil {
		return
	}
	ctx, cancel := context.WithTimeout(parent, s.timeout)
	defer cancel()

	started := time.Now()
	var stats s3Stats
	operation := "ListObjectsV2"
	var err error
	stats.current, err = s.scanCurrent(ctx)
	if err == nil {
		operation = "ListObjectVersions"
		stats.allVersions, err = s.scanVersions(ctx)
	}
	finished := time.Now()
	stats.lastRefreshUnixSeconds = finished.Unix()
	stats.lastDurationSeconds = finished.Sub(started).Seconds()
	s.store(stats)
	if err != nil {
		s.logger.Warn("S3 inventory scan failed", "operation", operation, "error_code", inventoryErrorCode(err))
	}
}

var errPagination = errors.New("S3 inventory pagination did not advance")

// Provider error codes can contain arbitrary text. Only log known codes.
func inventoryErrorCode(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "DeadlineExceeded"
	case errors.Is(err, context.Canceled):
		return "Canceled"
	case errors.Is(err, errPagination):
		return "InvalidPagination"
	}
	if apiErr, ok := errors.AsType[smithy.APIError](err); ok {
		switch code := apiErr.ErrorCode(); code {
		case "AccessDenied", "NoSuchBucket", "InvalidAccessKeyId", "SignatureDoesNotMatch",
			"ExpiredToken", "InvalidToken", "InvalidArgument", "InvalidRequest", "NotImplemented",
			"RequestTimeout", "SlowDown", "InternalError", "ServiceUnavailable":
			return code
		}
	}
	return "Unknown"
}

func (s *s3Scanner) scanCurrent(ctx context.Context) (*s3Inventory, error) {
	var inventory s3Inventory
	input := &s3.ListObjectsV2Input{
		Bucket: aws.String(s.bucket),
		Prefix: aws.String(s.pathPrefix),
	}
	for {
		output, err := s.client.ListObjectsV2(ctx, input)
		if err != nil {
			return nil, err
		}
		for _, object := range output.Contents {
			if aws.ToString(object.Key) == "" {
				continue
			}
			inventory.objects++
			inventory.bytes += aws.ToInt64(object.Size)
			if projectionsnapshot.IsSnapshotObject(strings.TrimPrefix(aws.ToString(object.Key), s.pathPrefix)) {
				inventory.snapshotObjects++
				inventory.snapshotBytes += aws.ToInt64(object.Size)
			}
		}
		if !aws.ToBool(output.IsTruncated) {
			break
		}
		if output.NextContinuationToken == nil || aws.ToString(output.NextContinuationToken) == aws.ToString(input.ContinuationToken) {
			return nil, errPagination
		}
		input.ContinuationToken = output.NextContinuationToken
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &inventory, nil
}

func (s *s3Scanner) scanVersions(ctx context.Context) (*s3Inventory, error) {
	var inventory s3Inventory
	input := &s3.ListObjectVersionsInput{
		Bucket: aws.String(s.bucket),
		Prefix: aws.String(s.pathPrefix),
	}
	for {
		output, err := s.client.ListObjectVersions(ctx, input)
		if err != nil {
			return nil, err
		}
		for _, object := range output.Versions {
			if aws.ToString(object.Key) == "" {
				continue
			}
			inventory.objects++
			inventory.bytes += aws.ToInt64(object.Size)
			if projectionsnapshot.IsSnapshotObject(strings.TrimPrefix(aws.ToString(object.Key), s.pathPrefix)) {
				inventory.snapshotObjects++
				inventory.snapshotBytes += aws.ToInt64(object.Size)
			}
		}
		for _, marker := range output.DeleteMarkers {
			if aws.ToString(marker.Key) == "" {
				continue
			}
			inventory.objects++
			if projectionsnapshot.IsSnapshotObject(strings.TrimPrefix(aws.ToString(marker.Key), s.pathPrefix)) {
				inventory.snapshotObjects++
			}
		}
		if !aws.ToBool(output.IsTruncated) {
			break
		}
		if (output.NextKeyMarker == nil && output.NextVersionIdMarker == nil) || (aws.ToString(output.NextKeyMarker) == aws.ToString(input.KeyMarker) && aws.ToString(output.NextVersionIdMarker) == aws.ToString(input.VersionIdMarker)) {
			return nil, errPagination
		}
		input.KeyMarker = output.NextKeyMarker
		input.VersionIdMarker = output.NextVersionIdMarker
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &inventory, nil
}

func (s *s3Scanner) store(stats s3Stats) {
	s.mu.Lock()
	if stats.complete() {
		stats.lastSuccessUnixSeconds = stats.lastRefreshUnixSeconds
	} else {
		stats.lastSuccessUnixSeconds = s.stats.lastSuccessUnixSeconds
	}
	s.stats = stats
	s.mu.Unlock()
}

func (s *s3Scanner) snapshot() s3Stats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.stats
}

// Objects can change between the two listings.
func (all s3Inventory) nonCurrent(current s3Inventory) s3Inventory {
	return s3Inventory{
		objects:         max(0, all.objects-current.objects),
		bytes:           max(0, all.bytes-current.bytes),
		snapshotObjects: max(0, all.snapshotObjects-current.snapshotObjects),
		snapshotBytes:   max(0, all.snapshotBytes-current.snapshotBytes),
	}
}
