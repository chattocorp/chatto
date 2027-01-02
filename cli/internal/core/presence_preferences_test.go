package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/charmbracelet/log"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	pubsubv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	realtimev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/realtime/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestEmptyPresenceReadSkipsPrivacyLookup(t *testing.T) {
	c, nc := newTestCore(t)
	before := nc.Stats().OutMsgs
	got, err := c.GetUserPresences(testContext(t), nil)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Empty(t, got)
	require.Equal(t, before, nc.Stats().OutMsgs)
}

func TestPresenceHeartbeatReadsRemotePreferenceOnce(t *testing.T) {
	ns, nc := testutil.StartNATS(t)
	ctx := testContext(t)
	// Leave the receiving replica's watchers stopped. Only the heartbeat
	// can learn the other replica's new choice.
	reader, err := NewChattoCore(ctx, nc, testCoreConfig())
	require.NoError(t, err)
	writer := startReplica(t, ns, testCoreConfig())
	require.NoError(t, writer.SetPresence(ctx, "user", PresenceStatusOnline))
	saved, err := writer.SetPresencePreference(ctx, "user", apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, "")
	require.NoError(t, err)
	before := nc.Stats().OutMsgs
	got, err := reader.ReportPresenceHeartbeat(ctx, "user")
	require.NoError(t, err)
	require.Equal(t, saved, got)
	// One choice read, one liveness read and one revision-checked TTL update.
	require.Equal(t, uint64(3), nc.Stats().OutMsgs-before)
}

func TestPresenceHeartbeatUsesWatchedRevision(t *testing.T) {
	ns, nc := testutil.StartNATS(t)
	ctx := testContext(t)
	c, err := NewChattoCore(ctx, nc, testCoreConfig())
	require.NoError(t, err)
	writer := startReplica(t, ns, testCoreConfig())
	s := c.presenceModel
	key := presenceKey("user")
	require.NoError(t, s.SetPresence(ctx, "user", PresenceStatusOnline))
	saved, err := c.SetPresencePreference(ctx, "user", apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, "")
	require.NoError(t, err)
	// Feed the watcher by hand to control the exact revision it has seen.
	for range 2 {
		entry, err := s.memoryCacheKV.Get(ctx, key)
		require.NoError(t, err)
		require.NoError(t, s.hub.applyWatcherEntry(ctx, entry, true))
		require.Empty(t, s.hub.snapshot)
		before := nc.Stats().OutMsgs
		got, err := c.ReportPresenceHeartbeat(ctx, "user")
		require.NoError(t, err)
		require.Equal(t, saved, got)
		// One private choice read and one conditional write, even after an identical report.
		require.Equal(t, uint64(2), nc.Stats().OutMsgs-before)
	}

	// A concurrent manual update supersedes the watched revision. The
	// heartbeat must read it after the conflict and leave it alone.
	require.NoError(t, writer.SetPresenceWithOptions(ctx, "user", PresenceStatusAway, true))
	manual, err := s.memoryCacheKV.Get(ctx, key)
	require.NoError(t, err)
	_, err = c.ReportPresenceHeartbeat(ctx, "user")
	require.NoError(t, err)
	current, err := s.memoryCacheKV.Get(ctx, key)
	require.NoError(t, err)
	require.Equal(t, manual.Revision(), current.Revision())
	require.NoError(t, s.hub.applyWatcherEntry(ctx, current, true))
	require.Zero(t, s.hub.heartbeatRevision("user"))
	require.Empty(t, s.hub.snapshot)
}

func TestPresenceHeartbeatRecreatesMissingLiveness(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	s := c.presenceModel
	key := presenceKey("user")
	require.NoError(t, s.SetPresence(ctx, "user", PresenceStatusOnline))
	entry, err := s.memoryCacheKV.Get(ctx, key)
	require.NoError(t, err)
	require.NoError(t, s.hub.applyWatcherEntry(ctx, entry, true))
	require.NoError(t, s.memoryCacheKV.Delete(ctx, key))
	_, err = c.ReportPresenceHeartbeat(ctx, "user")
	require.NoError(t, err)
	current, err := s.memoryCacheKV.Get(ctx, key)
	require.NoError(t, err)
	require.Greater(t, current.Revision(), entry.Revision())
}

func TestPresenceWatcherSkipsOnlyIdenticalHeartbeats(t *testing.T) {
	c, nc := newTestCore(t)
	ctx := testContext(t)
	s := c.presenceModel
	h := s.hub
	_, err := c.SetPresencePreference(ctx, "user", apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, "")
	require.NoError(t, err)
	report := func(status string, wantReads uint64) {
		t.Helper()
		require.NoError(t, s.SetPresence(ctx, "user", status))
		entry, err := s.memoryCacheKV.Get(ctx, presenceKey("user"))
		require.NoError(t, err)
		before := nc.Stats().OutMsgs
		require.NoError(t, h.applyWatcherEntry(ctx, entry, true))
		require.Equal(t, wantReads, nc.Stats().OutMsgs-before)
		require.Equal(t, status, h.live["user"].status)
		require.Empty(t, h.snapshot)
	}
	report(PresenceStatusOnline, 1)
	report(PresenceStatusOnline, 0)
	report(PresenceStatusAway, 1)
	require.NoError(t, s.forgetUser(ctx, "user"))
	_, err = c.SetPresencePreference(ctx, "user", apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, "")
	require.NoError(t, err)
	report(PresenceStatusAway, 1)
}

func TestPresencePreferenceOverridesEveryDevice(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := context.Background()
	p, err := c.SetPresencePreference(ctx, "user", apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, "")
	require.NoError(t, err)
	for _, explicit := range []bool{false, true} {
		require.NoError(t, c.SetPresenceWithOptions(ctx, "user", PresenceStatusOnline, explicit))
		status, err := c.GetUserPresence(ctx, "user")
		require.NoError(t, err)
		require.Equal(t, PresenceStatusOffline, status)
	}
	allowed, err := c.MayPublishTyping(ctx, "user")
	require.NoError(t, err)
	require.False(t, allowed)
	_, err = c.SetPresencePreference(ctx, "user", apiv1.PresenceStatus_PRESENCE_STATUS_ONLINE, "")
	require.ErrorIs(t, err, events.ErrConflict)
	p, err = c.SetPresencePreference(ctx, "user", apiv1.PresenceStatus_PRESENCE_STATUS_DO_NOT_DISTURB, p.Revision)
	require.NoError(t, err)
	require.NoError(t, c.SetPresenceWithOptions(ctx, "user", PresenceStatusOnline, true))
	status, err := c.GetUserPresence(ctx, "user")
	require.NoError(t, err)
	require.Equal(t, PresenceStatusDoNotDisturb, status)
	loaded, err := c.GetPresencePreference(ctx, "user")
	require.NoError(t, err)
	require.Equal(t, p, loaded)
}

func TestInvisiblePresenceHasNoPublicRefreshOrExpiryEvents(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := c.SetPresencePreference(ctx, "user", apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, "")
	require.NoError(t, err)
	sub, err := c.presenceModel.Subscribe(ctx)
	require.NoError(t, err)
	defer c.presenceModel.Unsubscribe(sub)
	require.NoError(t, c.SetPresence(ctx, "user", PresenceStatusOnline))
	require.NoError(t, c.refreshPresence(ctx, "user"))
	require.NoError(t, c.presenceModel.memoryCacheKV.Delete(ctx, presenceKey("user")))
	// Resync is a watcher barrier after the writes; no invisible transition may
	// have reached a public subscriber during the complete live lifecycle.
	require.NoError(t, c.presenceModel.Resync(ctx))
	select {
	case update := <-sub.C:
		t.Fatalf("invisible activity leaked: %#v", update)
	default:
	}
	count, err := c.LivePresenceCount(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	p, err := c.GetPresencePreference(ctx, "user")
	require.NoError(t, err)
	require.Equal(t, apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, p.Status)
}

func TestPresencePreferenceRejectsDelayedReadsAndClearsDeletedState(t *testing.T) {
	h := NewPresenceHub(nil, nil, nil)
	h.live["user"] = livePresence{status: PresenceStatusOnline}
	h.applyPreference("user", &apiv1.PresencePreference{Status: apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, Revision: "choice"}, 2)
	h.applyPreference("user", &apiv1.PresencePreference{Status: apiv1.PresenceStatus_PRESENCE_STATUS_ONLINE, Revision: "old"}, 1)
	require.Empty(t, h.snapshot)
	require.Equal(t, "choice", h.preference("user").Revision)
	h.applyPreference("user", nil, 3)
	require.Nil(t, h.preference("user"))
	require.Empty(t, h.live)
}

func TestPresencePreferenceSharedAcrossReplicasAndRestart(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	c := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	p, err := c.SetPresencePreference(ctx, "user", apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, "")
	require.NoError(t, err)
	replica := startReplica(t, ns, c.config)
	loaded, err := replica.GetPresencePreference(ctx, "user")
	require.NoError(t, err)
	require.Equal(t, p, loaded)
	require.NoError(t, replica.SetPresenceWithOptions(ctx, "user", PresenceStatusOnline, true))
	for _, instance := range []*ChattoCore{c, replica} {
		status, err := instance.GetUserPresence(ctx, "user")
		require.NoError(t, err)
		require.Equal(t, PresenceStatusOffline, status)
	}
	p, err = replica.SetPresencePreference(ctx, "user", apiv1.PresenceStatus_PRESENCE_STATUS_DO_NOT_DISTURB, p.Revision)
	require.NoError(t, err)
	loaded, err = c.GetPresencePreference(ctx, "user")
	require.NoError(t, err)
	require.Equal(t, p, loaded)
	require.NoError(t, c.presenceModel.memoryCacheKV.Delete(ctx, presenceKey("user")))
	public, err := c.GetUserPresence(ctx, "user")
	require.NoError(t, err)
	require.Equal(t, PresenceStatusOffline, public)
	policy, err := c.notificationPresence(ctx, "user")
	require.NoError(t, err)
	require.Equal(t, PresenceStatusDoNotDisturb, policy)
}

func TestPresenceWatcherWaitsForPrivateChoiceBeforeExposingLiveness(t *testing.T) {
	s, _, _ := newTestPresenceModel(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, s.SetPresence(ctx, "user", PresenceStatusOnline))
	entered := make(chan struct{})
	release := make(chan struct{})
	s.hub.beforeLiveRead = func(ctx context.Context, userID string) error {
		close(entered)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("liveness bypassed the private-choice readiness barrier")
	}
	// Simulate the lagging replica catching up to a committed invisible choice.
	s.hub.applyPreference("user", &apiv1.PresencePreference{Status: apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, Revision: "saved"}, 1)
	close(release)
	statuses, err := s.GetUserPresences(ctx, []string{"user"})
	require.NoError(t, err)
	require.Equal(t, PresenceStatusOffline, statuses["user"])
}

func TestPresenceChoicesReplaceRuntimeStateWithoutWritingEVT(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	evt, err := c.js.Stream(ctx, "EVT")
	require.NoError(t, err)
	before, err := evt.Info(ctx)
	require.NoError(t, err)
	var revision string
	for _, mode := range []apiv1.PresenceStatus{apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, apiv1.PresenceStatus_PRESENCE_STATUS_ONLINE, apiv1.PresenceStatus_PRESENCE_STATUS_AWAY, apiv1.PresenceStatus_PRESENCE_STATUS_DO_NOT_DISTURB} {
		choice, err := c.SetPresencePreference(ctx, "user", mode, revision)
		require.NoError(t, err)
		revision = choice.Revision
		require.NoError(t, c.SetPresence(ctx, "user", PresenceStatusOnline))
	}
	after, err := evt.Info(ctx)
	require.NoError(t, err)
	require.Equal(t, before.State.LastSeq, after.State.LastSeq, "presence must never append to EVT")
	history, err := c.storage.runtimeStateKV.History(ctx, presenceKey("user"))
	require.NoError(t, err)
	require.Len(t, history, 1, "presence must retain only its current value")
	var stored runtimestatev1.PresencePreference
	require.NoError(t, proto.Unmarshal(history[0].Value(), &stored))
	require.Equal(t, apiv1.PresenceStatus_PRESENCE_STATUS_DO_NOT_DISTURB, stored.Status)
	stream, err := c.js.Stream(ctx, "KV_RUNTIME_STATE")
	require.NoError(t, err)
	info, err := stream.Info(ctx)
	require.NoError(t, err)
	require.Equal(t, jetstream.FileStorage, info.Config.Storage)
	require.EqualValues(t, 1, info.Config.MaxMsgsPerSubject)
}

func TestPresencePreferenceSignalIsPrivateAndTransient(t *testing.T) {
	c, _ := setupTestCore(t)
	event := newPubSubEvent("owner", &pubsubv1.PubSubEvent{Event: &pubsubv1.PubSubEvent_ViewerPresencePreferenceChanged{ViewerPresencePreferenceChanged: &realtimev1.ViewerPresencePreferenceChangedEvent{}}})
	subject, err := userPubSubEventPublication("owner", event).subject()
	require.NoError(t, err)
	require.Equal(t, "live.sync.user.owner.presence_preference", subject)
	for _, viewer := range []string{"owner", "other"} {
		_, allowed := c.filterPubSubEvent(testContext(t), viewer, nil, &nats.Msg{Subject: subject}, event)
		require.Equal(t, viewer == "owner", allowed)
	}
}

func TestPresencePreferenceConcurrentReplacementAcrossReplicas(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	c := startReplica(t, ns, testCoreConfig())
	replica := startReplica(t, ns, c.config)
	ctx := testContext(t)
	initial, err := c.SetPresencePreference(ctx, "user", apiv1.PresenceStatus_PRESENCE_STATUS_ONLINE, "")
	require.NoError(t, err)
	start := make(chan struct{})
	results := make(chan error, 2)
	for index, instance := range []*ChattoCore{c, replica} {
		go func() {
			<-start
			mode := apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE
			if index == 1 {
				mode = apiv1.PresenceStatus_PRESENCE_STATUS_DO_NOT_DISTURB
			}
			_, err := instance.SetPresencePreference(ctx, "user", mode, initial.Revision)
			results <- err
		}()
	}
	close(start)
	var successes, conflicts int
	for range 2 {
		err := <-results
		if err == nil {
			successes++
		} else if errors.Is(err, events.ErrConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	require.Equal(t, 1, successes)
	require.Equal(t, 1, conflicts)
	first, err := c.GetPresencePreference(ctx, "user")
	require.NoError(t, err)
	second, err := replica.GetPresencePreference(ctx, "user")
	require.NoError(t, err)
	require.Equal(t, first, second)
}

func TestPresencePreferenceKVDeletionClearsWatcherAndSurvivesResync(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	_, err := c.SetPresencePreference(ctx, "user", apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, "")
	require.NoError(t, err)
	require.NoError(t, c.presenceModel.forgetUser(ctx, "user"))
	require.NoError(t, c.presenceModel.waitPreferencesCurrent(ctx))
	require.Nil(t, c.presenceModel.hub.preference("user"))
	require.NoError(t, c.presenceModel.Resync(ctx))
	choice, err := c.GetPresencePreference(ctx, "user")
	require.NoError(t, err)
	require.Nil(t, choice)
}

// replicatedConflictKV rejects Update as nats.go v1.54 does when a replicated
// stream reports a conflict with a write in progress: code 10164, wrapped as
// jetstream.ErrKeyRevisionMismatch. That error does not match ErrKeyExists.
type replicatedConflictKV struct{ jetstream.KeyValue }

func (replicatedConflictKV) Update(context.Context, string, []byte, uint64) (uint64, error) {
	conflict := &jetstream.APIError{Code: 400, ErrorCode: jetstream.JSErrCodeStreamWrongLastSequenceConstant, Description: "wrong last sequence"}
	return 0, fmt.Errorf("%w: %w", conflict, jetstream.ErrKeyRevisionMismatch)
}

func TestPresencePreferenceReportsReplicatedStreamConflicts(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	initial, err := c.SetPresencePreference(ctx, "user", apiv1.PresenceStatus_PRESENCE_STATUS_ONLINE, "")
	require.NoError(t, err)
	c.presenceModel.runtimeStateKV = bindTestKeyValue(t, c.js, replicatedConflictKV{c.storage.runtimeStateKV.KeyValue})

	_, err = c.SetPresencePreference(ctx, "user", apiv1.PresenceStatus_PRESENCE_STATUS_AWAY, initial.Revision)
	require.ErrorIs(t, err, events.ErrConflict)
}

type presenceWatchQueue struct {
	jetstream.KeyValue
	watches []chan jetstream.KeyValueEntry
}

func (q *presenceWatchQueue) Watch(context.Context, string, ...jetstream.WatchOpt) (jetstream.KeyWatcher, error) {
	updates := q.watches[0]
	q.watches = q.watches[1:]
	return &staticKeyWatcher{updates: updates}, nil
}

func TestPresenceReadWaitsForRebuiltSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		complete := func() chan jetstream.KeyValueEntry {
			ch := make(chan jetstream.KeyValueEntry, 1)
			ch <- nil
			return ch
		}
		live := make(chan jetstream.KeyValueEntry, 2)
		hub := NewPresenceHub(
			&presenceWatchQueue{watches: []chan jetstream.KeyValueEntry{complete(), live}},
			&presenceWatchQueue{watches: []chan jetstream.KeyValueEntry{complete(), complete()}},
			log.New(io.Discard),
		)
		testutil.StartService(t, "presence", hub.Run, func(ctx context.Context) error {
			_, err := hub.LivePresenceCount(ctx)
			return err
		})
		ctx := t.Context()
		resynced := make(chan error, 1)
		go func() { resynced <- hub.Resync(ctx) }()
		synctest.Wait()
		var values map[string]string
		read := make(chan error, 1)
		go func() {
			var err error
			values, err = hub.GetUserPresences(ctx, []string{"viewer"})
			read <- err
		}()
		synctest.Wait()
		require.Empty(t, read, "read returned before the live watch caught up")
		live <- benchmarkKVEntry{key: presenceKey("viewer"), revision: 1}
		live <- nil
		require.NoError(t, <-resynced)
		require.NoError(t, <-read)
		require.Equal(t, PresenceStatusOnline, values["viewer"])
	})
}

func TestHereUsesOnePresenceCheckForTheWholeRoom(t *testing.T) {
	ns, nc := testutil.StartNATS(t)
	writer := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	room := mustCreateRoom(t, ctx, writer, SystemActorID, KindChannel, "", "presence", "")
	ids := make([]string, 4)
	for i := range ids {
		user := mustCreateUser(t, ctx, writer, SystemActorID, fmt.Sprintf("member%d", i), "Member", "")
		ids[i] = user.Id
		_, err := writer.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
		require.NoError(t, err)
	}
	for _, id := range ids[:3] {
		require.NoError(t, writer.SetPresence(ctx, id, PresenceStatusOnline))
	}
	_, err := writer.SetPresencePreference(ctx, ids[0], apiv1.PresenceStatus_PRESENCE_STATUS_DO_NOT_DISTURB, "")
	require.NoError(t, err)
	reader, err := NewChattoCore(ctx, nc, testCoreConfig())
	require.NoError(t, err)
	projector := reader.contentView.projector
	testutil.StartService(t, "content view", projector.Run, projector.WaitForStartup)
	testutil.StartService(t, "presence", reader.presenceModel.Run, func(ctx context.Context) error {
		_, err := reader.PresenceHub.LivePresenceCount(ctx)
		return err
	})
	// A choice committed on the other replica must apply before @here.
	_, err = writer.SetPresencePreference(ctx, ids[1], apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE, "")
	require.NoError(t, err)
	before := nc.Stats().OutMsgs
	result, err := reader.ResolveRoomMentionKinds(ctx, KindChannel, room.Id, []string{MentionHandleHere})
	require.NoError(t, err)
	require.Equal(t, uint64(1), nc.Stats().OutMsgs-before)
	require.ElementsMatch(t, []string{ids[0], ids[2]}, result.RecipientIDs)
}
