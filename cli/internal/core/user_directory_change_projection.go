// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"slices"
	"sort"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/events/memsize"
)

// userDirectoryChangePosition is a position in the order of user directory
// changes. Changes are in ascending (Seq, UserID) order, because one fact can
// change more than one user. An empty UserID is the position after every user
// of Seq.
type userDirectoryChangePosition struct {
	// Seq is the EVT stream sequence of the fact.
	Seq uint64
	// UserID is the last user of Seq that the position includes, or empty
	// when it includes all of them.
	UserID string
}

// includes reports whether the change of userID at seq is at or before the
// position.
func (p userDirectoryChangePosition) includes(seq uint64, userID string) bool {
	if seq != p.Seq {
		return seq < p.Seq
	}
	return p.UserID == "" || userID <= p.UserID
}

// userDirectoryChange is one user whose public directory row changed.
type userDirectoryChange struct {
	// UserID is the stable ID of the user.
	UserID string
	// Seq is the EVT stream sequence of the last public change of the user.
	Seq uint64
	// Deleted is true when the account is deleted. Seq is then the sequence
	// of the fact that deleted it.
	Deleted bool
}

// userDirectoryChangeQuery selects one page of changes.
type userDirectoryChangeQuery struct {
	// After is the position after which changes are listed.
	After userDirectoryChangePosition
	// CompleteListingStart is true for the first page of a listing of every
	// user. The page then has no deleted accounts, and the result gives the
	// frontier as the tombstone floor for the later pages.
	CompleteListingStart bool
	// TombstoneFloor leaves out each deleted account whose deletion sequence
	// is not after it. Zero lists every deleted account after After. It is
	// not used when CompleteListingStart is true.
	TombstoneFloor uint64
	// Limit is the maximum number of changes in the page.
	Limit int
}

// userDirectoryChangePage is one consistent answer of the projection. All
// values come from the same critical section.
type userDirectoryChangePage struct {
	// Changes are in ascending (Seq, UserID) order.
	Changes []userDirectoryChange
	// HasMore is true when more changes exist after the last one of Changes.
	HasMore bool
	// Frontier is the highest sequence that the projection has applied. Each
	// change after it has a higher sequence.
	Frontier uint64
	// TombstoneFloor is the floor that the page used: the frontier for the
	// first page of a complete listing, or the floor of the query.
	TombstoneFloor uint64
	// LiveUsers is the number of users that are not deleted.
	LiveUsers int
}

// userDirectoryChangeState is the retained state of one user.
type userDirectoryChangeState struct {
	seq     uint64
	deleted bool
}

// userDirectoryChangeLogEntry is one element of the change log. An entry is
// current only while the user's state has the same sequence.
type userDirectoryChangeLogEntry struct {
	seq    uint64
	userID string
}

// UserDirectoryChangeProjection records, for each user, the EVT stream
// sequence of the last change of the public directory row, and whether the
// account is deleted. UserService.SyncUsers uses it to find the users that
// changed after a cursor.
//
// The projection has no snapshot. It replays its subjects at each start, so
// its positions are the exact stream sequences, and each replica derives the
// same positions from EVT. It keeps only user IDs, role names, and sequences.
//
// It applies only facts that already change public state for every client:
// the user facts of realtime delivery, a bot owner change, the role facts
// that change the roles of a row, and the time zone facts while the user
// shares the time zone. A sync thus shows no activity that realtime delivery
// hides.
type UserDirectoryChangeProjection struct {
	events.MemoryProjection
	users map[string]*userDirectoryChangeState
	// log has one entry for each change, in ascending (seq, userID) order.
	// An older entry of a user stays in the log until the next compaction.
	log []userDirectoryChangeLogEntry
	// roleUsers is the role-to-users index. A role deletion changes the row
	// of each user that had the role.
	roleUsers map[string]map[string]struct{}
	// sharesTimezone has the users whose public row shows their time zone.
	sharesTimezone map[string]struct{}
	frontier       uint64
	liveUsers      int
	replayGuard    projectionReplayGuard
}

func newUserDirectoryChangeProjection() *UserDirectoryChangeProjection {
	return &UserDirectoryChangeProjection{
		users:          make(map[string]*userDirectoryChangeState),
		roleUsers:      make(map[string]map[string]struct{}),
		sharesTimezone: make(map[string]struct{}),
		replayGuard:    newProjectionReplayGuard(),
	}
}

// userDirectoryChangeRBACEventTypes lists the role facts that change the
// roles of a directory row.
var userDirectoryChangeRBACEventTypes = []string{
	evtstream.EventRBACRoleAssigned,
	evtstream.EventRBACRoleRevoked,
	evtstream.EventRBACRoleDeleted,
}

// userDirectoryChangeConfigEventTypes lists the configuration facts that can
// change the public time zone of a directory row.
var userDirectoryChangeConfigEventTypes = []string{
	evtstream.EventUserTimezoneChanged,
	evtstream.EventUserTimezoneCleared,
	evtstream.EventUserTimezoneSharingChanged,
}

// Subjects returns one filter for each consumed fact type. The user filters
// come from deliverableLiveEVTUserEventTypes, which is also the source of
// realtime delivery.
func (p *UserDirectoryChangeProjection) Subjects() []string {
	subjects := make([]string, 0, len(deliverableLiveEVTUserEventTypes)+1+len(userDirectoryChangeRBACEventTypes)+len(userDirectoryChangeConfigEventTypes))
	for _, eventType := range deliverableLiveEVTUserEventTypes {
		subjects = append(subjects, evtstream.UserEventTypeFilter(eventType))
	}
	// The owner is part of the public bot information of a user row.
	subjects = append(subjects, evtstream.UserEventTypeFilter(evtstream.EventBotOwnerReassigned))
	for _, eventType := range userDirectoryChangeRBACEventTypes {
		subjects = append(subjects, evtstream.RBACEventTypeFilter(eventType))
	}
	for _, eventType := range userDirectoryChangeConfigEventTypes {
		subjects = append(subjects, evtstream.AggregateEventTypeFilter(evtstream.AggregateConfig, eventType))
	}
	return subjects
}

// ReplaySubjects uses one physical EVT filter. The logical contract has one
// filter for each fact type in three aggregate families, and JetStream scans
// every message block for a consumer with more than one filter. With one
// broad filter, the ordered consumer also receives the other EVT facts. The
// Projector drops them before it decodes them, and they do not move the
// frontier of this projection.
func (*UserDirectoryChangeProjection) ReplaySubjects() []string {
	return []string{evtstream.EventSubjectFilter()}
}

// Apply records the users whose public row the fact changes. seq must
// increase from call to call.
func (p *UserDirectoryChangeProjection) Apply(event *evtv1.Event, seq uint64) error {
	if event == nil {
		return nil
	}
	p.Lock()
	defer p.Unlock()
	if seq > p.frontier {
		p.frontier = seq
	}
	// The user and role projections ignore a repeated event ID. Do the same,
	// so that the deleted state here agrees with the rows that they give.
	if p.replayGuard.seenOrMark(event, seq) {
		return nil
	}

	switch e := event.GetEvent().(type) {
	case *evtv1.Event_UserAccountCreated:
		p.markCreatedLocked(e.UserAccountCreated.GetUserId(), seq)
	case *evtv1.Event_UserAccountDeleted:
		// The Config projection forgets the settings of a deleted account.
		delete(p.sharesTimezone, e.UserAccountDeleted.GetUserId())
		p.markDeletedLocked(e.UserAccountDeleted.GetUserId(), seq)
	case *evtv1.Event_UserKeyShreddingRequested:
		p.markDeletedLocked(e.UserKeyShreddingRequested.GetUserId(), seq)
	case *evtv1.Event_UserServerPreferencesChanged:
		// This historical fact can show or hide the public time zone.
		userID := e.UserServerPreferencesChanged.GetUserId()
		p.setSharesTimezoneLocked(userID, e.UserServerPreferencesChanged.GetPreferences().GetShareTimezone())
		p.markChangedLocked(userID, seq)
	case *evtv1.Event_BotOwnerReassigned:
		p.markChangedLocked(e.BotOwnerReassigned.GetUserId(), seq)
	case *evtv1.Event_RbacRoleAssigned:
		if e.RbacRoleAssigned.GetTarget() != nil {
			return nil
		}
		userID, roleName := e.RbacRoleAssigned.GetUserId(), e.RbacRoleAssigned.GetRoleName()
		if userID == "" || roleName == "" {
			return nil
		}
		if p.roleUsers[roleName] == nil {
			p.roleUsers[roleName] = make(map[string]struct{})
		}
		p.roleUsers[roleName][userID] = struct{}{}
		p.markExistingLocked(userID, seq)
	case *evtv1.Event_RbacRoleRevoked:
		if e.RbacRoleRevoked.GetTarget() != nil {
			return nil
		}
		userID, roleName := e.RbacRoleRevoked.GetUserId(), e.RbacRoleRevoked.GetRoleName()
		if userID == "" || roleName == "" {
			return nil
		}
		delete(p.roleUsers[roleName], userID)
		if len(p.roleUsers[roleName]) == 0 {
			delete(p.roleUsers, roleName)
		}
		p.markExistingLocked(userID, seq)
	case *evtv1.Event_RbacRoleDeleted:
		roleName := e.RbacRoleDeleted.GetRoleName()
		userIDs := make([]string, 0, len(p.roleUsers[roleName]))
		for userID := range p.roleUsers[roleName] {
			userIDs = append(userIDs, userID)
		}
		delete(p.roleUsers, roleName)
		// One fact changes these users at the same sequence. Keep the log in
		// (seq, userID) order.
		sort.Strings(userIDs)
		for _, userID := range userIDs {
			p.markExistingLocked(userID, seq)
		}
	case *evtv1.Event_UserTimezoneChanged:
		p.markTimezoneLocked(e.UserTimezoneChanged.GetUserId(), seq)
	case *evtv1.Event_UserTimezoneCleared:
		p.markTimezoneLocked(e.UserTimezoneCleared.GetUserId(), seq)
	case *evtv1.Event_UserTimezoneSharingChanged:
		userID := e.UserTimezoneSharingChanged.GetUserId()
		p.setSharesTimezoneLocked(userID, e.UserTimezoneSharingChanged.GetShareTimezone())
		p.markExistingLocked(userID, seq)
	default:
		if isDeliverableLiveEVTUserEvent(event) {
			p.markChangedLocked(userIDOfUserEvent(event), seq)
		}
	}
	p.compactLocked()
	return nil
}

// CompleteStartupReplay releases the event IDs of the startup replay.
func (p *UserDirectoryChangeProjection) CompleteStartupReplay() {
	p.Lock()
	defer p.Unlock()
	p.replayGuard.completeReplay()
}

func (p *UserDirectoryChangeProjection) setSharesTimezoneLocked(userID string, shares bool) {
	if userID == "" {
		return
	}
	if shares {
		p.sharesTimezone[userID] = struct{}{}
	} else {
		delete(p.sharesTimezone, userID)
	}
}

// markTimezoneLocked records a time zone change only while the user shares
// the time zone. Realtime delivery hides the change of a private time zone
// from other users in the same way.
func (p *UserDirectoryChangeProjection) markTimezoneLocked(userID string, seq uint64) {
	if _, shares := p.sharesTimezone[userID]; shares {
		p.markExistingLocked(userID, seq)
	}
}

// markCreatedLocked records an account creation. As in the Users projection,
// it makes a deleted account live again.
func (p *UserDirectoryChangeProjection) markCreatedLocked(userID string, seq uint64) {
	if userID == "" {
		return
	}
	state := p.users[userID]
	if state == nil {
		state = &userDirectoryChangeState{}
		p.users[userID] = state
		p.liveUsers++
	} else if state.deleted {
		state.deleted = false
		p.liveUsers++
	}
	p.recordLocked(userID, state, seq)
}

// markChangedLocked records a user-aggregate fact. Such a fact also makes
// the user known, because old histories have accounts without a creation
// fact. A deleted account stays at the position of its deletion.
func (p *UserDirectoryChangeProjection) markChangedLocked(userID string, seq uint64) {
	if userID == "" {
		return
	}
	state := p.users[userID]
	if state == nil {
		state = &userDirectoryChangeState{}
		p.users[userID] = state
		p.liveUsers++
	}
	if state.deleted {
		return
	}
	p.recordLocked(userID, state, seq)
}

// markExistingLocked records a fact of a different aggregate. It does not
// make an unknown user known, and it does not move a deleted account.
func (p *UserDirectoryChangeProjection) markExistingLocked(userID string, seq uint64) {
	state := p.users[userID]
	if state == nil || state.deleted {
		return
	}
	p.recordLocked(userID, state, seq)
}

// markDeletedLocked records the first deletion fact of an account. An unknown
// account becomes known as deleted, but gets no tombstone, because no client
// can have its row.
func (p *UserDirectoryChangeProjection) markDeletedLocked(userID string, seq uint64) {
	if userID == "" {
		return
	}
	state := p.users[userID]
	if state == nil {
		p.users[userID] = &userDirectoryChangeState{deleted: true}
		return
	}
	if state.deleted {
		return
	}
	state.deleted = true
	p.liveUsers--
	p.recordLocked(userID, state, seq)
}

func (p *UserDirectoryChangeProjection) recordLocked(userID string, state *userDirectoryChangeState, seq uint64) {
	if state.seq == seq {
		return
	}
	state.seq = seq
	p.log = append(p.log, userDirectoryChangeLogEntry{seq: seq, userID: userID})
}

// compactLocked removes superseded log entries when they are more than half
// of the log. The amortized cost of one change thus stays constant.
func (p *UserDirectoryChangeProjection) compactLocked() {
	if len(p.log) <= 2*len(p.users)+64 {
		return
	}
	p.log = slices.DeleteFunc(p.log, func(entry userDirectoryChangeLogEntry) bool {
		return p.users[entry.userID].seq != entry.seq
	})
}

// changes returns one page of changes together with the frontier and the
// number of live users. One read lock covers all values, so each change that
// the page does not show, and that is not after the page, has a sequence
// above Frontier.
func (p *UserDirectoryChangeProjection) changes(query userDirectoryChangeQuery) userDirectoryChangePage {
	p.RLock()
	defer p.RUnlock()
	page := userDirectoryChangePage{
		Frontier:       p.frontier,
		TombstoneFloor: query.TombstoneFloor,
		LiveUsers:      p.liveUsers,
	}
	if query.CompleteListingStart {
		page.TombstoneFloor = p.frontier
	}
	start, _ := slices.BinarySearchFunc(p.log, query.After, func(entry userDirectoryChangeLogEntry, after userDirectoryChangePosition) int {
		if after.includes(entry.seq, entry.userID) {
			return -1
		}
		return 1
	})
	for _, entry := range p.log[start:] {
		state := p.users[entry.userID]
		if state.seq != entry.seq {
			continue
		}
		if state.deleted && entry.seq <= page.TombstoneFloor {
			continue
		}
		if len(page.Changes) == query.Limit {
			page.HasMore = true
			break
		}
		page.Changes = append(page.Changes, userDirectoryChange{UserID: entry.userID, Seq: entry.seq, Deleted: state.deleted})
	}
	return page
}

func (p *UserDirectoryChangeProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	bytes := stringMapBytes(p.users) + memsize.Slice(p.log) + stringMapBytes(p.roleUsers) + stringMapBytes(p.sharesTimezone) +
		stringMapBytes(p.replayGuard.retainedEventIDs())
	for _, state := range p.users {
		bytes += memsize.Value(state)
	}
	for _, users := range p.roleUsers {
		bytes += stringMapBytes(users)
	}
	return int64(len(p.users)), bytes, nil
}
