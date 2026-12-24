package core

import (
	"slices"
	"sort"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/events/memsize"
)

// OAuthClientState is the durable administrator-visible state of one public
// client that completed a successful user authorization.
type OAuthClientState struct {
	ClientID             string
	ClientName           string
	ClientOrigin         string
	Source               evtv1.OAuthClientSource
	Policy               evtv1.OAuthClientPolicy
	FirstAuthorizationAt time.Time
	LastAuthorizationAt  time.Time
	RedirectOrigins      []string
	AuthorizedUserCount  uint32
	// Clients are never deleted, so their first EVT sequence provides an
	// append-stable order for the administration API's offset pagination.
	firstAuthorizationSeq uint64
	authorizedUsers       map[string]struct{}
}

type OAuthClientProjection struct {
	events.MemoryProjection
	clients  map[string]*OAuthClientState
	watchers accessWatchers
}

func NewOAuthClientProjection() *OAuthClientProjection {
	return &OAuthClientProjection{
		clients:  make(map[string]*OAuthClientState),
		watchers: newAccessWatchers(),
	}
}

func (p *OAuthClientProjection) Subjects() []string {
	return []string{evtstream.OAuthClientSubjectFilter()}
}

func (p *OAuthClientProjection) Apply(event *evtv1.Event, sequence uint64) error {
	if event == nil {
		return nil
	}
	p.Lock()
	defer p.Unlock()
	switch e := event.GetEvent().(type) {
	case *evtv1.Event_OauthClientAuthorizationRecorded:
		payload := e.OauthClientAuthorizationRecorded
		clientID := payload.GetClientId()
		if clientID == "" {
			return nil
		}
		state := p.clients[clientID]
		authorizedAt := event.GetCreatedAt().AsTime()
		if state == nil {
			state = &OAuthClientState{
				ClientID:              clientID,
				Policy:                evtv1.OAuthClientPolicy_OAUTH_CLIENT_POLICY_DEFAULT,
				FirstAuthorizationAt:  authorizedAt,
				firstAuthorizationSeq: sequence,
				authorizedUsers:       make(map[string]struct{}),
			}
			p.clients[clientID] = state
		}
		state.ClientName = payload.GetClientName()
		state.ClientOrigin = payload.GetClientUri()
		state.Source = payload.GetSource()
		state.LastAuthorizationAt = authorizedAt
		if origin := payload.GetRedirectOrigin(); origin != "" && !slices.Contains(state.RedirectOrigins, origin) {
			state.RedirectOrigins = append(state.RedirectOrigins, origin)
			sort.Strings(state.RedirectOrigins)
		}
		if actorID := event.GetActorId(); actorID != "" {
			state.authorizedUsers[actorID] = struct{}{}
			state.AuthorizedUserCount = uint32(len(state.authorizedUsers))
		}
	case *evtv1.Event_OauthClientPolicyChanged:
		payload := e.OauthClientPolicyChanged
		if state := p.clients[payload.GetClientId()]; state != nil {
			state.Policy = payload.GetPolicy()
			if oauthClientPolicyDeniesAccess(state.Policy) {
				p.watchers.end(payload.GetClientId())
			}
		}
	}
	return nil
}

// watchAccessDenied registers a process-local notification that closes when
// the durable projection observes a blocked or unsupported policy. Registration
// and the current-state check share the projection lock so a concurrent Apply
// cannot leave a watcher active after access is denied.
func (p *OAuthClientProjection) watchAccessDenied(clientID string) (<-chan struct{}, func()) {
	p.Lock()
	defer p.Unlock()
	state := p.clients[clientID]
	active := state == nil || !oauthClientPolicyDeniesAccess(state.Policy)
	return p.watchers.watch(p, active, clientID, "")
}

func (p *OAuthClientProjection) get(clientID string) (OAuthClientState, bool) {
	p.RLock()
	defer p.RUnlock()
	state, ok := p.clients[clientID]
	if !ok {
		return OAuthClientState{}, false
	}
	return cloneOAuthClientState(state), true
}

func (p *OAuthClientProjection) all() []OAuthClientState {
	p.RLock()
	defer p.RUnlock()
	result := make([]OAuthClientState, 0, len(p.clients))
	for _, state := range p.clients {
		result = append(result, cloneOAuthClientState(state))
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].firstAuthorizationSeq < result[j].firstAuthorizationSeq
	})
	return result
}

func cloneOAuthClientState(state *OAuthClientState) OAuthClientState {
	clone := *state
	clone.RedirectOrigins = append([]string(nil), state.RedirectOrigins...)
	clone.authorizedUsers = nil
	return clone
}

func (p *OAuthClientProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	// The keys are the IDs of the clients.
	estimatedBytes := stringMapBytes(p.clients)
	for _, state := range p.clients {
		estimatedBytes += memsize.Value(state) + int64(len(state.ClientName)+len(state.ClientOrigin))
		estimatedBytes += stringSliceBytes(state.RedirectOrigins) + stringMapBytes(state.authorizedUsers)
	}
	return int64(len(p.clients)), estimatedBytes, nil
}
