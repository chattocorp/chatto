package core

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	lkauth "github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"
)

// VoiceCallToken contains the LiveKit JWT for a client to join a call.
type VoiceCallToken struct {
	Token   string
	E2EEKey string
	CallID  string
}

// VoiceCallTokenTTL gives browser clients enough time for E2EE worker setup,
// permission prompts, and a signaling retry without making leaked join tokens
// long-lived.
const VoiceCallTokenTTL = 5 * time.Minute

// CallMediaPublisherTokenTTL only needs to cover starting the native helper's
// LiveKit connection. An established connection remains valid after expiry.
const CallMediaPublisherTokenTTL = time.Minute

// ParticipantPublisherKindGameShare identifies a native companion connection
// that contributes game media to another participant.
const ParticipantPublisherKindGameShare = "game_share"

// participantMetadata is serialized as JSON and stored in the LiveKit token's
// metadata field so the frontend can display avatars without extra queries.
// Also used to parse metadata from LiveKit webhook participant info.
type participantMetadata struct {
	Login         string `json:"login"`
	AvatarURL     string `json:"avatarUrl,omitempty"`
	IsBot         bool   `json:"isBot,omitempty"`
	CallID        string `json:"callId,omitempty"`
	PublisherKind string `json:"publisherKind,omitempty"`
	OwnerIdentity string `json:"ownerIdentity,omitempty"`
	// SelectionRef identifies private, expiring server state for this connection.
	SelectionRef string `json:"selectionRef,omitempty"`
}

// StoreCallRoleSelection saves the issuing credential's selection until its
// deadline. The reference is bound to one LiveKit room, participant and user.
func (c *ChattoCore) StoreCallRoleSelection(ctx context.Context, roomName, identity, userID string, now time.Time) (string, error) {
	credential, ok := authctx.CredentialForContext(ctx)
	if !ok || credential.Kind == authctx.RuntimeCredentialKindBotAPIKey || credential.UserID != userID {
		return "", nil
	}
	ttl := credential.PrivilegedModeExpiresAt.Sub(now)
	if ttl <= 0 || credential.PrivilegedSelection.Empty() {
		return "", nil
	}
	value, err := proto.Marshal(&runtimestatev1.CallRoleSelection{
		RoomName: roomName, ParticipantIdentity: identity, UserId: userID,
		Roles: credential.PrivilegedSelection.Roles, LocalAssignments: privilegedLocalRoles(credential.PrivilegedSelection), ExpiresAt: timestamppb.New(credential.PrivilegedModeExpiresAt),
	})
	if err != nil {
		return "", err
	}
	ref := rand.Text()
	_, err = c.storage.runtimeStateKV.Create(ctx, callSelectionKey(ref), value, jetstream.KeyTTL(runtimeStateRetention(ttl)))
	if err != nil {
		return "", fmt.Errorf("store call role selection: %w", err)
	}
	return ref, nil
}

func callSelectionKey(ref string) string { return "call_role_selection." + ref }

// callRoles returns only the unexpired selection for this exact connection.
func (c *ChattoCore) callRoles(ctx context.Context, ref, roomName, identity, userID string) (readmodel.PrivilegedSelection, error) {
	if ref == "" {
		return readmodel.PrivilegedSelection{}, nil
	}
	entry, err := c.storage.runtimeStateKV.Get(ctx, callSelectionKey(ref))
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return readmodel.PrivilegedSelection{}, nil
	}
	if err != nil {
		return readmodel.PrivilegedSelection{}, fmt.Errorf("read call role selection: %w", err)
	}
	var selection runtimestatev1.CallRoleSelection
	if err := proto.Unmarshal(entry.Value(), &selection); err != nil {
		return readmodel.PrivilegedSelection{}, err
	}
	if selection.RoomName != roomName || selection.ParticipantIdentity != identity || selection.UserId != userID || !time.Now().Before(selection.ExpiresAt.AsTime()) {
		return readmodel.PrivilegedSelection{}, nil
	}
	return storedPrivilegedSelection(selection.Roles, selection.LocalAssignments), nil
}

// ParseParticipantMetadata parses JSON metadata from a LiveKit participant.
// Returns zero-value struct if metadata is empty or invalid.
func ParseParticipantMetadata(metadata string) participantMetadata {
	if metadata == "" {
		return participantMetadata{}
	}
	var md participantMetadata
	if err := json.Unmarshal([]byte(metadata), &md); err != nil {
		return participantMetadata{}
	}
	return md
}

// IsCallMediaPublisher reports whether metadata belongs to a native companion
// publisher rather than a Chatto call participant.
func IsCallMediaPublisher(metadata string) bool {
	md := ParseParticipantMetadata(metadata)
	return md.PublisherKind == ParticipantPublisherKindGameShare && md.OwnerIdentity != ""
}

// LiveKitRoomName constructs a deterministic LiveKit room name from a room kind
// and room ID while preserving the legacy space token in LiveKit's wire name.
// When serverID is non-empty, the room name is prefixed with "{serverID}." so the
// webhook bridge can route events to the correct Chatto server in shared deployments.
// Authorization: Caller must verify room membership before calling.
func LiveKitRoomName(serverID string, kind RoomKind, roomID string, callID ...string) string {
	return liveKitRoomName(serverID, LegacySpaceIDForRoomKind(kind), roomID, optionalCallID(callID))
}

func liveKitRoomName(serverID, legacySpaceID, roomID, callID string) string {
	base := legacySpaceID + "_" + roomID
	if callID != "" {
		base += "@" + callID
	}
	if serverID != "" {
		return serverID + "." + base
	}
	return base
}

// ParseLiveKitRoomIdentity extracts the legacy space token, room ID, and
// optional Chatto call ID from a LiveKit room name. New room names append
// "@{callId}" so LiveKit room_finished events can be tied to one Chatto call
// session; names without a suffix are accepted for compatibility with older
// active LiveKit rooms.
func ParseLiveKitRoomIdentity(lkRoomName string) (legacySpaceID, roomID, callID string) {
	name := lkRoomName

	// Strip server ID prefix if present (dot separator).
	// Safe because server IDs (K8s names, UUIDs, NanoIDs) and legacy/room IDs
	// never contain dots.
	if idx := strings.IndexByte(name, '.'); idx >= 0 {
		name = name[idx+1:]
	}

	if idx := strings.LastIndexByte(name, '@'); idx >= 0 {
		callID = name[idx+1:]
		name = name[:idx]
	}

	// Split on first underscore: {legacySpaceID}_{roomID}
	idx := strings.IndexByte(name, '_')
	if idx < 0 {
		return "", "", ""
	}
	return name[:idx], name[idx+1:], callID
}

// ParseLiveKitRoomServerID extracts just the server ID prefix from a LiveKit room
// name. Returns empty string if no prefix is present (unprefixed format).
func ParseLiveKitRoomServerID(lkRoomName string) string {
	before, _, ok := strings.Cut(lkRoomName, ".")
	if !ok {
		return ""
	}
	return before
}

// GenerateVoiceCallToken creates a LiveKit join token for a user.
// The login, avatar URL, and bot status are embedded as JSON metadata so the
// frontend can render identity without additional queries. selectionRef refers to private call authorization state.
// Authorization: Caller must verify current membership and call.join, then
// pass the resolved publishing permissions.
func GenerateVoiceCallToken(apiKey, apiSecret, roomName, userID, displayName, login, avatarURL string, isBot bool, e2eeKey string, permissions CallPermissions, selectionRef, callID string) (*VoiceCallToken, error) {
	at := lkauth.NewAccessToken(apiKey, apiSecret)
	grant := &lkauth.VideoGrant{
		RoomJoin: true,
		Room:     roomName,
	}
	grant.SetCanSubscribe(true)
	grant.SetCanPublish(len(permissions.PublishSources()) > 0)
	grant.SetCanPublishSources(permissions.PublishSources())
	grant.SetCanPublishData(false)
	at.SetVideoGrant(grant).
		SetIdentity(userID).
		SetName(displayName).
		SetValidFor(VoiceCallTokenTTL)

	md, err := json.Marshal(participantMetadata{Login: login, AvatarURL: avatarURL, IsBot: isBot, CallID: callID, SelectionRef: selectionRef})
	if err != nil {
		return nil, fmt.Errorf("marshal participant metadata: %w", err)
	}
	at.SetMetadata(string(md))

	token, err := at.ToJWT()
	if err != nil {
		return nil, fmt.Errorf("generate LiveKit token: %w", err)
	}
	return &VoiceCallToken{Token: token, E2EEKey: e2eeKey, CallID: callID}, nil
}

// GenerateCallMediaPublisherToken creates a publish-only LiveKit credential
// for a native companion process. The companion has its own opaque identity so
// it cannot evict the owner's primary LiveKit connection.
// selectionRef refers to private call authorization state.
// Authorization: Caller must verify room membership and active participation.
func GenerateCallMediaPublisherToken(apiKey, apiSecret, roomName, publisherIdentity, ownerIdentity, displayName, e2eeKey, callID, publisherKind, selectionRef string) (*VoiceCallToken, error) {
	grant := &lkauth.VideoGrant{RoomJoin: true, Room: roomName}
	grant.SetCanSubscribe(false)
	grant.SetCanPublishData(false)
	grant.SetCanPublishSources([]livekit.TrackSource{
		livekit.TrackSource_SCREEN_SHARE,
		// The Swift SDK currently publishes ScreenCaptureKit application audio
		// through its local audio/mixer path, whose wire source is microphone.
		livekit.TrackSource_MICROPHONE,
	})

	at := lkauth.NewAccessToken(apiKey, apiSecret)
	at.SetVideoGrant(grant).
		SetIdentity(publisherIdentity).
		SetName(displayName).
		SetValidFor(CallMediaPublisherTokenTTL)

	md, err := json.Marshal(participantMetadata{
		CallID:        callID,
		PublisherKind: publisherKind,
		OwnerIdentity: ownerIdentity,
		SelectionRef:  selectionRef,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal media publisher metadata: %w", err)
	}
	at.SetMetadata(string(md))

	token, err := at.ToJWT()
	if err != nil {
		return nil, fmt.Errorf("generate LiveKit media publisher token: %w", err)
	}
	return &VoiceCallToken{
		Token:   token,
		E2EEKey: e2eeKey,
		CallID:  callID,
	}, nil
}

// HandleCallParticipantJoined appends a durable LiveKit-observed join fact.
// Called by the webhook handler when LiveKit reports a participant joined.
func (c *ChattoCore) HandleCallParticipantJoined(ctx context.Context, roomID, userID string, callID ...string) error {
	expectedCallID := optionalCallID(callID)
	if c.callModel == nil {
		return fmt.Errorf("call model is not initialized")
	}
	return c.callModel.AppendJoinedForCall(ctx, roomID, userID, expectedCallID, evtv1.CallParticipantEventSource_CALL_PARTICIPANT_EVENT_SOURCE_LIVEKIT)
}

// HandleCallParticipantLeft appends a durable LiveKit-observed leave fact.
// Called by the webhook handler when LiveKit reports a participant left.
func (c *ChattoCore) HandleCallParticipantLeft(ctx context.Context, roomID, userID string, callID ...string) error {
	if c.callModel == nil {
		return fmt.Errorf("call model is not initialized")
	}
	return c.callModel.AppendLeftForCall(ctx, roomID, userID, optionalCallID(callID), evtv1.CallParticipantEventSource_CALL_PARTICIPANT_EVENT_SOURCE_LIVEKIT)
}

// HandleCallRoomFinished appends LiveKit-observed leave facts for any remaining
// projected participants in the room.
// Called by the webhook handler when LiveKit reports a room has finished (closed).
func (c *ChattoCore) HandleCallRoomFinished(ctx context.Context, roomID string, callID ...string) error {
	if c.callModel == nil {
		return fmt.Errorf("call model is not initialized")
	}
	expectedCallID := optionalCallID(callID)
	if expectedCallID != "" {
		active, ok := c.callModel.activeCall(roomID)
		if !ok || active.CallID != expectedCallID {
			return nil
		}
	}
	for _, p := range c.callModel.participants(roomID) {
		if err := c.callModel.AppendLeftForCall(ctx, roomID, p.UserID, expectedCallID, evtv1.CallParticipantEventSource_CALL_PARTICIPANT_EVENT_SOURCE_LIVEKIT); err != nil {
			return err
		}
	}
	return nil
}

func optionalCallID(callID []string) string {
	if len(callID) == 0 {
		return ""
	}
	return callID[0]
}

func (c *ChattoCore) RecordCallParticipantJoined(ctx context.Context, roomID, userID string, source evtv1.CallParticipantEventSource) error {
	if c.callModel == nil {
		return fmt.Errorf("call model is not initialized")
	}
	return c.callModel.AppendJoined(ctx, roomID, userID, source)
}

func (c *ChattoCore) RecordCallParticipantLeft(ctx context.Context, roomID, userID string, source evtv1.CallParticipantEventSource) error {
	if c.callModel == nil {
		return fmt.Errorf("call model is not initialized")
	}
	return c.callModel.AppendLeft(ctx, roomID, userID, source)
}

func (c *ChattoCore) VoiceCallRoomForMember(ctx context.Context, actorID, roomID string) (*readmodel.Room, RoomKind, error) {
	return c.requireRoomMember(ctx, actorID, roomID)
}

func (c *ChattoCore) GetVoiceCallE2EEKey(ctx context.Context, roomID string) (string, error) {
	if c.callModel == nil {
		return "", fmt.Errorf("call model is not initialized")
	}
	return c.callModel.GetE2EEKey(ctx, roomID)
}

// GetVoiceCallAccessMaterial returns generation-consistent access data for
// issuing a call token.
// Authorization: Caller must verify room membership before calling.
func (c *ChattoCore) GetVoiceCallAccessMaterial(ctx context.Context, roomID string) (CallAccessMaterial, error) {
	if c.callModel == nil {
		return CallAccessMaterial{}, fmt.Errorf("call model is not initialized")
	}
	return c.callModel.GetAccessMaterial(ctx, roomID)
}

// GetVoiceCallPublisherAccessMaterial returns generation-consistent access
// data only when userID participates in that same active call generation.
// Authorization: Caller must verify room membership before calling.
func (c *ChattoCore) GetVoiceCallPublisherAccessMaterial(ctx context.Context, roomID, userID string) (CallAccessMaterial, error) {
	if c.callModel == nil {
		return CallAccessMaterial{}, fmt.Errorf("call model is not initialized")
	}
	return c.callModel.GetParticipantAccessMaterial(ctx, roomID, userID)
}

// GetCallParticipants returns the participants currently in a voice call.
// Returns an empty slice if no call is active.
// Authorization: Caller must verify room membership before calling.
func (c *ChattoCore) GetCallParticipants(roomID string) ([]CallParticipant, error) {
	if c.callModel == nil {
		return nil, fmt.Errorf("call model is not initialized")
	}
	return c.callModel.participants(roomID), nil
}

// GetActiveCall returns the current projected call session for a room.
// Authorization: Caller must verify room visibility before calling.
func (c *ChattoCore) GetActiveCall(roomID string) (CallSession, bool, error) {
	if c.callModel == nil {
		return CallSession{}, false, fmt.Errorf("call model is not initialized")
	}
	call, ok := c.callModel.activeCall(roomID)
	return call, ok, nil
}

// GetCallSnapshot returns one generation-consistent projected call snapshot.
// Authorization: Caller must verify room visibility before calling.
func (c *ChattoCore) GetCallSnapshot(roomID string) (CallRoomSnapshot, error) {
	if c.callModel == nil {
		return CallRoomSnapshot{}, fmt.Errorf("call model is not initialized")
	}
	return c.callModel.roomSnapshot(roomID), nil
}

// GetActiveCallRoomIDs returns every room ID that has an active voice call.
// Reads from the call-state projection, not MEMORY_CACHE.
// Authorization: Caller must filter the result to rooms visible to the actor.
func (c *ChattoCore) GetActiveCallRoomIDs(context.Context) ([]string, error) {
	if c.callModel == nil {
		return nil, fmt.Errorf("call model is not initialized")
	}
	return c.callModel.activeRoomIDs(), nil
}
