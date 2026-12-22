package core

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestNotificationBoundaryIndexInitialSnapshotAndReplicaChanges(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	kv := chattoCore.storage.runtimeStateKV
	ctx := testContext(t)

	const (
		userID     = "U-boundary-index"
		roomID     = "R-boundary-index"
		threadRoot = "E-boundary-index"
	)
	readKey := notificationReadBoundaryKey(userID, roomID, threadRoot)
	initialRead := notificationReadBoundary{targetSequence: 23}
	if _, err := kv.Put(ctx, readKey, encodeNotificationReadBoundary(initialRead)); err != nil {
		t.Fatalf("seed read boundary: %v", err)
	}
	index := newNotificationBoundaryIndex(kv, testCoreLogger())
	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- index.run(runCtx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("index Run returned %v, want context.Canceled", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("notification boundary index did not stop")
		}
	})
	if err := index.waitReady(ctx); err != nil {
		t.Fatalf("wait for initial snapshot: %v", err)
	}
	if boundary, exists, err := index.readBoundary(ctx, userID, roomID, threadRoot); err != nil || !exists || boundary != initialRead {
		t.Fatalf("read boundary = (%+v, %v, %v), want (%+v, true, nil)", boundary, exists, err, initialRead)
	}

	updatedRead := notificationReadBoundary{targetSequence: 50}
	revision, err := kv.Put(ctx, readKey, encodeNotificationReadBoundary(updatedRead))
	if err != nil {
		t.Fatalf("update read boundary: %v", err)
	}
	if err := index.waitForRevision(ctx, readKey, revision); err != nil {
		t.Fatalf("wait for read boundary revision: %v", err)
	}
	select {
	case <-index.readChanges():
	case <-ctx.Done():
		t.Fatalf("wait for read change: %v", ctx.Err())
	}
	scopes, full := index.takeReadChanges()
	wantScope := notificationReadBoundaryScope{userID: userID, roomID: roomID, threadRootEventID: threadRoot}
	if full || len(scopes) != 1 || scopes[0] != wantScope {
		t.Fatalf("read changes = (%+v, %v), want ([%+v], false)", scopes, full, wantScope)
	}
	if err := index.resync(ctx); err != nil {
		t.Fatalf("resync index: %v", err)
	}
	select {
	case <-index.readChanges():
	case <-ctx.Done():
		t.Fatalf("wait for resync repair signal: %v", ctx.Err())
	}
	if scopes, full := index.takeReadChanges(); !full || len(scopes) != 0 {
		t.Fatalf("resync changes = (%+v, %v), want ([], true)", scopes, full)
	}
	if boundary, exists, err := index.readBoundary(ctx, userID, roomID, threadRoot); err != nil || !exists || boundary != updatedRead {
		t.Fatalf("resynced read boundary = (%+v, %v, %v), want (%+v, true, nil)", boundary, exists, err, updatedRead)
	}
}

func TestNotificationBoundaryIndexParsesOwnedKeys(t *testing.T) {
	if scope, ok := parseNotificationReadBoundaryKey("notification_read_boundary.U1.R1.E1"); !ok || scope != (notificationReadBoundaryScope{userID: "U1", roomID: "R1", threadRootEventID: "E1"}) {
		t.Fatalf("read key = (%+v, %v)", scope, ok)
	}
	for _, key := range []string{"notification_visibility_boundary.U1.R1", "notification_read_boundary.U1", "other.U1.R1"} {
		if _, ok := parseNotificationReadBoundaryKey(key); ok {
			t.Fatalf("read parser accepted %q", key)
		}
	}
}
