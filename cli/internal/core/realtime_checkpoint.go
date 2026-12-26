// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
	"github.com/chattocorp/chatto/cli/internal/notificationstream"
	"github.com/chattocorp/chatto/cli/internal/publiccursor"
	"github.com/nats-io/nats.go/jetstream"
)

// RealtimeCheckpointLifetime stays below the 24-hour KV delete-marker retention.
// Heartbeats renew replay cursors independently of cached state.
const RealtimeCheckpointLifetime = 12 * time.Hour

// RealtimeCheckpoint validates a completed read set or issues a fresh baseline.
// The caller has already subscribed live and waited for the EVT projections.
// Scope binds the reads to one API instance and authorization. Failure to
// establish any input just leaves normal RPC reconciliation enabled.
func (c *ChattoCore) RealtimeCheckpoint(ctx context.Context, userID, scope string, boundary uint64, previous string) (string, bool) {
	return c.realtimeCheckpointAt(ctx, userID, scope, boundary, previous, time.Now())
}

func (c *ChattoCore) realtimeCheckpointAt(ctx context.Context, userID, scope string, boundary uint64, previous string, now time.Time) (string, bool) {
	const purpose = "chatto-realtime-state-v1"
	if !validPresenceUserID(userID) || scope == "" || c.hasTimedRoomBan(userID, now) {
		return "", false
	}
	evt, err := evtstream.Identity(c.storage.serverEvtStream)
	if err != nil {
		return "", false
	}
	notifications, err := currentStreamInfo(ctx, c.js, natsresources.Notifications)
	if err != nil {
		return "", false
	}
	identity, err := notificationstream.IdentityFromInfo(notifications)
	if err != nil || c.notificationOccurrences.WaitCurrent(ctx) != nil {
		return "", false
	}
	// Include the bucket incarnation even when the viewer has no keys.
	bucket, err := currentStreamInfo(ctx, c.js, "KV_"+c.storage.runtimeStateKV.Bucket())
	if err != nil {
		return "", false
	}
	// Bind the sealed time to the authoritative source positions. A change
	// followed by a reversal still invalidates the baseline, even if a live
	// hint was lost before the disconnect. Never advance this on a heartbeat.
	scope = fmt.Sprintf("%s/%s/%s/%d/%s/%d/%d", scope, userID, evt, boundary, identity, notifications.State.LastSeq, bucket.Created.UnixNano())
	for _, filter := range []string{"read.room." + userID + ".>", "read.thread." + userID + ".>", notificationReadBoundaryFilter(userID), presenceKey(userID)} {
		entry, err := c.storage.runtimeStateKV.Latest(ctx, filter)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			scope += "/0"
			continue
		}
		if err != nil || !c.checkpointMirrorCurrent(entry) {
			return "", false
		}
		scope += fmt.Sprintf("/%d", entry.Revision())
	}
	if previous != "" {
		payload, err := publiccursor.Open(c.config.SecretKey, purpose, scope, previous)
		if err == nil && len(payload) == 8 {
			issued := time.Unix(int64(binary.BigEndian.Uint64(payload)), 0)
			if !now.Before(issued) && now.Before(issued.Add(RealtimeCheckpointLifetime)) {
				return "", true
			}
		}
	}
	token, err := publiccursor.Seal(c.config.SecretKey, purpose, scope, binary.BigEndian.AppendUint64(nil, uint64(now.Unix())))
	if err != nil {
		return "", false
	}
	return token, false
}

// A timed suspension can hide the entire room, including its deadline.
func (c *ChattoCore) hasTimedRoomBan(userID string, now time.Time) bool {
	bans := c.roomModel.directory.Projection().Bans
	bans.RLock()
	defer bans.RUnlock()
	for ban := range bans.rows.All() {
		if ban.UserID == userID && ban.ExpiresAt != nil && ban.Active(now) {
			return true
		}
	}
	return false
}

// Each filtered watcher applies entries in revision order. Seeing its last
// matching key covers earlier writes to other keys in that family as well.
func (c *ChattoCore) checkpointMirrorCurrent(entry jetstream.KeyValueEntry) bool {
	key := entry.Key()
	if _, ok := parseNotificationReadBoundaryKey(key); ok {
		i := c.notificationBoundaries
		i.mu.RLock()
		defer i.mu.RUnlock()
		return i.synced && i.read[key].revision == entry.Revision()
	}
	if _, _, ok := parseRoomReadMarkerKey(key); ok {
		return c.readStateModel.index.checkpointCurrent(entry)
	}
	if _, _, ok := parseThreadReadMarkerKey(key); ok {
		return c.readStateModel.index.checkpointCurrent(entry)
	}
	// The viewer's saved presence preference is read through the leader.
	return true
}

func (i *ReadStateIndex) checkpointCurrent(entry jetstream.KeyValueEntry) bool {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.revisionForKeyLocked(entry.Key()) == entry.Revision()
}
