package core

import (
	"context"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/config"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

func TestAssetCleanupAdminStatusUsesSharedDurableConsumer(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	ctx := testContext(t)
	cfg := config.CoreConfig{SecretKey: "test-core-secret", Assets: config.AssetsConfig{SigningSecret: "test-signing-secret"}}
	workerCore, err := NewChattoCore(ctx, nc, cfg)
	if err != nil {
		t.Fatalf("worker core: %v", err)
	}
	readerCore, err := NewChattoCore(ctx, nc, cfg)
	if err != nil {
		t.Fatalf("reader core: %v", err)
	}

	appendAssetDeletionTestEvent(t, ctx, workerCore, &evtv1.AssetDeletedEvent{AssetId: "A-status"})
	// JetStream counts a stored message for a consumer a short time after it
	// acknowledges the publish. Wait for the count; do not read it one time.
	var status AssetCleanupAdminStatus
	waitForRecoveryTest(t, 5*time.Second, func() bool {
		status, err = readerCore.assetModel.AdminCleanupStatus(ctx)
		return err == nil && status.Health == AssetCleanupHealthRetrying && status.PendingCount == 1 && status.LatestDeletionSeq != 0
	}, "pending asset cleanup status")

	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- runWithEffectJobs(workerCtx, workerCore, workerCore.assetModel.Run) }()
	// Start the worker before its projection. The source consumer hands the
	// deletion to the job queue, but the cleanup job cannot finish until the
	// projection has replayed through the deletion. The status must count the
	// unfinished job, not only the source handoff.
	waitForRecoveryTest(t, 5*time.Second, func() bool {
		info, err := workerCore.assetModel.cleanupConsumer.Info(ctx)
		return err == nil && info.NumPending == 0 && info.NumAckPending == 0
	}, "asset cleanup source handoff")
	status, err = readerCore.assetModel.AdminCleanupStatus(ctx)
	if err != nil || status.Health != AssetCleanupHealthRetrying || status.PendingCount != 1 {
		t.Fatalf("status after handoff = %+v, %v; want one pending cleanup job", status, err)
	}
	startAssetProjectionForCleanupTest(t, workerCore.assetModel)
	waitForRecoveryTest(t, 5*time.Second, func() bool {
		status, err = readerCore.assetModel.AdminCleanupStatus(ctx)
		return err == nil && status.Health == AssetCleanupHealthHealthy && status.PendingCount == 0
	}, "shared durable asset cleanup consumer to settle")
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("asset cleanup worker shutdown: %v", err)
	}
}

func TestAssetCleanupAdminStatusUnavailableWithoutConsumer(t *testing.T) {
	core, _ := setupTestCore(t)
	core.assetModel.cleanupConsumer = nil
	status, err := core.assetModel.AdminCleanupStatus(testContext(t))
	if err == nil || status.Health != AssetCleanupHealthUnavailable {
		t.Fatalf("status, error = %+v, %v; want unavailable", status, err)
	}
}

func TestAssetCleanupAdminStatusDoesNotInferWorkerLiveness(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	ctx := testContext(t)
	core, err := NewChattoCore(ctx, nc, config.CoreConfig{
		SecretKey: "test-core-secret",
		Assets:    config.AssetsConfig{SigningSecret: "test-signing-secret"},
	})
	if err != nil {
		t.Fatalf("NewChattoCore: %v", err)
	}

	status, err := core.assetModel.AdminCleanupStatus(ctx)
	if err != nil {
		t.Fatalf("AdminCleanupStatus: %v", err)
	}
	if status.Health != AssetCleanupHealthHealthy || status.PendingCount != 0 {
		t.Fatalf("queue status = %+v, want healthy empty queue", status)
	}
	if !status.UpdatedAt.IsZero() {
		t.Fatalf("updated time = %v, want unknown without a real heartbeat", status.UpdatedAt)
	}
}
