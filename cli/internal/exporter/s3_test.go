package exporter

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/charmbracelet/log"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"
	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/testutil/fakes3"
)

func TestS3NonCurrentStats(t *testing.T) {
	current := s3Inventory{objects: 2, bytes: 100}
	all := s3Inventory{objects: 5, bytes: 175}
	require.Equal(t, s3Inventory{objects: 3, bytes: 75}, all.nonCurrent(current))
}

func TestS3NonCurrentStatsNeverNegative(t *testing.T) {
	current := s3Inventory{objects: 5, bytes: 175, snapshotObjects: 4, snapshotBytes: 150}
	all := s3Inventory{objects: 2, bytes: 100, snapshotObjects: 1, snapshotBytes: 90}
	require.Zero(t, all.nonCurrent(current))
}

func TestS3ScannerScansCurrentAndVersionedObjectsWithPrefix(t *testing.T) {
	s3Server := fakes3.NewServer(t)
	useSSL := false
	pathStyle := true
	assets := config.AssetsConfig{
		StorageBackend: config.StorageBackendS3,
		S3: config.S3Config{
			Endpoint:        s3Server.EndpointHost(),
			Bucket:          "test-bucket",
			PathPrefix:      "tenant-a/chatto",
			AccessKeyID:     "test-key",
			SecretAccessKey: "test-secret",
			UseSSL:          &useSSL,
			PathStyle:       &pathStyle,
		},
	}

	scanner, err := newS3Scanner(assets, time.Second, log.New(io.Discard))
	require.NoError(t, err)
	require.NotNil(t, scanner)
	require.Equal(t, aws.RequestChecksumCalculationWhenRequired, scanner.client.Options().RequestChecksumCalculation)

	ctx := context.Background()
	_, err = scanner.client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(scanner.bucket),
	})
	require.NoError(t, err)
	putObject := func(key, body string) {
		t.Helper()
		_, err := scanner.client.PutObject(ctx, &s3.PutObjectInput{
			Bucket:        aws.String(scanner.bucket),
			Key:           aws.String(key),
			Body:          bytes.NewReader([]byte(body)),
			ContentLength: aws.Int64(int64(len(body))),
			ContentType:   aws.String("text/plain"),
		})
		require.NoError(t, err)
	}
	putObject("tenant-a/chatto/one.txt", "one")
	putObject("tenant-a/chatto/two.txt", "two-two")
	putObject("tenant-b/chatto/ignored.txt", "ignored")

	current, err := scanner.scanCurrent(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(2), current.objects)
	require.Equal(t, int64(10), current.bytes)

	all, err := scanner.scanVersions(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(2), all.objects)
	require.Equal(t, int64(10), all.bytes)
}

func TestS3ScannerDefaultsToPathStyleForCustomEndpoint(t *testing.T) {
	s3Server := fakes3.NewServer(t)
	useSSL := false
	assets := config.AssetsConfig{
		StorageBackend: config.StorageBackendS3,
		S3: config.S3Config{
			Endpoint:        s3Server.EndpointHost(),
			Bucket:          "test-bucket",
			AccessKeyID:     "test-key",
			SecretAccessKey: "test-secret",
			UseSSL:          &useSSL,
		},
	}

	scanner, err := newS3Scanner(assets, time.Second, log.New(io.Discard))
	require.NoError(t, err)
	require.NotNil(t, scanner)

	ctx := context.Background()
	_, err = scanner.client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(scanner.bucket),
	})
	require.NoError(t, err)
	_, err = scanner.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(scanner.bucket),
		Key:           aws.String("one.txt"),
		Body:          bytes.NewReader([]byte("one")),
		ContentLength: aws.Int64(3),
		ContentType:   aws.String("text/plain"),
	})
	require.NoError(t, err)

	inventory, err := scanner.scanCurrent(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(1), inventory.objects)
	require.Equal(t, int64(3), inventory.bytes)
}

func TestS3InventoryStartup(t *testing.T) {
	require.Empty(t, snapshotInventoryText(t, newCollector(&Server{})))
	collector := newCollector(&Server{s3: &s3Scanner{}})
	// Scrapes use only the cache, including before any inventory is available.
	startup := snapshotInventoryText(t, collector)
	require.NotContains(t, startup, "chatto_projection_snapshot_storage_objects{")
	require.NotContains(t, startup, "chatto_projection_snapshot_storage_bytes{")
	require.NotContains(t, startup, "chatto_s3_bucket_objects{")
	require.NotContains(t, startup, "chatto_s3_bucket_bytes{")
	require.NotContains(t, startup, "chatto_s3_bucket_last_refresh_timestamp_seconds")
	require.NotContains(t, startup, "chatto_s3_bucket_refresh_duration_seconds")
	require.NotContains(t, startup, "chatto_s3_bucket_last_success_timestamp_seconds")
	require.Contains(t, startup, "chatto_s3_bucket_refresh_success 0")
	require.Contains(t, startup, `chatto_s3_bucket_scan_success{scope="current"} 0`)
	require.Contains(t, startup, `chatto_s3_bucket_scan_success{scope="all_versions"} 0`)
	require.Contains(t, startup, `chatto_projection_snapshot_storage_refresh_success{backend="s3"} 0`)
	require.Contains(t, startup, `chatto_exporter_scrape_error{collector="s3"} 1`)
}

// One listing supplies both bucket and snapshot totals. Versioned totals include
// old versions and delete markers, which must not disappear from storage metrics.
func TestSnapshotInventoryPaginationAndUnavailableMetrics(t *testing.T) {
	for _, failure := range []string{"none", "current", "versions", "pagination"} {
		t.Run(failure, func(t *testing.T) {
			var requests atomic.Int32
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				w.Header().Set("Content-Type", "application/xml")
				if r.URL.Query().Has("versions") && failure == "versions" {
					w.WriteHeader(http.StatusForbidden)
					fmt.Fprint(w, `<Error><Code>AccessDenied</Code><Message>private-message</Message></Error>`)
				} else if r.URL.Query().Has("versions") {
					fmt.Fprint(w, `<ListVersionsResult><IsTruncated>false</IsTruncated>
						<Version><Key>tenant/asset</Key><Size>100</Size></Version>
						<Version><Key>tenant/internal/projection-snapshots-other/a</Key><Size>40</Size></Version>
						<Version><Key>tenant/internal/projection-snapshots/a</Key><Size>5</Size></Version>
						<Version><Key>tenant/internal/projection-snapshots/a</Key><Size>3</Size></Version>
						<DeleteMarker><Key>tenant/internal/projection-snapshots/old</Key></DeleteMarker>
					</ListVersionsResult>`)
				} else if r.URL.Query().Get("continuation-token") == "" {
					fmt.Fprint(w, `<ListBucketResult><IsTruncated>true</IsTruncated><NextContinuationToken>next</NextContinuationToken><Contents><Key>tenant/asset</Key><Size>100</Size></Contents></ListBucketResult>`)
				} else if failure == "pagination" {
					fmt.Fprint(w, `<ListBucketResult><IsTruncated>true</IsTruncated><NextContinuationToken>next</NextContinuationToken></ListBucketResult>`)
				} else if failure == "current" {
					w.WriteHeader(http.StatusForbidden)
					fmt.Fprint(w, `<Error><Code>AccessDenied</Code><Message>private-message</Message></Error>`)
				} else {
					fmt.Fprint(w, `<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>tenant/internal/projection-snapshots/a</Key><Size>5</Size></Contents><Contents><Key>tenant/internal/projection-snapshots-other/a</Key><Size>40</Size></Contents></ListBucketResult>`)
				}
			}))
			defer provider.Close()
			var logs bytes.Buffer
			scanner := testInventoryScanner(provider.URL, &logs)
			collector := newCollector(&Server{s3: scanner})
			scanner.refresh(t.Context())
			before := requests.Load()
			output := snapshotInventoryText(t, collector)
			require.Equal(t, before, requests.Load())
			require.Contains(t, output, "chatto_s3_bucket_last_refresh_timestamp_seconds ")
			require.Contains(t, output, "chatto_s3_bucket_refresh_duration_seconds ")
			if failure == "none" || failure == "versions" {
				require.Equal(t, int32(3), before)
				require.Contains(t, output, `chatto_s3_bucket_scan_success{scope="current"} 1`)
				require.Contains(t, output, `chatto_s3_bucket_objects{scope="current"} 3`)
				require.Contains(t, output, `chatto_s3_bucket_bytes{scope="current"} 145`)
			} else {
				require.Equal(t, int32(2), before)
				require.Contains(t, output, `chatto_s3_bucket_scan_success{scope="current"} 0`)
				require.NotContains(t, output, "chatto_s3_bucket_objects{")
				require.NotContains(t, output, "chatto_s3_bucket_bytes{")
			}
			if failure != "none" {
				require.Contains(t, output, "chatto_s3_bucket_refresh_success 0")
				require.Contains(t, output, `chatto_exporter_scrape_error{collector="s3"} 1`)
				require.Contains(t, output, `chatto_s3_bucket_scan_success{scope="all_versions"} 0`)
				require.NotContains(t, output, "chatto_s3_bucket_last_success_timestamp_seconds")
				for _, metric := range []string{"chatto_s3_bucket_bytes", "chatto_s3_bucket_objects"} {
					require.NotContains(t, output, metric+`{scope="non_current"}`)
					require.NotContains(t, output, metric+`{scope="all_versions"}`)
				}
				require.NotContains(t, output, "chatto_projection_snapshot_storage_bytes{")
				require.False(t, scanner.snapshot().complete())
				operation, code := "ListObjectsV2", "AccessDenied"
				if failure == "versions" {
					operation = "ListObjectVersions"
				} else if failure == "pagination" {
					code = "InvalidPagination"
				}
				require.Contains(t, logs.String(), "operation="+operation)
				require.Contains(t, logs.String(), "error_code="+code)
				for _, sensitive := range []string{"private-message", "tenant", "private-bucket", provider.URL, "operation error"} {
					require.NotContains(t, logs.String(), sensitive)
				}
				require.Contains(t, output, `chatto_projection_snapshot_storage_refresh_success{backend="s3"} 0`)
				require.NotContains(t, output, "chatto_projection_snapshot_storage_objects{")
			} else {
				require.True(t, scanner.snapshot().complete())
				require.Empty(t, logs.String())
				require.Contains(t, output, "chatto_s3_bucket_refresh_success 1")
				require.Contains(t, output, `chatto_exporter_scrape_error{collector="s3"} 0`)
				require.Contains(t, output, `chatto_s3_bucket_scan_success{scope="all_versions"} 1`)
				require.Contains(t, output, "chatto_s3_bucket_last_success_timestamp_seconds ")
				require.Contains(t, output, `chatto_s3_bucket_objects{scope="all_versions"} 5`)
				require.Contains(t, output, `chatto_s3_bucket_bytes{scope="all_versions"} 148`)
				require.Contains(t, output, `chatto_s3_bucket_objects{scope="non_current"} 2`)
				require.Contains(t, output, `chatto_s3_bucket_bytes{scope="non_current"} 3`)
				require.Contains(t, output, `chatto_projection_snapshot_storage_objects{backend="s3",scope="current"} 1`)
				require.Contains(t, output, `chatto_projection_snapshot_storage_objects{backend="s3",scope="all_versions"} 3`)
				require.Contains(t, output, `chatto_projection_snapshot_storage_bytes{backend="s3",scope="non_current"} 3`)
			}
		})
	}
}

func TestS3InventoryRecovery(t *testing.T) {
	var attempt atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		switch attempt.Load() {
		case 1:
			if !r.URL.Query().Has("versions") {
				fmt.Fprint(w, `<ListBucketResult><Contents><Key>tenant/asset</Key><Size>12</Size></Contents></ListBucketResult>`)
				return
			}
			if !r.URL.Query().Has("key-marker") {
				fmt.Fprint(w, `<ListVersionsResult><IsTruncated>true</IsTruncated><NextKeyMarker>next</NextKeyMarker><Version><Key>tenant/asset</Key><Size>12</Size></Version></ListVersionsResult>`)
				return
			}
		case 3:
			if r.URL.Query().Has("versions") {
				fmt.Fprint(w, `<ListVersionsResult/>`)
			} else {
				fmt.Fprint(w, `<ListBucketResult/>`)
			}
			return
		}
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `<Error><Code>private-code</Code><Message>private-message</Message></Error>`)
	}))
	defer provider.Close()
	var logs bytes.Buffer
	scanner := testInventoryScanner(provider.URL, &logs)
	collector := newCollector(&Server{s3: scanner})
	// Seed a distinct completion time so the test needs no clock sleeps.
	scanner.store(s3Stats{
		current:                &s3Inventory{objects: 2, bytes: 42},
		allVersions:            &s3Inventory{objects: 4, bytes: 84},
		lastRefreshUnixSeconds: 100,
	})
	refresh := func() string {
		attempt.Add(1)
		scanner.refresh(t.Context())
		return snapshotInventoryText(t, collector)
	}

	partial := refresh()
	require.Contains(t, partial, `chatto_s3_bucket_bytes{scope="current"} 12`)
	require.NotContains(t, partial, `chatto_s3_bucket_bytes{scope="all_versions"}`)
	require.NotContains(t, partial, `chatto_s3_bucket_bytes{scope="non_current"}`)
	require.Contains(t, partial, "chatto_s3_bucket_last_success_timestamp_seconds 100")
	require.Contains(t, logs.String(), "error_code=Unknown")
	require.NotContains(t, logs.String(), "private")

	failed := refresh()
	require.NotContains(t, failed, "chatto_s3_bucket_bytes{")
	require.NotContains(t, failed, "chatto_s3_bucket_objects{")
	require.Contains(t, failed, "chatto_s3_bucket_last_success_timestamp_seconds 100")
	require.Greater(t, scanner.snapshot().lastRefreshUnixSeconds, int64(100))

	recovered := refresh()
	stats := scanner.snapshot()
	require.Greater(t, stats.lastSuccessUnixSeconds, int64(100))
	require.Equal(t, stats.lastRefreshUnixSeconds, stats.lastSuccessUnixSeconds)
	require.Contains(t, recovered, fmt.Sprintf("chatto_s3_bucket_last_success_timestamp_seconds %g", float64(stats.lastSuccessUnixSeconds)))
	require.Contains(t, recovered, "chatto_s3_bucket_refresh_success 1")
	require.Contains(t, recovered, `chatto_projection_snapshot_storage_refresh_success{backend="s3"} 1`)
	for _, scope := range []string{"current", "all_versions", "non_current"} {
		require.Contains(t, recovered, `chatto_s3_bucket_bytes{scope="`+scope+`"} 0`)
		require.Contains(t, recovered, `chatto_s3_bucket_objects{scope="`+scope+`"} 0`)
	}
}

func testInventoryScanner(endpoint string, logs io.Writer) *s3Scanner {
	return &s3Scanner{
		client: s3.New(s3.Options{
			BaseEndpoint: aws.String(endpoint),
			Region:       "test",
			UsePathStyle: true,
			Credentials:  credentials.NewStaticCredentialsProvider("test", "test", ""),
		}),
		bucket:     "private-bucket",
		pathPrefix: "tenant/",
		timeout:    time.Second,
		logger:     log.New(logs),
	}
}

// snapshotInventoryCollector isolates the cached S3 collector from unrelated
// exporter NATS/presence reads while preserving Prometheus descriptor checks.
type snapshotInventoryCollector struct{ c *collector }

func (c snapshotInventoryCollector) Describe(ch chan<- *prometheus.Desc) { c.c.Describe(ch) }
func (c snapshotInventoryCollector) Collect(ch chan<- prometheus.Metric) { c.c.collectS3(ch) }
func snapshotInventoryText(t *testing.T, c *collector) string {
	t.Helper()
	registry := prometheus.NewPedanticRegistry()
	registry.MustRegister(snapshotInventoryCollector{c})
	families, err := registry.Gather()
	require.NoError(t, err)
	var out bytes.Buffer
	for _, family := range families {
		_, err := expfmt.MetricFamilyToText(&out, family)
		require.NoError(t, err)
	}
	return out.String()
}
