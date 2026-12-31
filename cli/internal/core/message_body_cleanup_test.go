package core

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// Both replicas finish boot before any message exists. The surviving replica
// must use JOBS, even if the writer disappears before the first handoff.
func TestMessageBodyErasureAfterWriterCrash(t *testing.T) {
	ns, conn := testutil.StartNATS(t)
	ctx := testContext(t)
	writer, err := NewChattoCore(ctx, conn, testCoreConfig())
	require.NoError(t, err)
	stopWriter := testutil.StartService(t, "writer", writer.Run, writer.WaitForBoot)
	survivor := startReplica(t, ns, testCoreConfig())
	stream := survivor.storage.serverEvtStream
	_, err = stream.PauseConsumer(ctx, effectHandoffConsumerName, time.Now().Add(time.Minute))
	require.NoError(t, err)

	room, err := writer.CreateRoom(ctx, SystemActorID, KindChannel, "", "erasure", "")
	require.NoError(t, err)
	user, err := writer.CreateUser(ctx, SystemActorID, "erasure-user", "Erasure User", "password123")
	require.NoError(t, err)
	_, err = writer.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	message, err := writer.PostMessage(ctx, KindChannel, room.Id, user.Id, "A", nil, "", "", nil, false)
	require.NoError(t, err)
	for _, body := range []string{"B", "C"} {
		require.NoError(t, writer.EditMessage(ctx, user.Id, KindChannel, room.Id, message.Id, body))
	}
	seqs, current, ok := writer.roomModel.bodyEventSeqs(message.Id)
	require.True(t, ok)
	require.Len(t, seqs, 3)
	require.Equal(t, seqs[2], current)
	for _, seq := range seqs {
		_, err := stream.GetMsg(ctx, seq)
		require.NoError(t, err)
	}
	stopWriter()
	conn.Close()
	resumeConsumerAndWakePulls(t, ctx, stream, effectHandoffConsumerName)

	waitSucceeded := func(count int) {
		t.Helper()
		require.Eventually(t, func() bool {
			jobs := jobsOfType(t, ctx, survivor, jobTypeMessageBodyErasure)
			if len(jobs) != count {
				return false
			}
			for _, job := range jobs {
				if job.Status != jobqueue.Succeeded {
					return false
				}
			}
			return true
		}, 5*time.Second, 10*time.Millisecond)
	}
	waitSucceeded(2)
	for _, seq := range seqs[:2] {
		_, err := stream.GetMsg(ctx, seq)
		require.ErrorIs(t, err, jetstream.ErrMsgNotFound)
	}
	body, err := survivor.GetMessageBody(ctx, message.Id)
	require.NoError(t, err)
	require.Equal(t, "C", body)
	_, err = stream.GetMsg(ctx, current)
	require.NoError(t, err)
	require.NoError(t, survivor.DeleteMessage(ctx, user.Id, KindChannel, room.Id, message.Id))
	waitSucceeded(3)
	_, err = stream.GetMsg(ctx, current)
	require.ErrorIs(t, err, jetstream.ErrMsgNotFound)
}

// resumeConsumerAndWakePulls ends a consumer pause so that waiting pulls get
// the pending messages. nats-server does not wake waiting pulls when
// ResumeConsumer ends a pause early. They wait until their expiry, which is 30
// seconds for an idle durable worker. A pause deadline that ends by itself
// wakes them. The response reports Paused only when the server scheduled that
// wake-up, so the loop retries a deadline that passed before the server set it.
func resumeConsumerAndWakePulls(t *testing.T, ctx context.Context, stream jetstream.Stream, name string) {
	t.Helper()
	for {
		response, err := stream.PauseConsumer(ctx, name, time.Now().Add(50*time.Millisecond))
		require.NoError(t, err)
		if response.Paused {
			return
		}
	}
}

// failBodyDeletion leaves one physical body intact until storage recovers.
type failBodyDeletion struct {
	jetstream.Stream
	blocked uint64
}

func (s *failBodyDeletion) SecureDeleteMsg(ctx context.Context, seq uint64) error {
	if seq == s.blocked {
		return errors.New("temporary erasure failure")
	}
	return s.Stream.SecureDeleteMsg(ctx, seq)
}

func TestMessageBodyErasureRetriesPartialDeletion(t *testing.T) {
	core, _ := newTestCore(t)
	ctx := testContext(t)
	stream := &failBodyDeletion{Stream: core.storage.serverEvtStream}
	core.storage.serverEvtStream = stream
	subject := evtstream.RoomAggregate("R-erasure").Subject(evtstream.EventMessageBody)
	var seqs []uint64
	var tail uint64
	for range 2 {
		fact := newEvent(SystemActorID, &evtv1.Event{Event: &evtv1.Event_MessageBody{MessageBody: &evtv1.MessageBodyEvent{RoomId: "R-erasure", EventId: "M-erasure"}}})
		seq, err := core.EventPublisher.AppendBatch(ctx, []evtstream.BatchEntry{{Subject: subject, Event: fact, Expect: events.ExpectFilterSeq(subject, tail)}})
		require.NoError(t, err)
		tail = seq[0]
		seqs = append(seqs, tail)
	}
	stream.blocked = seqs[1]
	require.Error(t, core.secureDeleteMessageBodyEvents(ctx, seqs))
	_, err := stream.GetMsg(ctx, seqs[0])
	require.ErrorIs(t, err, jetstream.ErrMsgNotFound)
	_, err = stream.GetMsg(ctx, seqs[1])
	require.NoError(t, err)
	stream.blocked = 0
	require.NoError(t, core.secureDeleteMessageBodyEvents(ctx, seqs))
	_, err = stream.GetMsg(ctx, seqs[1])
	require.ErrorIs(t, err, jetstream.ErrMsgNotFound)
}

// Keep JetStream I/O inside the virtual clock used for the sweep retry.
type sweepTestStream struct {
	jetstream.Stream
	bodies       map[uint64]*jetstream.RawStreamMsg
	firstFailure time.Time
	retryReads   []uint64
}

func (*sweepTestStream) GetLastMsgForSubject(context.Context, string) (*jetstream.RawStreamMsg, error) {
	// No pending room directory updates.
	return nil, jetstream.ErrMsgNotFound
}

func (s *sweepTestStream) GetMsg(_ context.Context, seq uint64, _ ...jetstream.GetMsgOpt) (*jetstream.RawStreamMsg, error) {
	if !s.firstFailure.IsZero() && time.Now().After(s.firstFailure) {
		s.retryReads = append(s.retryReads, seq)
	}
	if msg := s.bodies[seq]; msg != nil {
		return msg, nil
	}
	return nil, jetstream.ErrMsgNotFound
}

func (s *sweepTestStream) SecureDeleteMsg(_ context.Context, seq uint64) error {
	if seq == 1 && s.firstFailure.IsZero() {
		s.firstFailure = time.Now()
		return errors.New("temporary erasure failure")
	}
	delete(s.bodies, seq)
	return nil
}

func TestMessageBodySweepRetriesOnlyFailedBodies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stream := &sweepTestStream{bodies: make(map[uint64]*jetstream.RawStreamMsg)}
		timeline := NewRoomTimelineProjection()
		for i, id := range []string{"B1", "B2", "B3"} {
			seq := uint64(i + 1)
			event := bodyEvent(id, "M1", "R1", "U1", id, i+1)
			require.NoError(t, timeline.Apply(event, seq))
			data, err := proto.Marshal(event)
			require.NoError(t, err)
			stream.bodies[seq] = &jetstream.RawStreamMsg{
				Sequence: seq, Subject: evtstream.RoomAggregate("R1").SubjectFor(event), Data: data,
			}
		}
		harness := &testEventHarness{js: detachedJetStream{}, stream: stream}
		c := &ChattoCore{
			bootDone: make(chan struct{}),
			logger:   testCoreLogger(),
			storage:  &storage{serverEvtStream: stream},
			roomModel: &RoomModel{
				directory: testProjectionHandle(harness, NewRoomDirectoryProjection()),
				timeline:  detachedTestProjectionHandle(timeline),
			},
		}
		close(c.bootDone)
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		require.NoError(t, c.runMessageBodySweep(ctx))
		// The first pass must erase B2 even though B1 failed. Only B1
		// needs another lookup when the retry timer fires.
		require.Equal(t, time.Minute, time.Since(stream.firstFailure))
		require.Equal(t, []uint64{1}, stream.retryReads)
		require.Len(t, stream.bodies, 1)
		require.Contains(t, stream.bodies, uint64(3))
	})
}

// A legacy history can have superseded bodies without a durable edit job.
// Block erasure to check readiness and interrupt the first pass.
type blockedBodySweep struct {
	jetstream.Stream
	entered chan uint64
}

func (s *blockedBodySweep) SecureDeleteMsg(ctx context.Context, seq uint64) error {
	select {
	case s.entered <- seq:
	case <-ctx.Done():
		return ctx.Err()
	}
	<-ctx.Done()
	return ctx.Err()
}

func TestMessageBodySweepDoesNotBlockBootAndResumesAfterRestart(t *testing.T) {
	c, nc := newTestCore(t)
	ctx := testContext(t)
	subject := evtstream.RoomAggregate("R1").Subject(evtstream.EventMessageBody)
	old, err := c.EventPublisher.AppendEventually(ctx, subject, bodyEvent("B1", "M1", "R1", "U1", "first", 1))
	require.NoError(t, err)
	current, err := c.EventPublisher.AppendEventually(ctx, subject, bodyEvent("B2", "M1", "R1", "U1", "current", 2))
	require.NoError(t, err)
	blocked := &blockedBodySweep{Stream: c.storage.serverEvtStream, entered: make(chan uint64, 1)}
	c.storage.serverEvtStream = blocked
	stop := testutil.StartService(t, "first", c.Run, c.WaitForBoot)
	select {
	case seq := <-blocked.entered:
		require.Equal(t, old, seq)
	case <-ctx.Done():
		t.Fatal("sweep did not try to erase the obsolete version")
	}
	require.NoError(t, c.Ready(ctx))
	stop()

	replacement, err := NewChattoCore(ctx, nc, testCoreConfig())
	require.NoError(t, err)
	startCoreServices(t, replacement)
	require.Eventually(t, func() bool {
		_, err := blocked.Stream.GetMsg(ctx, old)
		return errors.Is(err, jetstream.ErrMsgNotFound)
	}, 5*time.Second, 10*time.Millisecond)
	_, err = blocked.Stream.GetMsg(ctx, current)
	require.NoError(t, err)
	require.NoError(t, replacement.sweepObsoleteBody(ctx, old))
}
