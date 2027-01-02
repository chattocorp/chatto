package core

import (
	"context"
	"errors"
	"fmt"

	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	pubsubv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	realtimev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/realtime/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
)

// syncPreference reads only the latest RUNTIME_STATE choice before a privacy
// decision. Neither choices nor changes are written to the durable event log.
// It reads through the stream leader: a privacy decision must not resurrect an
// older mode from a lagging replica.
func (s *PresenceModel) syncPreference(ctx context.Context, userID string) (uint64, error) {
	if !validPresenceUserID(userID) {
		return 0, nil
	}
	entry, err := s.runtimeStateKV.Latest(ctx, presenceKey(userID))
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if entry.Operation() != jetstream.KeyValuePut {
		s.hub.applyPreference(userID, nil, entry.Revision())
		return 0, nil
	}
	var value runtimestatev1.PresencePreference
	if err := proto.Unmarshal(entry.Value(), &value); err != nil {
		return 0, fmt.Errorf("decode current presence choice: %w", err)
	}
	s.hub.applyPreference(userID, &apiv1.PresencePreference{Status: value.Status, Revision: value.Revision}, entry.Revision())
	return entry.Revision(), nil
}

// waitPreferencesCurrent uses one shared watcher barrier for a bulk read.
// It does not issue a separate KV request for every hydrated user.
func (s *PresenceModel) waitPreferencesCurrent(ctx context.Context) error {
	last, err := s.runtimeStateKV.Latest(ctx, "presence.>")
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for {
		s.hub.mu.Lock()
		seen, changed := s.hub.preferenceWatchRevision, s.hub.preferenceChanged
		s.hub.mu.Unlock()
		if seen >= last.Revision() {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

// GetPresencePreference returns the private saved choice. Callers must enforce
// self-only authorization. Missing choices are left absent for safe migration.
func (c *ChattoCore) GetPresencePreference(ctx context.Context, userID string) (*apiv1.PresencePreference, error) {
	if _, err := c.presenceModel.syncPreference(ctx, userID); err != nil {
		return nil, err
	}
	return c.presenceModel.hub.preference(userID), nil
}

// ReportPresenceHeartbeat refreshes liveness and returns the private choice
// checked for this heartbeat. The caller must enforce self-only access.
// A concurrent choice change is delivered separately and never overwritten.
func (c *ChattoCore) ReportPresenceHeartbeat(ctx context.Context, userID string) (*apiv1.PresencePreference, error) {
	choice, err := c.GetPresencePreference(ctx, userID)
	if err != nil {
		return nil, err
	}
	if err := c.presenceModel.writeLiveStatus(ctx, userID, PresenceStatusOnline, false); err != nil {
		return nil, err
	}
	return choice, nil
}

// forgetUser removes the current private choice on account deletion. The KV
// purge also removes the stored value; watchers clear their local copy.
func (s *PresenceModel) forgetUser(ctx context.Context, userID string) error {
	return s.runtimeStateKV.Purge(ctx, presenceKey(userID))
}

// SetPresencePreference commits an explicit, revision-checked selection. It
// does not retry stale user intent. Heartbeats never call this operation.
func (c *ChattoCore) SetPresencePreference(ctx context.Context, userID string, status apiv1.PresenceStatus, revision string) (*apiv1.PresencePreference, error) {
	if !validPresenceUserID(userID) || status < apiv1.PresenceStatus_PRESENCE_STATUS_ONLINE || status > apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE {
		return nil, fmt.Errorf("invalid presence status")
	}
	s := c.presenceModel
	seq, err := s.syncPreference(ctx, userID)
	if err != nil {
		return nil, err
	}
	current := s.hub.preference(userID)
	if current.GetRevision() != revision {
		return nil, events.ErrConflict
	}
	if current != nil && current.Status == status {
		return current, nil
	}
	value := &runtimestatev1.PresencePreference{Status: status, Revision: newID("P")}
	data, err := proto.Marshal(value)
	if err != nil {
		return nil, err
	}
	key := presenceKey(userID)
	var saved uint64
	if seq == 0 {
		saved, err = s.runtimeStateKV.Create(ctx, key, data)
	} else {
		saved, err = s.runtimeStateKV.Update(ctx, key, data, seq)
	}
	if jetstreamutil.IsSequenceConflict(err) {
		return nil, events.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	s.hub.applyPreference(userID, &apiv1.PresencePreference{Status: status, Revision: value.Revision}, saved)
	// This signal is private, transient, and contains no choice. A lost signal
	// is recovered by the next authoritative heartbeat read.
	event := newPubSubEvent(userID, &pubsubv1.PubSubEvent{Event: &pubsubv1.PubSubEvent_ViewerPresencePreferenceChanged{ViewerPresencePreferenceChanged: &realtimev1.ViewerPresencePreferenceChangedEvent{}}})
	if err := c.publishUserPubSubEvent(ctx, userID, event); err != nil {
		return nil, err
	}
	return s.hub.preference(userID), nil
}

// MayPublishTyping applies the private visibility choice to automatic activity.
func (c *ChattoCore) MayPublishTyping(ctx context.Context, userID string) (bool, error) {
	p, err := c.GetPresencePreference(ctx, userID)
	if err != nil {
		return false, err
	}
	return p == nil || (p.Status >= apiv1.PresenceStatus_PRESENCE_STATUS_ONLINE && p.Status <= apiv1.PresenceStatus_PRESENCE_STATUS_DO_NOT_DISTURB), nil
}

// notificationPresence preserves the saved DND policy even with no connected
// device. This private decision must never be used in public user responses.
func (c *ChattoCore) notificationPresence(ctx context.Context, userID string) (string, error) {
	p, err := c.GetPresencePreference(ctx, userID)
	if err != nil {
		return PresenceStatusOffline, err
	}
	if p.GetStatus() == apiv1.PresenceStatus_PRESENCE_STATUS_DO_NOT_DISTURB {
		return PresenceStatusDoNotDisturb, nil
	}
	return c.GetUserPresence(ctx, userID)
}
