package core

import (
	"context"
	"errors"
	"strings"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	state "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
)

const uiPrefix = "message_ui."
const maxUISnapshotBytes = 256 << 10

// All audiences share one atomic record. An absent viewer key can only mean
// "use shared" inside an authenticated, complete snapshot (ADR-139).
type uiRecord struct {
	key, author string
	sequence    uint64
	revision    string
	snapshot    *state.MessageUISnapshot
}

func (r *uiRecord) aad(c *ChattoCore, user, view string) []byte {
	// Bind the stored layout to the envelope. Incompatible snapshots must
	// fail authentication before protobuf can interpret them as empty.
	return []byte(c.runtimeTokenHash("message_ui.snapshot.v1", strings.Join([]string{r.key, r.author, user, view}, "\x00")))
}

func (r *uiRecord) seal(ctx context.Context, c *ChattoCore, user, view string, plain []byte) (*state.MessageUIEnvelope, error) {
	key, err := c.ensureActiveMessageContentKey(ctx, user)
	if err != nil {
		return nil, err
	}
	sealed, err := encryption.EncryptWithContentKey(key.key, plain, r.aad(c, user, view))
	if err != nil {
		return nil, err
	}
	return &state.MessageUIEnvelope{ContentKeyEpoch: key.epoch, Nonce: sealed.Nonce, Ciphertext: sealed.Ciphertext}, nil
}

func (r *uiRecord) open(ctx context.Context, c *ChattoCore, user, view string, box *state.MessageUIEnvelope) ([]byte, error) {
	if box.GetContentKeyEpoch() <= 0 {
		return nil, encryption.ErrKeyNotFound
	}
	if err := c.userModel.waitForContentKeysCurrent(ctx, user); err != nil {
		return nil, err
	}
	event, ok, err := c.userModel.contentKeyAtEpoch(user, evtv1.UserDEKPurpose_USER_DEK_PURPOSE_MESSAGE_BODY, box.ContentKeyEpoch)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, encryption.ErrKeyNotFound
	}
	key, err := c.unwrapMessageContentKey(ctx, event)
	if err != nil {
		return nil, err
	}
	return encryption.DecryptWithContentKey(key.key, box.Ciphertext, box.Nonce, r.aad(c, user, view))
}

func uiKey(room, id string) string { return uiPrefix + room + "." + id }

func uiUnavailable(err error) bool {
	return errors.Is(err, encryption.ErrKeyNotFound) || errors.Is(err, encryption.ErrDecryptionFailed) || errors.Is(err, encryption.ErrInvalidNonceSize)
}

func (c *ChattoCore) loadUI(ctx context.Context, entry *TimelineEntry) (*uiRecord, error) {
	r := &uiRecord{key: uiKey(entry.RoomID, entry.EventID), author: timelineEntryMessageAuthorID(entry)}
	item, err := c.storage.runtimeStateKV.Get(ctx, r.key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	r.sequence = item.Revision()
	// An ordinary incremental update must never replace unreadable data.
	// Only an author who observed unavailability can issue a recovery write.
	r.revision = c.runtimeTokenHash("unavailable."+r.key, string(item.Value()))
	box := new(state.MessageUIEnvelope)
	if proto.Unmarshal(item.Value(), box) != nil {
		return r, nil
	}
	raw, err := r.open(ctx, c, r.author, "", box)
	if err != nil && !uiUnavailable(err) {
		return nil, err
	}
	if err != nil {
		return r, nil
	}
	snapshot := new(state.MessageUISnapshot)
	if proto.Unmarshal(raw, snapshot) == nil {
		r.snapshot = snapshot
		r.revision = c.runtimeTokenHash(r.key, string(item.Value()))
	}
	return r, nil
}

func (r *uiRecord) encode(ctx context.Context, c *ChattoCore) ([]byte, error) {
	if len(r.snapshot.Viewers) > 128 || proto.Size(r.snapshot) > maxUISnapshotBytes {
		return nil, ErrLimitExceeded
	}
	raw, err := proto.Marshal(r.snapshot)
	if err != nil {
		return nil, err
	}
	box, err := r.seal(ctx, c, r.author, "", raw)
	if err != nil {
		return nil, err
	}
	encoded, err := proto.Marshal(box)
	if len(encoded) > maxUISnapshotBytes {
		return nil, ErrLimitExceeded
	}
	return encoded, err
}

func (r *uiRecord) save(ctx context.Context, c *ChattoCore, encoded []byte) error {
	kv := c.storage.runtimeStateKV
	var err error
	if r.sequence == 0 {
		r.sequence, err = kv.Create(ctx, r.key, encoded)
	} else {
		r.sequence, err = kv.Update(ctx, r.key, encoded, r.sequence)
	}
	if jetstreamutil.IsSequenceConflict(err) || errors.Is(err, jetstream.ErrKeyExists) {
		return events.ErrConflict
	}
	if err != nil {
		return err
	}
	r.revision = c.runtimeTokenHash(r.key, string(encoded))
	return nil
}
