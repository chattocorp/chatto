package exporter

import (
	"maps"
	"sort"
	"sync"
	"time"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

type evtStats struct {
	mu sync.RWMutex

	users map[string]userState
	rooms map[string]evtv1.RoomKind

	messages map[string]messageKind
	assets   map[string]assetState
	accounts accountStats
	activity accountActivity

	// runtimeStateSynced counts the runtimeStateWatchFilters whose initial
	// load is done.
	runtimeStateSynced int

	lastSeq        uint64
	replayComplete bool
}

type userState struct {
	verifiedEmail bool
}

type messageKind string

const (
	messageKindRoot   messageKind = "root"
	messageKindThread messageKind = "thread"
	messageKindEcho   messageKind = "echo"
)

type assetState struct {
	backend string
	kind    string
	deleted bool
}

type statsSnapshot struct {
	Users          map[string]int
	Accounts       map[string]int
	ActiveAccounts map[string]int
	// RuntimeStateSynced is true after the initial load of all
	// runtimeStateWatchFilters.
	RuntimeStateSynced bool
	Presence           map[string]int
	Rooms              map[string]int
	Messages           map[string]int
	Assets             map[string]int
	LastSeq            uint64
	ReplayComplete     bool
}

// newEVTStats returns empty stats. sessionTTL is the server's
// auth.token_ttl; see accountActivity.
func newEVTStats(sessionTTL time.Duration) *evtStats {
	return &evtStats{
		users:    make(map[string]userState),
		rooms:    make(map[string]evtv1.RoomKind),
		messages: make(map[string]messageKind),
		assets:   make(map[string]assetState),
		accounts: newAccountStats(),
		activity: newAccountActivity(sessionTTL),
	}
}

func (s *evtStats) apply(event *evtv1.Event, seq uint64) {
	if event == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if seq > s.lastSeq {
		s.lastSeq = seq
	}

	s.accounts.apply(event)
	s.activity.applyEvent(event)

	switch e := event.GetEvent().(type) {
	case *evtv1.Event_UserAccountCreated:
		if userID := e.UserAccountCreated.GetUserId(); userID != "" {
			state := s.users[userID]
			s.users[userID] = state
		}
	case *evtv1.Event_UserVerifiedEmailAdded:
		if userID := e.UserVerifiedEmailAdded.GetUserId(); userID != "" {
			if state, ok := s.users[userID]; ok {
				state.verifiedEmail = true
				s.users[userID] = state
			}
		}
	case *evtv1.Event_UserAccountDeleted:
		if userID := e.UserAccountDeleted.GetUserId(); userID != "" {
			delete(s.users, userID)
		}
	case *evtv1.Event_RoomCreated:
		roomID := e.RoomCreated.GetRoomId()
		if roomID != "" {
			s.rooms[roomID] = e.RoomCreated.GetKind()
		}
	case *evtv1.Event_RoomDeleted:
		roomID := e.RoomDeleted.GetRoomId()
		if roomID != "" {
			delete(s.rooms, roomID)
		}
	case *evtv1.Event_MessagePosted:
		eventID := event.GetId()
		if eventID != "" {
			s.messages[eventID] = classifyMessage(e.MessagePosted)
		}
	case *evtv1.Event_MessageRetracted:
		// Keep posted-message counters as lifetime totals. Retractions are
		// durable facts, but subtracting them would hide write volume.
	case *evtv1.Event_AssetCreated:
		asset := e.AssetCreated.GetAsset()
		if asset == nil || asset.GetId() == "" {
			return
		}
		s.assets[asset.GetId()] = assetState{
			backend: assetBackend(asset),
			kind:    assetKind(e.AssetCreated),
		}
	case *evtv1.Event_AssetDeleted:
		assetID := e.AssetDeleted.GetAssetId()
		if assetID == "" {
			return
		}
		state := s.assets[assetID]
		if state.backend == "" {
			state.backend = "unknown"
		}
		if state.kind == "" {
			state.kind = "unknown"
		}
		state.deleted = true
		s.assets[assetID] = state
	}
}

func (s *evtStats) markReplayComplete() {
	s.mu.Lock()
	s.replayComplete = true
	s.mu.Unlock()
}

// applyRuntimeState applies one entry of a family in
// runtimeStateWatchFilters.
func (s *evtStats) applyRuntimeState(key string, value []byte, removed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activity.applyRuntimeState(key, value, removed)
}

// markRuntimeStateSynced records the end of the initial load of one family.
func (s *evtStats) markRuntimeStateSynced() {
	s.mu.Lock()
	s.runtimeStateSynced++
	s.mu.Unlock()
}

// snapshot counts the state at now. now moves the activity window.
func (s *evtStats) snapshot(presence map[string]int, now time.Time) statsSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	users := map[string]int{"verified": 0, "unverified": 0}
	for _, user := range s.users {
		if user.verifiedEmail {
			users["verified"]++
		} else {
			users["unverified"]++
		}
	}

	rooms := map[string]int{"channel": 0, "dm": 0}
	for _, kind := range s.rooms {
		rooms[roomKindLabel(kind)]++
	}

	messages := map[string]int{
		string(messageKindRoot):   0,
		string(messageKindThread): 0,
		string(messageKindEcho):   0,
	}
	for _, kind := range s.messages {
		messages[string(kind)]++
	}

	assets := map[string]int{}
	for _, state := range s.assets {
		backend := state.backend
		if backend == "" {
			backend = "unknown"
		}
		lifecycle := "active"
		if state.deleted {
			lifecycle = "deleted"
		}
		kind := state.kind
		if kind == "" {
			kind = "unknown"
		}
		assets[backend+"|"+lifecycle+"|"+kind]++
	}

	presenceCopy := make(map[string]int, len(presence))
	maps.Copy(presenceCopy, presence)

	accounts := map[string]int{"human": 0, "bot": 0}
	activeAccounts := map[string]int{"human": 0, "bot": 0}
	since := now.Add(-activeAccountWindow)
	sessions := s.activity.latestSessionUse()
	for userID, kind := range s.accounts.kinds() {
		accounts[kind]++
		if s.activity.activeSince(userID, since, sessions) {
			activeAccounts[kind]++
		}
	}

	return statsSnapshot{
		Users:              users,
		Accounts:           accounts,
		ActiveAccounts:     activeAccounts,
		RuntimeStateSynced: s.runtimeStateSynced >= len(runtimeStateWatchFilters),
		Presence:           presenceCopy,
		Rooms:              rooms,
		Messages:           messages,
		Assets:             assets,
		LastSeq:            s.lastSeq,
		ReplayComplete:     s.replayComplete,
	}
}

func classifyMessage(event *evtv1.MessagePostedEvent) messageKind {
	if event == nil {
		return messageKindRoot
	}
	if event.GetEchoOfEventId() != "" {
		return messageKindEcho
	}
	if event.GetInThread() != "" || event.GetInReplyTo() != "" {
		return messageKindThread
	}
	return messageKindRoot
}

func assetBackend(asset *evtv1.AssetRecord) string {
	switch asset.GetStorage().(type) {
	case *evtv1.AssetRecord_Nats:
		return "nats"
	case *evtv1.AssetRecord_S3:
		return "s3"
	default:
		return "unknown"
	}
}

func assetKind(event *evtv1.AssetCreatedEvent) string {
	if event == nil || event.GetParentAssetId() == "" {
		return "original"
	}
	switch event.GetDerivativeRole() {
	case evtv1.AssetDerivativeRole_ASSET_DERIVATIVE_ROLE_THUMBNAIL:
		return "thumbnail"
	case evtv1.AssetDerivativeRole_ASSET_DERIVATIVE_ROLE_VIDEO_VARIANT:
		return "video_variant"
	default:
		return "derivative"
	}
}

func roomKindLabel(kind evtv1.RoomKind) string {
	switch kind {
	case evtv1.RoomKind_ROOM_KIND_DM:
		return "dm"
	default:
		return "channel"
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
