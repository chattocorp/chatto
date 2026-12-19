package core

import (
	"context"
	"fmt"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

// limitCompoundBatch leaves space for only a prefix of a command. JetStream
// must reject the entire atomic batch without storing that prefix.
func limitCompoundBatch(t *testing.T, ctx context.Context, core *ChattoCore, slots int) {
	t.Helper()
	stream, err := core.js.Stream(ctx, "EVT")
	require.NoError(t, err)
	info, err := stream.Info(ctx)
	require.NoError(t, err)
	cfg := info.Config
	cfg.Discard = jetstream.DiscardNew
	cfg.MaxMsgs = int64(info.State.Msgs) + int64(slots)
	_, err = core.js.UpdateStream(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := core.js.UpdateStream(context.Background(), info.Config)
		require.NoError(t, err)
	})
}

func TestCompoundRoomUpdateRejectsEveryPartialBatch(t *testing.T) {
	for slots := range 5 {
		t.Run(fmt.Sprint(slots), func(t *testing.T) {
			core, _ := setupTestCore(t)
			ctx := testContext(t)
			actor, err := core.CreateUser(ctx, SystemActorID, "compound-manager", "Manager", "password123")
			require.NoError(t, err)
			room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "before", "before")
			require.NoError(t, err)
			require.NoError(t, core.GrantUserGroupPermission(ctx, SystemActorID, room.GroupId, actor.Id, PermRoomManage))
			before, err := core.GetRoom(ctx, KindChannel, room.Id)
			require.NoError(t, err)
			filter := evtstream.RoomAggregate(room.Id).AllEventsFilter()
			beforeSeq, err := core.EventPublisher.LastSubjectSeq(ctx, filter)
			require.NoError(t, err)
			prepared := false
			_, err = core.RoomCommands().updateRoom(ctx, RoomUpdateInput{
				ActorID: actor.Id, RoomID: room.Id, Name: new("after"), Description: new("after"),
				Universal: new(true), SlowModeSeconds: proto.Uint32(30),
				ThreadingMode:        evtv1.RoomThreadingMode_ROOM_THREADING_MODE_REQUIRED.Enum(),
				ShowMembershipEvents: new(false),
			}, func(ctx context.Context) error {
				prepared = true
				limitCompoundBatch(t, ctx, core, slots)
				return nil
			})
			require.True(t, prepared)
			require.Error(t, err)
			afterSeq, err := core.EventPublisher.LastSubjectSeq(ctx, filter)
			require.NoError(t, err)
			require.Equal(t, beforeSeq, afterSeq, "a rejected batch must not persist any room field")
			after, err := core.GetRoom(ctx, KindChannel, room.Id)
			require.NoError(t, err)
			require.Equal(t, before, after)
		})
	}
}

func TestCompoundRoomUpdateRetriesAcrossReplicas(t *testing.T) {
	for _, scenario := range []string{"omitted-name", "name-collision", "permission-revoked"} {
		t.Run(scenario, func(t *testing.T) {
			ns, _ := testutil.StartNATS(t)
			first := startReplica(t, ns, testCoreConfig())
			ctx := testContext(t)
			actor, err := first.CreateUser(ctx, SystemActorID, "compound-manager", "Manager", "password123")
			require.NoError(t, err)
			room, err := first.CreateRoom(ctx, SystemActorID, KindChannel, "", "before", "before")
			require.NoError(t, err)
			require.NoError(t, first.GrantUserGroupPermission(ctx, SystemActorID, room.GroupId, actor.Id, PermRoomManage))
			concurrentManagerID := newRoomManagerForTest(t, ctx, first, "compound-concurrent-manager", room.Id)
			second := startReplica(t, ns, first.config)
			input := RoomUpdateInput{ActorID: actor.Id, RoomID: room.Id, Description: new("after"),
				Universal: new(true), SlowModeSeconds: proto.Uint32(30),
				ShowMembershipEvents: new(false),
				ThreadingMode:        evtv1.RoomThreadingMode_ROOM_THREADING_MODE_REQUIRED.Enum()}
			if scenario == "name-collision" {
				input.Name = new("claimed")
			}
			attempts := 0
			updated, updateErr := first.RoomCommands().updateRoom(ctx, input, func(ctx context.Context) error {
				attempts++
				if attempts != 1 {
					return nil
				}
				if scenario == "name-collision" {
					_, err := second.CreateRoom(ctx, SystemActorID, KindChannel, "", "claimed", "")
					return err
				}
				if scenario == "permission-revoked" {
					if err := second.DenyUserRoomPermission(ctx, SystemActorID, room.Id, actor.Id, PermRoomManage); err != nil {
						return err
					}
				}
				_, err := second.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{
					ActorID: concurrentManagerID, RoomID: room.Id, Name: new("concurrent"),
				})
				return err
			})
			require.Positive(t, attempts)
			if scenario == "omitted-name" {
				require.NoError(t, updateErr)
				require.Equal(t, 2, attempts)
				require.Equal(t, "concurrent", updated.Name)
				require.Equal(t, "after", updated.Description)
				require.True(t, updated.Universal)
				require.EqualValues(t, 30, updated.SlowModeSeconds)
				require.Equal(t, *input.ThreadingMode, updated.ThreadingMode)
				require.False(t, updated.ShowMembershipEvents)
				var previous uint64
				for _, eventType := range []string{evtstream.EventRoomUpdated, evtstream.EventRoomUniversalChanged, evtstream.EventRoomSlowModeChanged, evtstream.EventRoomThreadingModeChanged, evtstream.EventRoomMembershipEventsVisibilityChanged} {
					seq, err := first.EventPublisher.LastSubjectSeq(ctx, evtstream.RoomAggregate(room.Id).Subject(eventType))
					require.NoError(t, err)
					if previous != 0 {
						require.Equal(t, previous+1, seq, "all changed fields must form one contiguous batch")
					}
					previous = seq
				}
				_, err = first.RoomCommands().UpdateRoom(ctx, input)
				require.NoError(t, err)
				seq, err := first.EventPublisher.LastSubjectSeq(ctx, evtstream.RoomAggregate(room.Id).AllEventsFilter())
				require.NoError(t, err)
				require.Equal(t, previous, seq, "an unchanged patch must not append facts")
				return
			}
			if scenario == "name-collision" {
				require.ErrorIs(t, updateErr, ErrRoomNameExists)
			} else {
				require.ErrorIs(t, updateErr, ErrPermissionDenied)
			}
			unchanged, err := first.GetRoom(ctx, KindChannel, room.Id)
			require.NoError(t, err)
			require.Equal(t, "before", unchanged.Description)
			require.False(t, unchanged.Universal)
			require.True(t, unchanged.ShowMembershipEvents)
			require.Zero(t, unchanged.SlowModeSeconds)
			require.Equal(t, evtv1.RoomThreadingMode_ROOM_THREADING_MODE_ENABLED, unchanged.ThreadingMode)
		})
	}
}

func TestCompoundReplyEchoDM(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "compound-dm-author", "Author", "password123")
	require.NoError(t, err)
	peer, err := core.CreateUser(ctx, SystemActorID, "compound-dm-peer", "Peer", "password123")
	require.NoError(t, err)
	room, _, err := core.FindOrCreateDM(ctx, author.Id, []string{peer.Id})
	require.NoError(t, err)
	root, err := core.Messages().PostMessage(ctx, MessagePostInput{ActorID: author.Id, RoomID: room.Id, Body: "root"})
	require.NoError(t, err)
	reply, err := core.Messages().PostMessage(ctx, MessagePostInput{ActorID: author.Id, RoomID: room.Id, Body: "reply", ThreadRootEventID: root.Event.Id, AlsoSendToChannel: true})
	require.NoError(t, err)
	echoID, exists := core.roomModel.channelEchoEventID(reply.Event.Id)
	require.True(t, exists)
	echo, err := core.GetRoomEventByEventID(ctx, KindDM, room.Id, echoID)
	require.NoError(t, err)
	require.Equal(t, reply.Event.Id, echo.GetMessagePosted().GetEchoOfEventId())
	require.EqualValues(t, 1, core.GetThreadMetadata(root.Event.Id).ReplyCount)
	agg := evtstream.RoomAggregate(room.Id)
	_, bodySeq, err := core.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventMessageBody))
	require.NoError(t, err)
	posts, echoSeq, err := core.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventMessagePosted))
	require.NoError(t, err)
	require.Len(t, posts, 3)
	require.Equal(t, bodySeq+2, echoSeq, "body, reply, and echo must be adjacent")
}

func TestCompoundReplyEchoRejectsEveryPartialBatch(t *testing.T) {
	for _, existingThread := range []bool{false, true} {
		batchSize := 4 // body, initial thread, reply, echo
		if existingThread {
			batchSize = 3
		}
		for slots := 0; slots < batchSize; slots++ {
			t.Run(fmt.Sprintf("existing=%t/slots=%d", existingThread, slots), func(t *testing.T) {
				core, _ := setupTestCore(t)
				ctx := testContext(t)
				actor, err := core.CreateUser(ctx, SystemActorID, "compound-author", "Author", "password123")
				require.NoError(t, err)
				room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "echo", "")
				require.NoError(t, err)
				require.NoError(t, core.GrantUserRoomPermission(ctx, SystemActorID, room.Id, actor.Id, PermMessageEcho))
				_, err = core.JoinRoom(ctx, actor.Id, KindChannel, actor.Id, room.Id)
				require.NoError(t, err)
				root, err := core.Messages().PostMessage(ctx, MessagePostInput{ActorID: actor.Id, RoomID: room.Id, Body: "root", CreateThread: existingThread})
				require.NoError(t, err)
				filter := evtstream.RoomAggregate(room.Id).AllEventsFilter()
				beforeSeq, err := core.EventPublisher.LastSubjectSeq(ctx, filter)
				require.NoError(t, err)
				_, err = core.PostMessage(ctx, KindChannel, room.Id, actor.Id, "reply", nil, root.Event.Id, "", nil, true,
					withPostMessageAttemptPrepared(func(ctx context.Context) error {
						limitCompoundBatch(t, ctx, core, slots)
						return nil
					}))
				require.Error(t, err)
				afterSeq, err := core.EventPublisher.LastSubjectSeq(ctx, filter)
				require.NoError(t, err)
				require.Equal(t, beforeSeq, afterSeq, "no body, thread, reply, or echo may survive a rejected batch")
			})
		}
	}
}

func TestCompoundReplyEchoRetriesAcrossReplicas(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		t.Run(fmt.Sprintf("revoke=%t", revoke), func(t *testing.T) {
			ns, _ := testutil.StartNATS(t)
			first := startReplica(t, ns, testCoreConfig())
			ctx := testContext(t)
			actor, err := first.CreateUser(ctx, SystemActorID, "compound-author", "Author", "password123")
			require.NoError(t, err)
			room, err := first.CreateRoom(ctx, SystemActorID, KindChannel, "", "echo", "")
			require.NoError(t, err)
			_, err = first.JoinRoom(ctx, actor.Id, KindChannel, actor.Id, room.Id)
			require.NoError(t, err)
			require.NoError(t, first.GrantUserRoomPermission(ctx, SystemActorID, room.Id, actor.Id, PermMessageEcho))
			root, err := first.Messages().PostMessage(ctx, MessagePostInput{ActorID: actor.Id, RoomID: room.Id, Body: "root"})
			require.NoError(t, err)
			second := startReplica(t, ns, first.config)
			input := MessagePostInput{ActorID: actor.Id, RoomID: room.Id, Body: "reply", ThreadRootEventID: root.Event.Id, AlsoSendToChannel: true}
			attempts := 0
			reply, postErr := first.PostMessage(ctx, KindChannel, room.Id, actor.Id, input.Body, nil, root.Event.Id, "", nil, true,
				withPostMessageCommitAuthorization(func(ctx context.Context, threadID string) error {
					_, err := first.Messages().AuthorizePost(ctx, authorizationInputForPost(input, threadID))
					return err
				}),
				withPostMessageAttemptPrepared(func(ctx context.Context) error {
					attempts++
					if attempts != 1 {
						return nil
					}
					_, err := second.Messages().PostMessage(ctx, MessagePostInput{ActorID: actor.Id, RoomID: room.Id, Body: "concurrent reply", ThreadRootEventID: root.Event.Id})
					if err != nil {
						return err
					}
					if revoke {
						return second.DenyUserRoomPermission(ctx, SystemActorID, room.Id, actor.Id, PermMessageEcho)
					}
					return nil
				}))
			if revoke {
				require.ErrorIs(t, postErr, ErrPermissionDenied)
				require.Nil(t, reply)
			} else {
				require.NoError(t, postErr)
				require.Equal(t, 2, attempts)
				echoID, exists := first.roomModel.channelEchoEventID(reply.Id)
				require.True(t, exists, "the echo must be projected before return")
				echo, err := first.GetRoomEventByEventID(ctx, KindChannel, room.Id, echoID)
				require.NoError(t, err)
				require.Equal(t, reply.Id, echo.GetMessagePosted().GetEchoOfEventId())
			}
			agg := evtstream.RoomAggregate(room.Id)
			created, _, err := first.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventThreadCreated))
			require.NoError(t, err)
			require.Len(t, created, 1, "the retry must not create the thread a second time")
			posts, _, err := first.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventMessagePosted))
			require.NoError(t, err)
			wantPosts := 4 // root, concurrent reply, requested reply, echo
			if revoke {
				wantPosts = 2
			}
			require.Len(t, posts, wantPosts)
		})
	}
}

func TestCompoundRoomCreation(t *testing.T) {
	for _, private := range []bool{false, true} {
		size := 4
		if private {
			size++
		}
		for slots := range size + 1 {
			t.Run(fmt.Sprintf("private=%t/slots=%d", private, slots), func(t *testing.T) {
				c, _ := setupTestCore(t)
				ctx := testContext(t)
				actor := mustCreateUser(t, ctx, c, SystemActorID, "creator", "Creator", "password123")
				groupID := seedLobbyID(t, c)
				require.NoError(t, c.GrantUserGroupPermission(ctx, SystemActorID, groupID, actor.Id, PermRoomCreate))
				before, err := c.EventPublisher.LastStreamSeq(ctx)
				require.NoError(t, err)
				decisions := c.rbacModel.rbac.Projection().Decisions()
				group, err := c.GetRoomGroup(ctx, groupID)
				require.NoError(t, err)
				limitCompoundBatch(t, ctx, c, slots)
				room, createErr := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: actor.Id, GroupID: groupID, Name: "atomic", Private: private})
				facts, _, err := c.EventPublisher.SubjectEventsWithSubjectsAfter(ctx, evtstream.EventSubjectFilter(), before)
				require.NoError(t, err)
				if slots < size {
					require.Error(t, createErr)
					require.Empty(t, facts)
					rooms, err := c.ListRooms(ctx, KindChannel)
					require.NoError(t, err)
					require.Empty(t, rooms)
					current, err := c.GetRoomGroup(ctx, groupID)
					require.NoError(t, err)
					require.Equal(t, group, current)
					memberships, err := c.roomMemberships.GetUserRoomMemberships(ctx, KindChannel, actor.Id)
					require.NoError(t, err)
					require.Empty(t, memberships)
					require.Equal(t, decisions, c.rbacModel.rbac.Projection().Decisions())
					return
				}
				require.NoError(t, createErr)
				agg := evtstream.RoomAggregate(room.Id)
				want := []string{agg.Subject(evtstream.EventRoomCreated), evtstream.GroupAggregate(groupID).Subject(evtstream.EventRoomAddedToGroup)}
				if private {
					want = append(want, agg.Subject(evtstream.EventUserJoinedRoom))
				}
				grant := evtstream.RBACScopedAggregate(room.Id).Subject(evtstream.EventRBACPermissionGranted)
				want = append(want, grant, grant)
				require.Len(t, facts, size)
				for i, fact := range facts {
					require.Equal(t, before+uint64(i)+1, fact.Sequence)
					require.Equal(t, want[i], fact.Subject)
					if i >= size-2 {
						require.Equal(t, SystemActorID, fact.Event.ActorId)
					}
				}
				requireCreatorDecisions(t, ctx, c, room.Id, actor.Id, DecisionAllow)
				require.Equal(t, private, c.roomModel.hasExplicitRoomMembership(room.Id, actor.Id))
			})
		}
	}
}

func TestUniversalEnableRetriesGroupMove(t *testing.T) {
	for _, compound := range []bool{false, true} {
		for _, allowed := range []bool{false, true} {
			t.Run(fmt.Sprintf("compound=%t/allowed=%t", compound, allowed), func(t *testing.T) {
				ns, _ := testutil.StartNATS(t)
				first := startReplica(t, ns, testCoreConfig())
				ctx := testContext(t)
				target := mustCreateRoomGroup(t, ctx, first, SystemActorID, "target", "")
				room := mustCreateRoom(t, ctx, first, SystemActorID, KindChannel, seedLobbyID(t, first), "before", "before")
				manager := newRoomManagerForTest(t, ctx, first, "manager", room.Id)
				require.NoError(t, first.GrantUserGroupPermission(ctx, SystemActorID, room.GroupId, manager, PermRoomManage))
				if allowed {
					require.NoError(t, first.GrantUserGroupPermission(ctx, SystemActorID, target.Id, manager, PermRoomManage))
				}
				room, err := first.GetRoom(ctx, KindChannel, room.Id)
				require.NoError(t, err)
				second := startReplica(t, ns, first.config)
				filter := evtstream.RoomAggregate(room.Id).AllEventsFilter()
				before, err := first.EventPublisher.LastSubjectSeq(ctx, filter)
				require.NoError(t, err)
				input := RoomUpdateInput{ActorID: manager, RoomID: room.Id, Universal: new(true)}
				if compound {
					input.Name = new("after")
					input.Description = new("after")
					input.SlowModeSeconds = new(uint32(30))
				}
				attempts := 0
				updated, err := first.RoomCommands().updateRoom(ctx, input, func(ctx context.Context) error {
					attempts++
					if attempts == 1 {
						return second.RoomLayout().MoveRoomToGroup(ctx, SystemActorID, room.Id, target.Id)
					}
					return nil
				})
				if allowed {
					require.NoError(t, err)
					require.Equal(t, 2, attempts)
					require.True(t, updated.Universal)
					require.Equal(t, target.Id, updated.GroupId)
					if compound {
						require.Equal(t, "after", updated.Name)
						require.Equal(t, "after", updated.Description)
						require.EqualValues(t, 30, updated.SlowModeSeconds)
					}
					return
				}
				require.ErrorIs(t, err, ErrPermissionDenied)
				require.Equal(t, 1, attempts)
				after, err := first.EventPublisher.LastSubjectSeq(ctx, filter)
				require.NoError(t, err)
				require.Equal(t, before, after)
				current, err := first.GetRoom(ctx, KindChannel, room.Id)
				require.NoError(t, err)
				room.GroupId = target.Id
				require.Equal(t, room, current)
			})
		}
	}
}

func TestRoomCreatorGrantsReplay(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	c := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	actor := mustCreateUser(t, ctx, c, SystemActorID, "creator", "Creator", "password123")
	groupID := seedLobbyID(t, c)
	require.NoError(t, c.GrantUserGroupPermission(ctx, SystemActorID, groupID, actor.Id, PermRoomCreate))
	// The trusted command writes the same room and layout facts as a pre-upgrade creation.
	historical := mustCreateRoom(t, ctx, c, actor.Id, KindChannel, groupID, "historical", "")
	create := func(name string) string {
		t.Helper()
		room, err := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: actor.Id, GroupID: groupID, Name: name})
		require.NoError(t, err)
		return room.Id
	}
	original, cleared := create("original"), create("cleared")
	snapshot, err := c.rbacModel.rbac.Projection().Snapshot()
	require.NoError(t, err)
	position, err := c.EventPublisher.LastStreamSeq(ctx)
	require.NoError(t, err)
	for _, perm := range []Permission{PermRoomManage, PermRoomInvite} {
		require.NoError(t, c.ClearUserRoomPermissionState(ctx, SystemActorID, cleared, actor.Id, perm))
	}
	fresh := startReplica(t, ns, c.config)
	restored := NewRBACProjection()
	require.NoError(t, restored.Restore(snapshot))
	tail, _, err := c.EventPublisher.SubjectEventsWithSubjectsAfter(ctx, evtstream.RBACSubjectFilter(), position)
	require.NoError(t, err)
	require.Len(t, tail, 2)
	for _, fact := range tail {
		require.NoError(t, restored.Apply(fact.Event, fact.Sequence))
	}
	for id, want := range map[string]DecisionKind{historical.Id: DecisionNone, original: DecisionAllow, cleared: DecisionNone} {
		requireCreatorDecisions(t, ctx, fresh, id, actor.Id, want)
		for _, perm := range []Permission{PermRoomManage, PermRoomInvite} {
			require.Equal(t, want, restored.GetDecision(ScopeRoom, id, actor.Id, perm))
		}
	}
}

// afterCreateAuthorization injects a conflict after the first stable decision
// without changing the authorization model used by background services.
type afterCreateAuthorization struct {
	roomCommandAuthorization
	after func()
}

func (a *afterCreateAuthorization) authorizeAtStableInputs(ctx context.Context, check func() error) error {
	if err := a.roomCommandAuthorization.authorizeAtStableInputs(ctx, check); err != nil {
		return err
	}
	if a.after != nil {
		a.after()
		a.after = nil
	}
	return nil
}

func TestCompoundRoomCreationRechecksPermissions(t *testing.T) {
	for _, revoked := range []Permission{PermRoomCreate, PermRoomManage} {
		t.Run(string(revoked), func(t *testing.T) {
			c, _ := setupTestCore(t)
			ctx := testContext(t)
			actor := mustCreateUser(t, ctx, c, SystemActorID, "creator", "Creator", "password123")
			groupID := seedLobbyID(t, c)
			for _, perm := range []Permission{PermRoomCreate, PermRoomManage} {
				require.NoError(t, c.GrantGroupPermission(ctx, SystemActorID, groupID, RoleEveryone, perm))
			}
			commands := *c.RoomCommands()
			var conflictSeq uint64
			commands.authorization = &afterCreateAuthorization{commands.authorization, func() {
				require.NoError(t, c.ClearGroupPermissionState(ctx, SystemActorID, groupID, RoleEveryone, revoked))
				// Force a layout conflict without changing any rooms.
				mustCreateRoomGroup(t, ctx, c, SystemActorID, "concurrent", "")
				seq, err := c.EventPublisher.LastStreamSeq(ctx)
				require.NoError(t, err)
				conflictSeq = seq
			}}
			_, err := commands.CreateRoom(ctx, RoomCreateInput{ActorID: actor.Id, GroupID: groupID, Name: "project", Universal: true})
			require.ErrorIs(t, err, ErrPermissionDenied)
			require.NotZero(t, conflictSeq)
			after, err := c.EventPublisher.LastStreamSeq(ctx)
			require.NoError(t, err)
			require.Equal(t, conflictSeq, after)
		})
	}
}
