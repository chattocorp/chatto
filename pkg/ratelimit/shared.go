package ratelimit

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	"github.com/nats-io/nats.go/jetstream"
)

// maxSharedAttempts bounds the writes of one Allow call when other replicas
// write the same key at the same time.
const maxSharedAttempts = 8

// sharedBackend keeps the state of a Shared bucket in a key-value bucket.
//
// The record of a key is its TAT as an 8-byte big-endian Unix time in
// nanoseconds. Each write sets a per-message TTL that ends when the TAT is in
// the past, so an idle key leaves no record. Writes use the revision of the
// previous record for OCC, so concurrent writes from different replicas
// cannot lose a unit.
//
// The Bucket's state cache keeps the last state that this replica read or
// wrote. Its TAT is never later than the shared TAT, so a denial from the
// cache is correct without a request. An allowed unit is written with the
// cached revision; a conflict reads the record again.
type sharedBackend struct {
	store     Store
	keyPrefix string

	replicaMu  sync.Mutex
	replica    Policy
	replicaTAT int64
}

// takeReplica uses one unit of the replica limit for one key-value request.
func (s *sharedBackend) takeReplica(now int64) Decision {
	s.replicaMu.Lock()
	defer s.replicaMu.Unlock()
	var decision Decision
	s.replicaTAT, decision = s.replica.take(s.replicaTAT, now)
	return decision
}

func (b *Bucket) allowShared(ctx context.Context, key string) (Decision, error) {
	now := b.now().UnixNano()
	storeKey := b.shared.keyPrefix + key
	current, known := b.states.get(key)
	if known {
		if decision := b.policy.peek(current.tat, now); !decision.Allowed {
			return decision, nil
		}
	}
	// A key that this replica does not know is written as a new record. When
	// the record exists, the write conflicts and the loop reads it.
	for range maxSharedAttempts {
		next, decision := b.policy.take(current.tat, now)
		if !decision.Allowed {
			b.states.keep(key, current, now)
			return decision, nil
		}
		if decision := b.shared.takeReplica(now); !decision.Allowed {
			return decision, nil
		}
		revision, err := b.shared.store.UpdateWithTTL(ctx, storeKey, encodeTAT(next), current.revision, recordTTL(next, now))
		if err == nil {
			b.states.keep(key, state{tat: next, revision: revision}, now)
			return Decision{Allowed: true}, nil
		}
		b.states.forget(key, current.revision)
		if !jetstreamutil.IsSequenceConflict(err) {
			return Decision{}, fmt.Errorf("ratelimit: write bucket %q: %w", b.name, err)
		}
		if decision := b.shared.takeReplica(now); !decision.Allowed {
			return decision, nil
		}
		current, err = b.readLatest(ctx, storeKey)
		if err != nil {
			return Decision{}, err
		}
	}
	return Decision{}, ErrConflict
}

// readLatest reads the newest record of storeKey through the stream leader.
// A delete, purge, or expiry marker gives no TAT and the revision of the
// marker, which the next write must name.
func (b *Bucket) readLatest(ctx context.Context, storeKey string) (state, error) {
	entry, err := b.shared.store.Latest(ctx, storeKey)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return state{}, nil
	}
	if err != nil {
		return state{}, fmt.Errorf("ratelimit: read bucket %q: %w", b.name, err)
	}
	if entry.Operation() != jetstream.KeyValuePut {
		return state{revision: entry.Revision()}, nil
	}
	tat, err := decodeTAT(entry.Value())
	if err != nil {
		return state{}, fmt.Errorf("ratelimit: read bucket %q: %w", b.name, err)
	}
	return state{tat: tat, revision: entry.Revision()}, nil
}

// recordTTL is the time until tat, rounded up to whole seconds, because
// JetStream accepts per-message TTLs of one second or more.
func recordTTL(tat, now int64) time.Duration {
	ttl := time.Duration(tat - now)
	return max(time.Second, ttl.Truncate(time.Second)+time.Second)
}

func encodeTAT(tat int64) []byte {
	return binary.BigEndian.AppendUint64(nil, uint64(tat))
}

func decodeTAT(value []byte) (int64, error) {
	if len(value) != 8 {
		return 0, errors.New("invalid record")
	}
	return int64(binary.BigEndian.Uint64(value)), nil
}
