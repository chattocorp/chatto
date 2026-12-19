package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

type mentionableOwnerKind string

const (
	mentionableOwnerVirtual mentionableOwnerKind = "virtual"
	mentionableOwnerUser    mentionableOwnerKind = "user"
	mentionableOwnerRole    mentionableOwnerKind = "role"
)

type mentionableOwner struct {
	kind mentionableOwnerKind
	id   string
}

// MentionablesProjection derives the global @handle namespace from durable
// user and RBAC facts. It consumes the whole EVT stream so callers can use the
// stream-wide OCC boundary for user-vs-role uniqueness without adding a
// separate claim record.
type MentionablesProjection struct {
	events.MemoryProjection
	owners     map[string]map[mentionableOwner]struct{}
	userLogins map[string]string
	// userLoginSources retains only the latest encrypted login event per user.
	// Snapshot codecs use it instead of persisting the decrypted handle index.
	userLoginSources map[string]*evtv1.Event
	dekResolver      *unwrappedDEKResolver
	dekEvents        map[string]map[evtv1.UserDEKPurpose]map[int32]*evtv1.UserDEKGeneratedEvent
}

func newMentionablesProjectionWithDEKResolver(dekResolver *unwrappedDEKResolver) *MentionablesProjection {
	p := &MentionablesProjection{
		owners:           make(map[string]map[mentionableOwner]struct{}),
		userLogins:       make(map[string]string),
		userLoginSources: make(map[string]*evtv1.Event),
		dekResolver:      dekResolver,
		dekEvents:        make(map[string]map[evtv1.UserDEKPurpose]map[int32]*evtv1.UserDEKGeneratedEvent),
	}
	p.addOwner(MentionHandleAll, mentionableOwner{kind: mentionableOwnerVirtual, id: MentionHandleAll})
	p.addOwner(MentionHandleHere, mentionableOwner{kind: mentionableOwnerVirtual, id: MentionHandleHere})
	return p
}

func (p *MentionablesProjection) Subjects() []string {
	return []string{evtstream.EventSubjectFilter()}
}

func (p *MentionablesProjection) Apply(event *evtv1.Event, sequence uint64) error {
	mutation, err := p.Prepare(event, sequence)
	if err != nil {
		return err
	}
	if mutation != nil {
		mutation.Commit()
	}
	return nil
}

// Prepare resolves encrypted user handles before the content view commits any
// component mutation.
func (p *MentionablesProjection) Prepare(event *evtv1.Event, _ uint64) (events.PreparedMutation, error) {
	if event == nil {
		return nil, nil
	}
	switch event.GetEvent().(type) {
	case *evtv1.Event_UserAccountCreated, *evtv1.Event_UserLoginChanged:
		p.RLock()
		source := p.loginSource(event)
		p.RUnlock()
		if source.key == nil {
			return nil, nil
		}
		login, err := source.resolve(p.dekResolver, event.GetId())
		if errors.Is(err, encryption.ErrKeyNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if login == "" {
			return nil, nil
		}
		key := mentionableLookupKey(login)
		return events.PreparedMutationFunc(func() {
			p.Lock()
			defer p.Unlock()
			p.setUserLogin(source.userID, key, event)
		}), nil
	}
	return events.PreparedMutationFunc(func() {
		p.applyPreparedMentionablesEvent(event)
	}), nil
}

func (p *MentionablesProjection) applyPreparedMentionablesEvent(event *evtv1.Event) {
	p.Lock()
	defer p.Unlock()
	switch value := event.GetEvent().(type) {
	case *evtv1.Event_UserDekGenerated:
		p.applyDEKGenerated(value.UserDekGenerated)
	case *evtv1.Event_UserAccountDeleted:
		p.applyUserAccountDeleted(value.UserAccountDeleted)
	case *evtv1.Event_UserKeyShreddingRequested:
		p.applyUserKeyShredded(value.UserKeyShreddingRequested.GetUserId())
	case *evtv1.Event_UserKeyShredded:
		p.applyUserKeyShredded(value.UserKeyShredded.GetUserId())
	case *evtv1.Event_RbacRoleCreated:
		p.addOwner(value.RbacRoleCreated.GetRoleName(), mentionableOwner{kind: mentionableOwnerRole, id: strings.ToLower(value.RbacRoleCreated.GetRoleName())})
	case *evtv1.Event_RbacRoleDeleted:
		roleName := strings.ToLower(value.RbacRoleDeleted.GetRoleName())
		p.removeOwner(roleName, mentionableOwner{kind: mentionableOwnerRole, id: roleName})
	}
}

func (p *MentionablesProjection) applyDEKGenerated(e *evtv1.UserDEKGeneratedEvent) {
	if e == nil || e.GetUserId() == "" || e.GetEpoch() <= 0 || e.GetContentKeyRef() == "" {
		return
	}
	byPurpose := p.dekEvents[e.GetUserId()]
	if byPurpose == nil {
		byPurpose = make(map[evtv1.UserDEKPurpose]map[int32]*evtv1.UserDEKGeneratedEvent)
		p.dekEvents[e.GetUserId()] = byPurpose
	}
	epochs := byPurpose[e.GetPurpose()]
	if epochs == nil {
		epochs = make(map[int32]*evtv1.UserDEKGeneratedEvent)
		byPurpose[e.GetPurpose()] = epochs
	}
	epochs[e.GetEpoch()] = proto.Clone(e).(*evtv1.UserDEKGeneratedEvent)
}

func (p *MentionablesProjection) applyUserAccountDeleted(e *evtv1.UserAccountDeletedEvent) {
	if e == nil || e.GetUserId() == "" {
		return
	}
	p.removeUserLogin(e.GetUserId())
}

func (p *MentionablesProjection) applyUserKeyShredded(userID string) {
	if userID == "" {
		return
	}
	delete(p.dekEvents, userID)
	p.removeUserLogin(userID)
}

func (p *MentionablesProjection) setUserLogin(userID, key string, event *evtv1.Event) {
	p.removeUserLogin(userID)
	if key == "" {
		return
	}
	p.userLogins[userID] = key
	p.userLoginSources[userID] = proto.Clone(event).(*evtv1.Event)
	p.addOwnerKey(key, mentionableOwner{kind: mentionableOwnerUser, id: userID})
}

func (p *MentionablesProjection) removeUserLogin(userID string) {
	delete(p.userLoginSources, userID)
	old := p.userLogins[userID]
	if old == "" {
		return
	}
	delete(p.userLogins, userID)
	p.removeOwnerKey(old, mentionableOwner{kind: mentionableOwnerUser, id: userID})
}

func (p *MentionablesProjection) addOwner(handle string, owner mentionableOwner) {
	p.addOwnerKey(mentionableLookupKey(handle), owner)
}

func (p *MentionablesProjection) addOwnerKey(key string, owner mentionableOwner) {
	if key == "" || owner.kind == "" || owner.id == "" {
		return
	}
	owners := p.owners[key]
	if owners == nil {
		owners = make(map[mentionableOwner]struct{})
		p.owners[key] = owners
	}
	owners[owner] = struct{}{}
}

func (p *MentionablesProjection) removeOwner(handle string, owner mentionableOwner) {
	p.removeOwnerKey(mentionableLookupKey(handle), owner)
}

func (p *MentionablesProjection) removeOwnerKey(key string, owner mentionableOwner) {
	owners := p.owners[key]
	if owners == nil {
		return
	}
	delete(owners, owner)
	if len(owners) == 0 {
		delete(p.owners, key)
	}
}

type mentionableLoginSource struct {
	userID    string
	eventType string
	encrypted *evtv1.EncryptedUserString
	key       *evtv1.UserDEKGeneratedEvent
}

// loginSource pairs a login with its key event using only projected state.
// Capture must not contact the key store under the apply barrier.
func (p *MentionablesProjection) loginSource(event *evtv1.Event) mentionableLoginSource {
	var source mentionableLoginSource
	switch value := event.GetEvent().(type) {
	case *evtv1.Event_UserAccountCreated:
		source.userID = value.UserAccountCreated.GetUserId()
		source.eventType = evtstream.EventUserAccountCreated
		source.encrypted = value.UserAccountCreated.GetEncryptedLogin()
	case *evtv1.Event_UserLoginChanged:
		source.userID = value.UserLoginChanged.GetUserId()
		source.eventType = evtstream.EventUserLoginChanged
		source.encrypted = value.UserLoginChanged.GetEncryptedLogin()
	}
	byPurpose := p.dekEvents[source.userID]
	epoch := source.encrypted.GetContentKeyEpoch()
	source.key = byPurpose[evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII][epoch]
	if source.key == nil {
		source.key = byPurpose[evtv1.UserDEKPurpose_USER_DEK_PURPOSE_UNSPECIFIED][epoch]
	}
	return source
}

func (s mentionableLoginSource) resolve(resolver *unwrappedDEKResolver, eventID string) (string, error) {
	if resolver == nil || resolver.keyWrapper == nil || resolver.dekStore == nil {
		return "", fmt.Errorf("mentionable user PII resolver unavailable")
	}
	dek, err := resolver.Resolve(context.Background(), s.key, evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII)
	if err != nil {
		return "", fmt.Errorf("resolve mentionable user PII key: %w", err)
	}
	if dek == nil || len(dek.key) == 0 {
		return "", fmt.Errorf("empty mentionable user PII key")
	}
	plaintext, err := decryptUserPIIString(dek.key, eventID, s.userID, s.eventType, "login", s.encrypted)
	if err != nil {
		return "", fmt.Errorf("decrypt mentionable user PII: %w", err)
	}
	return plaintext, nil
}

func (p *MentionablesProjection) Availability(handle string, allowedOwner *mentionableOwner) MentionableAvailability {
	key := mentionableLookupKey(handle)
	if key == "" {
		return MentionableAvailability{Available: false}
	}
	p.RLock()
	defer p.RUnlock()
	owners := p.owners[key]
	if len(owners) == 0 {
		return MentionableAvailability{Available: true}
	}
	if allowedOwner != nil && len(owners) == 1 {
		if _, ok := owners[*allowedOwner]; ok {
			return MentionableAvailability{Available: true}
		}
	}
	for owner := range owners {
		return MentionableAvailability{Available: false, OwnerKind: owner.kind, OwnerID: owner.id}
	}
	return MentionableAvailability{Available: false}
}

func (p *MentionablesProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	var owners int64
	var bytes int64
	for handle, byOwner := range p.owners {
		bytes += projectionMapEntryOverhead + int64(len(handle))
		for owner := range byOwner {
			owners++
			bytes += projectionMapEntryOverhead + int64(len(owner.kind)+len(owner.id))
		}
	}
	for userID, handle := range p.userLogins {
		bytes += projectionMapEntryOverhead + int64(len(userID)+len(handle))
	}
	return int64(len(p.owners)), bytes, []ProjectionAdminMetric{
		{Name: "handles", Value: int64(len(p.owners)), Bytes: 0},
		{Name: "owners", Value: owners, Bytes: 0},
		{Name: "user_logins", Value: int64(len(p.userLogins)), Bytes: 0},
	}
}

type MentionableAvailability struct {
	Available bool
	OwnerKind mentionableOwnerKind
	OwnerID   string
}

// MentionablesModel owns lookups in the global mention-handle namespace and
// the readiness of the Mentionables projection.
type MentionablesModel struct {
	mentionables events.ProjectionHandle[*MentionablesProjection]
}

func newMentionablesModel(mentionables events.ProjectionHandle[*MentionablesProjection]) *MentionablesModel {
	return &MentionablesModel{mentionables: mentionables}
}

func (s *MentionablesModel) waitFor(ctx context.Context, pos events.StreamPosition) error {
	return s.mentionables.Projector().WaitFor(ctx, pos)
}

func (s *MentionablesModel) Availability(handle string, allowedOwner *mentionableOwner) MentionableAvailability {
	return s.mentionables.Projection().Availability(handle, allowedOwner)
}

func normalizeMentionableHandle(handle string) string {
	return strings.ToLower(strings.TrimSpace(handle))
}

func mentionableLookupKey(handle string) string {
	normalized := normalizeMentionableHandle(handle)
	if normalized == "" {
		return ""
	}
	return userPIILookupHash(normalized)
}

func mentionableRetryDelay(attempt int) time.Duration {
	return time.Duration(1<<attempt) * time.Millisecond
}

func (a MentionableAvailability) String() string {
	if a.Available {
		return "available"
	}
	if a.OwnerKind == "" || a.OwnerID == "" {
		return "unavailable"
	}
	return fmt.Sprintf("%s:%s", a.OwnerKind, a.OwnerID)
}
