package core

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/publiccursor"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
)

const (
	realtimeCursorVersion    = 4
	realtimeCursorPurpose    = "chatto-realtime-resume-v4"
	realtimeCursorScope      = "all-events"
	realtimeCursorLifetime   = 15 * time.Minute
	realtimeCursorFutureSkew = 5 * time.Minute
	// The sealed payload is version (1), sequence (8), issue time (8), and
	// stream identity digest (16). The version fixes the 15-minute lifetime.
	realtimeCursorPayloadSize     = 33
	realtimeCursorWaitTimeout     = 10 * time.Second
	realtimeReplayMaxSequenceSpan = uint64(10_000)
	realtimeReplayMaxEvents       = 2_000
	// Small gaps use the transport's general catch-up budget. This bounds their
	// work without charging a full replay token for each privilege audit event.
	realtimeReplaySmallSequenceSpan = uint64(32)
)

var (
	// ErrRealtimeCursorInvalid means the cursor is malformed, references a
	// different EVT incarnation, or points beyond the current stream.
	ErrRealtimeCursorInvalid = errors.New("invalid realtime cursor")
	// ErrRealtimeCursorExpired means the cursor is older than its public
	// lifetime or precedes retained EVT history.
	ErrRealtimeCursorExpired = errors.New("realtime cursor expired")
)

type realtimeCursorClaims struct {
	Sequence       uint64
	StreamIdentity [16]byte
	Version        int
	IssuedAt       int64
}

// realtimeStreamIdentity binds a cursor to the opaque EVT incarnation without
// copying its text prefix and hex encoding into every event delivery.
func realtimeStreamIdentity(identity string) [16]byte {
	digest := sha256.Sum256([]byte(identity))
	return [16]byte(digest[:16])
}

// RealtimeReplayPlan is a bounded, authorized durable replay ending at one
// stable EVT boundary. A poll stops there. A live caller subscribes before
// requesting the plan, buffers that stream during replay, and discards
// buffered EVT events through BoundarySequence before continuing live.
type RealtimeReplayPlan struct {
	// Reset requires the transport to use the requested current-state fallback.
	Reset bool
	// BoundaryCursor is safe to persist after all Events have been applied.
	BoundaryCursor string
	// BoundarySequence is the EVT cutoff used to suppress buffered duplicates.
	BoundarySequence uint64
	// Events contains authorized deliverable durable events in global EVT order.
	Events []EventEnvelope
}

// RealtimeCursorForSequence returns the opaque public cursor for one durable
// EVT delivery sequence.
func (c *ChattoCore) RealtimeCursorForSequence(userID string, sequence uint64) (string, error) {
	identity, err := evtstream.Identity(c.storage.serverEvtStream)
	if err != nil {
		return "", fmt.Errorf("read EVT stream identity: %w", err)
	}
	return c.encodeRealtimeCursor(userID, identity, sequence)
}

// WaitForRealtimeCursor validates one viewer-bound public cursor and waits
// until this replica's server content view includes at least that EVT boundary.
//
// This is a lower bound, not a historical read. The view consumes all evt.>
// sequences, including facts that do not change its resources. Other projections
// and asynchronous effects are not part of this barrier. The server caps the
// wait even if the caller provides no deadline.
//
// An expired cursor satisfies the barrier at once: its boundary is older than
// the cursor lifetime or the retained EVT history, so this replica is already
// past it. Only replay must reject expired cursors.
func (c *ChattoCore) WaitForRealtimeCursor(ctx context.Context, userID, cursor string) error {
	ctx, cancel := context.WithTimeout(ctx, realtimeCursorWaitTimeout)
	defer cancel()
	identity, err := evtstream.Identity(c.storage.serverEvtStream)
	if err != nil {
		return fmt.Errorf("read EVT stream identity: %w", err)
	}
	claims, err := c.parseRealtimeCursorAt(userID, strings.TrimSpace(cursor), time.Now())
	if errors.Is(err, ErrRealtimeCursorExpired) {
		return nil
	}
	if err != nil {
		return err
	}
	if claims.StreamIdentity != realtimeStreamIdentity(identity) {
		return ErrRealtimeCursorInvalid
	}
	// A minimum boundary needs no live metadata once this view has
	// applied it. Replay still checks retention and the current tail.
	if c.contentView.projector.LastSeq() >= claims.Sequence {
		return nil
	}
	info, err := c.currentEventStreamInfo(ctx)
	if err != nil {
		return fmt.Errorf("read EVT stream info: %w", err)
	}
	sequence, err := claims.resolveBounds(info.State.FirstSeq, info.State.LastSeq)
	if errors.Is(err, ErrRealtimeCursorExpired) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := c.contentView.projector.WaitFor(ctx, events.SubjectPosition("evt.>", sequence)); err != nil {
		return fmt.Errorf("wait for realtime resource boundary: %w", err)
	}
	return nil
}

// PlanRealtimeReplay builds a caller-wide replay of public durable events after
// resumeCursor. An empty cursor starts at the current EVT boundary and returns
// no history. Authorization uses the caller's current room visibility;
// transient live.sync events are intentionally not replayed.
//
// This initial implementation scans a bounded global sequence range directly.
// It is suitable for reconnect gaps, not bulk event-log export.
//
// admitReplay applies the transport's additional budget to an invalid cursor
// or a validated gap above 32 EVT sequences. It runs after the exact boundary
// is captured and before history is scanned or a fallback is returned. Its
// error aborts the plan. A nil callback applies no additional admission policy.
func (c *ChattoCore) PlanRealtimeReplay(ctx context.Context, userID, resumeCursor string, admitReplay func() error) (RealtimeReplayPlan, error) {
	stream := c.storage.serverEvtStream
	identity, err := evtstream.Identity(stream)
	if err != nil {
		return RealtimeReplayPlan{}, fmt.Errorf("read EVT stream identity: %w", err)
	}
	info, err := c.currentEventStreamInfo(ctx)
	if err != nil {
		return RealtimeReplayPlan{}, fmt.Errorf("read EVT stream info: %w", err)
	}
	boundarySeq := info.State.LastSeq
	boundaryCursor, err := c.encodeRealtimeCursor(userID, identity, boundarySeq)
	if err != nil {
		return RealtimeReplayPlan{}, err
	}
	// The public cursor promises that every current-state read used to shape
	// authorization or a snapshot fallback includes all durable facts through
	// this boundary. Waiting here, before any reset early-return or membership
	// capture, prevents a lagging replica from publishing stale plaintext or
	// permissions and then discarding the durable facts that would correct it.
	if err := c.WaitForProjectionsCurrent(ctx); err != nil {
		return RealtimeReplayPlan{}, fmt.Errorf("wait for realtime projection boundary: %w", err)
	}

	plan := RealtimeReplayPlan{
		Reset:            strings.TrimSpace(resumeCursor) == "",
		BoundaryCursor:   boundaryCursor,
		BoundarySequence: boundarySeq,
	}
	if plan.Reset {
		return plan, nil
	}

	cursorSequence, err := c.resolveRealtimeCursorAt(userID, resumeCursor, identity, info.State.FirstSeq, boundarySeq, time.Now())
	if (err != nil || boundarySeq-cursorSequence > realtimeReplaySmallSequenceSpan) && admitReplay != nil {
		if admissionErr := admitReplay(); admissionErr != nil {
			return RealtimeReplayPlan{}, admissionErr
		}
	}
	if err != nil || boundarySeq-cursorSequence > realtimeReplayMaxSequenceSpan {
		plan.Reset = true
		return plan, nil
	}

	memberRooms := make(map[string]struct{})
	if err := c.myEventsModel.populateMemberRoomsCache(ctx, userID, memberRooms); err != nil {
		return RealtimeReplayPlan{}, fmt.Errorf("load replay room visibility: %w", err)
	}

	for seq := cursorSequence + 1; seq <= boundarySeq; seq++ {
		msg, err := stream.GetMsg(ctx, seq)
		if err != nil {
			if errors.Is(err, jetstream.ErrMsgNotFound) {
				continue
			}
			return RealtimeReplayPlan{}, fmt.Errorf("read EVT sequence %d: %w", seq, err)
		}

		if realtimeReplayRequiresReset(msg.Subject) {
			plan.Reset = true
			plan.Events = nil
			return plan, nil
		}

		var event evtv1.Event
		if err := proto.Unmarshal(msg.Data, &event); err != nil {
			return RealtimeReplayPlan{}, fmt.Errorf("decode EVT sequence %d: %w", seq, err)
		}
		if evtstream.EventTypeOf(&event) != liveEventType(msg.Subject) {
			// Protobuf preserves an unknown future oneof field as unknown bytes,
			// which leaves Event unset on this older server. The subject can also
			// disagree with a known payload after damaged or invalid publication.
			// In both cases only a current exact snapshot is safe.
			plan.Reset = true
			plan.Events = nil
			return plan, nil
		}
		roomID, roomSubject := realtimeReplayRoomSubject(msg.Subject)
		assetID, assetSubject := evtstream.ParseAssetSubject(msg.Subject)
		userIDFromSubject, userSubject := evtstream.ParseUserSubject(msg.Subject)
		configSubjectID, configSubject := liveEVTConfigSubjectID(msg.Subject)
		switch {
		case strings.HasPrefix(msg.Subject, strings.TrimSuffix(evtstream.RBACSubjectFilter(), ">")):
			if !IsRBACEvent(&event) {
				plan.Reset = true
				plan.Events = nil
				return plan, nil
			}
		case roomSubject:
			if !isDeliverableLiveEVTRoomEvent(&event) {
				continue
			}
			legacyAssetEvent := isAssetLifecycleEvent(&event)
			if !legacyAssetEvent && roomIDOfEvent(&event) != roomID {
				continue
			}
			if sender, recipient, invitation := roomInvitationParticipants(&event); invitation {
				if !c.roomInvitations.invitationsEnabled(ctx, roomID) {
					continue
				}
				// Participants get the private event. Other current members get only a refresh hint.
				if sender != userID && recipient != userID && c.roomInvitations.requireInviteeListAccess(ctx, userID, roomID) != nil {
					continue
				}
			} else if _, authorized := memberRooms[roomID]; !authorized {
				// A visibility-closing fact for this viewer is safe and necessary:
				// it removes state that the client could have retained before the
				// gap. Other visibility changes need a new snapshot because current
				// state cannot prove that this viewer saw the earlier room.
				if eventClosesUserRoomVisibility(&event, userID) {
					// Continue and deliver the closing fact.
				} else if eventChangesRoomVisibility(&event) || isRoomDirectoryProjectionEvent(&event) {
					plan.Reset = true
					plan.Events = nil
					return plan, nil
				} else {
					continue
				}
			}
			waitCtx, cancel := context.WithTimeout(ctx, liveEVTProjectionWaitTimeout)
			err = c.myEventsModel.waitForLiveEVTRoomEvent(waitCtx, msg.Subject, &event, seq)
			cancel()
			if err != nil {
				return RealtimeReplayPlan{}, fmt.Errorf("wait for replay sequence %d: %w", seq, err)
			}
			if legacyAssetEvent {
				assetRoomID, ok := c.assetModel.AssetRoomID(assetIDOfLifecycleEvent(&event))
				if !ok || assetRoomID != roomID {
					continue
				}
			}
		case assetSubject:
			if assetIDOfLifecycleEvent(&event) != assetID || !isDeliverableLiveEVTAssetEvent(&event) {
				continue
			}
			waitCtx, cancel := context.WithTimeout(ctx, liveEVTProjectionWaitTimeout)
			err = c.myEventsModel.waitForLiveEVTAssetEvent(waitCtx, msg.Subject, &event, seq)
			cancel()
			if err != nil {
				return RealtimeReplayPlan{}, fmt.Errorf("wait for replay sequence %d: %w", seq, err)
			}
			assetRoomID, ok := c.assetModel.AssetRoomID(assetID)
			if !ok {
				continue
			}
			if _, authorized := memberRooms[assetRoomID]; !authorized {
				continue
			}
		case userSubject:
			if !isDeliverableLiveEVTUserEvent(&event) {
				continue
			}
			if userIDOfUserEvent(&event) != userIDFromSubject {
				plan.Reset = true
				plan.Events = nil
				return plan, nil
			}
			waitCtx, cancel := context.WithTimeout(ctx, liveEVTProjectionWaitTimeout)
			err = c.myEventsModel.waitForLiveEVTUserEvent(waitCtx, msg.Subject, seq)
			cancel()
			if err != nil {
				return RealtimeReplayPlan{}, fmt.Errorf("wait for replay sequence %d: %w", seq, err)
			}
			if event.GetUserServerPreferencesChanged() != nil {
				waitCtx, cancel := context.WithTimeout(ctx, liveEVTProjectionWaitTimeout)
				err = c.configModel.waitFor(waitCtx, events.SubjectPosition(msg.Subject, seq))
				cancel()
				if err != nil {
					return RealtimeReplayPlan{}, fmt.Errorf("wait for replay legacy preference sequence %d: %w", seq, err)
				}
			}
		case configSubject:
			if configSubjectID == evtstream.ConfigSingletonID {
				if !isDeliverableLiveEVTServerConfigEvent(&event) {
					if isKnownNonSnapshotServerConfigEventType(evtstream.EventTypeOf(&event)) {
						continue
					}
					plan.Reset = true
					plan.Events = nil
					return plan, nil
				}
			} else {
				if !isDeliverableLiveEVTUserConfigEvent(&event) {
					continue
				}
				if userIDOfUserConfigEvent(&event) != configSubjectID {
					plan.Reset = true
					plan.Events = nil
					return plan, nil
				}
			}
			waitCtx, cancel := context.WithTimeout(ctx, liveEVTProjectionWaitTimeout)
			err = c.configModel.waitFor(waitCtx, events.SubjectPosition(msg.Subject, seq))
			cancel()
			if err != nil {
				return RealtimeReplayPlan{}, fmt.Errorf("wait for replay config sequence %d: %w", seq, err)
			}
		default:
			if !isKnownNonRealtimeEVTSubject(msg.Subject) {
				// A newer server can introduce an aggregate that contributes to
				// the exact snapshot. Match live delivery and fail closed because
				// this replica cannot classify the fact's state impact.
				plan.Reset = true
				plan.Events = nil
				return plan, nil
			}
			continue
		}
		if protectedRoomID, protected := c.MessageReadProtectedEventRoomID(&event); protected {
			kind, err := c.FindRoomKind(ctx, protectedRoomID)
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return RealtimeReplayPlan{}, fmt.Errorf("resolve replay message room %s: %w", protectedRoomID, err)
			}
			canRead, err := c.CanReadMessageEvent(ctx, userID, kind, protectedRoomID, &event)
			if err != nil {
				return RealtimeReplayPlan{}, fmt.Errorf("authorize replay message room %s: %w", protectedRoomID, err)
			}
			if !canRead {
				continue
			}
		}
		plan.Events = append(plan.Events, NewEVTEventEnvelopeWithDeliverySeq(&event, seq))
		if len(plan.Events) > realtimeReplayMaxEvents {
			plan.Reset = true
			plan.Events = nil
			return plan, nil
		}
	}

	return plan, nil
}

// eventClosesUserRoomVisibility reports facts that remove the viewer's own
// room access. These facts are safe to replay after current authorization has
// removed the room because they only delete state the client might retain.
// Opening and room-wide visibility facts need snapshot fallback when current
// state cannot prove that the viewer may see the room.
func eventClosesUserRoomVisibility(event *evtv1.Event, userID string) bool {
	if event == nil || userID == "" {
		return false
	}
	switch payload := event.Event.(type) {
	case *evtv1.Event_UserLeftRoom:
		return event.GetActorId() == userID
	case *evtv1.Event_RoomMemberRemoved:
		return payload.RoomMemberRemoved.GetUserId() == userID
	case *evtv1.Event_RoomMemberBanned:
		return payload.RoomMemberBanned.GetUserId() == userID
	default:
		return false
	}
}

func realtimeReplayRequiresReset(subject string) bool {
	parts := strings.Split(subject, ".")
	if len(parts) < 2 || parts[0] != strings.TrimSuffix(evtstream.SubjectRoot, ".") {
		return false
	}
	switch parts[1] {
	case evtstream.AggregateGroup, evtstream.AggregateLayout:
		return true
	default:
		return false
	}
}

func realtimeReplayRoomSubject(subject string) (string, bool) {
	parts := strings.Split(subject, ".")
	if len(parts) != 4 || parts[0] != "evt" || parts[1] != evtstream.AggregateRoom || parts[2] == "" || parts[3] == "" {
		return "", false
	}
	return parts[2], true
}

func (c *ChattoCore) encodeRealtimeCursor(userID, streamIdentity string, sequence uint64) (string, error) {
	return c.encodeRealtimeCursorAt(userID, streamIdentity, sequence, time.Now())
}

func (c *ChattoCore) encodeRealtimeCursorAt(userID, streamIdentity string, sequence uint64, now time.Time) (string, error) {
	if userID == "" || !evtstream.ValidIdentity(streamIdentity) || now.Unix() < 0 {
		return "", ErrRealtimeCursorInvalid
	}
	payload := make([]byte, realtimeCursorPayloadSize)
	payload[0] = realtimeCursorVersion
	binary.BigEndian.PutUint64(payload[1:9], sequence)
	binary.BigEndian.PutUint64(payload[9:17], uint64(now.Unix()))
	identity := realtimeStreamIdentity(streamIdentity)
	copy(payload[17:], identity[:])
	return publiccursor.Seal(c.config.SecretKey, realtimeCursorPurpose, realtimeCursorScope+"\x00"+userID, payload)
}

func (c *ChattoCore) parseRealtimeCursorAt(userID, cursor string, now time.Time) (realtimeCursorClaims, error) {
	if userID == "" {
		return realtimeCursorClaims{}, ErrRealtimeCursorInvalid
	}
	payload, err := publiccursor.Open(c.config.SecretKey, realtimeCursorPurpose, realtimeCursorScope+"\x00"+userID, cursor)
	if err != nil {
		return realtimeCursorClaims{}, ErrRealtimeCursorInvalid
	}
	if len(payload) != realtimeCursorPayloadSize || payload[0] != realtimeCursorVersion {
		return realtimeCursorClaims{}, ErrRealtimeCursorInvalid
	}
	claims := realtimeCursorClaims{
		Version:        int(payload[0]),
		Sequence:       binary.BigEndian.Uint64(payload[1:9]),
		IssuedAt:       int64(binary.BigEndian.Uint64(payload[9:17])),
		StreamIdentity: [16]byte(payload[17:]),
	}
	if claims.IssuedAt < 0 || claims.IssuedAt > now.Add(realtimeCursorFutureSkew).Unix() {
		return realtimeCursorClaims{}, ErrRealtimeCursorInvalid
	}
	if now.Unix()-claims.IssuedAt >= int64(realtimeCursorLifetime/time.Second) {
		return realtimeCursorClaims{}, ErrRealtimeCursorExpired
	}
	return claims, nil
}

// resolveRealtimeCursorAt opens the sealed coordinates and validates their
// stream bounds. Replay work limits belong to the planner, not cursor validity:
// an RPC can wait for a valid boundary outside the replay scan window.
func (c *ChattoCore) resolveRealtimeCursorAt(
	userID, cursor, streamIdentity string,
	firstSequence, lastSequence uint64,
	now time.Time,
) (uint64, error) {
	claims, err := c.parseRealtimeCursorAt(userID, cursor, now)
	if err != nil {
		return 0, err
	}
	if claims.StreamIdentity != realtimeStreamIdentity(streamIdentity) {
		return 0, ErrRealtimeCursorInvalid
	}
	return claims.resolveBounds(firstSequence, lastSequence)
}

func (claims realtimeCursorClaims) resolveBounds(firstSequence, lastSequence uint64) (uint64, error) {
	if claims.Sequence > lastSequence {
		return 0, ErrRealtimeCursorInvalid
	}
	if firstSequence > 0 && claims.Sequence < firstSequence-1 {
		return 0, ErrRealtimeCursorExpired
	}
	return claims.Sequence, nil
}
