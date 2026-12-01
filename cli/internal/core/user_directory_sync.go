// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/pkg/events"
)

const (
	// UserDirectorySyncMaxLimit is the default and the maximum number of
	// users in one SyncUserDirectory page.
	UserDirectorySyncMaxLimit = 500
	// userDirectorySyncCursorLifetime is how long a sync cursor is usable
	// after its issue time. An older cursor starts a reset listing.
	userDirectorySyncCursorLifetime = 14 * 24 * time.Hour
	// userDirectorySyncCursorFutureSkew is the largest accepted difference
	// between the clocks of two replicas for a cursor issue time.
	userDirectorySyncCursorFutureSkew = 5 * time.Minute
	// userDirectorySyncWaitTimeout bounds each of the two projection waits
	// of one sync request.
	userDirectorySyncWaitTimeout = 5 * time.Second

	userDirectorySyncCursorPurpose = "user-directory-sync"
	userDirectorySyncCursorVersion = byte(1)
	// The sealed payload is version (1), flags (1), sequence (8), issue time
	// (8), tombstone floor (8), stream identity digest (16), and the user ID
	// of the position.
	userDirectorySyncCursorFixedSize   = 42
	userDirectorySyncCursorMaxUserID   = 128
	userDirectorySyncCursorFlagReset   = byte(1 << 0)
	userDirectorySyncCursorFlagListing = byte(1 << 1)
	userDirectorySyncCursorKnownFlags  = userDirectorySyncCursorFlagReset | userDirectorySyncCursorFlagListing
)

// ErrUserDirectorySyncNotReady means that this replica did not reach the
// position of the sync in the permitted time. The caller can try again.
var ErrUserDirectorySyncNotReady = errors.New("user directory sync is not ready")

// errUserDirectorySyncCursorUnusable means that a cursor cannot continue a
// sync. The sync then starts a reset listing.
var errUserDirectorySyncCursorUnusable = errors.New("user directory sync cursor is not usable")

// UserDirectorySyncChange is one user of a sync page.
type UserDirectorySyncChange struct {
	// UserID is the stable ID of the user.
	UserID string
	// Deleted is true when the account is deleted. The caller must then
	// return only the ID.
	Deleted bool
}

// UserDirectorySyncPage is one page of a user directory sync.
type UserDirectorySyncPage struct {
	// Changes lists the changed users, oldest change first. The caller reads
	// the rows of the live users after SyncUserDirectory returns. The rows
	// are then not older than NextCursor.
	Changes []UserDirectorySyncChange
	// NextCursor is the opaque cursor for the next request.
	NextCursor string
	// HasMore is true when more changed users exist after this page.
	HasMore bool
	// Reset is true on each page of a listing that replaced an unusable
	// cursor.
	Reset bool
	// DirectorySize is the number of users that are not deleted.
	DirectorySize int64
}

// userDirectorySyncCursor is the content of a sealed sync cursor. It never
// leaves the server in a readable form.
type userDirectorySyncCursor struct {
	// Position is the last change that the client has.
	Position userDirectoryChangePosition
	// Listing is true between the pages of a listing of every user.
	Listing bool
	// Reset is true between the pages of a listing that replaced an unusable
	// cursor.
	Reset bool
	// TombstoneFloor is the frontier at the start of a listing. A listing
	// leaves out the accounts that were deleted at or before it.
	TombstoneFloor uint64
	// StreamIdentity is the digest of the EVT incarnation.
	StreamIdentity [16]byte
	// IssuedAt is the issue time in Unix seconds.
	IssuedAt int64
}

// SyncUserDirectory returns the users whose public directory row changed
// after cursor, or every user when cursor is empty. A cursor that is not
// usable (malformed, of a different account, of a different EVT incarnation,
// or expired) gives a reset listing of every user.
//
// Authorization: the caller must be authenticated. Each authenticated account
// can read the user directory, as with ListServerMemberIDs.
//
// The operation makes this guarantee: when the caller reads the rows of the
// returned users after the call, no row is older than NextCursor. It captures
// the changes and the frontier of the change projection in one read, and then
// waits until the Server Content View, which holds the rows, has applied that
// frontier. Without this wait, a row could miss a change that NextCursor
// already includes, and the client would not get that change again.
//
// A cursor can come from a different replica. The operation waits until the
// change projection of this replica has reached the cursor. Both waits are
// local on the usual path. A wait that is still open after a short delay
// makes one read through the stream leader to validate the position.
func (c *ChattoCore) SyncUserDirectory(ctx context.Context, callerID, cursor string, limit int) (*UserDirectorySyncPage, error) {
	if callerID == "" {
		return nil, ErrNotAuthenticated
	}
	if limit <= 0 || limit > UserDirectorySyncMaxLimit {
		limit = UserDirectorySyncMaxLimit
	}
	streamIdentity, err := evtstream.Identity(c.storage.serverEvtStream)
	if err != nil {
		return nil, fmt.Errorf("read EVT stream identity: %w", err)
	}
	identity := realtimeStreamIdentity(streamIdentity)
	now := time.Now()

	// An empty cursor and an unusable cursor both start a complete listing.
	query := userDirectoryChangeQuery{CompleteListingStart: true, Limit: limit}
	listing, reset := true, false
	if cursor != "" {
		claims, err := c.openUserDirectorySyncCursor(callerID, cursor, identity, now)
		if err != nil {
			reset = true
		} else {
			listing, reset = claims.Listing, claims.Listing && claims.Reset
			query = userDirectoryChangeQuery{After: claims.Position, Limit: limit}
			if listing {
				query.TombstoneFloor = claims.TombstoneFloor
			}
			if err := c.waitForUserDirectorySync(ctx, c.userDirectoryChanges.Projector(), claims.Position.Seq); err != nil {
				return nil, err
			}
		}
	}

	page := c.userDirectoryChanges.Projection().changes(query)
	// Row freshness: the rows come from the Server Content View. It must
	// have applied the frontier before the caller reads a row.
	if err := c.waitForUserDirectorySync(ctx, c.contentView.projector, page.Frontier); err != nil {
		return nil, err
	}

	next := userDirectorySyncCursor{StreamIdentity: identity, IssuedAt: now.Unix()}
	if page.HasMore {
		last := page.Changes[len(page.Changes)-1]
		next.Position = userDirectoryChangePosition{Seq: last.Seq, UserID: last.UserID}
		// The later pages of a listing keep its tombstone floor and its
		// reset state. A page of changes after a cursor needs neither.
		if listing {
			next.Listing = true
			next.TombstoneFloor = page.TombstoneFloor
			next.Reset = reset
		}
	} else {
		// The last page ends at the frontier. Each later change has a
		// higher sequence.
		next.Position = userDirectoryChangePosition{Seq: page.Frontier}
	}
	nextCursor, err := c.sealUserDirectorySyncCursor(callerID, next)
	if err != nil {
		return nil, fmt.Errorf("seal user directory sync cursor: %w", err)
	}

	result := &UserDirectorySyncPage{
		Changes:       make([]UserDirectorySyncChange, 0, len(page.Changes)),
		NextCursor:    nextCursor,
		HasMore:       page.HasMore,
		Reset:         reset,
		DirectorySize: int64(page.LiveUsers),
	}
	for _, change := range page.Changes {
		result.Changes = append(result.Changes, UserDirectorySyncChange{UserID: change.UserID, Deleted: change.Deleted})
	}
	return result, nil
}

// waitForUserDirectorySync waits until projector has applied sequence. The
// wait is local while the projector reaches the sequence in time. A sequence
// that the projector cannot reach, or does not reach in the permitted time,
// gives ErrUserDirectorySyncNotReady.
func (c *ChattoCore) waitForUserDirectorySync(ctx context.Context, projector *events.Projector, sequence uint64) error {
	if sequence == 0 {
		return nil
	}
	waitCtx, cancel := context.WithTimeout(ctx, userDirectorySyncWaitTimeout)
	defer cancel()
	// Each sequence of a sync comes from the change projection, so it is the
	// sequence of an EVT fact. The subject filter names the complete stream,
	// because the fact can be of each consumed aggregate.
	if err := projector.WaitFor(waitCtx, events.SubjectPosition(evtstream.EventSubjectFilter(), sequence)); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		// A failed projector is a server fault, not a position to wait for.
		// The cause is formatted, not wrapped: the client then gets only the
		// generic internal error, and the server log has the cause.
		if errors.Is(err, events.ErrProjectionFailed) {
			return fmt.Errorf("user directory sync projection failed: %v", err)
		}
		// The cause can name a stream subject. Keep it out of the public
		// error, and do not let a deadline of the wait replace the code.
		c.logger.Debug("User directory sync position was not reached", "sequence", sequence, "error", err)
		return ErrUserDirectorySyncNotReady
	}
	return nil
}

// sealUserDirectorySyncCursor encodes and seals a cursor for one account. The
// seal keeps the stream coordinates private and binds the cursor to the
// account.
func (c *ChattoCore) sealUserDirectorySyncCursor(callerID string, cursor userDirectorySyncCursor) (string, error) {
	if len(cursor.Position.UserID) > userDirectorySyncCursorMaxUserID || cursor.IssuedAt < 0 {
		return "", errUserDirectorySyncCursorUnusable
	}
	payload := make([]byte, userDirectorySyncCursorFixedSize, userDirectorySyncCursorFixedSize+len(cursor.Position.UserID))
	payload[0] = userDirectorySyncCursorVersion
	if cursor.Reset {
		payload[1] |= userDirectorySyncCursorFlagReset
	}
	if cursor.Listing {
		payload[1] |= userDirectorySyncCursorFlagListing
	}
	binary.BigEndian.PutUint64(payload[2:10], cursor.Position.Seq)
	binary.BigEndian.PutUint64(payload[10:18], uint64(cursor.IssuedAt))
	binary.BigEndian.PutUint64(payload[18:26], cursor.TombstoneFloor)
	copy(payload[26:42], cursor.StreamIdentity[:])
	payload = append(payload, cursor.Position.UserID...)
	return c.SealPublicCursor(userDirectorySyncCursorPurpose, callerID, payload)
}

// openUserDirectorySyncCursor opens a cursor of callerID and validates it for
// the current EVT incarnation and time. Each failure gives
// errUserDirectorySyncCursorUnusable.
func (c *ChattoCore) openUserDirectorySyncCursor(callerID, token string, streamIdentity [16]byte, now time.Time) (userDirectorySyncCursor, error) {
	payload, err := c.OpenPublicCursor(userDirectorySyncCursorPurpose, callerID, token)
	if err != nil {
		return userDirectorySyncCursor{}, errUserDirectorySyncCursorUnusable
	}
	if len(payload) < userDirectorySyncCursorFixedSize ||
		len(payload) > userDirectorySyncCursorFixedSize+userDirectorySyncCursorMaxUserID ||
		payload[0] != userDirectorySyncCursorVersion ||
		payload[1]&^userDirectorySyncCursorKnownFlags != 0 {
		return userDirectorySyncCursor{}, errUserDirectorySyncCursorUnusable
	}
	cursor := userDirectorySyncCursor{
		Position: userDirectoryChangePosition{
			Seq:    binary.BigEndian.Uint64(payload[2:10]),
			UserID: string(payload[userDirectorySyncCursorFixedSize:]),
		},
		Listing:        payload[1]&userDirectorySyncCursorFlagListing != 0,
		Reset:          payload[1]&userDirectorySyncCursorFlagReset != 0,
		TombstoneFloor: binary.BigEndian.Uint64(payload[18:26]),
		StreamIdentity: [16]byte(payload[26:42]),
		IssuedAt:       int64(binary.BigEndian.Uint64(payload[10:18])),
	}
	issuedAt := time.Unix(cursor.IssuedAt, 0)
	if cursor.StreamIdentity != streamIdentity ||
		cursor.IssuedAt < 0 ||
		issuedAt.After(now.Add(userDirectorySyncCursorFutureSkew)) ||
		!now.Before(issuedAt.Add(userDirectorySyncCursorLifetime)) {
		return userDirectorySyncCursor{}, errUserDirectorySyncCursorUnusable
	}
	return cursor, nil
}
