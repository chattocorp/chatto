package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"github.com/charmbracelet/log"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// RoomCommands returns the operation-level model for public room lifecycle,
// membership, and moderation writes.
func (c *ChattoCore) RoomCommands() *RoomCommandModel {
	return c.roomCommands
}

// RoomCommandModel owns user-facing room commands. Lower-level room helpers are
// still available to trusted internal callers, while this model centralizes
// public API authorization and DM/channel preconditions. The publisher and
// projection owners keep lifecycle, update and pin consistency inside this model.
// Explicit capabilities supply the remaining policy and low-level mutations.
type RoomCommandModel struct {
	directory     *RoomDirectoryReadModel
	pins          roomPinOperations
	rooms         *RoomModel
	permissions   *PermissionResolver
	publisher     *evtstream.Publisher
	users         *UserModel
	authorization roomCommandAuthorization
	memberships   roomCommandMemberships
	readState     *ReadStateModel
	rbac          *RBACModel
	logger        *log.Logger
}

// newRoomCommandModel returns a RoomCommandModel with all collaborators.
// Isolated tests may build the struct directly with fakes for the interface
// dependencies.
func newRoomCommandModel(
	rooms *RoomModel,
	directory *RoomDirectoryReadModel,
	permissions *PermissionResolver,
	publisher *evtstream.Publisher,
	users *UserModel,
	rbac *RBACModel,
	readState *ReadStateModel,
	authorization roomCommandAuthorization,
	memberships roomCommandMemberships,
	pins roomPinOperations,
	logger *log.Logger,
) *RoomCommandModel {
	return &RoomCommandModel{
		rooms: rooms, directory: directory, permissions: permissions, publisher: publisher, users: users,
		rbac: rbac, readState: readState, authorization: authorization,
		memberships: memberships, pins: pins, logger: logger,
	}
}

type RoomCreateInput struct {
	ActorID     string
	GroupID     string
	Name        string
	Description string
	Universal   bool
	// Private requires explicit membership and adds the creator at creation.
	Private       bool
	ThreadingMode evtv1.RoomThreadingMode
	// Format selects how the channel is organized. UNSPECIFIED selects Chat.
	Format evtv1.RoomFormat
}

type RoomUpdateInput struct {
	ActorID         string
	RoomID          string
	Name            *string
	Description     *string
	Universal       *bool
	SlowModeSeconds *uint32
	// ThreadSlowModeSeconds changes the independent per-thread interval.
	ThreadSlowModeSeconds *uint32
	ThreadingMode         *evtv1.RoomThreadingMode
	// DefaultRoom controls explicit membership for future human accounts.
	DefaultRoom *bool
	// ShowMembershipEvents changes timeline display without changing membership facts.
	ShowMembershipEvents *bool
	// Format changes the channel format when supplied.
	Format *evtv1.RoomFormat
}

type RoomIDInput struct {
	ActorID string
	RoomID  string
}

type RoomUserInput struct {
	ActorID string
	RoomID  string
	UserID  string
	// IncludeHistory explicitly shares pre-join conversations when adding a private-room member.
	IncludeHistory bool
}

type RoomStartDMInput struct {
	ActorID        string
	ParticipantIDs []string
}

// RoomRemoveUserInput describes a reasoned moderation removal. Suspension is
// true for both a timed suspension and an indefinite one.
type RoomRemoveUserInput struct {
	decision   *caseDecision
	ActorID    string
	RoomID     string
	UserID     string
	Reason     string
	Suspension bool
	ExpiresAt  *time.Time
}

type RoomUnbanInput struct {
	ActorID string
	RoomID  string
	UserID  string
	Reason  string
}

type RoomBanListInput struct {
	ActorID string
	RoomID  *string
}

// CreateRoom grants the creator management and invitation permissions only
// in the new grouped room. Conversation participants have equal rights.
func (s *RoomCommandModel) CreateRoom(ctx context.Context, input RoomCreateInput) (*readmodel.Room, error) {
	if err := requireAuthenticatedActor(input.ActorID); err != nil {
		return nil, err
	}
	if err := validateRoomNameAndDescription(input.Name, input.Description, input.Private); err != nil {
		return nil, err
	}
	// A private room without a group is a conversation (ADR-134). The DM
	// permission controls it, as for DMs. Other rooms need room.create in
	// their group.
	conversation := input.GroupID == ""
	if conversation && !input.Private {
		return nil, invalidArgument("a public room requires a room group")
	}
	var authorizeCreator func() error
	if conversation {
		isBot, _, accountExists := s.users.isBotAndOwner(input.ActorID)
		if !accountExists {
			return nil, ErrNotFound
		}
		if isBot {
			return nil, ErrPermissionDenied
		}
		can, err := s.authorization.CanStartDM(ctx, input.ActorID)
		if err != nil {
			return nil, err
		}
		if !can {
			return nil, ErrPermissionDenied
		}
	} else {
		authorizeCreator = func() error {
			can, err := s.authorization.CanCreateRoom(ctx, input.ActorID, KindChannel, input.GroupID)
			if err != nil {
				return err
			}
			if !can {
				return ErrPermissionDenied
			}
			if input.Universal && !input.Private {
				return s.authorizeServerMembershipSetting(ctx, input.ActorID)
			}
			return nil
		}
		// Check before disclosing group existence or name conflicts.
		if err := authorizeCreator(); err != nil {
			return nil, err
		}
	}
	if input.ThreadingMode != evtv1.RoomThreadingMode_ROOM_THREADING_MODE_UNSPECIFIED && !IsValidRoomThreadingMode(input.ThreadingMode) {
		return nil, invalidArgument("invalid room threading mode")
	}
	return s.createRoom(ctx, input.ActorID, KindChannel, input.GroupID, input.Name, input.Description,
		WithUniversalRoom(input.Universal), WithRoomThreadingMode(input.ThreadingMode), WithRoomFormat(input.Format),
		func(options *createRoomOptions) {
			options.authorizeCreator = authorizeCreator
			options.private = input.Private
			options.conversation = conversation
		})
}

func (s *RoomCommandModel) authorizeServerMembershipSetting(ctx context.Context, actorID string) error {
	can, err := s.authorization.HasServerPermission(ctx, actorID, PermServerManage)
	if err != nil {
		return err
	}
	if !can {
		return ErrPermissionDenied
	}
	return nil
}

// UpdateRoom commits all supplied fields atomically. Omitted fields retain
// their latest values, including after a concurrent update forces a retry.
func (s *RoomCommandModel) UpdateRoom(ctx context.Context, input RoomUpdateInput) (*readmodel.Room, error) {
	return s.updateRoom(ctx, input, nil)
}

// updateRoom rebuilds the complete sparse patch after each OCC conflict. A
// name claim or enabling a default guards the whole room catalog. Other
// patches guard the target room.
// attemptPrepared is a test seam immediately before commit.
func (s *RoomCommandModel) updateRoom(ctx context.Context, input RoomUpdateInput, attemptPrepared func(context.Context) error) (*readmodel.Room, error) {
	kind, err := s.authorizeRoomManage(ctx, input.ActorID, input.RoomID)
	if err != nil {
		return nil, err
	}
	if input.Name == nil && input.Description == nil && input.Universal == nil && input.DefaultRoom == nil && input.SlowModeSeconds == nil && input.ThreadSlowModeSeconds == nil && input.ThreadingMode == nil && input.ShowMembershipEvents == nil && input.Format == nil {
		return nil, fmt.Errorf("%w: provide at least one room field to update", ErrInvalidArgument)
	}
	if input.SlowModeSeconds != nil && *input.SlowModeSeconds > MaxRoomSlowModeSeconds {
		return nil, invalidArgument("slow mode cannot exceed 21600 seconds")
	}
	if input.ThreadSlowModeSeconds != nil && *input.ThreadSlowModeSeconds > MaxRoomSlowModeSeconds {
		return nil, invalidArgument("thread slow mode cannot exceed 21600 seconds")
	}
	if input.ThreadingMode != nil && !IsValidRoomThreadingMode(*input.ThreadingMode) {
		return nil, invalidArgument("invalid room threading mode")
	}
	if input.Format != nil && !isValidRoomFormat(*input.Format) {
		return nil, invalidArgument("invalid room format")
	}
	// Privacy is fixed at creation. Guard the whole catalog for name uniqueness
	// or when a new default can consume a slot in the account batch.
	current, err := s.rooms.GetRoom(ctx, kind, input.RoomID)
	if err != nil {
		return nil, err
	}
	agg := evtstream.RoomAggregate(input.RoomID)
	filter := agg.AllEventsFilter()
	claimName := input.Name != nil && !current.Private
	if claimName || (input.DefaultRoom != nil && *input.DefaultRoom) {
		filter = evtstream.RoomSubjectFilter()
	}
	for range maxRoomNameClaimRetries {
		position, err := s.publisher.LastSubjectPosition(ctx, filter)
		if err != nil {
			return nil, err
		}
		if err := s.rooms.waitForDirectory(ctx, position); err != nil {
			return nil, err
		}
		var room *readmodel.Room
		var changeUniversal, changeDefault bool
		if err := s.authorization.authorizeAtStableInputs(ctx, func() error {
			if _, err := s.authorizeRoomManage(ctx, input.ActorID, input.RoomID); err != nil {
				return err
			}
			room, err = s.rooms.GetRoom(ctx, kind, input.RoomID)
			if err != nil {
				return err
			}
			if input.Universal != nil && *input.Universal && room.Private {
				return invalidArgument("private rooms cannot be universal")
			}
			// A retry can turn an unchanged value into a membership change.
			changeUniversal = input.Universal != nil && *input.Universal != room.Universal
			if input.DefaultRoom != nil && *input.DefaultRoom && room.Private {
				return invalidArgument("private rooms cannot be default rooms")
			}
			changeDefault = input.DefaultRoom != nil && *input.DefaultRoom != room.DefaultRoom
			if changeUniversal || changeDefault {
				return s.authorizeServerMembershipSetting(ctx, input.ActorID)
			}
			return nil
		}); err != nil {
			return nil, err
		}
		name, description := room.GetName(), room.GetDescription()
		if input.Name != nil {
			name = normalizeRoomName(*input.Name)
			if isConversation(room) && name != "" {
				return nil, invalidArgument("conversations cannot have a name")
			}
		}
		if input.Description != nil {
			description = *input.Description
		}
		if err := validateRoomNameAndDescription(name, description, room.Private); err != nil {
			return nil, err
		}
		if claimName && s.rooms.nameClaimSnapshot(name, input.RoomID).ConflictingRoomID != "" {
			return nil, ErrRoomNameExists
		}
		var entries []evtstream.BatchEntry
		add := func(event *evtv1.Event) {
			event = newEvent(input.ActorID, event)
			entries = append(entries, evtstream.BatchEntry{Subject: agg.SubjectFor(event), Event: event})
		}
		if name != room.GetName() || description != room.GetDescription() {
			add(&evtv1.Event{Event: &evtv1.Event_RoomUpdated{RoomUpdated: &evtv1.RoomUpdatedEvent{RoomId: input.RoomID, Name: name, Description: description}}})
		}
		if changeDefault {
			if *input.DefaultRoom && len(s.rooms.directory.Projection().Catalog.defaultRoomIDs(false)) >= maxDefaultRooms {
				return nil, ErrLimitExceeded
			}
			add(&evtv1.Event{Event: &evtv1.Event_RoomDefaultChanged{RoomDefaultChanged: &evtv1.RoomDefaultChangedEvent{RoomId: input.RoomID, DefaultRoom: *input.DefaultRoom}}})
		}
		if changeUniversal {
			add(&evtv1.Event{Event: &evtv1.Event_RoomUniversalChanged{RoomUniversalChanged: &evtv1.RoomUniversalChangedEvent{RoomId: input.RoomID, Universal: *input.Universal}}})
		}
		if input.SlowModeSeconds != nil || input.ThreadSlowModeSeconds != nil {
			rootSeconds, threadSeconds := room.GetSlowModeSeconds(), EffectiveThreadSlowModeSeconds(room)
			if input.SlowModeSeconds != nil {
				rootSeconds = *input.SlowModeSeconds
			}
			if input.ThreadSlowModeSeconds != nil {
				threadSeconds = *input.ThreadSlowModeSeconds
			}
			if room.ThreadSlowModeSeconds == nil || rootSeconds != room.GetSlowModeSeconds() || threadSeconds != EffectiveThreadSlowModeSeconds(room) {
				add(&evtv1.Event{Event: &evtv1.Event_RoomSlowModeChanged{RoomSlowModeChanged: &evtv1.RoomSlowModeChangedEvent{RoomId: input.RoomID, SlowModeSeconds: rootSeconds, ThreadSlowModeSeconds: &threadSeconds}}})
			}
		}
		if input.ThreadingMode != nil && *input.ThreadingMode != EffectiveRoomThreadingMode(room) {
			add(&evtv1.Event{Event: &evtv1.Event_RoomThreadingModeChanged{RoomThreadingModeChanged: &evtv1.RoomThreadingModeChangedEvent{RoomId: input.RoomID, ThreadingMode: *input.ThreadingMode}}})
		}
		if input.ShowMembershipEvents != nil && *input.ShowMembershipEvents != room.ShowMembershipEvents {
			add(&evtv1.Event{Event: &evtv1.Event_RoomMembershipEventsVisibilityChanged{
				RoomMembershipEventsVisibilityChanged: &evtv1.RoomMembershipEventsVisibilityChangedEvent{
					RoomId: input.RoomID, ShowMembershipEvents: *input.ShowMembershipEvents,
				},
			}})
		}
		if input.Format != nil && *input.Format != room.Format {
			add(&evtv1.Event{Event: &evtv1.Event_RoomFormatChanged{
				RoomFormatChanged: &evtv1.RoomFormatChangedEvent{RoomId: input.RoomID, Format: *input.Format},
			}})
		}
		if len(entries) == 0 {
			// Unchanged settings do not append another fact.
			return room, nil
		}
		entries[0].Expect = events.ExpectFilterSeq(filter, position.Seq)
		if attemptPrepared != nil {
			if err := attemptPrepared(ctx); err != nil {
				return nil, err
			}
		}
		seqs, err := s.publisher.AppendBatch(ctx, entries)
		if errors.Is(err, events.ErrConflict) {
			continue
		}
		if err != nil {
			return nil, err
		}
		last := len(entries) - 1
		if err := s.rooms.waitForDirectoryAndTimeline(ctx, events.SubjectPosition(entries[last].Subject, seqs[last])); err != nil {
			return nil, err
		}
		return s.rooms.GetRoom(ctx, kind, input.RoomID)
	}
	return nil, fmt.Errorf("room update retries exhausted: %w", events.ErrConflict)
}

func (s *RoomCommandModel) ArchiveRoom(ctx context.Context, input RoomIDInput) (*readmodel.Room, error) {
	kind, err := s.authorizeRoomManage(ctx, input.ActorID, input.RoomID)
	if err != nil {
		return nil, err
	}
	return s.archiveRoom(ctx, input.ActorID, kind, input.RoomID)
}

func (s *RoomCommandModel) UnarchiveRoom(ctx context.Context, input RoomIDInput) (*readmodel.Room, error) {
	kind, err := s.authorizeRoomManage(ctx, input.ActorID, input.RoomID)
	if err != nil {
		return nil, err
	}
	return s.unarchiveRoom(ctx, input.ActorID, kind, input.RoomID)
}

func (s *RoomCommandModel) JoinRoom(ctx context.Context, input RoomIDInput) (*readmodel.Room, error) {
	if err := requireAuthenticatedActor(input.ActorID); err != nil {
		return nil, err
	}
	kind, err := s.resolveRoomKind(ctx, input.RoomID)
	if err != nil {
		return nil, err
	}
	if kind == KindDM {
		return nil, invalidArgument("DM rooms cannot be joined through RoomService")
	}
	can, err := s.authorization.CanJoinRoomAt(ctx, input.ActorID, kind, input.RoomID)
	if err != nil {
		return nil, err
	}
	if !can {
		return nil, ErrPermissionDenied
	}
	if _, err := s.memberships.JoinRoom(ctx, input.ActorID, kind, input.ActorID, input.RoomID); err != nil {
		return nil, err
	}
	return s.rooms.GetRoom(ctx, kind, input.RoomID)
}

func (s *RoomCommandModel) LeaveRoom(ctx context.Context, input RoomIDInput) error {
	if err := requireAuthenticatedActor(input.ActorID); err != nil {
		return err
	}
	kind, err := s.resolveRoomKind(ctx, input.RoomID)
	if err != nil {
		return err
	}
	return s.memberships.LeaveRoom(ctx, input.ActorID, kind, input.ActorID, input.RoomID)
}

// AddMember prefers attributed participant adds in conversations. Account
// and room managers can independently add members without room.join.
// Bot managers without either override need their own effective room.join.
// The bot's join grant applies only to self-service joins. Bans and room
// lifecycle restrictions still apply.
func (s *RoomCommandModel) AddMember(ctx context.Context, input RoomUserInput) (*readmodel.RoomMembership, error) {
	if err := requireAuthenticatedActor(input.ActorID); err != nil {
		return nil, err
	}
	kind, err := s.resolveRoomKind(ctx, input.RoomID)
	if err != nil {
		return nil, err
	}
	return s.memberships.addMember(ctx, input.ActorID, kind, input.RoomID, input.UserID, input.IncludeHistory, func() (bool, error) {
		return s.authorizeMemberAdd(ctx, input)
	})
}

// authorizeMemberAdd decides attribution on each retry. A room.invite grant
// alone is insufficient, including when the resolver finds an explicit allow.
func (s *RoomCommandModel) authorizeMemberAdd(ctx context.Context, input RoomUserInput) (bool, error) {
	room, err := s.rooms.FindRoomByID(ctx, input.RoomID)
	if err != nil {
		return false, err
	}
	if isConversation(room) && !room.GetUniversal() && !room.GetArchived() &&
		input.ActorID != input.UserID && s.rooms.hasExplicitRoomMembership(input.RoomID, input.ActorID) &&
		s.users.activeHuman(input.ActorID) && s.users.activeHuman(input.UserID) {
		allowed, err := s.permissions.CanInviteToRoom(withPrivilegedModeEvaluation(ctx, input.ActorID, false), input.ActorID, input.RoomID, true)
		if err != nil || allowed {
			return allowed, err
		}
	}
	return false, s.authorizeMembershipChange(ctx, input, true)
}

// RemoveMember also lets human conversation members remove each other.
// Unlike RemoveUser, this never suspends the target or changes their grants.
func (s *RoomCommandModel) RemoveMember(ctx context.Context, input RoomUserInput) (bool, error) {
	if err := requireAuthenticatedActor(input.ActorID); err != nil {
		return false, err
	}
	kind, err := s.resolveRoomKind(ctx, input.RoomID)
	if err != nil {
		return false, err
	}
	return s.memberships.removeMember(ctx, input.ActorID, kind, input.RoomID, input.UserID, func() (bool, error) {
		// ADR-134. Only a removal by a fellow participant identifies the
		// remover in history. Make that decision again on each OCC retry.
		room, err := s.rooms.FindRoomByID(ctx, input.RoomID)
		if err != nil {
			return false, err
		}
		if input.ActorID != input.UserID && isConversation(room) &&
			!room.GetArchived() && s.rooms.hasExplicitRoomMembership(input.RoomID, input.ActorID) {
			if bot, _, exists := s.users.isBotAndOwner(input.ActorID); exists && !bot {
				return true, nil
			}
		}
		return false, s.authorizeMembershipChange(ctx, input, false)
	})
}

// authorizeMembershipChange runs inside the room OCC retry with stable
// ownership and permission inputs. Bot management does not imply room.manage.
func (s *RoomCommandModel) authorizeMembershipChange(ctx context.Context, input RoomUserInput, joining bool) error {
	if kind, err := s.resolveRoomKind(ctx, input.RoomID); err != nil {
		return err
	} else if kind == KindDM {
		return invalidArgument("DM room participants cannot be managed through RoomService")
	}
	user, err := s.users.GetUser(ctx, input.UserID)
	if err != nil {
		// Preserve the room-manager gate before disclosing a missing target.
		if _, gateErr := s.authorizeRoomManage(ctx, input.ActorID, input.RoomID); gateErr != nil {
			return gateErr
		}
		return err
	}
	accountManager, err := s.authorization.CanManageUserAccounts(ctx, input.ActorID)
	if err != nil {
		return err
	}
	roomManager, err := s.permissions.HasRoomPermission(ctx, input.ActorID, KindChannel, input.RoomID, PermRoomManage)
	if err != nil {
		return err
	}
	if !accountManager && !roomManager {
		if !user.GetIsBot() {
			return ErrPermissionDenied
		}
		if _, err := s.authorization.requireBotManager(ctx, input.ActorID, input.UserID); err != nil {
			return err
		}
	}
	room, err := s.rooms.FindRoomByID(ctx, input.RoomID)
	if err != nil {
		return err
	}
	if KindOfRoom(room) != KindChannel || room.GetUniversal() {
		return invalidArgument("direct-message and universal room membership cannot be managed explicitly")
	}
	if room.GetArchived() && joining {
		return ErrRoomArchived
	}
	if joining && s.rooms.isRoomBanActive(input.RoomID, input.UserID, time.Now()) {
		return ErrPermissionDenied
	}
	if joining && !accountManager && !roomManager {
		allowed, err := s.authorization.CanJoinRoomAt(ctx, input.ActorID, KindChannel, input.RoomID)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrPermissionDenied
		}
	}
	return nil
}

func (s *RoomCommandModel) StartDM(ctx context.Context, input RoomStartDMInput) (*readmodel.Room, bool, error) {
	if err := requireAuthenticatedActor(input.ActorID); err != nil {
		return nil, false, err
	}
	if len(input.ParticipantIDs) > MaxDMParticipants-1 {
		return nil, false, invalidArgument("DM conversations are limited to 10 participants")
	}
	_, _, accountExists := s.users.isBotAndOwner(input.ActorID)
	if !accountExists {
		return nil, false, ErrNotFound
	}
	room, found, err := s.findDM(ctx, input.ActorID, input.ParticipantIDs)
	if err != nil {
		return nil, false, err
	}
	if found {
		return room, false, nil
	}
	if err := validateNewDMParticipants(ensureInList(input.ParticipantIDs, input.ActorID)); err != nil {
		return nil, false, err
	}
	can, err := s.authorization.CanStartDM(ctx, input.ActorID)
	if err != nil {
		return nil, false, err
	}
	if !can {
		return nil, false, ErrPermissionDenied
	}
	// A user-page link can contain any ID. Do not create a conversation with
	// a missing account. Stored conversations with deleted accounts were found above.
	for _, id := range input.ParticipantIDs {
		user, err := s.users.GetUser(ctx, id)
		if err != nil {
			return nil, false, err
		}
		if user.GetDeactivated() {
			return nil, false, ErrPermissionDenied
		}
	}
	return s.findOrCreateDM(ctx, input.ActorID, input.ParticipantIDs)
}

// RemoveUser removes a current member and optionally prevents rejoining.
// It uses the room.remove-member permission at the target room.
func (s *RoomCommandModel) RemoveUser(ctx context.Context, input RoomRemoveUserInput) error {
	kind, err := s.authorizeRoomRemoval(ctx, input.ActorID, input.RoomID)
	if err != nil {
		return err
	}
	if err := validateRoomRemovalInput(input.Reason, input.Suspension, input.ExpiresAt); err != nil {
		return err
	}
	authorize := func() error {
		_, err := s.authorizeRoomRemoval(ctx, input.ActorID, input.RoomID)
		return err
	}
	if input.Suspension {
		_, err := s.memberships.banMember(ctx, input.ActorID, kind, input.RoomID, input.UserID, input.Reason, input.ExpiresAt, authorize)
		return err
	}
	return s.memberships.removeUserWithoutSuspension(ctx, input.ActorID, kind, input.RoomID, input.UserID, input.Reason, input.decision, authorize)
}

func (s *RoomCommandModel) LiftSuspension(ctx context.Context, input RoomUnbanInput) error {
	var kind RoomKind
	err := s.permissions.readInContentView(ctx, func(readCtx context.Context) error {
		var authErr error
		kind, authErr = s.authorizeRoomRemoval(readCtx, input.ActorID, input.RoomID)
		if authErr != nil {
			return authErr
		}
		// Check the same bot owner that supplied the permission ceiling.
		// Even an active owner needs another moderator to lift their suspension.
		isBot, ownerID, _ := s.users.isBotAndOwner(input.ActorID)
		if input.ActorID == input.UserID || (isBot && ownerID == input.UserID) {
			return ErrPermissionDenied
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := validateRoomRemovalReason(input.Reason); err != nil {
		return err
	}
	return s.memberships.UnbanMember(ctx, input.ActorID, kind, input.RoomID, input.UserID, input.Reason)
}

func (s *RoomCommandModel) ListActiveRoomSuspensions(ctx context.Context, input RoomBanListInput) ([]RoomBan, error) {
	if err := requireAuthenticatedActor(input.ActorID); err != nil {
		return nil, err
	}
	canModerate, err := s.authorization.HasServerPermission(ctx, input.ActorID, PermRoomMemberRemove)
	if err != nil {
		return nil, err
	}
	if !canModerate {
		return nil, ErrPermissionDenied
	}
	return s.memberships.ListActiveRoomBans(ctx, input.RoomID)
}

func (s *RoomCommandModel) authorizeRoomManage(ctx context.Context, actorID, roomID string) (RoomKind, error) {
	if err := requireAuthenticatedActor(actorID); err != nil {
		return KindChannel, err
	}
	kind, err := s.resolveRoomKind(ctx, roomID)
	if err != nil {
		return KindChannel, err
	}
	if kind == KindDM {
		return KindChannel, invalidArgument("DM rooms cannot be managed through RoomService")
	}
	can, err := s.permissions.HasRoomPermission(ctx, actorID, kind, roomID, PermRoomManage)
	if err != nil {
		return KindChannel, err
	}
	if !can {
		return KindChannel, ErrPermissionDenied
	}
	return kind, nil
}

func (s *RoomCommandModel) authorizeRoomRemoval(ctx context.Context, actorID, roomID string) (RoomKind, error) {
	if err := requireAuthenticatedActor(actorID); err != nil {
		return KindChannel, err
	}
	kind, err := s.resolveRoomKind(ctx, roomID)
	if err != nil {
		return KindChannel, err
	}
	if kind == KindDM {
		return KindChannel, ErrCannotRemoveDMRoomMember
	}
	can, err := s.permissions.HasRoomPermission(ctx, actorID, kind, roomID, PermRoomMemberRemove)
	if err != nil {
		return KindChannel, err
	}
	if !can {
		return KindChannel, ErrPermissionDenied
	}
	return kind, nil
}

func (s *RoomCommandModel) resolveRoomKind(ctx context.Context, roomID string) (RoomKind, error) {
	if strings.TrimSpace(roomID) == "" {
		return KindChannel, invalidArgument("room_id is required")
	}
	return s.rooms.FindRoomKind(ctx, roomID)
}

func validateRoomRemovalInput(reason string, suspension bool, expiresAt *time.Time) error {
	if err := validateRoomRemovalReason(reason); err != nil {
		return err
	}
	if !suspension && expiresAt != nil {
		return invalidArgument("suspension expiry requires a suspension")
	}
	if expiresAt != nil && !expiresAt.After(time.Now()) {
		return invalidArgument("suspension expiry must be in the future")
	}
	return nil
}

func validateRoomNameAndDescription(name, description string, private bool) error {
	if err := validateRoomName(name, private); err != nil {
		return invalidArgument(err.Error())
	}
	if err := ValidateRoomDescription(description); err != nil {
		return invalidArgument(err.Error())
	}
	return nil
}

func validateRoomRemovalReason(reason string) error {
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return invalidArgument("removal reason is required")
	}
	if len([]rune(trimmed)) > MaxRoomBanReasonLength {
		return invalidArgument(fmt.Sprintf("removal reason exceeds %d characters", MaxRoomBanReasonLength))
	}
	return nil
}

// roomCommandAuthorization supplies authorization operations used by the room model.
type roomCommandAuthorization interface {
	requireRoomMember(context.Context, string, string) (*readmodel.Room, RoomKind, error)
	CanReadMessage(context.Context, string, RoomKind, string, string) (bool, error)
	CanCreateRoom(ctx context.Context, userID string, kind RoomKind, groupID string) (bool, error)
	authorizeAtStableInputs(ctx context.Context, check func() error) error
	CanJoinRoomAt(ctx context.Context, userID string, kind RoomKind, roomID string) (bool, error)
	CanManageUserAccounts(ctx context.Context, userID string) (bool, error)
	requireBotManager(ctx context.Context, actorID, botID string) (*readmodel.User, error)
	CanStartDM(ctx context.Context, userID string) (bool, error)
	HasServerPermission(ctx context.Context, userID string, perm Permission) (bool, error)
}

// roomCommandMemberships supplies membership operations used by the room model.
type roomCommandMemberships interface {
	RoomMembershipExists(context.Context, RoomKind, string, string) (bool, error)
	addMember(ctx context.Context, actorID string, kind RoomKind, roomID, targetUserID string, includeHistory bool, authorize authorizeMembershipChange) (*readmodel.RoomMembership, error)
	removeMember(ctx context.Context, actorID string, kind RoomKind, roomID, targetUserID string, authorize authorizeMembershipChange) (bool, error)
	banMember(ctx context.Context, actorID string, kind RoomKind, roomID, targetUserID, reason string, expiresAt *time.Time, authorize func() error) (*RoomBan, error)
	removeUserWithoutSuspension(ctx context.Context, actorID string, kind RoomKind, roomID, targetUserID, reason string, decision *caseDecision, authorize func() error) error
	UnbanMember(ctx context.Context, actorID string, kind RoomKind, roomID, targetUserID, reason string) error
	ListActiveRoomBans(_ context.Context, roomID *string) ([]RoomBan, error)
	JoinRoom(ctx context.Context, actorID string, kind RoomKind, user_id, room_id string) (*readmodel.RoomMembership, error)
	LeaveRoom(ctx context.Context, actorID string, kind RoomKind, user_id, room_id string) error
}

// roomPinOperations supplies message identity and consistent authorization for
// pin writes. The command owns the event batch and projection wait.
type roomPinOperations interface {
	prepareMessageAppendAttempt(context.Context, evtstream.Aggregate, func(context.Context) error) (messageAppendAttempt, error)
	canonicalReactionMessageEventID(string, string) (string, error)
}

// JoinGroup joins active rooms that offer Join in the directory. Invitations
// require a separate decision. Each join keeps its own OCC and projection barrier.
func (s *RoomCommandModel) JoinGroup(ctx context.Context, actorID, groupID string) ([]string, error) {
	if err := requireAuthenticatedActor(actorID); err != nil {
		return nil, err
	}
	group, err := s.rooms.GetRoomGroup(ctx, groupID)
	if err != nil {
		return nil, err
	}

	invitations := s.directory.invitations.projection
	if err := invitations.Projector().WaitForCurrent(ctx); err != nil {
		return nil, err
	}
	joined := make([]string, 0, len(group.GetRoomIds()))
	for _, roomID := range group.GetRoomIds() {
		room, err := s.rooms.GetRoom(ctx, KindChannel, roomID)
		if err != nil {
			return nil, err
		}
		if room.GetArchived() || room.GetUniversal() {
			continue
		}
		alreadyMember, err := s.memberships.RoomMembershipExists(ctx, KindChannel, actorID, roomID)
		if err != nil {
			return nil, err
		}
		if alreadyMember {
			continue
		}
		if _, invited := invitations.Projection().pending(roomID, actorID, time.Now()); invited {
			continue
		}
		visible, err := s.directory.canSeeRoom(ctx, actorID, KindChannel, roomID)
		if err != nil {
			return nil, err
		}
		if !visible {
			continue
		}
		canJoin, err := s.authorization.CanJoinRoomAt(ctx, actorID, KindChannel, roomID)
		if err != nil {
			return nil, err
		}
		if !canJoin {
			continue
		}
		if _, err := s.memberships.JoinRoom(ctx, actorID, KindChannel, actorID, roomID); err != nil {
			return nil, fmt.Errorf("join %s: %w", roomID, err)
		}
		joined = append(joined, roomID)
	}
	return joined, nil
}
