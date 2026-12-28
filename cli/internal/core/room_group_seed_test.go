package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/charmbracelet/log"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

// seedLobbyID returns the ID of the seed "Lobby" group.
func seedLobbyID(t *testing.T, core *ChattoCore) string {
	t.Helper()
	groups, err := core.ListRoomGroupsOrdered(testContext(t), KindChannel)
	require.NoError(t, err)
	for _, group := range groups {
		if group.GetName() == SeedDefaultRoomGroupName {
			return group.GetId()
		}
	}
	t.Fatal("seed Lobby group not found")
	return ""
}

// A fresh server gets only "Lobby". Conversations need no group (ADR-134).
func TestSeedRoomGroups_FreshServerGetsOnlyLobby(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	groups, err := core.ListRoomGroupsOrdered(ctx, KindChannel)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, SeedDefaultRoomGroupName, groups[0].GetName())
	grants, _, err := core.GetGroupRolePermissions(ctx, groups[0].GetId(), RoleEveryone)
	require.NoError(t, err)
	require.Empty(t, grants)
}

func TestSeedRoomGroups_AfterAllGroupsDeletedCreatesLobbyAgain(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	lobbyID := seedLobbyID(t, core)

	require.NoError(t, core.roomLayout.DeleteRoomGroup(ctx, SystemActorID, lobbyID))
	require.NoError(t, core.ensureChannelRoomsAreInAGroup(ctx))

	groups, err := core.ListRoomGroupsOrdered(ctx, KindChannel)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, SeedDefaultRoomGroupName, groups[0].GetName())
	require.NotEqual(t, lobbyID, groups[0].GetId())
}

// Replicas that boot a fresh server at the same time commit one seed only.
func TestSeedRoomGroups_ConcurrentFreshBootsSeedOnce(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	cfg := config.CoreConfig{
		SecretKey: "test-core-secret",
		Assets:    config.AssetsConfig{SigningSecret: "test-signing-secret"},
	}
	ctx := testContext(t)
	first, err := NewChattoCore(ctx, newReplicaConn(t, ns), cfg)
	require.NoError(t, err)
	second, err := NewChattoCore(ctx, newReplicaConn(t, ns), cfg)
	require.NoError(t, err)

	bootRoomGroupReplicas(t, first, second)

	for _, replica := range []*ChattoCore{first, second} {
		groups, err := replica.ListRoomGroupsOrdered(ctx, KindChannel)
		require.NoError(t, err)
		names := make([]string, 0, len(groups))
		for _, group := range groups {
			names = append(names, group.GetName())
		}
		require.Equal(t, []string{SeedDefaultRoomGroupName}, names)
	}
}

func bootRoomGroupReplicas(t *testing.T, first, second *ChattoCore) {
	t.Helper()
	testutil.StartService(t, "room group replicas", func(ctx context.Context) error {
		g, ctx := errgroup.WithContext(ctx)
		g.Go(func() error { return first.Run(ctx) })
		g.Go(func() error { return second.Run(ctx) })
		return g.Wait()
	}, func(ctx context.Context) error {
		if err := first.WaitForBoot(ctx); err != nil {
			return err
		}
		return second.WaitForBoot(ctx)
	})
}

// A legacy deletion committed only the catalog event, leaving the assignment.
func deleteCatalogRoomOnly(t *testing.T, ctx context.Context, c *ChattoCore, id string) {
	t.Helper()
	_, err := c.roomModel.appendDirectoryEventually(ctx, c.EventPublisher, evtstream.RoomAggregate(id), newEvent(SystemActorID, roomDeletedEvent(id)))
	require.NoError(t, err)
}

func TestRepairDeletedRoomAssignmentsMixedGroup(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	group := seedLobbyID(t, c)
	public := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, group, "public", "")
	first := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, group, "first", "")
	link, err := c.roomLayout.CreateSidebarLink(ctx, SystemActorID, group, "Docs", "/docs")
	require.NoError(t, err)
	creator := mustCreateUser(t, ctx, c, SystemActorID, "creator", "Creator", "password")
	private := mustCreateRoom(t, ctx, c, creator.Id, KindChannel, group, "private", "", func(o *createRoomOptions) { o.private = true })
	second := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, group, "second", "")
	archived := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, group, "archived", "")
	_, err = c.ArchiveRoom(ctx, SystemActorID, KindChannel, archived.Id)
	require.NoError(t, err)
	deleteCatalogRoomOnly(t, ctx, c, first.Id)
	deleteCatalogRoomOnly(t, ctx, c, second.Id)
	const unknown = "unconfirmed-room"
	_, err = c.roomLayout.appendGroupLayoutMutation(ctx, evtstream.GroupAggregate(group), newEvent(SystemActorID, roomAddedToGroupEvent(group, unknown)), func() error { return nil })
	require.NoError(t, err)

	var output bytes.Buffer
	layout := *c.RoomLayout()
	layout.logger = log.New(&output)
	layout.logger.SetFormatter(log.JSONFormatter)
	before, err := c.EventPublisher.LastStreamSeq(ctx)
	require.NoError(t, err)
	require.NoError(t, layout.ensureChannelRoomsAreInAGroup(ctx))
	var entry map[string]any
	require.NoError(t, json.Unmarshal(output.Bytes(), &entry))
	require.Equal(t, float64(2), entry["confirmed"])
	require.Equal(t, float64(2), entry["repaired"])
	require.Equal(t, float64(1), entry["unconfirmed"])
	require.Zero(t, entry["already_resolved"])
	require.Zero(t, entry["deferred"])
	for _, id := range []string{first.Id, second.Id, unknown, group} {
		require.NotContains(t, output.String(), id)
	}

	stored, err := layout.GetRoomGroup(ctx, group)
	require.NoError(t, err)
	require.Equal(t, []string{public.Id, private.Id, archived.Id, unknown}, stored.RoomIds)
	require.Equal(t, []string{"room:" + public.Id, "link:" + link.Id, "room:" + private.Id, "room:" + archived.Id, "room:" + unknown}, sidebarEntryKeys(stored.Entries))
	for _, id := range stored.RoomIds {
		require.Equal(t, group, layout.rooms.roomGroupForRoom(id))
	}
	require.NoError(t, layout.ensureChannelRoomsAreInAGroup(ctx))
	facts, _, err := c.EventPublisher.SubjectEventsWithSubjectsAfter(ctx, evtstream.EventSubjectFilter(), before)
	require.NoError(t, err)
	require.Len(t, facts, 2)
	for i, id := range []string{first.Id, second.Id} {
		require.Empty(t, layout.rooms.roomGroupForRoom(id))
		require.Equal(t, evtstream.GroupAggregate(group).Subject(evtstream.EventRoomRemovedFromGroup), facts[i].Subject)
		require.Equal(t, SystemActorID, facts[i].Event.ActorId)
		require.Equal(t, group, facts[i].Event.GetRoomRemovedFromGroup().GetGroupId())
		require.Equal(t, id, facts[i].Event.GetRoomRemovedFromGroup().GetRoomId())
	}
}

func TestRepairDeletedRoomAssignmentsConcurrentBoots(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	cfg := testCoreConfig()
	ctx := testContext(t)
	var group, kept string
	var ids []string
	t.Run("interrupted pass", func(t *testing.T) {
		c := startReplica(t, ns, cfg)
		group = seedLobbyID(t, c)
		kept = mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, group, "kept", "").Id
		for _, name := range []string{"first", "second", "third"} {
			id := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, group, name, "").Id
			deleteCatalogRoomOnly(t, ctx, c, id)
			ids = append(ids, id)
		}
		// Stop after the first commit and before the next append.
		pass, cancel := context.WithCancel(ctx)
		defer cancel()
		attempts := 0
		err := c.roomLayout.repairDeletedRoomAssignments(pass, ids, func() {
			attempts++
			if attempts == 2 {
				cancel()
			}
		})
		require.ErrorIs(t, err, context.Canceled)
		require.Empty(t, c.roomModel.roomGroupForRoom(ids[0]))
		require.Equal(t, group, c.roomModel.roomGroupForRoom(ids[1]))
	})
	require.Len(t, ids, 3)
	first, err := NewChattoCore(ctx, newReplicaConn(t, ns), cfg)
	require.NoError(t, err)
	second, err := NewChattoCore(ctx, newReplicaConn(t, ns), cfg)
	require.NoError(t, err)
	bootRoomGroupReplicas(t, first, second)
	replay := startReplica(t, ns, cfg)
	for _, c := range []*ChattoCore{first, second, replay} {
		require.NoError(t, c.WaitForProjectionsCurrent(ctx))
		g, err := c.GetRoomGroup(ctx, group)
		require.NoError(t, err)
		require.Equal(t, []string{kept}, g.RoomIds)
		require.Equal(t, []string{"room:" + kept}, sidebarEntryKeys(g.Entries))
		for _, id := range ids {
			require.Empty(t, c.roomModel.roomGroupForRoom(id))
		}
	}
	facts, _, err := replay.EventPublisher.SubjectEvents(ctx, evtstream.GroupAggregate(group).Subject(evtstream.EventRoomRemovedFromGroup))
	require.NoError(t, err)
	var removed []string
	for _, event := range facts {
		require.Equal(t, SystemActorID, event.ActorId)
		removed = append(removed, event.GetRoomRemovedFromGroup().GetRoomId())
	}
	require.ElementsMatch(t, ids, removed)
}

func TestRepairDeletedRoomAssignmentsRetriesFreshSnapshot(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	first := startReplica(t, ns, testCoreConfig())
	second := startReplica(t, ns, first.config)
	ctx := testContext(t)
	source := seedLobbyID(t, first)
	target := mustCreateRoomGroup(t, ctx, first, SystemActorID, "Target", "").Id
	kept := mustCreateRoom(t, ctx, first, SystemActorID, KindChannel, target, "kept", "")
	moved := mustCreateRoom(t, ctx, first, SystemActorID, KindChannel, source, "moved", "")
	restored := mustCreateRoom(t, ctx, first, SystemActorID, KindChannel, source, "restored", "")
	deleteCatalogRoomOnly(t, ctx, first, moved.Id)
	deleteCatalogRoomOnly(t, ctx, first, restored.Id)
	require.NoError(t, second.WaitForProjectionsCurrent(ctx))
	attempts := 0
	err := first.roomLayout.repairDeletedRoomAssignments(ctx, []string{moved.Id}, func() {
		attempts++
		if attempts == 1 {
			// A legacy writer changes the assignment after the snapshot.
			_, err := second.roomLayout.appendGroupLayoutMutation(ctx, evtstream.GroupAggregate(target), newEvent(SystemActorID, roomAddedToGroupEvent(target, moved.Id)), func() error { return nil })
			require.NoError(t, err)
		}
	})
	require.NoError(t, err)
	require.Equal(t, 2, attempts)

	// Only the catalog changes. A group-only guard would remove a live room.
	var output bytes.Buffer
	layout := *first.RoomLayout()
	layout.logger = log.New(&output)
	layout.logger.SetFormatter(log.JSONFormatter)
	err = layout.repairDeletedRoomAssignments(ctx, []string{restored.Id, moved.Id}, func() {
		created := roomCreatedEvent(restored.Id, "restored", "", ProtoKindForRoomKind(KindChannel))
		_, err := second.roomModel.appendDirectoryEventually(ctx, second.EventPublisher, evtstream.RoomAggregate(restored.Id), newEvent(SystemActorID, created))
		require.NoError(t, err)
	})
	require.NoError(t, err)
	var entry map[string]any
	require.NoError(t, json.Unmarshal(output.Bytes(), &entry))
	require.Equal(t, float64(2), entry["already_resolved"])
	require.Zero(t, entry["repaired"])
	for _, c := range []*ChattoCore{first, second} {
		require.NoError(t, c.WaitForProjectionsCurrent(ctx))
		require.Empty(t, c.roomModel.roomGroupForRoom(moved.Id))
		require.Equal(t, source, c.roomModel.roomGroupForRoom(restored.Id))
		group, err := c.GetRoomGroup(ctx, target)
		require.NoError(t, err)
		require.Equal(t, []string{"room:" + kept.Id}, sidebarEntryKeys(group.Entries))
	}
	facts, _, err := first.EventPublisher.SubjectEvents(ctx, evtstream.GroupAggregate(target).Subject(evtstream.EventRoomRemovedFromGroup))
	require.NoError(t, err)
	require.Len(t, facts, 1)
	require.Equal(t, moved.Id, facts[0].GetRoomRemovedFromGroup().GetRoomId())
}

func TestRepairDeletedRoomAssignmentsReportsAppendFailure(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	group := seedLobbyID(t, c)
	room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, group, "deleted", "")
	deleteCatalogRoomOnly(t, ctx, c, room.Id)
	limitCompoundBatch(t, ctx, c, 0)

	var output bytes.Buffer
	layout := *c.RoomLayout()
	layout.logger = log.New(&output)
	layout.logger.SetFormatter(log.JSONFormatter)
	err := layout.ensureChannelRoomsAreInAGroup(ctx)
	cause, ok := errors.AsType[*jetstream.APIError](err)
	require.True(t, ok, "expected a JetStream error, got %v", err)
	require.NotEmpty(t, cause.Description)
	require.ErrorContains(t, err, "repair deleted room assignments: ")
	require.ErrorContains(t, err, cause.Description)
	require.Equal(t, group, layout.rooms.roomGroupForRoom(room.Id))
	require.JSONEq(t, `{
		"level": "info", "msg": "Checked deleted room assignments",
		"confirmed": 1, "repaired": 0, "already_resolved": 0, "unconfirmed": 0, "deferred": 0
	}`, output.String())
}

func TestRepairDeletedRoomAssignmentsDefersContention(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	group := seedLobbyID(t, c)
	room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, group, "deleted", "")
	deleteCatalogRoomOnly(t, ctx, c, room.Id)
	var output bytes.Buffer
	layout := *c.RoomLayout()
	layout.logger = log.New(&output)
	layout.logger.SetFormatter(log.JSONFormatter)
	attempts := 0
	err := layout.repairDeletedRoomAssignments(ctx, []string{room.Id}, func() {
		attempts++
		_, err := c.roomLayout.CreateSidebarLink(ctx, SystemActorID, group, "Docs", "/docs")
		require.NoError(t, err)
	})
	require.NoError(t, err)
	require.Equal(t, maxMutationAttempts, attempts)
	require.Equal(t, group, c.roomModel.roomGroupForRoom(room.Id))
	var entry map[string]any
	require.NoError(t, json.Unmarshal(output.Bytes(), &entry))
	require.Equal(t, "warn", entry["level"])
	require.Equal(t, float64(1), entry["deferred"])
	require.Zero(t, entry["repaired"])
	require.NoError(t, layout.ensureChannelRoomsAreInAGroup(ctx))
	require.Empty(t, c.roomModel.roomGroupForRoom(room.Id))
}
