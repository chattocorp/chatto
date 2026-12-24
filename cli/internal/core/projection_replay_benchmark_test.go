package core

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

const (
	projectionBenchmarkRooms = 10
	projectionBenchmarkUsers = 100
	// Bump the fixture version when changing its event mix so benchmark
	// results from materially different workloads are not compared directly.
	projectionBenchmarkFixtureVersion = "mixed_v2"
)

// BenchmarkThreadSlowModeRead measures the latest-reply fast path and the
// root fallback after a long thread in which the root author never replied.
func BenchmarkThreadSlowModeRead(b *testing.B) {
	for _, replies := range []int{1_000, 100_000} {
		timeline := NewRoomTimelineProjection()
		threads := NewThreadProjection()
		// Intern the root author through another thread so the fallback must
		// scan, rather than taking the unknown-principal shortcut.
		other := postedEvent(postedOpts{envelopeID: "other-reply", roomID: "room", actorID: "root-author", inThread: "other-root", at: 1})
		if err := threads.Apply(other, 1); err != nil {
			b.Fatal(err)
		}
		root := postedEvent(postedOpts{envelopeID: "root", roomID: "room", actorID: "root-author", at: 1})
		for i := 0; i <= replies; i++ {
			event := root
			if i > 0 {
				event = postedEvent(postedOpts{envelopeID: fmt.Sprintf("reply-%d", i), roomID: "room", actorID: "reply-author", inThread: "root", at: i + 1})
			}
			if err := timeline.Apply(event, uint64(i+1)); err != nil {
				b.Fatal(err)
			}
			if err := threads.Apply(event, uint64(i+2)); err != nil {
				b.Fatal(err)
			}
		}
		for _, actor := range []string{"root-author", "reply-author"} {
			b.Run(fmt.Sprintf("replies_%d/%s", replies, actor), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if _, ok := threads.latestPostAt(timeline, "room", "root", actor); !ok {
						b.Fatal("missing original post")
					}
				}
			})
		}
	}
}

type projectionBenchmarkWireEvent struct {
	subject string
	data    []byte
	// seq is the stream sequence of a record read from a store; synthetic
	// fixtures leave it zero.
	seq uint64
}

type projectionBenchmarkTarget struct {
	projection any
	subjects   []string
	apply      func(*evtv1.Event, string, uint64) error
	complete   func()
	estimate   func() int64
}

// BenchmarkProjectionReplay measures the complete decode-and-apply startup
// path. The fixture is serialized before timing so the benchmark includes the
// protobuf decode performed by the shared projector, but not fixture creation.
func BenchmarkProjectionReplay(b *testing.B) {
	for _, logicalMessages := range []int{1_000, 10_000} {
		fixture := newProjectionBenchmarkFixture(b, logicalMessages)
		for _, scope := range []string{"room_timeline", "threads", "timeline_and_threads", "content_view_timeline_and_threads", "infallible_content_view"} {
			b.Run(fmt.Sprintf("%s/%s/messages_%d", projectionBenchmarkFixtureVersion, scope, logicalMessages), func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(projectionBenchmarkWireBytes(fixture)))
				b.ResetTimer()

				for range b.N {
					targets, err := replayProjectionBenchmarkFixture(fixture, scope)
					if err != nil {
						b.Fatal(err)
					}
					runtime.KeepAlive(targets)
				}

				b.StopTimer()
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*len(fixture)), "ns/event")
				b.ReportMetric(float64(len(fixture)), "events/replay")
			})
		}
	}
}

// BenchmarkThreadProjectionSnapshotCodec measures the Threads codec's
// canonical protobuf encode and derived-index rebuild costs in isolation.
func BenchmarkThreadProjectionSnapshotCodec(b *testing.B) {
	for _, logicalMessages := range []int{1_000, 10_000} {
		fixture := newProjectionBenchmarkFixture(b, logicalMessages)
		targets, err := replayProjectionBenchmarkFixture(fixture, "threads")
		if err != nil {
			b.Fatal(err)
		}
		threads := targets[0].projection.(*ThreadProjection)
		payload, err := threads.Snapshot()
		if err != nil {
			b.Fatal(err)
		}

		b.Run(fmt.Sprintf("%s/snapshot/messages_%d", projectionBenchmarkFixtureVersion, logicalMessages), func(b *testing.B) {
			b.ReportAllocs()
			b.ReportMetric(float64(len(payload)), "snapshot-bytes")
			for range b.N {
				encoded, err := threads.Snapshot()
				if err != nil {
					b.Fatal(err)
				}
				runtime.KeepAlive(encoded)
			}
		})
		b.Run(fmt.Sprintf("%s/restore/messages_%d", projectionBenchmarkFixtureVersion, logicalMessages), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(payload)))
			for range b.N {
				restored := NewThreadProjection()
				if err := restored.Restore(payload); err != nil {
					b.Fatal(err)
				}
				runtime.KeepAlive(restored)
			}
		})
	}
}

// BenchmarkProjectionRetainedHeap reports live Go heap after a full replay,
// startup-only dedupe state release, and forced GC. Run it with
// -benchtime=1x: retaining more than one replay in a benchmark iteration would
// measure a workload that does not exist in a Chatto process.
func BenchmarkProjectionRetainedHeap(b *testing.B) {
	if b.N != 1 {
		b.Skip("run with -benchtime=1x")
	}
	if os.Getenv("CHATTO_BENCH_HEAP_PROFILE_DIR") != "" {
		runtime.MemProfileRate = 1
	}

	for _, logicalMessages := range []int{10_000, 50_000} {
		for _, scope := range []string{"room_timeline", "threads", "timeline_and_threads", "content_view_timeline_and_threads", "infallible_content_view"} {
			b.Run(fmt.Sprintf("%s/%s/messages_%d", projectionBenchmarkFixtureVersion, scope, logicalMessages), func(b *testing.B) {
				if b.N != 1 {
					b.Skip("run with -benchtime=1x")
				}
				fixture := newProjectionBenchmarkFixture(b, logicalMessages)

				runtime.GC()
				var before runtime.MemStats
				runtime.ReadMemStats(&before)

				b.ReportAllocs()
				b.ResetTimer()
				targets, err := replayProjectionBenchmarkFixture(fixture, scope)
				b.StopTimer()
				if err != nil {
					b.Fatal(err)
				}

				runtime.GC()
				var after runtime.MemStats
				runtime.ReadMemStats(&after)
				retainedBytes := int64(after.HeapAlloc) - int64(before.HeapAlloc)
				b.ReportMetric(float64(retainedBytes)/float64(len(fixture)), "retained-heap-B/event")
				b.ReportMetric(float64(retainedBytes)/float64(logicalMessages), "retained-heap-B/message")
				b.ReportMetric(float64(len(fixture)), "events/replay")
				var estimatedBytes int64
				for _, target := range targets {
					estimatedBytes += target.estimate()
				}
				b.ReportMetric(float64(estimatedBytes), "estimated-B")

				// Keep the serialized fixture present for both memory snapshots so
				// the delta contains projection state only. Release it before an
				// optional heap profile so pprof attribution is not obscured by the
				// benchmark input corpus.
				runtime.KeepAlive(fixture)
				fixture = nil
				runtime.GC()
				writeProjectionBenchmarkHeapProfile(b, scope, logicalMessages)
				runtime.KeepAlive(targets)
			})
		}
	}
}

// TestProjectionEstimatesMatchHeap fails if an estimate omits state that uses
// much memory. It measures in a new process that runs only this test. In a
// shared process, state that earlier tests release later changes the result.
func TestProjectionEstimatesMatchHeap(t *testing.T) {
	const childEnv = "CHATTO_TEST_HEAP_CHILD"
	if os.Getenv(childEnv) == "" {
		command := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestProjectionEstimatesMatchHeap$", "-test.v")
		command.Env = append(os.Environ(), childEnv+"=1")
		output, err := command.CombinedOutput()
		if err != nil || !strings.Contains(string(output), "--- PASS: TestProjectionEstimatesMatchHeap") {
			t.Fatalf("heap comparison failed: %v\n%s", err, output)
		}
		return
	}

	heap := func() int64 {
		var stats runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&stats)
		return int64(stats.HeapAlloc)
	}
	fixture := newProjectionBenchmarkFixture(t, 60_000)
	before := heap()
	targets, err := replayProjectionBenchmarkFixture(fixture, "infallible_content_view")
	if err != nil {
		t.Fatal(err)
	}
	used, estimate := heap()-before, targets[0].estimate()
	if estimate < used*8/10 || estimate > used*12/10 {
		t.Errorf("estimate = %d bytes, heap = %d bytes, want a difference of at most 20%%", estimate, used)
	}
	runtime.KeepAlive(targets)
	runtime.KeepAlive(fixture)
}

func TestProjectionBenchmarkFixture(t *testing.T) {
	first := newProjectionBenchmarkFixture(t, 1_000)
	second := newProjectionBenchmarkFixture(t, 1_000)
	if len(first) <= 2_000 {
		t.Fatalf("fixture contains %d events, want more than two events per logical message", len(first))
	}
	eventKinds := make(map[string]int)
	var echoes, attachments int
	timelineSubjects := NewRoomTimelineProjection().Subjects()
	if len(first) != len(second) {
		t.Fatalf("fixture event count changed between identical runs: %d != %d", len(first), len(second))
	}
	for i := range first {
		if first[i].subject != second[i].subject || !bytes.Equal(first[i].data, second[i].data) {
			t.Fatalf("fixture is not deterministic at event %d", i)
		}
		var event evtv1.Event
		if err := proto.Unmarshal(first[i].data, &event); err != nil {
			t.Fatalf("decode fixture event %d: %v", i, err)
		}
		eventKinds[evtstream.EventTypeOf(&event)]++
		if posted := event.GetMessagePosted(); posted != nil && posted.GetEchoOfEventId() != "" {
			echoes++
		}
		if body := event.GetMessageBody(); body != nil && len(body.GetBody().GetAssetIds()) != 0 {
			attachments++
		}
		if !projectionBenchmarkMatchesAnySubject(timelineSubjects, first[i].subject) {
			t.Fatalf("fixture event %d on %q is not consumed by the room timeline", i, first[i].subject)
		}
	}
	for _, kind := range []string{
		evtstream.EventMessagePosted,
		evtstream.EventMessageBody,
		evtstream.EventMessageEdited,
		evtstream.EventMessageRetracted,
		evtstream.EventThreadCreated,
		evtstream.EventThreadFollowed,
		evtstream.EventUserKeyShreddingRequested,
	} {
		if eventKinds[kind] == 0 {
			t.Errorf("fixture contains no %s events", kind)
		}
	}
	if echoes == 0 {
		t.Error("fixture contains no message echoes")
	}
	if attachments == 0 {
		t.Error("fixture contains no message attachments")
	}

	targets, err := replayProjectionBenchmarkFixture(first, "timeline_and_threads")
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		switch projection := target.projection.(type) {
		case *RoomTimelineProjection:
			if got := len(projection.replayGuard.retainedEventIDs()); got != 0 {
				t.Fatalf("room timeline retained %d startup replay IDs", got)
			}
		case *ThreadProjection:
			if got := len(projection.replayGuard.retainedEventIDs()); got != 0 {
				t.Fatalf("threads retained %d startup replay IDs", got)
			}
		}
	}
}

func newProjectionBenchmarkFixture(tb testing.TB, logicalMessages int) []projectionBenchmarkWireEvent {
	tb.Helper()
	// mixed_v2 uses production-length IDs, 10 rooms, and 100 users, with 20% replies, 4% edits,
	// 1% retractions, 5% echoes, 2% attachments, one follow per created
	// thread, and one key-shred fact in fixtures of at least 1,000 messages.
	fixture := make([]projectionBenchmarkWireEvent, 0, logicalMessages*2+logicalMessages/4)
	latestRootByRoom := make([]string, projectionBenchmarkRooms)
	createdThreads := make(map[string]struct{}, logicalMessages/5)
	serial := 0

	nextID := func(prefix string) string {
		serial++
		return fmt.Sprintf("%s%014d", prefix, serial)
	}
	createdAt := func() *timestamppb.Timestamp {
		return timestamppb.New(time.Unix(1_700_000_000+int64(serial), 0).UTC())
	}
	appendEvent := func(aggregate evtstream.Aggregate, event *evtv1.Event) {
		data, err := proto.Marshal(event)
		if err != nil {
			tb.Fatalf("marshal benchmark event: %v", err)
		}
		fixture = append(fixture, projectionBenchmarkWireEvent{
			subject: aggregate.SubjectFor(event),
			data:    data,
		})
	}

	for messageIndex := range logicalMessages {
		roomIndex := messageIndex % projectionBenchmarkRooms
		ordinalInRoom := messageIndex / projectionBenchmarkRooms
		roomID := fmt.Sprintf("R%014d", roomIndex)
		actorID := fmt.Sprintf("U%014d", messageIndex%projectionBenchmarkUsers)
		roomAggregate := evtstream.RoomAggregate(roomID)
		previousRoot := latestRootByRoom[roomIndex]
		messageID := nextID("E")
		threadRoot := ""
		if ordinalInRoom > 0 && ordinalInRoom%5 == 0 {
			threadRoot = previousRoot
			if _, exists := createdThreads[threadRoot]; !exists {
				createdThreads[threadRoot] = struct{}{}
				appendEvent(roomAggregate, &evtv1.Event{
					Id:        nextID("T"),
					ActorId:   actorID,
					CreatedAt: createdAt(),
					Event: &evtv1.Event_ThreadCreated{ThreadCreated: &evtv1.ThreadCreatedEvent{
						RoomId:            roomID,
						ThreadRootEventId: threadRoot,
					}},
				})
				appendEvent(roomAggregate, &evtv1.Event{
					Id:        nextID("F"),
					ActorId:   actorID,
					CreatedAt: createdAt(),
					Event: &evtv1.Event_ThreadFollowed{ThreadFollowed: &evtv1.ThreadFollowedEvent{
						RoomId:            roomID,
						ThreadRootEventId: threadRoot,
						UserId:            actorID,
						Source:            evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_MANUAL,
					}},
				})
			}
		} else {
			latestRootByRoom[roomIndex] = messageID
		}

		echoOfEventID := ""
		if threadRoot == "" && previousRoot != "" && ordinalInRoom%20 == 11 {
			echoOfEventID = previousRoot
		}
		appendEvent(roomAggregate, &evtv1.Event{
			Id:        messageID,
			ActorId:   actorID,
			CreatedAt: createdAt(),
			Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{
				RoomId:        roomID,
				InReplyTo:     threadRoot,
				InThread:      threadRoot,
				EchoOfEventId: echoOfEventID,
			}},
		})

		assetIDs := []string(nil)
		if messageIndex%50 == 0 {
			assetIDs = []string{fmt.Sprintf("A%014d", messageIndex)}
		}
		bodyID := nextID("B")
		appendEvent(roomAggregate, projectionBenchmarkBodyEvent(bodyID, messageID, roomID, actorID, assetIDs, createdAt()))

		if messageIndex > 0 && messageIndex%25 == 0 {
			appendEvent(roomAggregate, &evtv1.Event{
				Id:        nextID("X"),
				ActorId:   actorID,
				CreatedAt: createdAt(),
				Event: &evtv1.Event_MessageEdited{MessageEdited: &evtv1.MessageEditedEvent{
					RoomId:  roomID,
					EventId: messageID,
				}},
			})
			bodyID = nextID("B")
			appendEvent(roomAggregate, projectionBenchmarkBodyEvent(bodyID, messageID, roomID, actorID, assetIDs, createdAt()))
		}
		if messageIndex > 0 && messageIndex%100 == 0 {
			appendEvent(roomAggregate, &evtv1.Event{
				Id:        nextID("D"),
				ActorId:   actorID,
				CreatedAt: createdAt(),
				Event: &evtv1.Event_MessageRetracted{MessageRetracted: &evtv1.MessageRetractedEvent{
					RoomId:  roomID,
					EventId: messageID,
				}},
			})
		}
	}

	if logicalMessages >= 1_000 {
		userID := fmt.Sprintf("U%014d", 0)
		appendEvent(evtstream.UserAggregate(userID), &evtv1.Event{
			Id:        nextID("S"),
			CreatedAt: createdAt(),
			Event: &evtv1.Event_UserKeyShreddingRequested{UserKeyShreddingRequested: &evtv1.UserKeyShreddingRequestedEvent{
				UserId: userID,
			}},
		})
	}

	return fixture
}

func projectionBenchmarkBodyEvent(id, messageID, roomID, actorID string, assetIDs []string, createdAt *timestamppb.Timestamp) *evtv1.Event {
	return &evtv1.Event{
		Id:        id,
		ActorId:   actorID,
		CreatedAt: createdAt,
		Event: &evtv1.Event_MessageBody{MessageBody: &evtv1.MessageBodyEvent{
			RoomId:  roomID,
			EventId: messageID,
			Body: &evtv1.MessageBody{
				AuthorId:      actorID,
				BodyEventId:   id,
				EncryptedBody: []byte(strings.Repeat("benchmark message body ", 8)),
				AssetIds:      assetIDs,
			},
		}},
	}
}

func replayProjectionBenchmarkFixture(fixture []projectionBenchmarkWireEvent, scope string) ([]projectionBenchmarkTarget, error) {
	targets, err := newProjectionBenchmarkTargets(scope)
	if err != nil {
		return nil, err
	}
	for i, wireEvent := range fixture {
		var event evtv1.Event
		if err := proto.Unmarshal(wireEvent.data, &event); err != nil {
			return nil, fmt.Errorf("decode event %d: %w", i, err)
		}
		for _, target := range targets {
			if !projectionBenchmarkMatchesAnySubject(target.subjects, wireEvent.subject) {
				continue
			}
			if err := target.apply(&event, wireEvent.subject, uint64(i+1)); err != nil {
				return nil, fmt.Errorf("apply event %d to %T: %w", i, target.projection, err)
			}
		}
	}
	for _, target := range targets {
		target.complete()
	}
	return targets, nil
}

func newProjectionBenchmarkTargets(scope string) ([]projectionBenchmarkTarget, error) {
	newTarget := func(projection evtstream.Projection) projectionBenchmarkTarget {
		return projectionBenchmarkTarget{
			projection: projection,
			subjects:   projection.Subjects(),
			apply: func(event *evtv1.Event, _ string, sequence uint64) error {
				return projection.Apply(event, sequence)
			},
			complete: func() {
				if completer, ok := projection.(events.StartupReplayCompleter); ok {
					completer.CompleteStartupReplay()
				}
			},
			estimate: func() int64 {
				if estimator, ok := projection.(interface {
					adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric)
				}); ok {
					_, bytes, _ := estimator.adminProjectionEstimate()
					return bytes
				}
				return 0
			},
		}
	}
	switch scope {
	case "room_timeline":
		return []projectionBenchmarkTarget{newTarget(NewRoomTimelineProjection())}, nil
	case "threads":
		return []projectionBenchmarkTarget{newTarget(NewThreadProjection())}, nil
	case "timeline_and_threads":
		return []projectionBenchmarkTarget{
			newTarget(NewRoomTimelineProjection()),
			newTarget(NewThreadProjection()),
		}, nil
	case "reactions":
		return []projectionBenchmarkTarget{newTarget(NewReactionProjection())}, nil
	case "notification_decisions":
		eventIDs := newEventIDTable()
		p := newDecisionTestView(eventIDs)
		target := newContentViewBenchmarkTarget(p.view, eventIDs, p.rooms, p.groups, p.rbac, p.config, p.badges.timeline, p.threads, p.NotificationSourceProjection)
		target.projection = p
		return []projectionBenchmarkTarget{target}, nil
	case "assets":
		return []projectionBenchmarkTarget{newTarget(NewAssetProjection())}, nil
	case "rbac":
		return []projectionBenchmarkTarget{newTarget(NewRBACProjection())}, nil
	case "content_keys":
		return []projectionBenchmarkTarget{newTarget(NewContentKeyProjection())}, nil
	case "infallible_content_view":
		// Every Server Content View component that needs no DEK resolver.
		roomDirectory := NewRoomDirectoryProjection()
		serverConfig := NewConfigProjection()
		roomGroupLayout := NewRoomGroupLayoutProjection()
		eventIDs := newEventIDTable()
		timeline := newRoomTimelineProjection(eventIDs)
		callState := NewCallStateProjection()
		assets := NewAssetProjection()
		threads := newThreadProjection(eventIDs)
		reactions := newReactionProjection(eventIDs)
		contentKeys := NewContentKeyProjection()
		rbac := NewRBACProjection()
		sources := newNotificationSourceProjection(threads, timeline)
		view := newServerContentView(
			newServerContentComponent("room_directory", roomDirectory, roomDirectory),
			newInfallibleServerContentComponent("server_config", serverConfig, serverConfig.Apply),
			newInfallibleServerContentComponent("room_group_layout", roomGroupLayout, roomGroupLayout.Apply),
			newInfallibleServerContentComponent("room_timeline", timeline, timeline.Apply),
			newInfallibleServerContentComponent("call_state", callState, callState.Apply),
			newInfallibleServerContentComponent("assets", assets, assets.Apply),
			newInfallibleServerContentComponent("threads", threads, threads.Apply),
			newInfallibleServerContentComponent("reactions", reactions, reactions.Apply),
			newInfallibleServerContentComponent("content_keys", contentKeys, contentKeys.Apply),
			newInfallibleServerContentComponent("rbac", rbac, rbac.Apply),
			newInfallibleServerContentComponent("notification_decisions", sources, sources.Apply),
		)
		return []projectionBenchmarkTarget{newContentViewBenchmarkTarget(view, eventIDs,
			roomDirectory, serverConfig, roomGroupLayout, timeline, callState,
			assets, threads, reactions, contentKeys, rbac, sources,
		)}, nil
	case "content_view_timeline_and_threads":
		eventIDs := newEventIDTable()
		timeline := newRoomTimelineProjection(eventIDs)
		threads := newThreadProjection(eventIDs)
		view := newServerContentView(
			newInfallibleServerContentComponent("room_timeline", timeline, timeline.Apply),
			newInfallibleServerContentComponent("threads", threads, threads.Apply),
		)
		return []projectionBenchmarkTarget{newContentViewBenchmarkTarget(view, eventIDs, timeline, threads)}, nil
	default:
		return nil, fmt.Errorf("unknown projection benchmark scope %q", scope)
	}
}

// newContentViewBenchmarkTarget applies events through the content view's
// shared prepare-and-commit barrier, as the production projector does.
func newContentViewBenchmarkTarget(view *ServerContentView, eventIDs *eventIDTable, components ...events.SnapshotComponentModel) projectionBenchmarkTarget {
	return projectionBenchmarkTarget{
		projection: view,
		subjects:   view.Subjects(),
		apply: func(event *evtv1.Event, subject string, sequence uint64) error {
			mutation, err := view.PrepareSubject(event, subject, sequence)
			if err != nil {
				return err
			}
			mutation.Commit()
			return nil
		},
		complete: view.CompleteStartupReplay,
		estimate: func() int64 {
			_, bytes, _ := view.adminProjectionEstimate(eventIDs, components...)
			return bytes
		},
	}
}

func projectionBenchmarkMatchesAnySubject(filters []string, subject string) bool {
	for _, filter := range filters {
		if projectionBenchmarkSubjectMatches(filter, subject) {
			return true
		}
	}
	return false
}

func projectionBenchmarkSubjectMatches(filter, subject string) bool {
	filterParts := strings.Split(filter, ".")
	subjectParts := strings.Split(subject, ".")
	for i, part := range filterParts {
		if part == ">" {
			return true
		}
		if i >= len(subjectParts) || (part != "*" && part != subjectParts[i]) {
			return false
		}
	}
	return len(filterParts) == len(subjectParts)
}

func projectionBenchmarkWireBytes(fixture []projectionBenchmarkWireEvent) int {
	total := 0
	for _, event := range fixture {
		total += len(event.data)
	}
	return total
}

func writeProjectionBenchmarkHeapProfile(b *testing.B, scope string, logicalMessages int) {
	b.Helper()
	configuredDirectory := os.Getenv("CHATTO_BENCH_HEAP_PROFILE_DIR")
	if configuredDirectory == "" {
		return
	}
	directory := projectionBenchmarkOutputDirectory(b, configuredDirectory)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		b.Fatalf("create heap profile directory: %v", err)
	}
	path := filepath.Join(directory, fmt.Sprintf("%s-%s-messages-%d.pb.gz", projectionBenchmarkFixtureVersion, scope, logicalMessages))
	file, err := os.Create(path)
	if err != nil {
		b.Fatalf("create heap profile: %v", err)
	}
	defer file.Close()
	if err := pprof.WriteHeapProfile(file); err != nil {
		b.Fatalf("write heap profile: %v", err)
	}
}

// Go test binaries run from the package directory, while benchmark paths are
// configured relative to the cli module. Resolve through go.mod so the same
// task works from the repository root, cli, or an IDE.
func projectionBenchmarkOutputDirectory(tb testing.TB, configuredDirectory string) string {
	tb.Helper()
	if filepath.IsAbs(configuredDirectory) {
		return configuredDirectory
	}
	directory, err := os.Getwd()
	if err != nil {
		tb.Fatalf("get benchmark working directory: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(directory, "go.mod")); err == nil {
			return filepath.Clean(filepath.Join(directory, configuredDirectory))
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			tb.Fatalf("resolve benchmark output %q: no go.mod above %q", configuredDirectory, directory)
		}
		directory = parent
	}
}

// BenchmarkBadgeHistory measures retained heap and snapshot size with
// identical recent and mostly expired histories. Run with -benchtime=1x.
func BenchmarkBadgeHistory(b *testing.B) {
	for _, old := range []bool{false, true} {
		b.Run(fmt.Sprintf("expired_%t", old), func(b *testing.B) {
			if b.N != 1 {
				b.Skip("use -benchtime=1x")
			}
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			now := time.Unix(1800000000, 0)
			c := newSharedCompactProjections(0)
			h := generateCompactHistory(42, 1)
			seq := uint64(0)
			apply := func(e *evtv1.Event) {
				seq++
				for _, p := range c.all() {
					if err := p.Apply(e, seq); err != nil {
						b.Fatal(err)
					}
				}
			}
			for _, e := range h.events {
				if e.GetMessagePosted() == nil {
					apply(e)
				}
			}
			b.ResetTimer()
			for i := range 100000 {
				at := now.Add(time.Duration(i-100000) * time.Second)
				if old && i < 90000 {
					at = at.Add(-2 * notificationTTL)
				}
				id := fmt.Sprintf("M%08d", i)
				root := ""
				if i%10 != 0 {
					root = fmt.Sprintf("M%08d", i-i%10)
				}
				apply(&evtv1.Event{Id: id, ActorId: "U2", CreatedAt: timestamppb.New(at), Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1", InThread: root}}})
				if i%17 == 0 {
					apply(&evtv1.Event{Id: "r" + id, CreatedAt: timestamppb.New(at), Event: &evtv1.Event_MessageRetracted{MessageRetracted: &evtv1.MessageRetractedEvent{RoomId: "R1", EventId: id}}})
				}
			}
			b.StopTimer()
			runtime.GC()
			runtime.ReadMemStats(&after)
			b.ReportMetric(float64(after.HeapAlloc-before.HeapAlloc), "heap-B")
			for name, snapshot := range map[string]func() ([]byte, error){"timeline": c.timeline.Snapshot, "sources": c.decisions.Snapshot} {
				data, err := snapshot()
				if err != nil {
					b.Fatal(err)
				}
				b.ReportMetric(float64(len(data)), name+"-B")
			}
			for _, user := range []string{"U1", "U2", "read"} {
				q := badgeQuery{userID: user, roomID: "R1", now: now}
				if user == "read" {
					q.userID = "U1"
					q.readBoundary = func(string) (notificationReadBoundary, bool) {
						return notificationReadBoundary{targetSequence: seq}, true
					}
				}
				start := time.Now()
				for range 1000 {
					_ = c.decisions.withCurrent(now, func(s *notificationDecisionSnapshot) error {
						if s.hasBadgeAttention(q) != (user == "U1") {
							b.Fatal("unexpected attention for " + user)
						}
						return nil
					})
				}
				b.ReportMetric(float64(time.Since(start).Nanoseconds())/1000, user+"-ns")
			}
			runtime.KeepAlive(c)
		})
	}
}
