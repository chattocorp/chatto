package core

import (
	"fmt"
	"slices"
	"sort"

	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var threadSnapshotContractID = snapshotContractID("v4", &projectionv1.ThreadProjectionSnapshot{})

func (*ThreadProjection) SnapshotContractID() string {
	return threadSnapshotContractID
}

func (p *ThreadProjection) Snapshot() ([]byte, error) {
	p.RLock()
	defer p.RUnlock()

	snapshot := &projectionv1.ThreadProjectionSnapshot{ReplayGuard: snapshotReplayGuard(p.replayGuard)}
	snapshot.ChannelRoomIds = sortedMapKeys(p.channelRooms)
	for _, roomID := range sortedMapKeys(p.dmRooms) {
		snapshot.DirectMessageRooms = append(snapshot.DirectMessageRooms, &projectionv1.RoomMembershipSnapshot{
			RoomId: roomID, UserIds: sortedMapKeys(p.dmRooms[roomID]),
		})
	}

	for _, root := range sortedHandleKeys(p.eventIDs, p.byThread) {
		thread := &projectionv1.ThreadSnapshot{
			RootEventId: p.eventIDs.Resolve(root),
			RoomId:      p.principalIDs.Resolve(p.summaryByThread[root].room),
		}
		if title := p.titles[root]; title != nil {
			thread.TitleKeyOwnerId = p.principalIDs.Resolve(title.keyOwner)
			thread.TitleSequences = slices.Clone(title.seqs)
			thread.CurrentTitleSequence = title.current
		}
		for _, entry := range p.byThread[root] {
			row := &projectionv1.ThreadTimelineEntrySnapshot{
				EventId:        p.eventIDs.Resolve(entry.event),
				StreamSequence: entry.streamSeq,
				ActorId:        p.principalIDs.Resolve(entry.actor),
				Retracted:      entry.retracted,
			}
			if entry.createdAt != 0 {
				row.CreatedAt = timestamppb.New(projectionTime(entry.createdAt))
			}
			thread.Entries = append(thread.Entries, row)
		}
		snapshot.Threads = append(snapshot.Threads, thread)
	}

	for f := range p.follows.All() {
		snapshot.Follows = append(snapshot.Follows, &projectionv1.ThreadFollowSnapshot{
			UserId:            p.principalIDs.Resolve(f.user),
			RoomId:            p.principalIDs.Resolve(f.room),
			ThreadRootEventId: p.eventIDs.Resolve(f.root),
			State:             string(f.state.public()),
			Sequence:          f.since,
		})
	}
	sort.Slice(snapshot.Follows, func(i, j int) bool {
		a, b := snapshot.Follows[i], snapshot.Follows[j]
		if a.GetUserId() != b.GetUserId() {
			return a.GetUserId() < b.GetUserId()
		}
		if a.GetRoomId() != b.GetRoomId() {
			return a.GetRoomId() < b.GetRoomId()
		}
		return a.GetThreadRootEventId() < b.GetThreadRootEventId()
	})

	type messageRow struct {
		eventID string
		ref     threadMessageRef
	}
	messages := make([]messageRow, 0, len(p.messageRefs))
	for i, ref := range p.messageRefs {
		if ref.room != 0 {
			messages = append(messages, messageRow{eventID: p.eventIDs.Resolve(eventHandle(i + 1)), ref: ref})
		}
	}
	sort.Slice(messages, func(i, j int) bool { return messages[i].eventID < messages[j].eventID })
	for _, message := range messages {
		snapshot.Messages = append(snapshot.Messages, &projectionv1.ThreadMessageSnapshot{
			EventId: message.eventID, RoomId: p.principalIDs.Resolve(message.ref.room), ThreadRootEventId: p.eventIDs.Resolve(message.ref.root),
		})
	}

	interactions := make([]*projectionv1.ThreadInteractionSnapshot, 0, len(p.interactions))
	for key, room := range p.interactions {
		interactions = append(interactions, &projectionv1.ThreadInteractionSnapshot{
			UserId: p.principalIDs.Resolve(key.user), RoomId: p.principalIDs.Resolve(room), ThreadRootEventId: p.eventIDs.Resolve(key.root),
		})
	}
	sort.Slice(interactions, func(i, j int) bool {
		a, b := interactions[i], interactions[j]
		if a.UserId != b.UserId {
			return a.UserId < b.UserId
		}
		if a.RoomId != b.RoomId {
			return a.RoomId < b.RoomId
		}
		return a.ThreadRootEventId < b.ThreadRootEventId
	})
	snapshot.Interactions = interactions

	snapshot.ShreddedUserIds = sortedMapKeys(p.shreddedUsers)
	return proto.MarshalOptions{Deterministic: true}.Marshal(snapshot)
}

// Restore replaces the projection state with a snapshot. Empty data restores
// an empty projection. A failed restore leaves the current state unchanged; it
// can only add IDs to the append-only event ID table.
func (p *ThreadProjection) Restore(data []byte) error {
	var snapshot projectionv1.ThreadProjectionSnapshot
	if err := proto.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("unmarshal Thread projection snapshot: %w", err)
	}
	// The restored model interns into the same table so handles stay shared
	// with the other ServerContentView components.
	restored := newThreadProjection(p.eventIDs)
	if len(data) > 0 {
		if err := restored.loadSnapshot(&snapshot); err != nil {
			return err
		}
	}
	p.Lock()
	p.threadProjectionState = restored.threadProjectionState
	p.Unlock()
	return nil
}

// loadSnapshot fills an empty, unpublished projection from a snapshot.
func (p *ThreadProjection) loadSnapshot(snapshot *projectionv1.ThreadProjectionSnapshot) error {
	if err := insertUniqueIDs(p.channelRooms, snapshot.GetChannelRoomIds(),
		"Thread projection snapshot has empty channel room id", "Thread projection snapshot repeats channel room"); err != nil {
		return err
	}
	for _, room := range snapshot.GetDirectMessageRooms() {
		roomID := room.GetRoomId()
		if roomID == "" {
			return fmt.Errorf("Thread projection snapshot has empty direct-message room id")
		}
		if _, duplicate := p.dmRooms[roomID]; duplicate {
			return fmt.Errorf("Thread projection snapshot repeats direct-message room %q", roomID)
		}
		if _, channel := p.channelRooms[roomID]; channel {
			return fmt.Errorf("Thread projection snapshot room %q has conflicting kinds", roomID)
		}
		members := make(map[string]struct{})
		for _, userID := range room.GetUserIds() {
			if userID == "" {
				return fmt.Errorf("Thread projection snapshot has empty DM member id")
			}
			if !insertUnique(members, userID, struct{}{}) {
				return fmt.Errorf("Thread projection snapshot repeats DM member")
			}
		}
		p.dmRooms[roomID] = members
	}

	for _, message := range snapshot.GetMessages() {
		eventID := message.GetEventId()
		roomID := message.GetRoomId()
		rootID := message.GetThreadRootEventId()
		if eventID == "" || roomID == "" || rootID == "" {
			return fmt.Errorf("Thread projection snapshot has invalid message mapping")
		}
		if !p.isInteractionRoomLocked(roomID) {
			return fmt.Errorf("Thread projection snapshot message %q has unknown room", eventID)
		}
		handle := p.eventIDs.Intern(eventID)
		if _, duplicate := p.messageRefs.get(handle); duplicate {
			return fmt.Errorf("Thread projection snapshot repeats message mapping %q", eventID)
		}
		p.messageRefs.set(handle, threadMessageRef{room: p.principalIDs.Intern(roomID), root: p.eventIDs.Intern(rootID)})
	}

	if err := insertUniqueIDs(p.shreddedUsers, snapshot.GetShreddedUserIds(),
		"Thread projection snapshot has empty shredded user id", "Thread projection snapshot repeats shredded user"); err != nil {
		return err
	}
	// A historical reply or channel echo can itself root a thread. Its
	// message reference still points to the original thread. Restore threads
	// and interactions independently of that reference, as Apply does.
	for _, thread := range snapshot.GetThreads() {
		rootID := thread.GetRootEventId()
		if rootID == "" || thread.GetRoomId() == "" {
			return fmt.Errorf("Thread projection snapshot has incomplete thread identity")
		}
		root := p.eventIDs.Intern(rootID)
		if _, exists := p.byThread[root]; exists {
			return fmt.Errorf("Thread projection snapshot repeats thread %q", rootID)
		}
		summary := p.ensureThreadLocked(root, thread.GetRoomId())
		entries := make([]threadEntry, 0, len(thread.GetEntries()))
		for _, row := range thread.GetEntries() {
			if row.GetEventId() == "" {
				return fmt.Errorf("Thread projection snapshot has invalid entry in thread %q", rootID)
			}
			entry := threadEntry{
				event:     p.eventIDs.Intern(row.GetEventId()),
				streamSeq: row.GetStreamSequence(),
				actor:     p.principalIDs.Intern(row.GetActorId()),
				retracted: row.GetRetracted(),
			}
			if !insertUnique(p.replyRoots, entry.event, root) {
				return fmt.Errorf("Thread projection snapshot repeats timeline entry %q", row.GetEventId())
			}
			if at := row.GetCreatedAt(); at != nil {
				if err := at.CheckValid(); err != nil {
					return fmt.Errorf("Thread projection snapshot reply %q timestamp: %w", row.GetEventId(), err)
				}
				entry.createdAt = projectionUnixNanos(at.AsTime())
			}
			entries = append(entries, entry)
			p.applyReplyToSummaryLocked(summary, entry)
		}
		p.byThread[root] = entries
		if len(thread.GetTitleSequences()) > 0 {
			current := thread.GetCurrentTitleSequence()
			if thread.GetTitleKeyOwnerId() == "" || (current != 0 && !slices.Contains(thread.GetTitleSequences(), current)) {
				return fmt.Errorf("Thread projection snapshot has invalid title in thread %q", rootID)
			}
			p.titles[root] = &threadTitleState{
				keyOwner: p.principalIDs.Intern(thread.GetTitleKeyOwnerId()),
				seqs:     slices.Clone(thread.GetTitleSequences()),
				current:  current,
			}
		}
	}

	for _, follow := range snapshot.GetFollows() {
		state := ThreadFollowState(follow.GetState())
		if state != ThreadFollowStateFollowing && state != ThreadFollowStateUnfollowed {
			return fmt.Errorf("Thread projection snapshot has invalid follow state %q", state)
		}
		if follow.GetUserId() == "" || follow.GetRoomId() == "" || follow.GetThreadRootEventId() == "" {
			return fmt.Errorf("Thread projection snapshot has incomplete follow identity")
		}
		key := threadFollowKey{
			user:               p.principalIDs.Intern(follow.GetUserId()),
			threadFollowTarget: threadFollowTarget{room: p.principalIDs.Intern(follow.GetRoomId()), root: p.eventIDs.Intern(follow.GetThreadRootEventId())},
		}
		if _, duplicate := p.follows.Get(key); duplicate {
			return fmt.Errorf("Thread projection snapshot repeats follow state")
		}
		if (state == ThreadFollowStateFollowing) != (follow.GetSequence() != 0) {
			return fmt.Errorf("Thread projection snapshot has invalid follow sequence")
		}
		p.setThreadFollowStateLocked(follow.GetUserId(), follow.GetRoomId(), follow.GetThreadRootEventId(), state, follow.GetSequence())
	}

	for _, row := range snapshot.GetInteractions() {
		userID := row.GetUserId()
		roomID := row.GetRoomId()
		rootID := row.GetThreadRootEventId()
		if userID == "" || roomID == "" || rootID == "" {
			return fmt.Errorf("Thread projection snapshot has incomplete interaction identity")
		}
		if !p.isInteractionRoomLocked(roomID) {
			return fmt.Errorf("Thread projection snapshot interaction has unknown room %q", roomID)
		}
		room := p.principalIDs.Intern(roomID)
		root := p.eventIDs.Intern(rootID)
		key := threadInteractionKey{user: p.principalIDs.Intern(userID), root: root}
		if !insertUnique(p.interactions, key, room) {
			return fmt.Errorf("Thread projection snapshot repeats interaction")
		}
	}

	if snapshot.GetReplayGuard() == nil {
		return fmt.Errorf("Thread projection snapshot is missing replay guard")
	}
	guard, err := restoreReplayGuard(snapshot.GetReplayGuard())
	if err != nil {
		return fmt.Errorf("Thread projection snapshot replay guard: %w", err)
	}
	p.replayGuard = guard
	return nil
}

func sortedMapKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
