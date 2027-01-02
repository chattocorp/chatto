package bleve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/log"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/dekstore"
	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/kms"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	searchv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/search/v1"
	"github.com/chattocorp/chatto/cli/internal/runtimeunit"
	"github.com/chattocorp/chatto/cli/internal/search"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

type synchronizedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *synchronizedBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(data)
}

func (b *synchronizedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

func TestUnitReportsCanceledConsumerWithLiveParent(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	js, err := jetstream.New(nc)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err = js.CreateStream(ctx, jetstream.StreamConfig{
		Name: "EVT", Subjects: []string{"evt.>"},
		Metadata: map[string]string{evtstream.IdentityMetadataKey: "evt-incarnation-v1:dddddddddddddddddddddddddddddddd"},
	})
	require.NoError(t, err)
	failure := fmt.Errorf("consumer request: %w", context.Canceled)
	env := runtimeunit.Env{NC: nc, JS: testutil.FailOrderedConsumer(js, failure), Logger: log.New(io.Discard)}
	for _, bucket := range []string{"ENCRYPTION_KEYS", "RUNTIME_STATE"} {
		_, err = js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: bucket})
		require.NoError(t, err)
	}
	env.Config.SearchProvider.Directory = t.TempDir() + "/index"

	require.ErrorIs(t, (Unit{}).Run(ctx, env), failure)
	require.NoError(t, ctx.Err())
}

func TestUnitName(t *testing.T) {
	require.Equal(t, "search.BleveProvider", (Unit{}).Name())
}

func TestUnitReplaysEVTAndServesNATSContract(t *testing.T) {
	t.Run("default", func(t *testing.T) { checkUnitReplay(t, "") })
	t.Run("file", func(t *testing.T) {
		path := t.TempDir() + "/root"
		key, err := encryption.GenerateKey()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, key, 0600))
		checkUnitReplay(t, path)
	})
}

func checkUnitReplay(t *testing.T, rootFile string) {
	_, nc := testutil.StartNATS(t)
	js, err := jetstream.New(nc)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	stream, err := js.CreateStream(ctx, jetstream.StreamConfig{
		Name: "EVT", Subjects: []string{"evt.>"}, Storage: jetstream.MemoryStorage,
		Metadata: map[string]string{evtstream.IdentityMetadataKey: "evt-incarnation-v1:cccccccccccccccccccccccccccccccc"},
	})
	require.NoError(t, err)
	encryptionBucket, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "ENCRYPTION_KEYS", Storage: jetstream.MemoryStorage})
	require.NoError(t, err)
	runtimeStateBucket, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "RUNTIME_STATE", Storage: jetstream.MemoryStorage})
	require.NoError(t, err)
	encryptionKeys, err := jetstreamutil.NewKeyValue(js, encryptionBucket)
	require.NoError(t, err)
	runtimeState, err := jetstreamutil.NewKeyValue(js, runtimeStateBucket)
	require.NoError(t, err)
	keys, err := kms.NewProviders(ctx, encryptionKeys, log.New(io.Discard), rootFile)
	require.NoError(t, err)
	keyStore := keys.Wrapper
	wrappingKeyRef, err := keyStore.CreateKey(ctx, "U1")
	require.NoError(t, err)
	contentKey, err := encryption.GenerateKey()
	require.NoError(t, err)
	wrapped, err := keyStore.WrapContentKey(ctx, wrappingKeyRef, contentKey, encryption.UserDEKAAD("U1", evtv1.UserDEKPurpose_USER_DEK_PURPOSE_MESSAGE_BODY, 1))
	require.NoError(t, err)
	contentKeyRef := "dek.integration"
	storedDEK, err := proto.Marshal(&runtimestatev1.UserDataEncryptionKey{
		EncryptedContentKey: wrapped.EncryptedContentKey,
		ContentKeyNonce:     wrapped.Nonce,
		WrappingAlgorithm:   wrapped.Algorithm,
		WrappingKeyRef:      wrappingKeyRef,
		WrappingMetadata:    wrapped.Metadata,
	})
	require.NoError(t, err)
	_, err = runtimeState.Create(ctx, contentKeyRef, storedDEK)
	require.NoError(t, err)

	publisher := evtstream.NewPublisher(js, stream, log.New(io.Discard))
	_, err = publisher.AppendEventually(ctx, evtstream.UserAggregate("U1").Subject(evtstream.EventUserDEKGenerated), &evtv1.Event{
		Id: "D1", ActorId: "U1", CreatedAt: timestamppb.Now(),
		Event: &evtv1.Event_UserDekGenerated{UserDekGenerated: &evtv1.UserDEKGeneratedEvent{
			UserId: "U1", Purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_MESSAGE_BODY,
			Epoch: 1, ContentKeyRef: contentKeyRef, WrappingKeyRef: wrappingKeyRef,
		}},
	})
	require.NoError(t, err)
	createdAt := timestamppb.Now()
	encrypted, err := encryption.EncryptWithContentKey(contentKey, []byte("search contract integration"), encryption.MessageBodyAAD("M1", "B1", "R1", "U1", 1))
	require.NoError(t, err)
	_, err = publisher.AppendEventually(ctx, evtstream.RoomAggregate("R1").Subject(evtstream.EventMessageBody), &evtv1.Event{
		Id: "B1", ActorId: "U1", CreatedAt: createdAt,
		Event: &evtv1.Event_MessageBody{MessageBody: &evtv1.MessageBodyEvent{
			RoomId: "R1", EventId: "M1", Body: &evtv1.MessageBody{
				AuthorId: "U1", CreatedAt: createdAt, BodyEventId: "B1",
				EncryptionVersion: encryption.EnvelopeVersionV2, ContentKeyEpoch: 1,
				EncryptedBody: encrypted.Ciphertext, EncryptionNonce: encrypted.Nonce,
			},
		}},
	})
	require.NoError(t, err)
	_, err = publisher.AppendEventually(ctx, evtstream.RoomAggregate("R1").Subject(evtstream.EventMessagePosted), &evtv1.Event{
		Id: "M1", ActorId: "U1", CreatedAt: createdAt,
		Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1"}},
	})
	require.NoError(t, err)

	var unitLogs synchronizedBuffer
	unitLogger := log.New(&unitLogs)
	unitLogger.SetFormatter(log.JSONFormatter)
	indexDirectory := t.TempDir() + "/index"
	unitConfig := config.ChattoConfig{Core: config.CoreConfig{RootKeyFile: rootFile}, SearchProvider: config.SearchProviderConfig{Directory: indexDirectory, Languages: []string{}}}
	var stopUnit context.CancelFunc
	var done chan error
	startUnit := func() {
		unitContext, cancelUnit := context.WithCancel(context.Background())
		stopUnit = cancelUnit
		done = make(chan error, 1)
		go func() {
			done <- (Unit{}).Run(unitContext, runtimeunit.Env{
				Config: unitConfig,
				NC:     nc, JS: js, Logger: unitLogger, Version: "test",
			})
		}()
	}
	stopActiveUnit := func() {
		if stopUnit == nil {
			return
		}
		stopUnit()
		require.NoError(t, <-done)
		stopUnit = nil
		done = nil
	}
	t.Cleanup(stopActiveUnit)
	if rootFile != "" {
		original, err := os.ReadFile(rootFile)
		require.NoError(t, err)
		wrong, err := encryption.GenerateKey()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(rootFile, wrong, 0600))
		probe, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = (Unit{}).Run(probe, runtimeunit.Env{Config: unitConfig, NC: nc, JS: js, Logger: unitLogger})
		cancel()
		require.ErrorContains(t, err, "does not authenticate")
		require.NotContains(t, err.Error(), rootFile)
		require.NoError(t, os.WriteFile(rootFile, original, 0600))
	}
	started := time.Now()
	startUnit()

	client := search.NewClient(nc)
	var response *searchv1.QueryResponse
	for ctx.Err() == nil {
		response, err = client.Query(ctx, &searchv1.QueryRequest{
			RequiredTerms: []string{"integration"}, Order: searchv1.SearchOrder_SEARCH_ORDER_RELEVANCE, PageSize: 10,
		})
		if err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	require.NoError(t, err)
	require.Equal(t, []string{"M1"}, hitIDs(response))
	t.Logf("cold index to first hit %v", time.Since(started))
	// Match the operator wrapper's JSON readiness marker, not the human log text.
	require.Eventually(t, func() bool {
		return strings.Contains(unitLogs.String(), `"stage":"service_ready"`)
	}, time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool {
		return strings.Contains(unitLogs.String(), "Projection startup complete")
	}, time.Second, 10*time.Millisecond)
	logged := unitLogs.String()
	require.NotContains(t, logged, "Starting bundled search provider")
	require.NotContains(t, logged, "Search index opened")
	require.NotContains(t, logged, "Search provider service registered")
	require.Contains(t, logged, "Projection startup complete")
	require.Contains(t, logged, `"projection":"message_search"`)

	stopActiveUnit()
	unrelatedAck, err := js.Publish(ctx, "evt.unrelated.integration", []byte{0xff})
	require.NoError(t, err)
	streamInfo, err := stream.Info(ctx)
	require.NoError(t, err)
	legacyProjection, err := NewProjection(
		indexDirectory,
		unitConfig.SearchProvider.LanguagesOrDefault(),
		keyStore,
		keys.Legacy,
		dekstore.New(runtimeState, unitLogger),
		unitLogger,
	)
	require.NoError(t, err)
	checkpoint, err := legacyProjection.RestoreCheckpoint(ctx, events.ProjectionCheckpointRequest{
		ProjectionKey:  "message_search",
		ContractID:     legacyProjection.CheckpointContractID(),
		StreamName:     streamInfo.Config.Name,
		StreamIdentity: streamInfo.Config.Metadata[evtstream.IdentityMetadataKey],
		FirstSequence:  streamInfo.State.FirstSeq,
		LastSequence:   streamInfo.State.LastSeq,
	})
	require.NoError(t, err)
	require.Less(t, checkpoint.CutoffSequence, unrelatedAck.Sequence)
	// Simulate the previous broad projection filters, which atomically recorded
	// irrelevant EVT positions even though they did not change the search index.
	require.NoError(t, legacyProjection.Apply(&evtv1.Event{Id: "ignored-legacy-event"}, unrelatedAck.Sequence))
	require.NoError(t, legacyProjection.Close())

	startUnit()
	response = nil
	for ctx.Err() == nil {
		response, err = client.Query(ctx, &searchv1.QueryRequest{
			RequiredTerms: []string{"integration"}, Order: searchv1.SearchOrder_SEARCH_ORDER_RELEVANCE, PageSize: 10,
		})
		if err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	require.NoError(t, err)
	require.Equal(t, []string{"M1"}, hitIDs(response))
	status, err := client.GetStatus(ctx)
	require.NoError(t, err)
	require.Equal(t, searchv1.ProviderState_PROVIDER_STATE_READY, status.GetState())
	require.Eventually(t, func() bool {
		return strings.Contains(unitLogs.String(), `"restore":"checkpoint"`)
	}, time.Second, 10*time.Millisecond)

	// Upgrade an on-disk v10 checkpoint through the real startup/replay path.
	// Remove its message to prove the new result comes from EVT, not old state.
	stopActiveUnit()
	legacyProjection, err = NewProjection(indexDirectory, unitConfig.SearchProvider.LanguagesOrDefault(), keyStore, keys.Legacy, dekstore.New(runtimeState, unitLogger), unitLogger)
	require.NoError(t, err)
	data, err := legacyProjection.index.GetInternal([]byte(checkpointInternalKey))
	require.NoError(t, err)
	var oldCheckpoint checkpointRecord
	require.NoError(t, json.Unmarshal(data, &oldCheckpoint))
	oldCheckpoint.ContractID = languageCheckpointContractIDForBase("bleve-message-index-v10", legacyProjection.languages)
	data, err = json.Marshal(oldCheckpoint)
	require.NoError(t, err)
	require.NoError(t, legacyProjection.index.SetInternal([]byte(checkpointInternalKey), data))
	require.NoError(t, legacyProjection.index.Delete(messageDocumentID("M1")))
	require.NoError(t, legacyProjection.Close())
	startUnit()
	require.Eventually(t, func() bool {
		response, err = client.Query(ctx, &searchv1.QueryRequest{
			RequiredTerms: []string{"integration"}, ThreadRootIds: []string{"M1"},
			Order: searchv1.SearchOrder_SEARCH_ORDER_RELEVANCE, PageSize: 10,
		})
		return err == nil && len(response.Hits) == 1
	}, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, []string{"M1"}, hitIDs(response))
	require.Contains(t, unitLogs.String(), "Search index format changed; rebuilding from EVT")
}

func TestUnitFailsClosedWhenCheckpointPrecedesRetainedEVT(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	js, err := jetstream.New(nc)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	stream, err := js.CreateStream(ctx, jetstream.StreamConfig{
		Name: "EVT", Subjects: []string{"evt.>"}, Storage: jetstream.MemoryStorage,
		Metadata: map[string]string{evtstream.IdentityMetadataKey: "evt-incarnation-v1:dddddddddddddddddddddddddddddddd"},
	})
	require.NoError(t, err)
	encryptionBucket, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "ENCRYPTION_KEYS", Storage: jetstream.MemoryStorage})
	require.NoError(t, err)
	runtimeStateBucket, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "RUNTIME_STATE", Storage: jetstream.MemoryStorage})
	require.NoError(t, err)
	encryptionKeys, err := jetstreamutil.NewKeyValue(js, encryptionBucket)
	require.NoError(t, err)
	runtimeState, err := jetstreamutil.NewKeyValue(js, runtimeStateBucket)
	require.NoError(t, err)
	var unitLogs synchronizedBuffer
	logger := log.New(&unitLogs)
	logger.SetFormatter(log.JSONFormatter)
	keys, err := kms.NewProviders(ctx, encryptionKeys, logger, "")
	require.NoError(t, err)

	retraction := &evtv1.Event{
		Id: "E1", ActorId: "U1", CreatedAt: timestamppb.Now(),
		Event: &evtv1.Event_MessageRetracted{MessageRetracted: &evtv1.MessageRetractedEvent{RoomId: "R1", EventId: "M1"}},
	}
	payload, err := proto.Marshal(retraction)
	require.NoError(t, err)
	var sequences []uint64
	for range 3 {
		ack, publishErr := js.Publish(ctx, evtstream.RoomAggregate("R1").Subject(evtstream.EventMessageRetracted), payload)
		require.NoError(t, publishErr)
		sequences = append(sequences, ack.Sequence)
	}

	unitConfig := config.ChattoConfig{SearchProvider: config.SearchProviderConfig{
		Directory: t.TempDir() + "/index",
		Languages: []string{},
	}}
	projection, err := NewProjection(
		unitConfig.SearchProvider.Directory,
		unitConfig.SearchProvider.LanguagesOrDefault(),
		keys.Wrapper,
		keys.Legacy,
		dekstore.New(runtimeState, logger),
		logger,
	)
	require.NoError(t, err)
	streamInfo, err := stream.Info(ctx)
	require.NoError(t, err)
	_, err = projection.RestoreCheckpoint(ctx, events.ProjectionCheckpointRequest{
		ProjectionKey:  "message_search",
		ContractID:     projection.CheckpointContractID(),
		StreamName:     streamInfo.Config.Name,
		StreamIdentity: streamInfo.Config.Metadata[evtstream.IdentityMetadataKey],
		FirstSequence:  streamInfo.State.FirstSeq,
		LastSequence:   streamInfo.State.LastSeq,
	})
	require.NoError(t, err)
	require.NoError(t, projection.Apply(retraction, sequences[0]))
	require.NoError(t, projection.Close())
	require.NoError(t, stream.Purge(ctx, jetstream.WithPurgeSequence(sequences[2])))

	startupResult := make(chan error, 1)
	releaseStartupFailure := make(chan struct{})
	unit := Unit{startupResultHook: func(err error) {
		startupResult <- err
		<-releaseStartupFailure
	}}
	unitContext, stopUnit := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- unit.Run(unitContext, runtimeunit.Env{
			Config: unitConfig,
			NC:     nc, JS: js, Logger: logger, Version: "test",
		})
	}()
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseStartupFailure) }) }
	finished := false
	t.Cleanup(func() {
		release()
		stopUnit()
		if !finished {
			<-done
		}
	})

	startupErr := <-startupResult
	require.ErrorContains(t, startupErr, "behind retained stream start")
	client := search.NewClient(nc)
	status, err := client.GetStatus(ctx)
	require.NoError(t, err)
	require.Equal(t, searchv1.ProviderState_PROVIDER_STATE_UNAVAILABLE, status.GetState())
	_, err = client.Query(ctx, &searchv1.QueryRequest{
		RequiredTerms: []string{"anything"}, Order: searchv1.SearchOrder_SEARCH_ORDER_RELEVANCE, PageSize: 10,
	})
	require.ErrorIs(t, err, search.ErrUnavailable)

	release()
	unitErr := <-done
	finished = true
	require.ErrorContains(t, unitErr, "behind retained stream start")
	require.ErrorContains(t, unitErr, "move or delete")
	require.NotContains(t, unitLogs.String(), `"stage":"service_ready"`)
	afterContext, cancelAfter := context.WithTimeout(context.Background(), time.Second)
	defer cancelAfter()
	_, err = client.GetStatus(afterContext)
	require.True(t, errors.Is(err, search.ErrUnavailable), "GetStatus after unit exit = %v", err)
}

func TestLogSearchIndexingStatusReportsSafeProgressFields(t *testing.T) {
	var output bytes.Buffer
	logger := log.New(&output)
	logger.SetFormatter(log.JSONFormatter)

	logSearchIndexingStatus(logger, events.ProjectorStatus{
		Started:          true,
		LastSeq:          600,
		StartupTargetSeq: 1_000,
		StartupDuration:  2 * time.Second,
		StartupMessages:  400,
	}, 100, 500*time.Millisecond)

	logged := output.String()
	for _, expected := range []string{
		"Search provider indexing progress",
		`"stage":"startup_replay"`,
		`"indexed_events":400`,
		`"events_since_last_report":300`,
		`"events_per_second":200`,
		`"average_events_per_second":200`,
		`"stalled":false`,
		`"current_seq":600`,
		`"target_seq":1000`,
	} {
		if !strings.Contains(logged, expected) {
			t.Fatalf("progress log %q does not contain %q", logged, expected)
		}
	}
	for _, forbidden := range []string{"query", "message_id", "room_id", "author_id"} {
		if strings.Contains(logged, forbidden) {
			t.Fatalf("progress log %q contains forbidden field %q", logged, forbidden)
		}
	}
}

func TestLogSearchIndexingStatusMakesStallsExplicit(t *testing.T) {
	var output bytes.Buffer
	logger := log.New(&output)
	logger.SetFormatter(log.JSONFormatter)

	logSearchIndexingStatus(logger, events.ProjectorStatus{
		Started:          true,
		LastSeq:          31_876,
		StartupTargetSeq: 54_207,
		StartupDuration:  50 * time.Second,
		StartupMessages:  27_904,
	}, 27_904, 40*time.Second)

	logged := output.String()
	require.Contains(t, logged, `"events_since_last_report":0`)
	require.Contains(t, logged, `"events_per_second":0`)
	require.Contains(t, logged, `"stalled":true`)
}
