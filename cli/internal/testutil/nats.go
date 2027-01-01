package testutil

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/natsresources"
	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

var (
	sharedNATSMu     sync.Mutex
	sharedNATSOnce   sync.Once
	sharedNATSServer *server.Server
	sharedNATSStore  string
	sharedNATSErr    error
)

// StartNATS starts an embedded JetStream-enabled NATS server for tests and
// connects to it in-process. It intentionally does not open a TCP listener.
func StartNATS(t testing.TB) (*server.Server, *nats.Conn) {
	t.Helper()

	ns, err := server.NewServer(&server.Options{
		JetStream:  true,
		DontListen: true,
		StoreDir:   newStoreDir(t, ephemeralStoreRoot()),
		NoSigs:     true,
	})
	if err != nil {
		t.Fatalf("Failed to create NATS server: %v", err)
	}

	ns.Start()
	if !ns.ReadyForConnections(5 * time.Second) {
		t.Fatal("NATS server not ready")
	}

	nc, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(ns))
	if err != nil {
		t.Fatalf("Failed to connect to NATS: %v", err)
	}

	t.Cleanup(func() {
		// A shutdown writes the state of every stream and consumer to disk.
		// With the resources of a complete core, this write takes most of
		// the teardown time of a test. The store directory is removed after
		// the shutdown, so delete the streams first. The shutdown then has
		// nothing to write.
		deleteAllStreams(ns, nc)
		nc.Close()
		ns.Shutdown()
		ns.WaitForShutdown()
	})

	return ns, nc
}

// deleteAllStreams deletes every stream of the connection's account, with
// its consumers. It does nothing when the test has already stopped the server
// or closed the connection. It ignores errors, because the caller removes the
// store directory afterwards.
func deleteAllStreams(ns *server.Server, nc *nats.Conn) {
	if !ns.Running() || !nc.IsConnected() {
		return
	}
	js, err := jetstream.New(nc)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var names []string
	for name := range js.StreamNames(ctx).Name() {
		names = append(names, name)
	}
	for _, name := range names {
		_ = js.DeleteStream(ctx, name)
	}
}

// StoreDir returns a new temporary JetStream store directory for one test.
// Unlike t.TempDir, its cleanup retries the removal. nats-server can still
// write consumer state after Shutdown returns: a consumer store does not wait
// for a flush in progress when its state is not dirty. A single removal then
// fails with "directory not empty".
func StoreDir(t testing.TB) string {
	t.Helper()

	return newStoreDir(t, "")
}

func newStoreDir(t testing.TB, root string) string {
	t.Helper()

	dir, err := os.MkdirTemp(root, "chatto-nats-*")
	if err != nil && root != "" {
		// The preferred mount can be missing or not writable.
		dir, err = os.MkdirTemp("", "chatto-nats-*")
	}
	if err != nil {
		t.Fatalf("create JetStream store directory: %v", err)
	}
	t.Cleanup(func() {
		deadline := time.Now().Add(5 * time.Second)
		for {
			err := os.RemoveAll(dir)
			if err == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Errorf("remove JetStream store directory: %v", err)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
	return dir
}

// StartSharedNATS returns a fresh in-process connection to a package-shared
// embedded NATS server. It removes Chatto's known JetStream resources before
// returning so callers can create a fresh ChattoCore without paying per-test
// server startup cost.
//
// This helper assumes package tests are not marked t.Parallel. It is intended
// for integration-style test helpers that already serialize access through Go's
// default test runner.
func StartSharedNATS(t testing.TB) (*server.Server, *nats.Conn) {
	t.Helper()

	ns := sharedNATS(t)
	nc, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(ns))
	if err != nil {
		t.Fatalf("Failed to connect to shared NATS: %v", err)
	}
	t.Cleanup(nc.Close)

	ResetChattoJetStream(t, ns, nc)

	return ns, nc
}

// ShutdownSharedNATS stops the package-shared embedded server and removes its
// JetStream store directory. Packages that use StartSharedNATS should call this
// from TestMain after m.Run so the store survives for the whole package test
// process but does not leak under the system temp directory.
func ShutdownSharedNATS() {
	sharedNATSMu.Lock()
	defer sharedNATSMu.Unlock()

	if sharedNATSServer != nil {
		sharedNATSServer.Shutdown()
		sharedNATSServer.WaitForShutdown()
		sharedNATSServer = nil
	}
	if sharedNATSStore != "" {
		_ = os.RemoveAll(sharedNATSStore)
		sharedNATSStore = ""
	}
	sharedNATSErr = nil
	sharedNATSOnce = sync.Once{}
}

// ResetChattoJetStream deletes every current Chatto resource in the
// natsresources registry. It deliberately targets those names rather than
// deleting every stream in the account, so ad-hoc test streams remain opt-in.
//
// nats-server moves a deleted stream's directory to a "."-prefixed name and
// removes it in the background. If an earlier removal of that name is still
// in progress, the move fails, the server ignores the error, and the old
// message blocks stay in place. A stream created later with the same name
// then recovers the old messages. Thus, the reset also removes both
// directories itself before it returns.
func ResetChattoJetStream(t testing.TB, ns *server.Server, nc *nats.Conn) {
	t.Helper()

	sharedNATSMu.Lock()
	defer sharedNATSMu.Unlock()

	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("create JetStream context: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	for _, resource := range natsresources.Current() {
		var err error
		switch resource.Kind {
		case natsresources.KindKeyValue:
			err = js.DeleteKeyValue(ctx, resource.Name)
		case natsresources.KindObjectStore:
			err = js.DeleteObjectStore(ctx, resource.Name)
		default:
			err = js.DeleteStream(ctx, resource.Name)
		}
		if err != nil && !errors.Is(err, jetstream.ErrBucketNotFound) && !errors.Is(err, jetstream.ErrStreamNotFound) {
			t.Fatalf("delete %s: %v", resource.Name, err)
		}
	}

	if err := nc.FlushTimeout(2 * time.Second); err != nil {
		t.Fatalf("flush after JetStream reset: %v", err)
	}
	removeDeletedStreamDirectories(t, ns)
}

// removeDeletedStreamDirectories removes the directories of every deleted
// Chatto stream in every account.
func removeDeletedStreamDirectories(t testing.TB, ns *server.Server) {
	t.Helper()

	accounts, err := filepath.Glob(filepath.Join(ns.JetStreamConfig().StoreDir, "*", "streams"))
	if err != nil {
		t.Fatalf("find JetStream stream directories: %v", err)
	}
	for _, streams := range accounts {
		for _, resource := range natsresources.Current() {
			for _, dir := range []string{resource.StreamName(), "." + resource.StreamName()} {
				// The server can remove the same directory at the same time;
				// os.RemoveAll then still succeeds.
				if err := os.RemoveAll(filepath.Join(streams, dir)); err != nil {
					t.Fatalf("remove deleted stream directory %s: %v", dir, err)
				}
			}
		}
	}
}

// WaitForValue reads from ch until match accepts a value or timeout expires.
func WaitForValue[T any](t testing.TB, ch <-chan T, timeout time.Duration, description string, match func(T) bool) T {
	t.Helper()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	var zero T
	for {
		select {
		case value, ok := <-ch:
			if !ok {
				t.Fatalf("channel closed while waiting for %s", description)
			}
			if match(value) {
				return value
			}
		case <-timer.C:
			t.Fatalf("timeout waiting for %s", description)
			return zero
		}
	}
}

func sharedNATS(t testing.TB) *server.Server {
	t.Helper()

	sharedNATSOnce.Do(func() {
		storeDir, err := os.MkdirTemp("", "chatto-shared-nats-*")
		if err != nil {
			sharedNATSErr = err
			return
		}
		sharedNATSStore = storeDir

		sharedNATSServer, sharedNATSErr = server.NewServer(&server.Options{
			JetStream:  true,
			DontListen: true,
			StoreDir:   storeDir,
			NoSigs:     true,
		})
		if sharedNATSErr != nil {
			return
		}

		sharedNATSServer.Start()
		if !sharedNATSServer.ReadyForConnections(5 * time.Second) {
			sharedNATSErr = errors.New("shared NATS server not ready")
		}
	})

	if sharedNATSErr != nil {
		t.Fatalf("Failed to create shared NATS server: %v", sharedNATSErr)
	}

	return sharedNATSServer
}

// FailOrderedConsumer injects a client error when a projector starts its
// consumer. The caller's context and the underlying connection stay live.
func FailOrderedConsumer(js jetstream.JetStream, err error) jetstream.JetStream {
	return failingConsumerJS{js, err}
}

type failingConsumerJS struct {
	jetstream.JetStream
	err error
}

func (js failingConsumerJS) Stream(ctx context.Context, name string) (jetstream.Stream, error) {
	stream, err := js.JetStream.Stream(ctx, name)
	if err != nil {
		return nil, err
	}
	return failingConsumerStream{stream, js.err}, nil
}

type failingConsumerStream struct {
	jetstream.Stream
	err error
}

func (s failingConsumerStream) OrderedConsumer(context.Context, jetstream.OrderedConsumerConfig) (jetstream.Consumer, error) {
	return nil, s.err
}
