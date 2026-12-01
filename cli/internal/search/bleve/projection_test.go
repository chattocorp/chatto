package bleve

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"

	blevesearch "github.com/blevesearch/bleve/v2"
	"github.com/charmbracelet/log"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/chacha20poly1305"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/kms"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	searchv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/search/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

type staticLegacyKeys struct{ key []byte }

func (s staticLegacyKeys) LegacyUserKey(context.Context, string) ([]byte, error) {
	return append([]byte(nil), s.key...), nil
}

type staticKeyWrapper struct {
	key         []byte
	expectedAAD []byte
}

func (s staticKeyWrapper) CreateKey(context.Context, string) (string, error) { return "", nil }
func (s staticKeyWrapper) KeyExists(context.Context, string) (bool, error)   { return true, nil }
func (s staticKeyWrapper) WrapContentKey(context.Context, string, []byte, []byte) (*kms.WrappedContentKey, error) {
	return nil, nil
}
func (s staticKeyWrapper) UnwrapContentKey(_ context.Context, _ string, _ kms.WrappedContentKey, aad []byte) ([]byte, error) {
	if !bytes.Equal(aad, s.expectedAAD) {
		return nil, errors.New("unexpected DEK AAD")
	}
	return append([]byte(nil), s.key...), nil
}
func (s staticKeyWrapper) ShredKey(context.Context, string) error { return nil }

type staticDEKStore struct {
	value *runtimestatev1.UserDataEncryptionKey
}

func (s staticDEKStore) Get(context.Context, string) (*runtimestatev1.UserDataEncryptionKey, error) {
	return s.value, nil
}

func TestProjectionSubjectsOnlyConsumeSearchFacts(t *testing.T) {
	projection := &Projection{}
	require.Equal(t, []string{
		evtstream.RoomEventTypeFilter(evtstream.EventMessageBody),
		evtstream.RoomEventTypeFilter(evtstream.EventMessagePosted),
		evtstream.RoomEventTypeFilter(evtstream.EventMessageRetracted),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomDeleted),
		evtstream.UserEventTypeFilter(evtstream.EventUserDEKGenerated),
		evtstream.UserEventTypeFilter(evtstream.EventUserKeyShreddingRequested),
		evtstream.UserEventTypeFilter(evtstream.EventUserKeyShredded),
	}, projection.Subjects())
}

func TestProjectionThreadScopeIncludesRootAndRepliesAcrossEditsAndRestore(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	directory := t.TempDir() + "/index"
	projection, err := NewProjection(directory, nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	applyLegacyMessage(t, projection, key, "root", "body-root", "room", "user", "needle root", time.Unix(100, 0), 1)
	applyLegacyMessage(t, projection, key, "other", "body-other", "room", "user", "needle other", time.Unix(110, 0), 3)
	applyLegacyBody(t, projection, key, "reply", "body-reply", "room", "user", "needle reply", time.Unix(120, 0), nil, 5)
	posted := messagePostedEvent("reply", "room", "user", time.Unix(120, 0))
	posted.GetMessagePosted().InThread = "root"
	require.NoError(t, projection.Apply(posted, 6))
	applyLegacyBody(t, projection, key, "reply", "body-edit", "room", "user", "needle edited", time.Unix(120, 0), nil, 7)
	request := &searchv1.QueryRequest{RequiredTerms: []string{"needle"}, ThreadRootIds: []string{"root"}, PageSize: 1, Order: searchv1.SearchOrder_SEARCH_ORDER_NEWEST}
	response, err := projection.query(context.Background(), request)
	require.NoError(t, err)
	require.True(t, response.ThreadScopeApplied)
	require.Equal(t, []string{"reply"}, hitIDs(response))
	request.Cursor = response.NextCursor
	response, err = projection.query(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, []string{"root"}, hitIDs(response))
	require.Empty(t, response.NextCursor)
	require.NoError(t, projection.Close())
	projection, err = NewProjection(directory, nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })
	request.Cursor = nil
	request.PageSize = 100
	response, err = projection.query(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, []string{"reply", "root"}, hitIDs(response))
	request.ThreadRootIds = []string{"missing"}
	response, err = projection.query(context.Background(), request)
	require.NoError(t, err)
	require.Empty(t, response.Hits)
	request.ThreadRootIds = nil
	request.Order = searchv1.SearchOrder_SEARCH_ORDER_RELEVANCE
	all, err := projection.query(context.Background(), request)
	require.NoError(t, err)
	request.ExcludedThreadRootIds = []string{"root"}
	excluded, err := projection.query(context.Background(), request)
	require.NoError(t, err)
	require.True(t, excluded.ThreadExclusionsApplied)
	require.Equal(t, []string{"other"}, hitIDs(excluded))
	request.ExcludedThreadRootIds = nil
	request.ThreadRootIds = []string{"other"}
	scoped, err := projection.query(context.Background(), request)
	require.NoError(t, err)
	for _, hit := range all.Hits {
		if hit.MessageId == "other" {
			require.InDelta(t, hit.RelevanceScore, excluded.Hits[0].RelevanceScore, 0.000001)
			require.InDelta(t, hit.RelevanceScore, scoped.Hits[0].RelevanceScore, 0.000001)
		}
	}
}

func TestProjectionQueryPagination(t *testing.T) {
	index, err := blevesearch.NewMemOnly(newIndexMapping(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = index.Close() })
	for i, body := range []string{"needle", "needle", "needle", "needle extra words", "needle extra words", "needle extra words and more"} {
		id := fmt.Sprintf("message-%d", i)
		require.NoError(t, index.Index(messageDocumentID(id), messageDocument{
			MessageID: id, RoomID: "room", AuthorID: "author", Body: body,
			CreatedAt: time.Unix(int64(i/2), 0), Visible: true,
		}))
	}
	projection := &Projection{index: index}
	for _, order := range []searchv1.SearchOrder{searchv1.SearchOrder_SEARCH_ORDER_RELEVANCE, searchv1.SearchOrder_SEARCH_ORDER_NEWEST} {
		t.Run(order.String(), func(t *testing.T) {
			request := &searchv1.QueryRequest{RequiredTerms: []string{"needle"}, Order: order, PageSize: 100}
			all, err := projection.query(context.Background(), request)
			require.NoError(t, err)
			require.Len(t, all.Hits, 6)
			for _, size := range []uint32{1, 2, 4} {
				t.Run(fmt.Sprintf("page-size-%d", size), func(t *testing.T) {
					request.PageSize = size
					request.Cursor = nil
					var ids []string
					for page := 0; ; page++ {
						require.Less(t, page, 6, "pagination must terminate")
						response, err := projection.query(context.Background(), request)
						require.NoError(t, err)
						require.NotEmpty(t, response.Hits, "each cursor must reach more results")
						ids = append(ids, hitIDs(response)...)
						if len(response.NextCursor) == 0 {
							break
						}
						request.Cursor = response.NextCursor
					}
					require.Equal(t, hitIDs(all), ids)
				})
			}
		})
	}
}

func TestProjectionIndexesRestoresAndRemovesMessages(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	directory := t.TempDir() + "/index"
	projection, err := NewProjection(directory, nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)

	request := events.ProjectionCheckpointRequest{
		ProjectionKey: "message_search", ContractID: projection.CheckpointContractID(),
		StreamName: "EVT", StreamIdentity: "evt-incarnation-v1:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		FirstSequence: 1, LastSequence: 10,
	}
	checkpoint, err := projection.RestoreCheckpoint(context.Background(), request)
	require.NoError(t, err)
	require.Zero(t, checkpoint.CutoffSequence)

	applyLegacyMessage(t, projection, key, "M1", "B1", "R1", "U1", "motherfucking search works", time.Unix(100, 0), 1)
	applyLegacyMessage(t, projection, key, "M2", "B2", "R2", "U2", "search works elsewhere", time.Unix(200, 0), 3)

	response, err := projection.query(context.Background(), &searchv1.QueryRequest{
		RequiredTerms: []string{"search", "works"}, RoomIds: []string{"R1"},
		Order: searchv1.SearchOrder_SEARCH_ORDER_RELEVANCE, PageSize: 10,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"M1"}, hitIDs(response))
	firstPage, err := projection.query(context.Background(), &searchv1.QueryRequest{
		RequiredTerms: []string{"search"}, Order: searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 1,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"M2"}, hitIDs(firstPage))
	require.NotEmpty(t, firstPage.GetNextCursor())
	secondPage, err := projection.query(context.Background(), &searchv1.QueryRequest{
		RequiredTerms: []string{"search"}, Order: searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 1,
		Cursor: firstPage.GetNextCursor(),
	})
	require.NoError(t, err)
	require.Equal(t, []string{"M1"}, hitIDs(secondPage))
	require.Empty(t, secondPage.GetNextCursor())

	require.NoError(t, projection.Close())
	projection, err = NewProjection(directory, nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })
	checkpoint, err = projection.RestoreCheckpoint(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, uint64(4), checkpoint.CutoffSequence)

	require.NoError(t, projection.Apply(&evtv1.Event{Event: &evtv1.Event_MessageRetracted{MessageRetracted: &evtv1.MessageRetractedEvent{EventId: "M1"}}}, 5))
	response, err = projection.query(context.Background(), &searchv1.QueryRequest{
		RequiredTerms: []string{"search"}, Order: searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 10,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"M2"}, hitIDs(response))

	require.NoError(t, projection.Apply(&evtv1.Event{Event: &evtv1.Event_RoomDeleted{RoomDeleted: &evtv1.RoomDeletedEvent{RoomId: "R2"}}}, 6))
	response, err = projection.query(context.Background(), &searchv1.QueryRequest{
		RequiredTerms: []string{"search"}, Order: searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 10,
	})
	require.NoError(t, err)
	require.Empty(t, response.GetHits())
	require.NoError(t, projection.Apply(&evtv1.Event{
		Event: &evtv1.Event_UserKeyShredded{UserKeyShredded: &evtv1.UserKeyShreddedEvent{UserId: "U1"}},
	}, 7))
	require.NoError(t, projection.Close())
	projection, err = NewProjection(directory, nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	checkpoint, err = projection.RestoreCheckpoint(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, uint64(7), checkpoint.CutoffSequence)
}

func TestProjectionBatchCommitsMessageAndCheckpointOnce(t *testing.T) {
	for _, live := range []bool{false, true} {
		t.Run(fmt.Sprintf("live=%t", live), func(t *testing.T) {
			key, err := encryption.GenerateKey()
			require.NoError(t, err)
			directory := t.TempDir() + "/index"
			projection, err := NewProjection(directory, []string{"de", "en"}, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
			require.NoError(t, err)
			request := events.ProjectionCheckpointRequest{
				ProjectionKey: "message_search", ContractID: projection.CheckpointContractID(),
				StreamName: "EVT", StreamIdentity: "evt-incarnation-v1:dddddddddddddddddddddddddddddddd",
				FirstSequence: 1, LastSequence: 2,
			}
			_, err = projection.RestoreCheckpoint(context.Background(), request)
			require.NoError(t, err)
			batches := 0
			projection.commitBatch = func(batch *blevesearch.Batch) error {
				batches++
				return projection.index.Batch(batch)
			}

			createdAt := time.Unix(100, 0)
			bodyEvent := legacyBodyEvent(t, key, "M1", "B1", "R1", "U1", "batched searchable body", createdAt, nil)
			postedEvent := messagePostedEvent("M1", "R1", "U1", createdAt)
			apply := projection.ApplyStartupBatch
			if live {
				apply = projection.ApplyLiveBatch
			}
			require.NoError(t, apply([]evtstream.SequencedEvent{
				{Event: bodyEvent, Sequence: 1},
				{Event: postedEvent, Sequence: 2},
			}))
			require.Equal(t, 1, batches)

			response, err := projection.query(context.Background(), &searchv1.QueryRequest{
				RequiredTerms: []string{"batched"}, Order: searchv1.SearchOrder_SEARCH_ORDER_RELEVANCE, PageSize: 10,
			})
			require.NoError(t, err)
			require.Equal(t, []string{"M1"}, hitIDs(response))
			require.NoError(t, projection.Close())

			projection, err = NewProjection(directory, []string{"de", "en"}, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
			require.NoError(t, err)
			t.Cleanup(func() { _ = projection.Close() })
			checkpoint, err := projection.RestoreCheckpoint(context.Background(), request)
			require.NoError(t, err)
			require.Equal(t, uint64(2), checkpoint.CutoffSequence)
		})
	}
}

func TestProjectionStartupBatchAppliesDeletesAgainstPendingMessages(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	projection, err := NewProjection(t.TempDir()+"/index", []string{"en"}, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })
	createdAt := time.Unix(100, 0)
	items := []evtstream.SequencedEvent{
		{Event: legacyBodyEvent(t, key, "M1", "B1", "R1", "U1", "pending retract", createdAt, nil), Sequence: 1},
		{Event: messagePostedEvent("M1", "R1", "U1", createdAt), Sequence: 2},
		{Event: &evtv1.Event{Event: &evtv1.Event_MessageRetracted{MessageRetracted: &evtv1.MessageRetractedEvent{EventId: "M1"}}}, Sequence: 3},
		{Event: legacyBodyEvent(t, key, "M2", "B2", "R2", "U2", "pending room deletion", createdAt, nil), Sequence: 4},
		{Event: messagePostedEvent("M2", "R2", "U2", createdAt), Sequence: 5},
		{Event: &evtv1.Event{Event: &evtv1.Event_RoomDeleted{RoomDeleted: &evtv1.RoomDeletedEvent{RoomId: "R2"}}}, Sequence: 6},
		{Event: legacyBodyEvent(t, key, "M3", "B3", "R3", "U3", "pending key shredding", createdAt, nil), Sequence: 7},
		{Event: messagePostedEvent("M3", "R3", "U3", createdAt), Sequence: 8},
		{Event: &evtv1.Event{Event: &evtv1.Event_UserKeyShredded{UserKeyShredded: &evtv1.UserKeyShreddedEvent{UserId: "U3"}}}, Sequence: 9},
	}
	require.NoError(t, projection.ApplyStartupBatch(items))

	response, err := projection.query(context.Background(), &searchv1.QueryRequest{
		RequiredTerms: []string{"pending"}, Order: searchv1.SearchOrder_SEARCH_ORDER_RELEVANCE, PageSize: 10,
	})
	require.NoError(t, err)
	require.Empty(t, response.GetHits())
	for _, id := range []string{"M1", "M2", "M3"} {
		document, err := projection.index.Document(messageDocumentID(id))
		require.NoError(t, err)
		require.Nil(t, document)
	}
}

func TestProjectionStartupReplayKeepsBoltMetadataBounded(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	directory := t.TempDir() + "/index"
	projection, err := NewProjection(directory, []string{}, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	createdAt := time.Unix(100, 0)
	sequence := uint64(0)
	batch := make([]evtstream.SequencedEvent, 0, startupReplayBatchSize)
	for i := range uint32(4096) {
		// Multiplicative hashing prevents this fixture from accidentally testing
		// only bbolt's cheapest monotonically increasing key pattern.
		messageID := fmt.Sprintf("M%08x", i*2654435761)
		bodyEventID := "B" + messageID[1:]
		sequence++
		batch = append(batch, evtstream.SequencedEvent{
			Event:    legacyBodyEvent(t, key, messageID, bodyEventID, fmt.Sprintf("R%d", i%32), fmt.Sprintf("U%d", i%64), "bounded bolt metadata", createdAt, nil),
			Sequence: sequence,
		})
		sequence++
		batch = append(batch, evtstream.SequencedEvent{
			Event:    messagePostedEvent(messageID, fmt.Sprintf("R%d", i%32), fmt.Sprintf("U%d", i%64), createdAt),
			Sequence: sequence,
		})
		if len(batch) == startupReplayBatchSize {
			require.NoError(t, projection.ApplyStartupBatch(batch))
			batch = batch[:0]
		}
	}
	require.Empty(t, batch)
	require.NoError(t, projection.Close())

	info, err := os.Stat(filepath.Join(directory, "store", "root.bolt"))
	require.NoError(t, err)
	require.Less(t, info.Size(), int64(32<<20), "per-message internal state must not inflate root.bolt")
}

func TestProjectionStartupBatchUsesPendingDEKMetadata(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	dekEvent := &evtv1.UserDEKGeneratedEvent{
		UserId: "U1", Purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_MESSAGE_BODY,
		Epoch: 1, ContentKeyRef: "dek.test", WrappingKeyRef: "kek.test",
	}
	wrapper := staticKeyWrapper{key: key, expectedAAD: encryption.UserDEKAAD("U1", dekEvent.GetPurpose(), 1)}
	store := staticDEKStore{value: &runtimestatev1.UserDataEncryptionKey{WrappingKeyRef: "kek.test"}}
	projection, err := NewProjection(t.TempDir()+"/index", []string{"en"}, wrapper, nil, store, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })
	createdAt := time.Unix(100, 0)

	require.NoError(t, projection.ApplyStartupBatch([]evtstream.SequencedEvent{
		{Event: &evtv1.Event{Event: &evtv1.Event_UserDekGenerated{UserDekGenerated: dekEvent}}, Sequence: 1},
		{Event: v2MessageBodyEvent(t, key, "M1", "B1", "R1", "U1", "pending encrypted body", createdAt), Sequence: 2},
		{Event: messagePostedEvent("M1", "R1", "U1", createdAt), Sequence: 3},
	}))

	response, err := projection.query(context.Background(), relevanceRequest([]string{"encrypted"}, nil))
	require.NoError(t, err)
	require.Equal(t, []string{"M1"}, hitIDs(response))
}

func TestProjectionFailedStartupBatchDoesNotAdvanceDurableCheckpoint(t *testing.T) {
	projection, err := NewProjection(t.TempDir()+"/index", []string{}, nil, nil, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })
	request := events.ProjectionCheckpointRequest{
		ProjectionKey: "message_search", ContractID: projection.CheckpointContractID(),
		StreamName: "EVT", StreamIdentity: "evt-incarnation-v1:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee",
		FirstSequence: 1, LastSequence: 2,
	}
	_, err = projection.RestoreCheckpoint(context.Background(), request)
	require.NoError(t, err)
	commitErr := errors.New("injected batch failure")
	projection.commitBatch = func(*blevesearch.Batch) error { return commitErr }

	err = projection.ApplyStartupBatch([]evtstream.SequencedEvent{
		{Event: &evtv1.Event{}, Sequence: 1},
		{Event: &evtv1.Event{}, Sequence: 2},
	})
	require.ErrorIs(t, err, commitErr)
	checkpoint, err := projection.RestoreCheckpoint(context.Background(), request)
	require.NoError(t, err)
	require.Zero(t, checkpoint.CutoffSequence)
}

func TestProjectionNonDEKBatchRetainsDEKMap(t *testing.T) {
	projection, err := NewProjection(t.TempDir()+"/index", nil, nil, nil, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })
	dek := &evtv1.UserDEKGeneratedEvent{
		UserId: "U1", Purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_MESSAGE_BODY,
		Epoch: 1, ContentKeyRef: "dek.test", WrappingKeyRef: "kek.test",
	}
	require.NoError(t, projection.Apply(&evtv1.Event{
		Event: &evtv1.Event_UserDekGenerated{UserDekGenerated: dek},
	}, 1))

	retained := projection.deks
	require.NoError(t, projection.Apply(&evtv1.Event{}, 2))
	retained["map-identity-sentinel"] = dek
	require.Contains(t, projection.deks, "map-identity-sentinel",
		"ordinary events must not copy the retained DEK map")
}

func TestProjectionFailedDEKBatchDoesNotMutateRetainedMetadata(t *testing.T) {
	projection, err := NewProjection(t.TempDir()+"/index", nil, nil, nil, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })
	first := &evtv1.UserDEKGeneratedEvent{
		UserId: "U1", Purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_MESSAGE_BODY,
		Epoch: 1, ContentKeyRef: "dek.1", WrappingKeyRef: "kek.test",
	}
	require.NoError(t, projection.Apply(&evtv1.Event{
		Event: &evtv1.Event_UserDekGenerated{UserDekGenerated: first},
	}, 1))

	retained := projection.deks
	commitErr := errors.New("injected batch failure")
	projection.commitBatch = func(*blevesearch.Batch) error { return commitErr }
	second := &evtv1.UserDEKGeneratedEvent{
		UserId: "U1", Purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_MESSAGE_BODY,
		Epoch: 2, ContentKeyRef: "dek.2", WrappingKeyRef: "kek.test",
	}
	err = projection.Apply(&evtv1.Event{
		Event: &evtv1.Event_UserDekGenerated{UserDekGenerated: second},
	}, 2)
	require.ErrorIs(t, err, commitErr)
	require.Len(t, retained, 1)
	require.Len(t, projection.deks, 1)
	require.NotContains(t, projection.deks, dekKey("U1", second.GetPurpose(), 2))
	retained["map-identity-sentinel"] = first
	require.Contains(t, projection.deks, "map-identity-sentinel",
		"a failed copy-on-write batch must leave the retained map installed")
}

func TestProjectionRestoresDEKMetadataForTailEdits(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	dekEvent := &evtv1.UserDEKGeneratedEvent{
		UserId: "U1", Purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_MESSAGE_BODY,
		Epoch: 1, ContentKeyRef: "dek.test", WrappingKeyRef: "kek.test",
	}
	wrapper := staticKeyWrapper{key: key, expectedAAD: encryption.UserDEKAAD("U1", dekEvent.GetPurpose(), 1)}
	store := staticDEKStore{value: &runtimestatev1.UserDataEncryptionKey{WrappingKeyRef: "kek.test"}}
	directory := t.TempDir() + "/index"
	projection, err := NewProjection(directory, nil, wrapper, nil, store, log.New(nil))
	require.NoError(t, err)
	request := events.ProjectionCheckpointRequest{
		ProjectionKey: "message_search", ContractID: projection.CheckpointContractID(),
		StreamName: "EVT", StreamIdentity: "evt-incarnation-v1:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		FirstSequence: 1, LastSequence: 10,
	}
	_, err = projection.RestoreCheckpoint(context.Background(), request)
	require.NoError(t, err)
	require.NoError(t, projection.Apply(&evtv1.Event{Event: &evtv1.Event_UserDekGenerated{UserDekGenerated: dekEvent}}, 1))
	applyV2MessageBody(t, projection, key, "M1", "B1", "R1", "U1", "original searchable body", time.Unix(100, 0), 2)
	require.NoError(t, projection.Apply(&evtv1.Event{
		Id: "M1", CreatedAt: timestamppb.New(time.Unix(100, 0)), ActorId: "U1",
		Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1"}},
	}, 3))
	require.NoError(t, projection.Close())

	projection, err = NewProjection(directory, nil, wrapper, nil, store, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })
	checkpoint, err := projection.RestoreCheckpoint(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, uint64(3), checkpoint.CutoffSequence)
	applyV2MessageBody(t, projection, key, "M1", "B2", "R1", "U1", "edited searchable body", time.Unix(200, 0), 4)

	response, err := projection.query(context.Background(), &searchv1.QueryRequest{
		RequiredTerms: []string{"edited"}, Order: searchv1.SearchOrder_SEARCH_ORDER_RELEVANCE, PageSize: 10,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"M1"}, hitIDs(response))
	response, err = projection.query(context.Background(), &searchv1.QueryRequest{
		RequiredTerms: []string{"original"}, Order: searchv1.SearchOrder_SEARCH_ORDER_RELEVANCE, PageSize: 10,
	})
	require.NoError(t, err)
	require.Empty(t, response.GetHits())
}

func TestProjectionIndexesMessagesInEitherEventOrder(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	projection, err := NewProjection(t.TempDir()+"/index", nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })

	applyLegacyBody(t, projection, key, "M1", "B1", "R1", "U1", "sequenceword body first", time.Unix(100, 0), nil, 1)
	applyMessagePosted(t, projection, "M1", "R1", "U1", time.Unix(100, 0), 2)
	applyMessagePosted(t, projection, "M2", "R1", "U2", time.Unix(200, 0), 3)
	applyLegacyBody(t, projection, key, "M2", "B2", "R1", "U2", "sequenceword post first", time.Unix(200, 0), nil, 4)

	response, err := projection.query(context.Background(), &searchv1.QueryRequest{
		RequiredTerms: []string{"sequenceword"}, Order: searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 10,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"M2", "M1"}, hitIDs(response))
}

func TestProjectionFiltersByAuthorDateAndAttachments(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	projection, err := NewProjection(t.TempDir()+"/index", nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })

	applyLegacyMessageWithAssets(t, projection, key, "M1", "B1", "R1", "U1", "shared filter term", time.Unix(100, 0), []string{"A1"}, 1)
	applyLegacyMessage(t, projection, key, "M2", "B2", "R1", "U2", "shared filter term", time.Unix(200, 0), 3)
	applyLegacyMessageWithAssets(t, projection, key, "M3", "B3", "R2", "U1", "shared filter term", time.Unix(300, 0), []string{"A2"}, 5)

	tests := []struct {
		name    string
		request *searchv1.QueryRequest
		want    []string
	}{
		{
			name: "author",
			request: &searchv1.QueryRequest{
				AuthorIds: []string{"U2"},
				Order:     searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 10,
			},
			want: []string{"M2"},
		},
		{
			name: "creation window",
			request: &searchv1.QueryRequest{
				CreatedAfter:  timestamppb.New(time.Unix(150, 0)),
				CreatedBefore: timestamppb.New(time.Unix(250, 0)), Order: searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 10,
			},
			want: []string{"M2"},
		},
		{
			name: "attachments",
			request: &searchv1.QueryRequest{
				HasAttachments: true,
				Order:          searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 10,
			},
			want: []string{"M3", "M1"},
		},
		{
			name: "multiple rooms are alternatives",
			request: &searchv1.QueryRequest{
				RoomIds: []string{"R1", "R2"},
				Order:   searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 10,
			},
			want: []string{"M3", "M2", "M1"},
		},
		{
			name: "multiple authors are alternatives",
			request: &searchv1.QueryRequest{
				AuthorIds: []string{"U1", "U2"},
				Order:     searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 10,
			},
			want: []string{"M3", "M2", "M1"},
		},
		{
			name: "after excludes exact boundary",
			request: &searchv1.QueryRequest{
				CreatedAfter: timestamppb.New(time.Unix(200, 0)),
				Order:        searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 10,
			},
			want: []string{"M3"},
		},
		{
			name: "before excludes exact boundary",
			request: &searchv1.QueryRequest{
				CreatedBefore: timestamppb.New(time.Unix(200, 0)),
				Order:         searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 10,
			},
			want: []string{"M1"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response, err := projection.query(context.Background(), test.request)
			require.NoError(t, err)
			require.Equal(t, test.want, hitIDs(response))
			for _, hit := range response.GetHits() {
				require.Positive(t, hit.GetRelevanceScore())
			}
		})
	}
}

func TestProjectionImprovesRecallWithoutWeakeningExactPhrases(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	projection, err := NewProjection(t.TempDir()+"/index", nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })

	applyLegacyMessage(t, projection, key, "english", "B1", "R1", "U1", "the runner was running quickly", time.Unix(100, 0), 1)
	applyLegacyMessage(t, projection, key, "german", "B2", "R1", "U1", "die Häuser stehen am Fluss", time.Unix(200, 0), 3)
	applyLegacyMessage(t, projection, key, "typo", "B3", "R1", "U1", "deployment status", time.Unix(300, 0), 5)
	applyLegacyMessage(t, projection, key, "short", "B4", "R1", "U1", "cat", time.Unix(400, 0), 7)
	applyLegacyMessage(t, projection, key, "phrase", "B5", "R1", "U1", "the quick brown fox", time.Unix(500, 0), 9)
	applyLegacyMessage(t, projection, key, "version-two", "B6", "R1", "U1", "the v2 rollout", time.Unix(600, 0), 11)
	applyLegacyMessage(t, projection, key, "version-three", "B7", "R1", "U1", "the v3 rollout", time.Unix(700, 0), 13)
	applyLegacyMessage(t, projection, key, "stop-phrase", "B8", "R1", "U1", "to be or not to be", time.Unix(800, 0), 15)
	applyLegacyMessage(t, projection, key, "stop-distractor", "B9", "R1", "U1", "be ready", time.Unix(900, 0), 17)
	applyLegacyMessage(t, projection, key, "cjk", "B6", "R1", "U1", "検索機能は便利です", time.Unix(600, 0), 11)
	applyLegacyMessage(t, projection, key, "finnish", "B10", "R1", "U1", "edeltäjiinsä", time.Unix(1000, 0), 19)
	applyLegacyMessage(t, projection, key, "hungarian", "B11", "R1", "U1", "babakocsijáért", time.Unix(1100, 0), 21)
	applyLegacyMessage(t, projection, key, "norwegian", "B12", "R1", "U1", "havnedistriktene", time.Unix(1200, 0), 23)
	applyLegacyMessage(t, projection, key, "polish", "B13", "R1", "U1", "przypadku", time.Unix(1300, 0), 25)
	applyLegacyMessage(t, projection, key, "russian", "B14", "R1", "U1", "километрах", time.Unix(1400, 0), 27)

	tests := []struct {
		name    string
		request *searchv1.QueryRequest
		want    []string
	}{
		{name: "English stemming", request: relevanceRequest([]string{"run"}, nil), want: []string{"english"}},
		{name: "German stemming", request: relevanceRequest([]string{"Haus"}, nil), want: []string{"german"}},
		{name: "Finnish stemming", request: relevanceRequest([]string{"edeltäjistään"}, nil), want: []string{"finnish"}},
		{name: "Hungarian stemming", request: relevanceRequest([]string{"babakocsi"}, nil), want: []string{"hungarian"}},
		{name: "Norwegian stemming", request: relevanceRequest([]string{"havnedistrikter"}, nil), want: []string{"norwegian"}},
		{name: "Polish stemming", request: relevanceRequest([]string{"przypadek"}, nil), want: []string{"polish"}},
		{name: "Russian stemming", request: relevanceRequest([]string{"километр"}, nil), want: []string{"russian"}},
		{name: "single edit typo", request: relevanceRequest([]string{"deploymant"}, nil), want: []string{"typo"}},
		{name: "short terms stay exact", request: relevanceRequest([]string{"bat"}, nil), want: []string{}},
		{name: "CJK terms", request: relevanceRequest([]string{"検索"}, nil), want: []string{"cjk"}},
		{name: "exact phrase", request: relevanceRequest(nil, []string{"quick brown"}), want: []string{"phrase"}},
		{name: "non-contiguous phrase", request: relevanceRequest(nil, []string{"quick fox"}), want: []string{}},
		{name: "numeric exact phrase", request: relevanceRequest(nil, []string{"v2 rollout"}), want: []string{"version-two"}},
		{name: "stop words remain exact", request: relevanceRequest(nil, []string{"to be"}), want: []string{"stop-phrase"}},
		{name: "stop-word term", request: relevanceRequest([]string{"to"}, nil), want: []string{"stop-phrase"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response, err := projection.query(context.Background(), test.request)
			require.NoError(t, err)
			require.Equal(t, test.want, hitIDs(response))
		})
	}
}

func TestProjectionIndexesAddressFormsAndReplacesThemOnEdit(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	projection, err := NewProjection(t.TempDir()+"/index", []string{}, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })

	created := time.Unix(100, 0)
	applyLegacyMessage(t, projection, key, "url", "B1", "R1", "U1", "[Preview](https://dev.preview.chatto.run/Help-Center?Token=AbC)", created, 1)
	applyLegacyMessage(t, projection, key, "words", "B2", "R1", "U1", "preview notes for chatto on the next run", created, 3)
	applyLegacyMessage(t, projection, key, "email", "B3", "R1", "U1", "Write Alice.Smith@example.com", created, 5)
	applyLegacyMessage(t, projection, key, "host", "B4", "R1", "U1", "Use dev.preview.chatto.run", created, 7)
	applyLegacyMessage(t, projection, key, "other", "B5", "R1", "U1", "See other.example.com", created, 9)
	applyLegacyMessage(t, projection, key, "disjoint", "B6", "R1", "U1", "Alice discussed example.com", created, 11)
	applyLegacyMessage(t, projection, key, "prefix", "B7", "R1", "U1", "Try notpreview.chatto.run", created, 13)

	tests := []struct {
		term string
		want []string
	}{
		{term: "preview.chatto.run", want: []string{"url", "host"}},
		{term: "https://DEV.preview.chatto.run/Help-Center?Token=AbC", want: []string{"url"}},
		{term: "https://dev.preview.chatto.run/help-center?Token=AbC"},
		{term: "ALICE.SMITH@EXAMPLE.COM", want: []string{"email"}},
		{term: "example.com", want: []string{"email", "other", "disjoint"}},
		{term: "smith", want: []string{"email"}},
		{term: "center", want: []string{"url"}},
	}
	for _, test := range tests {
		t.Run(test.term, func(t *testing.T) {
			response, err := projection.query(context.Background(), relevanceRequest([]string{test.term}, nil))
			require.NoError(t, err)
			require.ElementsMatch(t, test.want, hitIDs(response))
		})
	}

	state, err := projection.loadMessage("url")
	require.NoError(t, err)
	require.Empty(t, state.AddressURLs)
	require.Empty(t, state.AddressHosts)
	require.Empty(t, state.AddressParts)

	applyLegacyBody(t, projection, key, "url", "B8", "R1", "U1", "https://other.example.org/new", created, nil, 15)
	response, err := projection.query(context.Background(), relevanceRequest([]string{"https://dev.preview.chatto.run/Help-Center?Token=AbC"}, nil))
	require.NoError(t, err)
	require.Empty(t, response.GetHits())
	response, err = projection.query(context.Background(), relevanceRequest([]string{"other.example.org"}, nil))
	require.NoError(t, err)
	require.Equal(t, []string{"url"}, hitIDs(response))

	require.NoError(t, projection.Apply(&evtv1.Event{Event: &evtv1.Event_MessageRetracted{
		MessageRetracted: &evtv1.MessageRetractedEvent{EventId: "host"},
	}}, 16))
	response, err = projection.query(context.Background(), relevanceRequest([]string{"preview.chatto.run"}, nil))
	require.NoError(t, err)
	require.Empty(t, response.GetHits())
}

func TestProjectionUsesOnlyConfiguredLanguageAnalyzers(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)

	newProjection := func(t *testing.T, languages []string) *Projection {
		t.Helper()
		projection, err := NewProjection(
			t.TempDir()+"/index",
			languages,
			nil,
			staticLegacyKeys{key: key},
			nil,
			log.New(nil),
		)
		require.NoError(t, err)
		t.Cleanup(func() { _ = projection.Close() })
		applyLegacyMessage(t, projection, key, "english", "B1", "R1", "U1", "running", time.Unix(100, 0), 1)
		return projection
	}

	request := relevanceRequest([]string{"run"}, nil)
	withEnglish, err := newProjection(t, []string{"en"}).query(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, []string{"english"}, hitIDs(withEnglish))

	literalOnly, err := newProjection(t, []string{}).query(context.Background(), request)
	require.NoError(t, err)
	require.Empty(t, hitIDs(literalOnly))
}

func TestProjectionCheckpointContractTracksConfiguredLanguages(t *testing.T) {
	english, err := NewProjection(t.TempDir()+"/en", []string{"en"}, nil, nil, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = english.Close() })
	englishReordered, err := NewProjection(t.TempDir()+"/en-reordered", []string{"fr", "en"}, nil, nil, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = englishReordered.Close() })
	englishReorderedAgain, err := NewProjection(t.TempDir()+"/en-reordered-again", []string{"en", "fr"}, nil, nil, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = englishReorderedAgain.Close() })

	require.NotEqual(t, english.CheckpointContractID(), englishReordered.CheckpointContractID())
	require.Equal(t, englishReordered.CheckpointContractID(), englishReorderedAgain.CheckpointContractID())
	require.NotEqual(t,
		languageCheckpointContractIDForBase("bleve-message-index-v8", english.languages),
		english.CheckpointContractID(),
		"the privacy-boundary semantics must reject pre-request checkpoints",
	)
}

func TestProjectionMatchesCaseInsensitivelyAndRequiresEveryTerm(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	projection, err := NewProjection(t.TempDir()+"/index", nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })

	applyLegacyMessage(t, projection, key, "both", "B1", "R1", "U1", "The Quick Brown Fox", time.Unix(100, 0), 1)
	applyLegacyMessage(t, projection, key, "quick-only", "B2", "R1", "U1", "quick rabbit", time.Unix(200, 0), 3)
	applyLegacyMessage(t, projection, key, "fox-only", "B3", "R1", "U1", "sleepy fox", time.Unix(300, 0), 5)

	tests := []struct {
		name  string
		terms []string
		want  []string
	}{
		{name: "case insensitive", terms: []string{"QUICK", "FOX"}, want: []string{"both"}},
		{name: "all terms required", terms: []string{"quick", "rabbit"}, want: []string{"quick-only"}},
		{name: "no result", terms: []string{"xyzzyplugh"}, want: []string{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response, err := projection.query(context.Background(), relevanceRequest(test.terms, nil))
			require.NoError(t, err)
			require.Equal(t, test.want, hitIDs(response))
		})
	}
}

func TestProjectionUpdatesAttachmentFilterWhenBodyIsEdited(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	projection, err := NewProjection(t.TempDir()+"/index", nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })

	applyLegacyMessageWithAssets(t, projection, key, "M1", "B1", "R1", "U1", "attached release notes", time.Unix(100, 0), []string{"A1"}, 1)
	withAttachments := &searchv1.QueryRequest{
		RequiredTerms: []string{"release"}, HasAttachments: true,
		Order: searchv1.SearchOrder_SEARCH_ORDER_RELEVANCE, PageSize: 10,
	}
	response, err := projection.query(context.Background(), withAttachments)
	require.NoError(t, err)
	require.Equal(t, []string{"M1"}, hitIDs(response))

	applyLegacyBody(t, projection, key, "M1", "B2", "R1", "U1", "updated release notes", time.Unix(200, 0), nil, 3)
	response, err = projection.query(context.Background(), withAttachments)
	require.NoError(t, err)
	require.Empty(t, response.GetHits())

	response, err = projection.query(context.Background(), relevanceRequest([]string{"updated"}, nil))
	require.NoError(t, err)
	require.Equal(t, []string{"M1"}, hitIDs(response))
}

func TestProjectionDoesNotDeleteUnreadableIndex(t *testing.T) {
	directory := t.TempDir() + "/index"
	require.NoError(t, os.MkdirAll(directory, 0o755))
	metadata := []byte("not json")
	metadataPath := filepath.Join(directory, "index_meta.json")
	sentinel := []byte("operator data")
	sentinelPath := filepath.Join(directory, "do-not-delete")
	require.NoError(t, os.WriteFile(metadataPath, metadata, 0o600))
	require.NoError(t, os.WriteFile(sentinelPath, sentinel, 0o600))

	_, err := NewProjection(directory, nil, nil, nil, nil, log.New(nil))
	require.ErrorContains(t, err, "Chatto will not modify an unreadable index")
	retainedMetadata, readErr := os.ReadFile(metadataPath)
	require.NoError(t, readErr)
	require.Equal(t, metadata, retainedMetadata)
	retainedSentinel, readErr := os.ReadFile(sentinelPath)
	require.NoError(t, readErr)
	require.Equal(t, sentinel, retainedSentinel)
}

func TestProjectionCreatesIndexInExistingEmptyDirectory(t *testing.T) {
	directory := t.TempDir()
	projection, err := NewProjection(directory, []string{"de", "en"}, nil, nil, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })

	_, err = os.Stat(filepath.Join(directory, "index_meta.json"))
	require.NoError(t, err)
}

func TestProjectionDoesNotResetIncompatibleCheckpoint(t *testing.T) {
	directory := t.TempDir() + "/index"
	projection, err := NewProjection(directory, nil, nil, nil, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })
	sentinelPath := filepath.Join(directory, "do-not-delete")
	require.NoError(t, os.WriteFile(sentinelPath, []byte("operator data"), 0o600))

	err = projection.ResetCheckpoint(context.Background(), events.ProjectionCheckpointRequest{ProjectionKey: "message_search"})
	require.ErrorContains(t, err, "move or delete that directory")
	require.ErrorContains(t, err, directory)
	require.ErrorContains(t, err, "a full reindex is required")
	require.ErrorContains(t, err, "#rebuild-the-search-index")
	retained, readErr := os.ReadFile(sentinelPath)
	require.NoError(t, readErr)
	require.Equal(t, []byte("operator data"), retained)
}

func TestProjectionIgnoresMismatchedBodyRevisionID(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	projection, err := NewProjection(t.TempDir()+"/index", nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })
	applyLegacyMessage(t, projection, key, "M1", "B1", "R1", "U1", "original body", time.Unix(100, 0), 1)

	encrypted, err := encryptLegacyBody(key, []byte("poisoned revision"))
	require.NoError(t, err)
	require.NoError(t, projection.Apply(&evtv1.Event{
		Id: "B2",
		Event: &evtv1.Event_MessageBody{MessageBody: &evtv1.MessageBodyEvent{
			RoomId: "R1", EventId: "M1", Body: &evtv1.MessageBody{
				AuthorId: "U1", BodyEventId: "B1",
				EncryptedBody: encrypted.Ciphertext, EncryptionNonce: encrypted.Nonce,
			},
		}},
	}, 3))

	poisoned, err := projection.query(context.Background(), relevanceRequest([]string{"poisoned"}, nil))
	require.NoError(t, err)
	require.Empty(t, poisoned.GetHits())
	original, err := projection.query(context.Background(), relevanceRequest([]string{"original"}, nil))
	require.NoError(t, err)
	require.Equal(t, []string{"M1"}, hitIDs(original))
}

func TestProjectionDoesNotDeleteIndexForUnclassifiedOpenFailure(t *testing.T) {
	directory := t.TempDir() + "/index"
	require.NoError(t, os.MkdirAll(directory, 0o755))
	metadata := []byte(`{"storage":"scorch","index_type":"unknown"}`)
	metadataPath := filepath.Join(directory, "index_meta.json")
	require.NoError(t, os.WriteFile(metadataPath, metadata, 0o600))

	_, err := NewProjection(directory, nil, nil, nil, nil, log.New(nil))
	require.Error(t, err)
	retained, readErr := os.ReadFile(metadataPath)
	require.NoError(t, readErr)
	require.Equal(t, metadata, retained)
}

func TestProjectionRanksLiteralMatchesAboveStemmedMatches(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	projection, err := NewProjection(t.TempDir()+"/index", nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })

	applyLegacyMessage(t, projection, key, "literal", "B1", "R1", "U1", "run", time.Unix(100, 0), 1)
	applyLegacyMessage(t, projection, key, "stemmed", "B2", "R1", "U1", "running", time.Unix(200, 0), 3)

	response, err := projection.query(context.Background(), relevanceRequest([]string{"run"}, nil))
	require.NoError(t, err)
	require.Equal(t, []string{"literal", "stemmed"}, hitIDs(response))
}

func relevanceRequest(terms, phrases []string) *searchv1.QueryRequest {
	return &searchv1.QueryRequest{
		RequiredTerms: terms, RequiredPhrases: phrases,
		Order: searchv1.SearchOrder_SEARCH_ORDER_RELEVANCE, PageSize: 10,
	}
}

func TestProjectionRejectsMalformedOrForeignCursors(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	projection, err := NewProjection(t.TempDir()+"/index", nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })

	applyLegacyMessage(t, projection, key, "M1", "B1", "R1", "U1", "cursor search", time.Unix(100, 0), 1)
	applyLegacyMessage(t, projection, key, "M2", "B2", "R1", "U1", "cursor search", time.Unix(200, 0), 3)
	firstPage, err := projection.query(context.Background(), &searchv1.QueryRequest{
		RequiredTerms: []string{"cursor"}, Order: searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 1,
	})
	require.NoError(t, err)
	require.NotEmpty(t, firstPage.GetNextCursor())
	request := &searchv1.QueryRequest{
		RequiredTerms: []string{"cursor"}, Order: searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 1,
	}
	hash, err := queryHash(request)
	require.NoError(t, err)
	wrongSortCursor, err := json.Marshal(cursor{QueryHash: hash, Sort: []string{"too-short"}})
	require.NoError(t, err)

	tests := []struct {
		name   string
		cursor []byte
		terms  []string
	}{
		{name: "malformed", cursor: []byte("not-json"), terms: []string{"cursor"}},
		{name: "different query", cursor: firstPage.GetNextCursor(), terms: []string{"search"}},
		{name: "wrong sort shape", cursor: wrongSortCursor, terms: []string{"cursor"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := projection.query(context.Background(), &searchv1.QueryRequest{
				RequiredTerms: test.terms, Order: searchv1.SearchOrder_SEARCH_ORDER_NEWEST,
				PageSize: 1, Cursor: test.cursor,
			})
			require.ErrorIs(t, err, errInvalidCursor)
		})
	}
}

func TestProjectionKeyShreddingRemovesIndexedMessages(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	projection, err := NewProjection(t.TempDir()+"/index", nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
	require.NoError(t, err)
	t.Cleanup(func() { _ = projection.Close() })

	applyLegacyMessage(t, projection, key, "M1", "B1", "R1", "U1", "privacy boundary", time.Unix(100, 0), 1)
	applyLegacyMessage(t, projection, key, "M2", "B2", "R1", "U2", "privacy boundary", time.Unix(200, 0), 3)
	require.NoError(t, projection.Apply(&evtv1.Event{
		Event: &evtv1.Event_UserKeyShreddingRequested{UserKeyShreddingRequested: &evtv1.UserKeyShreddingRequestedEvent{UserId: "U1"}},
	}, 5))

	response, err := projection.query(context.Background(), &searchv1.QueryRequest{
		RequiredTerms: []string{"privacy"}, Order: searchv1.SearchOrder_SEARCH_ORDER_NEWEST, PageSize: 10,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"M2"}, hitIDs(response))
	document, err := projection.index.Document(messageDocumentID("M1"))
	require.NoError(t, err)
	require.Nil(t, document)
}

func applyLegacyMessage(t *testing.T, projection *Projection, key []byte, messageID, bodyEventID, roomID, authorID, text string, createdAt time.Time, startSeq uint64) {
	t.Helper()
	applyLegacyMessageWithAssets(t, projection, key, messageID, bodyEventID, roomID, authorID, text, createdAt, nil, startSeq)
}

func applyLegacyMessageWithAssets(t *testing.T, projection *Projection, key []byte, messageID, bodyEventID, roomID, authorID, text string, createdAt time.Time, assetIDs []string, startSeq uint64) {
	t.Helper()
	applyLegacyBody(t, projection, key, messageID, bodyEventID, roomID, authorID, text, createdAt, assetIDs, startSeq)
	applyMessagePosted(t, projection, messageID, roomID, authorID, createdAt, startSeq+1)
}

func applyLegacyBody(t *testing.T, projection *Projection, key []byte, messageID, bodyEventID, roomID, authorID, text string, createdAt time.Time, assetIDs []string, seq uint64) {
	t.Helper()
	require.NoError(t, projection.Apply(legacyBodyEvent(t, key, messageID, bodyEventID, roomID, authorID, text, createdAt, assetIDs), seq))
}

func legacyBodyEvent(t testing.TB, key []byte, messageID, bodyEventID, roomID, authorID, text string, createdAt time.Time, assetIDs []string) *evtv1.Event {
	t.Helper()
	encrypted, err := encryptLegacyBody(key, []byte(text))
	require.NoError(t, err)
	body := &evtv1.MessageBody{
		AuthorId: authorID, CreatedAt: timestamppb.New(createdAt), BodyEventId: bodyEventID,
		EncryptedBody: encrypted.Ciphertext, EncryptionNonce: encrypted.Nonce, AssetIds: assetIDs,
	}
	return &evtv1.Event{
		Id: bodyEventID, CreatedAt: timestamppb.New(createdAt), ActorId: authorID,
		Event: &evtv1.Event_MessageBody{MessageBody: &evtv1.MessageBodyEvent{RoomId: roomID, EventId: messageID, Body: body}},
	}
}

func applyMessagePosted(t *testing.T, projection *Projection, messageID, roomID, authorID string, createdAt time.Time, seq uint64) {
	t.Helper()
	require.NoError(t, projection.Apply(messagePostedEvent(messageID, roomID, authorID, createdAt), seq))
}

func messagePostedEvent(messageID, roomID, authorID string, createdAt time.Time) *evtv1.Event {
	return &evtv1.Event{
		Id: messageID, CreatedAt: timestamppb.New(createdAt), ActorId: authorID,
		Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: roomID}},
	}
}

func applyV2MessageBody(t *testing.T, projection *Projection, key []byte, messageID, bodyEventID, roomID, authorID, text string, timestamp time.Time, seq uint64) {
	t.Helper()
	require.NoError(t, projection.Apply(v2MessageBodyEvent(t, key, messageID, bodyEventID, roomID, authorID, text, timestamp), seq))
}

func v2MessageBodyEvent(t *testing.T, key []byte, messageID, bodyEventID, roomID, authorID, text string, timestamp time.Time) *evtv1.Event {
	t.Helper()
	encrypted, err := encryption.EncryptWithContentKey(key, []byte(text), encryption.MessageBodyAAD(messageID, bodyEventID, roomID, authorID, 1))
	require.NoError(t, err)
	body := &evtv1.MessageBody{
		AuthorId: authorID, CreatedAt: timestamppb.New(timestamp), UpdatedAt: timestamppb.New(timestamp),
		EncryptionVersion: encryption.EnvelopeVersionV2, ContentKeyEpoch: 1, BodyEventId: bodyEventID,
		EncryptedBody: encrypted.Ciphertext, EncryptionNonce: encrypted.Nonce,
	}
	return &evtv1.Event{
		Id: bodyEventID, CreatedAt: timestamppb.New(timestamp), ActorId: authorID,
		Event: &evtv1.Event_MessageBody{MessageBody: &evtv1.MessageBodyEvent{RoomId: roomID, EventId: messageID, Body: body}},
	}
}

func hitIDs(response *searchv1.QueryResponse) []string {
	ids := make([]string, 0, len(response.GetHits()))
	for _, hit := range response.GetHits() {
		ids = append(ids, hit.GetMessageId())
	}
	return ids
}

func TestProjectionEchoesNeverCreateSearchCopies(t *testing.T) {
	for _, bodyFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("bodyFirst=%v", bodyFirst), func(t *testing.T) {
			key, err := encryption.GenerateKey()
			require.NoError(t, err)
			p, err := NewProjection(t.TempDir()+"/index", nil, nil, staticLegacyKeys{key: key}, nil, log.New(nil))
			require.NoError(t, err)
			defer p.Close()
			applyLegacyMessage(t, p, key, "REPLY", "B1", "R1", "U1", "canonical content", time.Unix(1, 0), 1)
			echo := messagePostedEvent("ECHO", "R1", "U1", time.Unix(1, 0))
			echo.GetMessagePosted().EchoOfEventId = "REPLY"
			echo.GetMessagePosted().EchoFromThreadRootEventId = "ROOT"
			body := legacyBodyEvent(t, key, "ECHO", "OLD", "R1", "U1", "stale content", time.Unix(1, 0), nil)
			if bodyFirst {
				require.NoError(t, p.Apply(body, 3))
				require.NoError(t, p.Apply(echo, 4))
			} else {
				require.NoError(t, p.Apply(echo, 3))
				require.NoError(t, p.Apply(body, 4))
			}
			applyLegacyBody(t, p, key, "ECHO", "LATE", "R1", "U1", "stale content", time.Unix(2, 0), nil, 5)
			response, err := p.query(context.Background(), &searchv1.QueryRequest{RequiredTerms: []string{"content"}, PageSize: 10, Order: searchv1.SearchOrder_SEARCH_ORDER_RELEVANCE})
			require.NoError(t, err)
			require.Equal(t, []string{"REPLY"}, hitIDs(response))
			state, err := p.loadMessage("ECHO")
			require.NoError(t, err)
			require.Empty(t, state.Body)
		})
	}
}

// encryptLegacyBody encrypts plaintext in the legacy direct-key body format
// (ChaCha20-Poly1305 without associated data) that encryption.Decrypt reads.
// Current servers do not write this format.
func encryptLegacyBody(key, plaintext []byte) (*encryption.EncryptedData, error) {
	aead, err := chacha20poly1305.New(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, chacha20poly1305.NonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return &encryption.EncryptedData{Ciphertext: aead.Seal(nil, nonce, plaintext, nil), Nonce: nonce}, nil
}
