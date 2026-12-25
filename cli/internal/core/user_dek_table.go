package core

import (
	"cmp"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events/table"
)

type userDEKKey struct {
	userID  string
	purpose evtv1.UserDEKPurpose
	epoch   int32
}

// userDEKs holds the wrapped content keys that a projection needs to decrypt
// user PII. Stored events are immutable.
type userDEKs struct {
	*table.Table[userDEKKey, *evtv1.UserDEKGeneratedEvent]
	byUser *table.Index[string, *evtv1.UserDEKGeneratedEvent]
}

func newUserDEKs() userDEKs {
	rows := table.New(func(e *evtv1.UserDEKGeneratedEvent) userDEKKey {
		return userDEKKey{e.GetUserId(), e.GetPurpose(), e.GetEpoch()}
	})
	return userDEKs{
		Table:  rows,
		byUser: table.NewIndex(rows, func(e *evtv1.UserDEKGeneratedEvent) (string, bool) { return e.GetUserId(), true }),
	}
}

// validUserDEK reports whether the event identifies a usable key.
func validUserDEK(e *evtv1.UserDEKGeneratedEvent) bool {
	return e.GetUserId() != "" && e.GetEpoch() > 0 && e.GetContentKeyRef() != ""
}

// store keeps a copy of a valid key. The last event for a key wins.
func (d userDEKs) store(e *evtv1.UserDEKGeneratedEvent) {
	if validUserDEK(e) {
		d.Put(proto.Clone(e).(*evtv1.UserDEKGeneratedEvent))
	}
}

// pii returns the stored PII key of a user, or nil. Older histories have keys
// without a purpose.
func (d userDEKs) pii(userID string, epoch int32) *evtv1.UserDEKGeneratedEvent {
	if key, ok := d.Get(userDEKKey{userID, evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, epoch}); ok {
		return key
	}
	key, _ := d.Get(userDEKKey{userID, evtv1.UserDEKPurpose_USER_DEK_PURPOSE_UNSPECIFIED, epoch})
	return key
}

// snapshot returns the keys in a stable order. The caller must not change them.
func (d userDEKs) snapshot() []*evtv1.UserDEKGeneratedEvent {
	return slices.SortedFunc(d.All(), compareUserDEKs)
}

func (d userDEKs) estimatedBytes() int64 {
	bytes := d.EstimatedBytes()
	for key := range d.All() {
		bytes += protoBytes(key)
	}
	return bytes
}

// compareUserDEKs is the order of keys in snapshots.
func compareUserDEKs(a, b *evtv1.UserDEKGeneratedEvent) int {
	return cmp.Or(
		strings.Compare(a.GetUserId(), b.GetUserId()),
		cmp.Compare(a.GetPurpose(), b.GetPurpose()),
		cmp.Compare(a.GetEpoch(), b.GetEpoch()),
	)
}

// restore adds the keys of a snapshot. It reports false if one is invalid or
// repeated.
func (d userDEKs) restore(keys []*evtv1.UserDEKGeneratedEvent) bool {
	for _, key := range keys {
		if !validUserDEK(key) || !d.Insert(proto.Clone(key).(*evtv1.UserDEKGeneratedEvent)) {
			return false
		}
	}
	return true
}
