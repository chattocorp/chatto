package core

import (
	"bytes"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/events/table"
)

// ContentKeyProjection indexes per-user encrypted DEK epochs by purpose.
type ContentKeyProjection struct {
	events.MemoryProjection
	contentKeyState
	// onUserKeysCleared runs when a shredding fact removes a user's keys. It
	// must not block or do I/O: it runs while the projection is locked. It is
	// not part of the snapshot state, so a restore keeps it.
	onUserKeysCleared func(userID string)
}

// contentKeyState is the snapshot-restorable state of a ContentKeyProjection.
// Restore builds a new value and replaces the complete state at once.
type contentKeyState struct {
	// users interns the user IDs of stored keys.
	users projectionIDTable[userIDKind]
	// keys holds each stored DEK epoch in compact form. Reads rebuild the
	// UserDEKGeneratedEvent. The first event for a key wins.
	keys contentKeys
	// algorithms interns wrapping algorithm names, which few distinct values
	// repeat across all keys.
	algorithms    map[string]string
	shreddedUsers map[string]struct{}
	replayGuard   projectionReplayGuard
}

// contentKeyID identifies one DEK epoch. user is a users handle.
type contentKeyID struct {
	user    userHandle
	purpose evtv1.UserDEKPurpose
	epoch   int32
}

// contentKeyRecord holds the stored fields of one UserDEKGeneratedEvent.
type contentKeyRecord struct {
	contentKeyID
	contentKeyRef     string
	wrappingKeyRef    string
	wrappingAlgorithm string
	wrappingMetadata  []byte
}

type contentKeys struct {
	*table.Table[contentKeyID, contentKeyRecord]
	byUser *table.Index[userHandle, contentKeyRecord]
}

func newContentKeys() contentKeys {
	rows := table.New(func(r contentKeyRecord) contentKeyID { return r.contentKeyID })
	return contentKeys{
		Table:  rows,
		byUser: table.NewIndex(rows, func(r contentKeyRecord) (userHandle, bool) { return r.user, true }),
	}
}

func NewContentKeyProjection() *ContentKeyProjection {
	return &ContentKeyProjection{contentKeyState: contentKeyState{
		keys:          newContentKeys(),
		algorithms:    make(map[string]string),
		shreddedUsers: make(map[string]struct{}),
		replayGuard:   newProjectionReplayGuard(),
	}}
}

func (p *ContentKeyProjection) Subjects() []string {
	return []string{
		evtstream.UserEventTypeFilter(evtstream.EventUserDEKGenerated),
		evtstream.UserEventTypeFilter(evtstream.EventUserKeyShreddingRequested),
		evtstream.UserEventTypeFilter(evtstream.EventUserKeyShredded),
	}
}

func (p *ContentKeyProjection) Apply(event *evtv1.Event, seq uint64) error {
	if event == nil {
		return nil
	}
	p.Lock()
	defer p.Unlock()

	if p.replayGuard.seenOrMark(event, seq) {
		return nil
	}

	switch e := event.GetEvent().(type) {
	case *evtv1.Event_UserDekGenerated:
		p.applyDEKGeneratedLocked(e.UserDekGenerated)
	case *evtv1.Event_UserKeyShreddingRequested:
		p.clearUserLocked(e.UserKeyShreddingRequested.GetUserId())
	case *evtv1.Event_UserKeyShredded:
		p.clearUserLocked(e.UserKeyShredded.GetUserId())
	}
	return nil
}

func (p *ContentKeyProjection) clearUserLocked(userID string) {
	if userID == "" {
		return
	}
	if p.onUserKeysCleared != nil {
		p.onUserKeysCleared(userID)
	}
	if user, known := p.users.Lookup(userID); known {
		p.keys.byUser.DeleteAll(user)
	}
	p.shreddedUsers[userID] = struct{}{}
}

func (p *ContentKeyProjection) CompleteStartupReplay() {
	p.Lock()
	defer p.Unlock()
	p.replayGuard.completeReplay()
}

func (p *ContentKeyProjection) applyDEKGeneratedLocked(e *evtv1.UserDEKGeneratedEvent) {
	if !validUserDEK(e) {
		return
	}
	if _, shredded := p.shreddedUsers[e.GetUserId()]; shredded {
		return
	}
	algorithm, known := p.algorithms[e.GetWrappingAlgorithm()]
	if !known {
		algorithm = e.GetWrappingAlgorithm()
		p.algorithms[algorithm] = algorithm
	}
	p.keys.Insert(contentKeyRecord{
		contentKeyID:      contentKeyID{p.users.Intern(e.GetUserId()), e.GetPurpose(), e.GetEpoch()},
		contentKeyRef:     e.GetContentKeyRef(),
		wrappingKeyRef:    e.GetWrappingKeyRef(),
		wrappingAlgorithm: algorithm,
		wrappingMetadata:  bytes.Clone(e.GetWrappingMetadata()),
	})
}

// Active returns the newest key of a user for a purpose. Without one, it returns
// the newest key that has no purpose, from an older history.
func (p *ContentKeyProjection) Active(userID string, purpose evtv1.UserDEKPurpose) (*evtv1.UserDEKGeneratedEvent, bool) {
	p.RLock()
	defer p.RUnlock()
	user, _ := p.users.Lookup(userID)
	var active, legacy contentKeyRecord
	for key := range p.keys.byUser.Find(user) {
		if key.purpose == purpose && key.epoch > active.epoch {
			active = key
		}
		if key.purpose == evtv1.UserDEKPurpose_USER_DEK_PURPOSE_UNSPECIFIED && key.epoch > legacy.epoch {
			legacy = key
		}
	}
	if active.epoch == 0 {
		active = legacy
	}
	if active.epoch == 0 {
		return nil, false
	}
	return active.event(userID), true
}

// UserShredded reports whether the projection removed the keys of userID for a
// key-shredding request or a completed shredding.
func (p *ContentKeyProjection) UserShredded(userID string) bool {
	p.RLock()
	defer p.RUnlock()
	_, shredded := p.shreddedUsers[userID]
	return shredded
}

// Get returns a detached key. It also finds a key that has no purpose, from an
// older history.
func (p *ContentKeyProjection) Get(userID string, purpose evtv1.UserDEKPurpose, epoch int32) (*evtv1.UserDEKGeneratedEvent, bool) {
	p.RLock()
	defer p.RUnlock()
	user, _ := p.users.Lookup(userID)
	key, ok := p.keys.Get(contentKeyID{user, purpose, epoch})
	if !ok {
		key, ok = p.keys.Get(contentKeyID{user, evtv1.UserDEKPurpose_USER_DEK_PURPOSE_UNSPECIFIED, epoch})
	}
	if !ok {
		return nil, false
	}
	return key.event(userID), true
}

// event rebuilds a detached event for a stored key.
func (r contentKeyRecord) event(userID string) *evtv1.UserDEKGeneratedEvent {
	return &evtv1.UserDEKGeneratedEvent{
		UserId:            userID,
		Purpose:           r.purpose,
		Epoch:             r.epoch,
		ContentKeyRef:     r.contentKeyRef,
		WrappingKeyRef:    r.wrappingKeyRef,
		WrappingAlgorithm: r.wrappingAlgorithm,
		WrappingMetadata:  bytes.Clone(r.wrappingMetadata),
	}
}
