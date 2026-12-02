package sessions

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/chattocorp/chatto/authling/internal/config"
	"github.com/chattocorp/chatto/authling/internal/natsruntime"
	"github.com/chattocorp/chatto/authling/internal/storage"
	"github.com/chattocorp/chatto/pkg/datacrypto"
	"github.com/nats-io/nats.go/jetstream"
)

func TestSessionLifecycleAndEncryptedStorage(t *testing.T) {
	service, stores, cleanup := testService(t)
	defer cleanup()
	now := time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }

	token, created, err := service.Create(t.Context(), "acc_example")
	if err != nil {
		t.Fatal(err)
	}
	if !validToken(token) || created.AccountID != "acc_example" || created.ExpiresAt.Sub(created.CreatedAt) != AbsoluteLifetime {
		t.Fatalf("created session = %+v, token valid = %v", created, validToken(token))
	}
	entry, err := stores.RuntimeState.Get(t.Context(), service.sessionKey(token))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(entry.Value(), []byte("acc_example")) || bytes.Contains(entry.Value(), []byte(token)) {
		t.Fatal("runtime session record exposes account or bearer plaintext")
	}

	now = now.Add(10 * time.Minute)
	validated, err := service.Validate(t.Context(), token)
	if err != nil {
		t.Fatal(err)
	}
	if !validated.AuthenticatedAt.Equal(created.AuthenticatedAt) || !created.AuthenticatedAt.Equal(created.CreatedAt) {
		t.Fatal("session activity advanced authentication time")
	}
	if !validated.LastSeenAt.Equal(now) {
		t.Fatalf("last seen = %v, want %v", validated.LastSeenAt, now)
	}

	if err := service.Revoke(t.Context(), token); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Validate(t.Context(), token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("validate revoked session error = %v, want ErrNotFound", err)
	}
	if err := service.Revoke(t.Context(), token); err != nil {
		t.Fatalf("second revoke: %v", err)
	}
}

func TestSessionRemembersIdleBrowsersFor90DaysWithoutSliding(t *testing.T) {
	service, _, cleanup := testService(t)
	defer cleanup()
	started := time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC)
	now := started
	service.now = func() time.Time { return now }

	idleToken, _, err := service.Create(t.Context(), "acc_idle")
	if err != nil {
		t.Fatal(err)
	}
	now = started.Add(89 * 24 * time.Hour)
	if _, err := service.Validate(t.Context(), idleToken); err != nil {
		t.Fatalf("idle browser was not remembered: %v", err)
	}

	now = started
	absoluteToken, _, err := service.Create(t.Context(), "acc_absolute")
	if err != nil {
		t.Fatal(err)
	}
	for now = started.Add(30 * 24 * time.Hour); now.Before(started.Add(90 * 24 * time.Hour)); now = now.Add(30 * 24 * time.Hour) {
		if _, err := service.Validate(t.Context(), absoluteToken); err != nil {
			t.Fatalf("validate active session at %v: %v", now, err)
		}
	}
	now = started.Add(90 * 24 * time.Hour)
	if _, err := service.Validate(t.Context(), idleToken); !errors.Is(err, ErrNotFound) {
		t.Fatalf("idle session exceeded 90 days: %v", err)
	}
	if _, err := service.Validate(t.Context(), absoluteToken); !errors.Is(err, ErrNotFound) {
		t.Fatalf("absolute validation error = %v, want ErrNotFound", err)
	}
}

func TestInspectDoesNotExtendSessionActivity(t *testing.T) {
	service, _, cleanup := testService(t)
	defer cleanup()
	started := time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC)
	now := started
	service.now = func() time.Time { return now }
	token, _, err := service.Create(t.Context(), "acc_passive")
	if err != nil {
		t.Fatal(err)
	}
	now = started.Add(30 * time.Minute)
	inspected, err := service.Inspect(t.Context(), token)
	if err != nil {
		t.Fatal(err)
	}
	if !inspected.LastSeenAt.Equal(started) {
		t.Fatalf("passive inspection changed last seen to %v", inspected.LastSeenAt)
	}
	now = started.Add(AbsoluteLifetime)
	if _, err := service.Inspect(t.Context(), token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("idle passive inspection error = %v, want ErrNotFound", err)
	}
}

func TestSessionRejectsForgedTokensWithoutKVLookup(t *testing.T) {
	service, _, cleanup := testService(t)
	defer cleanup()
	for _, token := range []string{"", "not-base64!", "c2hvcnQ"} {
		if _, err := service.Validate(t.Context(), token); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Validate(%q) error = %v, want ErrNotFound", token, err)
		}
	}
}

func TestSessionRejectsAnOlderAuthenticationVersion(t *testing.T) {
	service, _, cleanup := testService(t)
	defer cleanup()
	version := uint64(3)
	service.authenticationVersion = func(ctx context.Context, accountID string) (uint64, bool, error) {
		return version, accountID == "acc_versioned", nil
	}
	token, created, err := service.Create(t.Context(), "acc_versioned")
	if err != nil {
		t.Fatal(err)
	}
	if created.AuthenticationVersion != version {
		t.Fatalf("authentication version = %d, want %d", created.AuthenticationVersion, version)
	}
	version++
	if _, err := service.Validate(t.Context(), token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("validate older authentication version error = %v, want ErrNotFound", err)
	}
}

func TestGenerationBoundSessionDoesNotUpgradeAcrossCredentialChange(t *testing.T) {
	service, _, cleanup := testService(t)
	defer cleanup()
	version := uint64(4)
	service.authenticationVersion = func(ctx context.Context, accountID string) (uint64, bool, error) {
		return version, accountID == "acc_generation_bound", nil
	}
	if _, created, err := service.CreateAtAuthenticationVersion(t.Context(), "acc_generation_bound", version, time.Now()); err != nil {
		t.Fatal(err)
	} else if created.AuthenticationVersion != version {
		t.Fatalf("authentication version = %d, want %d", created.AuthenticationVersion, version)
	}
	version++
	if _, _, err := service.CreateAtAuthenticationVersion(t.Context(), "acc_generation_bound", version-1, time.Now()); err == nil {
		t.Fatal("generation-bound session silently upgraded across credential change")
	}
}

func TestGenerationBoundSessionRemovesRecordWhenVersionChangesAfterStore(t *testing.T) {
	service, stores, cleanup := testService(t)
	defer cleanup()
	const expected = uint64(7)
	var resolutions int
	service.authenticationVersion = func(ctx context.Context, accountID string) (uint64, bool, error) {
		resolutions++
		if resolutions == 1 {
			return expected, accountID == "acc_post_store_race", nil
		}
		return expected + 1, accountID == "acc_post_store_race", nil
	}
	if _, _, err := service.CreateAtAuthenticationVersion(t.Context(), "acc_post_store_race", expected, time.Now()); err == nil {
		t.Fatal("generation-bound session survived a post-store credential change")
	}
	keys, err := stores.RuntimeState.Keys(t.Context())
	if err != nil && !errors.Is(err, jetstream.ErrNoKeysFound) {
		t.Fatal(err)
	}
	if len(keys) != 0 {
		t.Fatalf("runtime session keys after rejected creation = %v, want none", keys)
	}
}

func TestSessionInventoryListsOnlyTheAccountsSessionsAndRebuildsAfterRestart(t *testing.T) {
	first, stores, key, cleanup := testInventoryService(t)
	defer cleanup()
	stopFirst := startTestInventory(t, first)

	for range 2 {
		if _, _, err := first.Create(t.Context(), "acc_owner"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := first.Create(t.Context(), "acc_foreign"); err != nil {
		t.Fatal(err)
	}
	owner, err := first.List(t.Context(), "acc_owner")
	if err != nil || len(owner) != 2 {
		t.Fatalf("owner sessions = %+v, %v, want two", owner, err)
	}
	if owner[0].LastSeenAt.Before(owner[1].LastSeenAt) {
		t.Fatalf("owner sessions = %+v, want most recently active first", owner)
	}
	if foreign, err := first.List(t.Context(), "acc_foreign"); err != nil || len(foreign) != 1 {
		t.Fatalf("foreign sessions = %+v, %v, want one", foreign, err)
	}
	if none, err := first.List(t.Context(), "acc_unknown"); err != nil || len(none) != 0 {
		t.Fatalf("unknown account sessions = %+v, %v, want none", none, err)
	}
	if _, err := first.List(t.Context(), " "); !errors.Is(err, ErrNotFound) {
		t.Fatalf("blank account error = %v, want ErrNotFound", err)
	}
	stopFirst()

	restarted := New(stores.RuntimeState, key, nil)
	stopRestarted := startTestInventory(t, restarted)
	defer stopRestarted()
	if afterRestart, err := restarted.List(t.Context(), "acc_owner"); err != nil || len(afterRestart) != 2 {
		t.Fatalf("restarted inventory sessions = %+v, %v, want two", afterRestart, err)
	}
}

func TestSessionInventoryOmitsMalformedAndStaleAuthenticationVersions(t *testing.T) {
	service, stores, _, cleanup := testInventoryService(t)
	defer cleanup()
	version := uint64(1)
	service.authenticationVersion = func(ctx context.Context, accountID string) (uint64, bool, error) {
		return version, accountID == "acc_filtered", nil
	}
	if _, err := stores.RuntimeState.Put(t.Context(), "session.malformed", []byte("not encrypted session state")); err != nil {
		t.Fatal(err)
	}
	stopInventory := startTestInventory(t, service)
	defer stopInventory()

	staleToken, _, err := service.Create(t.Context(), "acc_filtered")
	if err != nil {
		t.Fatal(err)
	}
	version++
	_, _, err = service.Create(t.Context(), "acc_filtered")
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := service.List(t.Context(), "acc_filtered")
	if err != nil || len(sessions) != 1 {
		t.Fatalf("filtered sessions = %+v, %v, want only current generation", sessions, err)
	}
	if _, err := service.Validate(t.Context(), staleToken); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale session validation error = %v, want ErrNotFound", err)
	}
}

func TestSessionInventoryRemovesRuntimeTTLExpirations(t *testing.T) {
	service, stores, _, cleanup := testInventoryService(t)
	defer cleanup()
	stopInventory := startTestInventory(t, service)
	defer stopInventory()

	_, current, err := service.Create(t.Context(), "acc_expiry")
	if err != nil {
		t.Fatal(err)
	}
	expiringToken := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{7}, tokenBytes))
	expiringKey := service.sessionKey(expiringToken)
	expiringState := current
	expiringState.LastSeenAt = current.CreatedAt.Add(time.Nanosecond)
	data, err := service.seal(expiringKey, expiringState)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stores.RuntimeState.Create(t.Context(), expiringKey, data, jetstream.KeyTTL(time.Second)); err != nil {
		t.Fatal(err)
	}

	deadline, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	waitForCount := func(want int) {
		t.Helper()
		for {
			sessions, listErr := service.List(deadline, "acc_expiry")
			if listErr == nil && len(sessions) == want {
				return
			}
			select {
			case <-deadline.Done():
				t.Fatalf("session count did not reach %d: sessions=%+v error=%v", want, sessions, listErr)
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	waitForCount(2)
	waitForCount(1)
}

func TestSessionInventoryReflectsWritesFromAnotherService(t *testing.T) {
	indexed, stores, key, cleanup := testInventoryService(t)
	defer cleanup()
	stopInventory := startTestInventory(t, indexed)
	defer stopInventory()
	writer := New(stores.RuntimeState, key, nil)

	currentToken, _, err := writer.Create(t.Context(), "acc_replicated")
	if err != nil {
		t.Fatal(err)
	}
	deadline, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		sessions, listErr := indexed.List(deadline, "acc_replicated")
		if listErr == nil && len(sessions) == 1 {
			break
		}
		select {
		case <-deadline.Done():
			t.Fatalf("replicated create did not reach inventory: %v", deadline.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := writer.Revoke(t.Context(), currentToken); err != nil {
		t.Fatal(err)
	}
	for {
		sessions, listErr := indexed.List(deadline, "acc_replicated")
		if listErr == nil && len(sessions) == 0 {
			break
		}
		select {
		case <-deadline.Done():
			t.Fatalf("replicated revoke did not reach inventory: %v", deadline.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func testInventoryService(t *testing.T) (*Service, storage.Stores, []byte, func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	connection, err := natsruntime.Open(ctx, config.NATSConfig{Embedded: config.EmbeddedNATSConfig{Enabled: true, DataDir: t.TempDir()}})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	js, err := jetstream.New(connection.NATS)
	if err != nil {
		cancel()
		connection.Close()
		t.Fatal(err)
	}
	stores, err := storage.OpenStores(ctx, js, 1)
	if err != nil {
		cancel()
		connection.Close()
		t.Fatal(err)
	}
	key, err := datacrypto.GenerateKey()
	if err != nil {
		cancel()
		connection.Close()
		t.Fatal(err)
	}
	service := New(stores.RuntimeState, key, nil)
	return service, stores, key, func() {
		clear(key)
		cancel()
		if err := connection.Close(); err != nil {
			t.Errorf("close NATS: %v", err)
		}
	}
}

func startTestInventory(t *testing.T, service *Service) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	runErrors := make(chan error, 1)
	go func() { runErrors <- service.RunInventory(ctx) }()
	readyContext, readyCancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer readyCancel()
	if err := service.WaitForInventoryStartup(readyContext); err != nil {
		cancel()
		<-runErrors
		t.Fatalf("wait for inventory startup: %v", err)
	}
	stopped := false
	return func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case err := <-runErrors:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("inventory shutdown error = %v, want context cancellation", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("session inventory did not stop")
		}
	}
}

func testService(t *testing.T) (*Service, storage.Stores, func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	connection, err := natsruntime.Open(ctx, config.NATSConfig{Embedded: config.EmbeddedNATSConfig{Enabled: true, DataDir: t.TempDir()}})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	js, err := jetstream.New(connection.NATS)
	if err != nil {
		cancel()
		connection.Close()
		t.Fatal(err)
	}
	stores, err := storage.OpenStores(ctx, js, 1)
	if err != nil {
		cancel()
		connection.Close()
		t.Fatal(err)
	}
	key, err := datacrypto.GenerateKey()
	if err != nil {
		cancel()
		connection.Close()
		t.Fatal(err)
	}
	service := New(stores.RuntimeState, key, nil)
	clear(key)
	return service, stores, func() {
		cancel()
		if err := connection.Close(); err != nil {
			t.Errorf("close NATS: %v", err)
		}
	}
}

func TestSessionRejectsInvalidAuthenticationTime(t *testing.T) {
	service, _, cleanup := testService(t)
	defer cleanup()
	service.authenticationVersion = func(context.Context, string) (uint64, bool, error) { return 1, true, nil }
	now := time.Now().UTC()
	service.now = func() time.Time { return now }
	for _, at := range []time.Time{{}, now.Add(time.Nanosecond)} {
		if _, _, err := service.CreateAtAuthenticationVersion(t.Context(), "acc_invalid_time", 1, at); err == nil {
			t.Fatal("accepted invalid authentication time")
		}
	}
}

func TestSessionStorageOutageDeniesAccessWithoutRevokingRecord(t *testing.T) {
	service, stores, cleanup := testService(t)
	defer cleanup()
	token, _, err := service.Create(t.Context(), "acc_outage")
	if err != nil {
		t.Fatal(err)
	}
	outage := errors.New("injected account storage outage")
	service.authenticationVersion = func(context.Context, string) (uint64, bool, error) { return 0, false, outage }
	if _, err := service.Validate(t.Context(), token); !errors.Is(err, outage) {
		t.Fatalf("validate outage: %v", err)
	}
	if _, err := stores.RuntimeState.Get(t.Context(), service.sessionKey(token)); err != nil {
		t.Fatal("outage revoked valid record", err)
	}
}
