package core

import (
	"context"
	"crypto/hmac"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// PersonalKeyPrefix selects the personal credential validator at the HTTP edge.
const PersonalKeyPrefix = "cht_PK_"
const personalUsagePrefix = "personal_api_key:"
const personalNameField = "personal_api_key_name"

// PersonalKey is owner-only metadata. It never contains the secret or verifier.
type PersonalKey struct {
	ID, Name                         string
	CreatedAt, ExpiresAt, LastUsedAt time.Time
	UsageAvailable                   bool
	Roles                            []string
}

// Records are immutable. Closing revoked invalidates every local connection
// without keeping a separate subscription registry.
type personalKeyRecord struct {
	fact             *evtv1.PersonalApiKeyCreatedEvent
	eventID          string
	created, expires time.Time
	revoked          chan struct{}
}

func (u *projectedUserAuth) removePersonalKey(id string) {
	if key := u.personalKeys[id]; key != nil {
		close(key.revoked)
		delete(u.personalKeys, id)
	}
}

func (u *projectedUserAuth) changeGeneration(seq uint64) {
	u.authGeneration = seq
	for id := range u.personalKeys {
		u.removePersonalKey(id)
	}
}

func (p *UserAuthProjection) applyPersonalKey(event *evtv1.Event, k *evtv1.PersonalApiKeyCreatedEvent) {
	u := p.users[k.GetUserId()]
	if u == nil || u.isBot || u.deleted || u.deactivated || k.GetAuthGeneration() != u.authGeneration {
		return
	}
	if k.GetKeyId() == "" || len(k.Verifier) != 32 || k.EncryptedName == nil || u.personalKeys[k.KeyId] != nil {
		return
	}
	created := timestampTime(event.CreatedAt)
	expires := timestampTime(k.ExpiresAt)
	if k.ExpiresAt != nil && (!k.ExpiresAt.IsValid() || !expires.After(created)) || len(k.ProtectedRoles) > 0 && expires.IsZero() {
		return
	}
	if u.personalKeys == nil {
		u.personalKeys = make(map[string]*personalKeyRecord)
	}
	for id, record := range u.personalKeys {
		if !record.expires.IsZero() && !record.expires.After(created) {
			u.removePersonalKey(id)
		}
	}
	u.personalKeys[k.KeyId] = &personalKeyRecord{fact: proto.CloneOf(k), eventID: event.Id, created: created, expires: expires, revoked: make(chan struct{})}
}

func (p *UserAuthProjection) personalKeys(userID string) []*personalKeyRecord {
	p.RLock()
	defer p.RUnlock()
	u := p.users[userID]
	if u == nil || u.isBot || u.deleted || u.deactivated {
		return nil
	}
	now := time.Now()
	keys := make([]*personalKeyRecord, 0, len(u.personalKeys))
	for _, k := range u.personalKeys {
		if k.fact.AuthGeneration == u.authGeneration && (k.expires.IsZero() || now.Before(k.expires)) {
			keys = append(keys, k)
		}
	}
	return keys
}

func (p *UserAuthProjection) personalKey(userID, id string) *personalKeyRecord {
	for _, k := range p.personalKeys(userID) {
		if k.fact.KeyId == id {
			return k
		}
	}
	return nil
}

// Capture the original grant, so deleting and recreating a role or reassigning
// it does not restore authority to a previously issued credential.
func (p *RBACProjection) personalRoleBindings(userID string, names []string) ([]*evtv1.PersonalApiKeyRole, error) {
	p.RLock()
	defer p.RUnlock()
	var result []*evtv1.PersonalApiKeyRole
	for i, name := range names {
		role := p.roles[name]
		assignment, _ := p.assignments.Get(rbacAssignmentKey{userID, name})
		if role == nil || !role.RequiresShieldMode || assignment.eventID == "" || i > 0 && name == names[i-1] {
			return nil, invalidArgument("select distinct assigned protected roles")
		}
		result = append(result, &evtv1.PersonalApiKeyRole{RoleName: name, AssignmentEventId: assignment.eventID})
	}
	return result, nil
}

func (c *ChattoCore) personalRoles(k *personalKeyRecord) []string {
	p := c.rbacModel.rbac.Projection()
	p.RLock()
	defer p.RUnlock()
	var roles []string
	for _, binding := range k.fact.ProtectedRoles {
		name := binding.GetRoleName()
		assignment, _ := p.assignments.Get(rbacAssignmentKey{k.fact.UserId, name})
		if binding.GetAssignmentEventId() != "" && assignment.eventID == binding.AssignmentEventId {
			roles = append(roles, name)
		}
	}
	return roles
}

// CreatePersonalKey returns the secret once. The caller must first verify
// freshness. Recheck the session generation inside the user OCC retry.
func (c *ChattoCore) CreatePersonalKey(ctx context.Context, userID, name string, expiry time.Time, roles []string) (PersonalKey, string, error) {
	var empty PersonalKey
	session, ok := authctx.CredentialForContext(ctx)
	if !ok || !session.Kind.IsSession() || session.UserID != userID || session.OAuthClientID != "" {
		return empty, "", ErrNotAuthenticated
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 64 {
		return empty, "", invalidArgument("key name must contain 1 to 64 characters")
	}
	if expiry.IsZero() && len(roles) > 0 {
		return empty, "", invalidArgument("protected roles require an expiry")
	}
	roles = slices.Clone(roles)
	slices.Sort(roles)
	secret, err := newBotCredential(PersonalKeyPrefix, userID, "personal API key")
	if err != nil {
		return empty, "", err
	}
	fact := &evtv1.PersonalApiKeyCreatedEvent{
		UserId: userID, KeyId: newID("K"), AuthGeneration: session.AuthGeneration,
		Verifier: c.botCredentialVerifier(personalUsagePrefix, secret),
	}
	if !expiry.IsZero() {
		fact.ExpiresAt = timestamppb.New(expiry)
	}
	event := newEvent(userID, &evtv1.Event{Event: &evtv1.Event_PersonalApiKeyCreated{PersonalApiKeyCreated: fact}})
	fact.EncryptedName, err = c.encryptUserPIIString(ctx, event.Id, userID, evtstream.EventPersonalAPIKeyCreated, personalNameField, name)
	if err != nil {
		return empty, "", err
	}
	_, err = c.appendUserEvent(ctx, userID, event, "", func() error {
		if err := c.requireHumanUser(ctx, userID); err != nil {
			return err
		}
		if current, active := c.userModel.authGeneration(userID); !active || current != session.AuthGeneration {
			return ErrNotAuthenticated
		}
		if fact.ExpiresAt != nil && (!fact.ExpiresAt.IsValid() || !expiry.After(time.Now())) {
			return invalidArgument("expiry must be in the future")
		}
		if len(c.userModel.auth.Projection().personalKeys(userID)) >= 20 {
			return invalidArgument("at most 20 active personal API keys")
		}
		return c.authorizeAtStableInputs(ctx, func() error {
			bindings, err := c.rbacModel.rbac.Projection().personalRoleBindings(userID, roles)
			fact.ProtectedRoles = bindings
			return err
		})
	})
	if err != nil {
		return empty, "", err
	}
	return PersonalKey{ID: fact.KeyId, Name: name, CreatedAt: event.CreatedAt.AsTime(), ExpiresAt: expiry, Roles: roles, UsageAvailable: true}, secret, nil
}

// RevokePersonalKey only addresses keys belonging to the caller.
func (c *ChattoCore) RevokePersonalKey(ctx context.Context, userID, id string) error {
	if err := c.waitPersonalKeys(ctx, userID); err != nil {
		return err
	}
	if c.userModel.auth.Projection().personalKey(userID, id) == nil {
		return nil
	}
	event := newEvent(userID, &evtv1.Event{Event: &evtv1.Event_PersonalApiKeyRevoked{PersonalApiKeyRevoked: &evtv1.PersonalApiKeyRevokedEvent{UserId: userID, KeyId: id}}})
	_, err := c.appendUserEvent(ctx, userID, event, "", func() error { return c.requireHumanUser(ctx, userID) })
	if err == nil {
		c.credentialUsage.Forget(ctx, userID, personalUsagePrefix+id)
	}
	return err
}

func (c *ChattoCore) waitPersonalKeys(ctx context.Context, id string) error {
	agg := evtstream.UserAggregate(id)
	subjects := append(userAuthGenerationSubjects(id), agg.Subject(evtstream.EventPersonalAPIKeyCreated), agg.Subject(evtstream.EventPersonalAPIKeyRevoked))
	return c.userModel.waitForUserProjectionsCurrent(ctx, "personal API key", []string{agg.AllEventsFilter()}, subjects)
}

// ListPersonalKeys decrypts labels only at the owner read boundary.
func (c *ChattoCore) ListPersonalKeys(ctx context.Context, id string) ([]PersonalKey, error) {
	if err := c.waitPersonalKeys(ctx, id); err != nil {
		return nil, err
	}
	usage, available := c.credentialUsage.LastUsed(ctx, id)
	var result []PersonalKey
	for _, k := range c.userModel.auth.Projection().personalKeys(id) {
		encrypted := k.fact.EncryptedName
		key, ok, err := c.userModel.contentKeyAtEpoch(id, evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, encrypted.ContentKeyEpoch)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrNotFound
		}
		dek, err := c.unwrapUserDEK(ctx, key, evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII)
		if err != nil {
			return nil, err
		}
		name, err := decryptUserPIIString(dek.key, k.eventID, id, evtstream.EventPersonalAPIKeyCreated, personalNameField, encrypted)
		if err != nil {
			return nil, err
		}
		result = append(result, PersonalKey{ID: k.fact.KeyId, Name: name, CreatedAt: k.created, ExpiresAt: k.expires, Roles: c.personalRoles(k), LastUsedAt: usage[personalUsagePrefix+k.fact.KeyId], UsageAvailable: available})
	}
	slices.SortFunc(result, func(a, b PersonalKey) int {
		if n := a.CreatedAt.Compare(b.CreatedAt); n != 0 {
			return n
		}
		return strings.Compare(a.ID, b.ID)
	})
	return result, nil
}

// ValidatePersonalKey checks leader positions for every request. Only the
// nonsecret key ID is retained in the authenticated context.
func (c *ChattoCore) ValidatePersonalKey(ctx context.Context, token string) (*readmodel.User, authctx.RuntimeCredential, error) {
	var empty authctx.RuntimeCredential
	id, ok := parseBotCredential(token, PersonalKeyPrefix, false)
	if !ok {
		return nil, empty, ErrAuthTokenNotFound
	}
	if err := c.waitPersonalKeys(ctx, id); err != nil {
		return nil, empty, err
	}
	verifier := c.botCredentialVerifier(personalUsagePrefix, token)
	for _, k := range c.userModel.auth.Projection().personalKeys(id) {
		if !hmac.Equal(verifier, k.fact.Verifier) {
			continue
		}
		user, err := c.GetUser(ctx, id)
		if err != nil {
			return nil, empty, err
		}
		if user.GetDeactivated() || user.GetIsBot() {
			return nil, empty, ErrAuthTokenNotFound
		}
		cred := authctx.RuntimeCredential{
			Kind: authctx.RuntimeCredentialKindPersonalAPIKey, UserID: id, Handle: k.fact.KeyId,
			ExpiresAt: k.expires, PrivilegedRoles: c.personalRoles(k), AuthGeneration: k.fact.AuthGeneration,
		}
		c.credentialUsage.recordIfActive(id, personalUsagePrefix+cred.Handle, time.Now(), func() bool { return c.userModel.auth.Projection().personalKey(id, cred.Handle) == k })
		return user, cred, nil
	}
	return nil, empty, ErrAuthTokenNotFound
}

// PersonalKeyAccess checks the current projection before delivery. A closed
// channel or missing record ends access. Changed roles require a reconnect.
func (c *ChattoCore) PersonalKeyAccess(cred authctx.RuntimeCredential) (revoked <-chan struct{}, rolesChanged bool) {
	k := c.userModel.auth.Projection().personalKey(cred.UserID, cred.Handle)
	if k == nil {
		return nil, false
	}
	return k.revoked, !slices.Equal(c.personalRoles(k), cred.PrivilegedRoles)
}

// RevalidatePersonalKey makes a strict check after registering the watch and
// on each periodic credential check, including idle sockets.
func (c *ChattoCore) RevalidatePersonalKey(ctx context.Context, cred authctx.RuntimeCredential) (rolesChanged bool, err error) {
	if err := c.waitPersonalKeys(ctx, cred.UserID); err != nil {
		return false, err
	}
	revoked, changed := c.PersonalKeyAccess(cred)
	if revoked == nil {
		return false, ErrNotAuthenticated
	}
	return changed, nil
}
