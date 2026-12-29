package core

import (
	"context"
	"fmt"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// createRoom serves trusted callers after authorization. It commits creation,
// group membership and optional defaults atomically, then waits for their views.
func (s *RoomCommandModel) createRoom(ctx context.Context, actorID string, kind RoomKind, groupID, name, description string, opts ...CreateRoomOption) (*readmodel.Room, error) {
	options := collectCreateRoomOptions(opts)
	if err := validateRoomName(name, options.private); err != nil {
		return nil, err
	}
	if err := ValidateRoomDescription(description); err != nil {
		return nil, err
	}
	if options.private && (kind != KindChannel || options.universal || actorID == SystemActorID) {
		return nil, invalidArgument("private rooms require a channel and a creator, and cannot be universal")
	}
	if options.conversation && (!options.private || groupID != "") {
		return nil, invalidArgument("a conversation is a private room without a room group")
	}
	name = normalizeRoomName(name)
	if options.conversation && name != "" {
		return nil, invalidArgument("conversations cannot have a name")
	}
	if kind == KindDM && options.universal {
		return nil, fmt.Errorf("DM rooms cannot be universal")
	}
	if kind == KindDM && options.applyAnnouncementsDefaults {
		return nil, fmt.Errorf("DM rooms cannot use announcements defaults")
	}
	if kind == KindDM && options.threadingMode != evtv1.RoomThreadingMode_ROOM_THREADING_MODE_UNSPECIFIED {
		return nil, invalidArgument("DM rooms cannot configure threading")
	}
	if kind == KindChannel && options.threadingMode != evtv1.RoomThreadingMode_ROOM_THREADING_MODE_UNSPECIFIED && !IsValidRoomThreadingMode(options.threadingMode) {
		return nil, invalidArgument("invalid room threading mode")
	}
	if options.format != evtv1.RoomFormat_ROOM_FORMAT_UNSPECIFIED && (kind != KindChannel || !isValidRoomFormat(options.format)) {
		return nil, invalidArgument("invalid room format")
	}
	threadingMode, err := forumThreadingMode(options.format, options.threadingMode)
	if err != nil {
		return nil, err
	}
	threadingMode = normalizedRoomThreadingMode(ProtoKindForRoomKind(kind), threadingMode)
	format := effectiveRoomFormat(ProtoKindForRoomKind(kind), options.format)

	if groupID != "" {
		if _, err := s.rooms.GetRoomGroup(ctx, groupID); err != nil {
			return nil, err
		}
	} else if kind == KindChannel && !options.conversation {
		groups, err := s.rooms.ListRoomGroupsOrdered(ctx, KindChannel)
		if err != nil {
			return nil, fmt.Errorf("lookup default group: %w", err)
		}
		if len(groups) > 0 {
			groupID = groups[0].Id
		}
	}

	room_id := NewRoomID()

	room := &readmodel.Room{
		Id:                   room_id,
		Kind:                 ProtoKindForRoomKind(kind),
		Name:                 name,
		Description:          description,
		GroupId:              groupID,
		DefaultRoom:          options.defaultRoom,
		Universal:            options.universal,
		Private:              options.private,
		ThreadingMode:        threadingMode,
		ShowMembershipEvents: true,
		Format:               format,
	}

	createdEvent := newEvent(actorID, &evtv1.Event{
		Event: &evtv1.Event_RoomCreated{
			RoomCreated: &evtv1.RoomCreatedEvent{
				RoomId:        room_id,
				Name:          name,
				Description:   description,
				Kind:          ProtoKindForRoomKind(kind),
				DefaultRoom:   options.defaultRoom,
				Universal:     options.universal,
				Private:       options.private,
				ThreadingMode: threadingMode,
				Format:        format,
			},
		},
	})

	var defaultPermissionEntries []evtstream.BatchEntry
	if options.importContext != nil {
		createdEvent.ImportContext = options.importContext
	}
	if kind == KindChannel && options.applyAnnouncementsDefaults {
		defaultPermissionEntries = rbacSeedEntries(nil, nil, defaultAnnouncementsRoomDecisions(room_id))
	}
	if options.authorizeCreator != nil && actorID != SystemActorID {
		// The room ID is fresh. Both grants are creation facts and need no
		// read of existing RBAC state.
		for _, perm := range []Permission{PermRoomInvite, PermRoomManage} {
			grant := newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_RbacPermissionGranted{
				RbacPermissionGranted: rbacPermissionGrantedEvent(ScopeRoom, room_id, rbacUserSubject, actorID, perm),
			}})
			defaultPermissionEntries = append(defaultPermissionEntries, evtstream.BatchEntry{
				Subject: rbacSubjectForEvent(grant), Event: grant,
			})
		}
	}
	var creatorEntry *evtstream.BatchEntry
	if options.private {
		// Commit the creator's membership with the room so a retry or a failed
		// follow-up request cannot leave a new private room without a member.
		joined := newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_UserJoinedRoom{
			UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: room_id},
		}})
		creatorEntry = &evtstream.BatchEntry{Subject: evtstream.RoomAggregate(room_id).SubjectFor(joined), Event: joined}
	}
	additionalEntries := func(ctx context.Context) ([]evtstream.BatchEntry, error) {
		entries := make([]evtstream.BatchEntry, 0, len(defaultPermissionEntries)+1)
		if groupID != "" {
			groupPosition, err := s.publisher.LastSubjectPosition(ctx, evtstream.GroupSubjectFilter())
			if err != nil {
				return nil, fmt.Errorf("read room-group OCC position before room creation: %w", err)
			}
			if !groupPosition.IsZero() {
				if err := s.rooms.waitForGroupLayout(ctx, groupPosition); err != nil {
					return nil, fmt.Errorf("wait for room group before room creation: %w", err)
				}
			}
			if _, ok := s.rooms.roomGroup(groupID); !ok {
				return nil, ErrRoomGroupNotFound
			}
			if options.authorizeCreator != nil {
				if err := s.authorization.authorizeAtStableInputs(ctx, options.authorizeCreator); err != nil {
					return nil, err
				}
			}
			added := newEvent(actorID, &evtv1.Event{
				Event: &evtv1.Event_RoomAddedToGroup{
					RoomAddedToGroup: &evtv1.RoomAddedToGroupEvent{GroupId: groupID, RoomId: room_id},
				},
			})
			entries = append(entries, evtstream.BatchEntry{
				Subject: evtstream.GroupAggregate(groupID).SubjectFor(added),
				Event:   added,
				Expect:  events.ExpectFilterSeq(evtstream.GroupSubjectFilter(), groupPosition.Seq),
			})
		}
		if creatorEntry != nil {
			entries = append(entries, *creatorEntry)
		}
		entries = append(entries, defaultPermissionEntries...)
		if options.importReceipt != nil {
			for _, entry := range entries {
				entry.Event.ImportContext = options.importContext
			}
			entries = append(entries, options.importReceipt(room_id))
		}
		return entries, nil
	}
	seqs, err := s.publishRoomEventWithNameOCCEntries(ctx, name, !options.private, createdEvent, room_id, additionalEntries)
	if err != nil {
		return nil, err
	}
	createdSeq := seqs[0]

	s.logger.Info("Room created", "kind", kind, "room_id", room_id, "group_id", groupID)

	createdSubject := evtstream.RoomAggregate(room_id).SubjectFor(createdEvent)
	if err := s.rooms.waitForDirectoryAndTimeline(ctx, events.SubjectPosition(createdSubject, createdSeq)); err != nil {
		return nil, err
	}
	if groupID != "" {
		groupEntryIndex := 1
		groupSubject := evtstream.GroupAggregate(groupID).Subject(evtstream.EventRoomAddedToGroup)
		if err := s.rooms.waitForGroupLayout(ctx, events.SubjectPosition(groupSubject, seqs[groupEntryIndex])); err != nil {
			return nil, fmt.Errorf("wait for created room group membership: %w", err)
		}
	}
	if creatorEntry != nil {
		index := 1
		if groupID != "" {
			index++
		}
		if err := s.rooms.waitForDirectoryAndTimeline(ctx, events.SubjectPosition(creatorEntry.Subject, seqs[index])); err != nil {
			return nil, err
		}
	}
	if len(defaultPermissionEntries) > 0 {
		last := len(defaultPermissionEntries) - 1
		if err := s.rbac.waitFor(ctx, events.SubjectPosition(defaultPermissionEntries[last].Subject, seqs[len(seqs)-1])); err != nil {
			return nil, fmt.Errorf("wait for channel room defaults: %w", err)
		}
	}
	return room, nil
}

// publishRoomEventWithNameOCCEntries publishes a name-claiming room event
// (RoomCreated or RoomUpdated) with cluster-wide name uniqueness enforced via
// JetStream wildcard OCC against `evt.room.>`. The name-claiming event and the
// additional entries commit atomically.
//
// The flow per attempt:
//  1. Read the catalog name-claim snapshot for the desired `name`;
//     if any other room holds it, return ErrRoomNameExists immediately.
//  2. Rebuild the additional entries, so that their expected positions and
//     projection-derived facts describe the same event-log prefix as the
//     commit attempt.
//  3. Publish the event, and the additional entries, with the snapshot's
//     applied evt.room.> seq.
//     The projected state and OCC token describe the same observed
//     event-log prefix.
//  4. JetStream
//     rejects with ErrConflict if any evt.room.> message landed in the
//     read-publish window — backoff briefly and retry.
//
// excludeRoomID is the ID to exclude from the uniqueness check, so that a
// room can keep a name it already holds.
//
// claimName is false for a private room. Private rooms do not claim names, so
// the event then guards only its own room aggregate and skips the check.
func (s *RoomCommandModel) publishRoomEventWithNameOCCEntries(
	ctx context.Context,
	name string,
	claimName bool,
	event *evtv1.Event,
	excludeRoomID string,
	buildAdditionalEntries func(context.Context) ([]evtstream.BatchEntry, error),
) ([]uint64, error) {
	// Determine publish subject from the event payload. Room events
	// all target the per-room aggregate subject; this doesn't change
	// across retries.
	var roomID string
	switch e := event.GetEvent().(type) {
	case *evtv1.Event_RoomCreated:
		roomID = e.RoomCreated.GetRoomId()
	case *evtv1.Event_RoomUpdated:
		roomID = e.RoomUpdated.GetRoomId()
	default:
		return nil, fmt.Errorf("publishRoomEventWithNameOCCEntries: unsupported event type %T", e)
	}
	publishSubject := evtstream.RoomAggregate(roomID).SubjectFor(event)
	occFilter := evtstream.RoomSubjectFilter()
	if !claimName {
		occFilter = evtstream.RoomAggregate(roomID).AllEventsFilter()
	}

	return retryOnConflict(ctx, "publish room event with name claim", s.waitForDirectoryAfterConflict, func(int) ([]uint64, error) {
		var snapshot RoomNameClaimSnapshot
		if claimName {
			snapshot = s.rooms.nameClaimSnapshot(name, excludeRoomID)
			if snapshot.ConflictingRoomID != "" {
				return nil, ErrRoomNameExists
			}
		} else {
			position, err := s.publisher.LastSubjectPosition(ctx, occFilter)
			if err != nil {
				return nil, stopRetry(err)
			}
			snapshot.Seq = position.Seq
		}
		additionalEntries, err := buildAdditionalEntries(ctx)
		if err != nil {
			return nil, stopRetry(err)
		}

		var seqs []uint64
		if len(additionalEntries) == 0 {
			var seq uint64
			seq, err = s.publisher.AppendAt(ctx, publishSubject, event, events.ExpectFilterSeq(occFilter, snapshot.Seq))
			seqs = []uint64{seq}
		} else {
			entries := make([]evtstream.BatchEntry, 1, len(additionalEntries)+1)
			entries[0] = evtstream.BatchEntry{
				Subject: publishSubject,
				Event:   event,
				Expect:  events.ExpectFilterSeq(occFilter, snapshot.Seq),
			}
			entries = append(entries, additionalEntries...)
			seqs, err = s.publisher.AppendBatch(ctx, entries)
		}
		if err != nil {
			return nil, err
		}
		return seqs, nil
	})
}

// waitForDirectoryAfterConflict waits until the room directory projection is
// current after an OCC conflict, so the next attempt reads a fresh snapshot.
func (s *RoomCommandModel) waitForDirectoryAfterConflict(ctx context.Context) error {
	if err := s.rooms.waitForDirectoryCurrent(ctx, s.publisher); err != nil {
		return fmt.Errorf("wait for room directory after OCC conflict: %w", err)
	}
	return nil
}

func newRoomArchivedEvent(actorID, roomID string) *evtv1.Event {
	return newEvent(actorID, &evtv1.Event{
		Event: &evtv1.Event_RoomArchived{
			RoomArchived: &evtv1.RoomArchivedEvent{RoomId: roomID},
		},
	})
}

// archiveRoom serves trusted callers after authorization and waits for room views.
func (s *RoomCommandModel) archiveRoom(ctx context.Context, actorID string, kind RoomKind, roomID string) (*readmodel.Room, error) {
	room, err := s.rooms.GetRoom(ctx, kind, roomID)
	if err != nil {
		return nil, err
	}
	room.Archived = true

	archivedEvent := newRoomArchivedEvent(actorID, roomID)
	pos, err := s.rooms.appendDirectoryEventually(ctx, s.publisher, evtstream.RoomAggregate(roomID), archivedEvent)
	if err != nil {
		return nil, fmt.Errorf("publish RoomArchivedEvent: %w", err)
	}
	if err := s.rooms.waitForTimeline(ctx, pos); err != nil {
		return nil, err
	}

	s.logger.Info("Room archived", "kind", kind, "room_id", roomID)
	return room, nil
}

// unarchiveRoom serves trusted callers after authorization and waits for room views.
func (s *RoomCommandModel) unarchiveRoom(ctx context.Context, actorID string, kind RoomKind, roomID string) (*readmodel.Room, error) {
	room, err := s.rooms.GetRoom(ctx, kind, roomID)
	if err != nil {
		return nil, err
	}
	room.Archived = false

	unarchivedEvent := newEvent(actorID, &evtv1.Event{
		Event: &evtv1.Event_RoomUnarchived{
			RoomUnarchived: &evtv1.RoomUnarchivedEvent{
				RoomId: roomID,
			},
		},
	})
	pos, err := s.rooms.appendDirectoryEventually(ctx, s.publisher, evtstream.RoomAggregate(roomID), unarchivedEvent)
	if err != nil {
		return nil, fmt.Errorf("publish RoomUnarchivedEvent: %w", err)
	}
	if err := s.rooms.waitForTimeline(ctx, pos); err != nil {
		return nil, err
	}

	s.logger.Info("Room unarchived", "kind", kind, "room_id", roomID)
	return room, nil
}
