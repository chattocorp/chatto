package core

import (
	"context"
	"slices"
	"time"
	"unsafe"

	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/events/memsize"
)

// ProjectionAdminState is the operator-facing runtime state for one
// event-sourced projection.
type ProjectionAdminState struct {
	Key               string
	Name              string
	Subjects          []string
	Started           bool
	StartupComplete   bool
	StartupDuration   float64
	StartupMessages   uint64
	LastAppliedSeq    uint64
	MatchingStreamSeq uint64
	StreamLastSeq     uint64
	Lag               uint64
	Failed            bool
	FailedSeq         uint64
	Failure           string
	// Stalled, PendingFor, CurrentOperation, CurrentOperationDuration, and
	// LastCommitAt copy the projector's freshness status.
	Stalled                  bool
	PendingFor               time.Duration
	CurrentOperation         string
	CurrentOperationDuration time.Duration
	LastSourceCheckAt        time.Time
	LastCommitAt             time.Time
	LastCommitDuration       time.Duration
	// EstimateAvailable is false when the memory estimate did not finish in
	// time, for example because a blocked apply holds the projection lock.
	// EntryCount, EstimatedBytes, AverageEntryBytes, and Metrics are then zero.
	EstimateAvailable bool
	EntryCount        int64
	EstimatedBytes    int64
	AverageEntryBytes int64
	Metrics           []ProjectionAdminMetric
}

type ProjectionAdminMetric struct {
	Name  string
	Value int64
	Bytes int64
}

// projectionEstimateTimeout bounds how long diagnostics wait for the estimate
// of one projection. Estimates take projection read locks, and a blocked apply
// can hold the write lock indefinitely. Diagnostics must still report the
// projector status in that case.
const projectionEstimateTimeout = 500 * time.Millisecond

type projectionEstimate struct {
	entries, bytes int64
	metrics        []ProjectionAdminMetric
}

// boundedProjectionEstimate runs estimate in its own goroutine and waits at
// most projectionEstimateTimeout, or until ctx ends. At most one estimate per
// projection runs at a time: while an earlier estimate still waits for a lock,
// later calls return at once, so a blocked projection holds at most one
// goroutine. ok is false when no estimate is available.
func (c *ChattoCore) boundedProjectionEstimate(ctx context.Context, key string, estimate func() (int64, int64, []ProjectionAdminMetric)) (projectionEstimate, bool) {
	if _, running := c.projectionEstimates.LoadOrStore(key, struct{}{}); running {
		return projectionEstimate{}, false
	}
	result := make(chan projectionEstimate, 1)
	go func() {
		defer c.projectionEstimates.Delete(key)
		entries, bytes, metrics := estimate()
		result <- projectionEstimate{entries: entries, bytes: bytes, metrics: metrics}
	}()
	timer := time.NewTimer(projectionEstimateTimeout)
	defer timer.Stop()
	select {
	case r := <-result:
		return r, true
	case <-timer.C:
	case <-ctx.Done():
	}
	return projectionEstimate{}, false
}

// ProjectionAdminStates returns read-only projection diagnostics for the
// server-admin UI. It is intentionally on-demand; the byte counts walk
// in-memory projection state and are meant for operator pages, not hot paths.
func (c *ChattoCore) ProjectionAdminStates(ctx context.Context) ([]ProjectionAdminState, error) {
	info, err := c.currentEventStreamInfo(ctx)
	if err != nil {
		return nil, err
	}
	states := make([]ProjectionAdminState, 0, len(c.projections))
	for _, p := range c.projections {
		estimate, ok := c.boundedProjectionEstimate(ctx, p.key, p.estimate)
		target, err := p.projector.CurrentTargetSeq(ctx)
		if err != nil {
			return nil, err
		}
		states = append(states, p.diagnostics(p.projector.Status(), target, info.State.LastSeq, estimate, ok))
	}
	return states, nil
}

// ProjectionMetricStates reports local observations without requesting stream
// tails. Only the operator page needs a fresh target and the global stream tail.
func (c *ChattoCore) ProjectionMetricStates(ctx context.Context) []ProjectionAdminState {
	states := make([]ProjectionAdminState, 0, len(c.projections))
	for _, p := range c.projections {
		status := p.projector.Status()
		var estimate projectionEstimate
		var ok bool
		if status.StartupComplete {
			estimate, ok = c.metricEstimate(ctx, p)
		}
		states = append(states, p.diagnostics(status, status.ObservedSeq, 0, estimate, ok))
	}
	return states
}

const metricEstimateLifetime = 5 * time.Minute

type cachedProjectionEstimate struct {
	value projectionEstimate
	at    time.Time
}

func (c *ChattoCore) metricEstimate(ctx context.Context, p projectionRegistration) (projectionEstimate, bool) {
	if value, ok := c.metricEstimates.Load(p.key); ok {
		cached := value.(cachedProjectionEstimate)
		if time.Since(cached.at) < metricEstimateLifetime {
			return cached.value, true
		}
	}
	// Publish inside the worker. A slow estimate can outlive the requesting
	// scrape and still serve later scrapes without starting another walk.
	return c.boundedProjectionEstimate(ctx, p.key, func() (int64, int64, []ProjectionAdminMetric) {
		entries, bytes, metrics := p.estimate()
		c.metricEstimates.Store(p.key, cachedProjectionEstimate{projectionEstimate{entries, bytes, metrics}, time.Now()})
		return entries, bytes, metrics
	})
}

func (p projectionRegistration) diagnostics(status events.ProjectorStatus, targetSeq, streamLastSeq uint64, estimate projectionEstimate, ok bool) ProjectionAdminState {
	entries, estimatedBytes, metrics := estimate.entries, estimate.bytes, slices.Clone(estimate.metrics)
	var failure string
	if status.Err != nil {
		failure = status.Err.Error()
	}
	lastApplied := status.LastSeq
	var lag uint64
	if targetSeq > lastApplied {
		lag = targetSeq - lastApplied
	}
	var avg int64
	if entries > 0 {
		avg = estimatedBytes / entries
	}
	return ProjectionAdminState{
		Key:                      p.key,
		Name:                     p.name,
		Subjects:                 p.projector.Subjects(),
		Started:                  status.Started,
		StartupComplete:          status.StartupComplete,
		StartupDuration:          status.StartupDuration.Seconds(),
		StartupMessages:          status.StartupMessages,
		LastAppliedSeq:           lastApplied,
		MatchingStreamSeq:        targetSeq,
		StreamLastSeq:            streamLastSeq,
		Lag:                      lag,
		Failed:                   status.Err != nil,
		FailedSeq:                status.FailedSeq,
		Failure:                  failure,
		Stalled:                  status.Stalled,
		PendingFor:               status.PendingFor,
		CurrentOperation:         string(status.CurrentOperation),
		CurrentOperationDuration: status.CurrentOperationDuration,
		EstimateAvailable:        ok,
		LastSourceCheckAt:        status.LastSourceCheckAt,
		LastCommitAt:             status.LastCommitAt,
		LastCommitDuration:       status.LastCommitDuration,
		EntryCount:               entries,
		EstimatedBytes:           estimatedBytes,
		AverageEntryBytes:        avg,
		Metrics:                  metrics,
	}
}

func (p *RoomCatalogProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	bytes := stringMapBytes(p.rooms)
	var archived int64
	for _, room := range p.rooms {
		bytes += memsize.Value(room) + memsize.Value(room.createdAt) + memsize.Value(room.threadSlowModeSeconds) + memsize.Value(room.notice)
		bytes += int64(len(room.name) + len(room.description) + len(room.purpose))
		if room.archived {
			archived++
		}
	}
	return int64(len(p.rooms)), bytes, []ProjectionAdminMetric{
		{Name: "rooms", Value: int64(len(p.rooms)), Bytes: bytes},
		{Name: "archived_rooms", Value: archived, Bytes: 0},
	}
}

func (p *RoomMembershipProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	memberships := int64(p.members.rows.Len())
	bytes := p.members.rows.EstimatedBytes() + p.members.rooms.EstimatedBytes() + p.members.users.EstimatedBytes()
	return memberships, bytes, []ProjectionAdminMetric{
		{Name: "rooms", Value: int64(p.members.byRoom.Len()), Bytes: 0},
		{Name: "memberships", Value: memberships, Bytes: bytes},
	}
}

func (p *RoomDirectoryProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	catalogEntries, catalogBytes, catalogMetrics := p.Catalog.adminProjectionEstimate()
	membershipEntries, membershipBytes, membershipMetrics := p.Membership.adminProjectionEstimate()
	banEntries, banBytes, banMetrics := p.Bans.adminProjectionEstimate()
	metrics := make([]ProjectionAdminMetric, 0, len(catalogMetrics)+len(membershipMetrics)+len(banMetrics))
	for _, metric := range catalogMetrics {
		metric.Name = "catalog_" + metric.Name
		metrics = append(metrics, metric)
	}
	for _, metric := range membershipMetrics {
		metric.Name = "membership_" + metric.Name
		metrics = append(metrics, metric)
	}
	for _, metric := range banMetrics {
		metric.Name = "bans_" + metric.Name
		metrics = append(metrics, metric)
	}
	return catalogEntries + membershipEntries + banEntries, catalogBytes + membershipBytes + banBytes, metrics
}

func (p *RoomBanProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	bans := int64(p.rows.Len())
	bytes := p.rows.EstimatedBytes() + stringMapBytes(p.deletedUsers)
	for ban := range p.rows.All() {
		bytes += int64(len(ban.RoomID) + len(ban.UserID) + len(ban.EventID) + len(ban.ModeratorID) + len(ban.Reason))
	}
	return bans, bytes, []ProjectionAdminMetric{
		{Name: "active_bans", Value: bans, Bytes: bytes},
		{Name: "rooms_with_bans", Value: int64(p.rows.byRoom.Len()), Bytes: 0},
	}
}

func (p *ConfigProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	var values, notificationPolicyValues int64
	server := &p.server
	bytes := int64(len(server.serverName)+len(server.description)+len(server.welcomeMessage)+len(server.motd)) +
		protoBytes(server.logo) + protoBytes(server.banner)
	if server.serverName != "" {
		values++
	}
	if server.description != "" {
		values++
	}
	if server.welcomeMessage != "" {
		values++
	}
	if server.motd != "" {
		values++
	}
	if server.blockedUsernames != nil {
		bytes += memsize.Value(server.blockedUsernames) + int64(len(*server.blockedUsernames))
		values++
	}
	if server.logo != nil {
		values++
	}
	if server.banner != nil {
		values++
	}
	// The keys and the ordered list share the ID and name strings of the rows.
	emojiBytes := memsize.Map(server.emojis.rows) + memsize.Map(server.emojis.names) + memsize.Slice(server.emojis.ids)
	for _, row := range server.emojis.rows {
		emojiBytes += protoBytes(row)
	}
	values += int64(len(server.emojis.rows))
	values += int64(len(server.neighbors)) * 3
	neighborBytes := memsize.Map(server.neighbors)
	for _, neighbor := range server.neighbors {
		neighborBytes += int64(len(neighbor.ID) + len(neighbor.Origin) + len(neighbor.Revision))
	}
	userBytes := stringMapBytes(p.users) + stringMapBytes(p.deletedUsers)
	var policyBytes int64
	for _, u := range p.users {
		userBytes += memsize.Value(u) + memsize.Value(u.timezone) + memsize.Value(u.timeFormat)
		if u.timezone != nil {
			userBytes += int64(len(*u.timezone))
			values++
		}
		if u.timeFormat != nil {
			values++
		}
		serverPolicyValues := notificationDeliveryModeFieldCount(u.serverModes)
		values += serverPolicyValues
		notificationPolicyValues += serverPolicyValues
		policyBytes += protoBytes(u.serverModes) + stringMapBytes(u.roomGroupModesByGroup) + stringMapBytes(u.roomModesByRoom)
		for _, modes := range u.roomGroupModesByGroup {
			policyValues := notificationDeliveryModeFieldCount(modes)
			values += policyValues
			notificationPolicyValues += policyValues
			policyBytes += protoBytes(modes)
		}
		for _, modes := range u.roomModesByRoom {
			policyValues := notificationDeliveryModeFieldCount(modes)
			values += policyValues
			notificationPolicyValues += policyValues
			policyBytes += protoBytes(modes)
		}
	}
	subjects := int64(len(p.users))
	if server.serverName != "" ||
		server.description != "" ||
		server.welcomeMessage != "" ||
		server.motd != "" ||
		server.blockedUsernames != nil ||
		server.logo != nil ||
		server.banner != nil ||
		len(server.emojis.rows) > 0 || len(server.neighbors) > 0 {
		subjects++
	}
	bytes += emojiBytes + neighborBytes + userBytes + policyBytes
	return values, bytes, []ProjectionAdminMetric{
		{Name: "subjects", Value: subjects, Bytes: 0},
		{Name: "values", Value: values, Bytes: bytes},
		{Name: "notification_policy_values", Value: notificationPolicyValues, Bytes: policyBytes},
		{Name: "custom_emojis", Value: int64(len(server.emojis.rows)), Bytes: emojiBytes},
		{Name: "neighbors", Value: int64(len(server.neighbors)), Bytes: neighborBytes},
	}
}

func (p *RBACProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	roleBytes := stringMapBytes(p.roles)
	for _, role := range p.roles {
		roleBytes += memsize.Value(role)
		if role != nil {
			roleBytes += int64(len(role.Name) + len(role.DisplayName) + len(role.Description))
		}
	}
	assignments := int64(p.assignments.Len())
	assignmentBytes := p.assignments.EstimatedBytes()
	for assignment := range p.assignments.All() {
		assignmentBytes += int64(len(assignment.userID) + len(assignment.roleName) + len(assignment.ownerIssuer))
	}
	decisionBytes := memsize.Map(p.decisions)
	for key, decision := range p.decisions {
		decisionBytes += int64(len(key.scope) + len(key.scopeID) + len(key.subject) + len(key.permission) + len(decision))
	}
	retainedEventIDs := p.replayGuard.retainedEventIDs()
	retainedEventIDsBytes := stringMapBytes(retainedEventIDs)
	totalEntries := int64(len(p.roles)) + assignments + int64(len(p.decisions))
	totalBytes := roleBytes + assignmentBytes + decisionBytes + retainedEventIDsBytes
	return totalEntries, totalBytes, []ProjectionAdminMetric{
		{Name: "roles", Value: int64(len(p.roles)), Bytes: roleBytes},
		{Name: "assignments", Value: assignments, Bytes: assignmentBytes},
		{Name: "permission_decisions", Value: int64(len(p.decisions)), Bytes: decisionBytes},
		{Name: "seen_event_ids", Value: int64(len(retainedEventIDs)), Bytes: retainedEventIDsBytes},
		{Name: "event_id_compatibility_mode", Value: p.replayGuard.compatibilityValue(), Bytes: 0},
	}
}

func (p *RoomGroupProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	// Assignments use the ID strings of the groups and their room lists.
	bytes := stringMapBytes(p.groups) + memsize.Map(p.assignments)
	var roomRefs int64
	for _, group := range p.groups {
		roomRefs += int64(len(group.roomIDs))
		bytes += memsize.Value(group) + int64(len(group.name)+len(group.description))
		bytes += stringSliceBytes(group.roomIDs) + memsize.Slice(group.entries) + stringMapBytes(group.links)
		for _, entry := range group.entries {
			bytes += protoBytes(entry)
		}
		for _, link := range group.links {
			bytes += memsize.Value(link) + int64(len(link.Id)+len(link.Label)+len(link.Url))
		}
	}
	return int64(len(p.groups)), bytes, []ProjectionAdminMetric{
		{Name: "groups", Value: int64(len(p.groups)), Bytes: bytes},
		{Name: "room_references", Value: roomRefs, Bytes: 0},
	}
}

func (p *RoomLayoutProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	bytes := stringSliceBytes(p.groupIDs)
	return int64(len(p.groupIDs)), bytes, []ProjectionAdminMetric{
		{Name: "ordered_groups", Value: int64(len(p.groupIDs)), Bytes: bytes},
	}
}

func (p *RoomGroupLayoutProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	groupEntries, groupBytes, groupMetrics := p.Groups.adminProjectionEstimate()
	layoutEntries, layoutBytes, layoutMetrics := p.Layout.adminProjectionEstimate()
	metrics := make([]ProjectionAdminMetric, 0, len(groupMetrics)+len(layoutMetrics))
	for _, metric := range groupMetrics {
		metric.Name = "groups_" + metric.Name
		metrics = append(metrics, metric)
	}
	for _, metric := range layoutMetrics {
		metric.Name = "layout_" + metric.Name
		metrics = append(metrics, metric)
	}
	return groupEntries + layoutEntries, groupBytes + layoutBytes, metrics
}

func (p *RoomTimelineProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	var entries int64
	roomIndexBytes := stringMapBytes(p.byRoom)
	for _, roomEntries := range p.byRoom {
		roomIndexBytes += memsize.Slice(roomEntries)
		entries += int64(len(roomEntries))
	}
	rawBytes := memsize.Slice(p.entries)
	sharedIDBytes := p.rooms.EstimatedBytes() + p.users.EstimatedBytes()

	messagePostIndexBytes := stringMapBytes(p.messagePostsByRoom)
	var messagePosts int64
	for _, roomEntries := range p.messagePostsByRoom {
		messagePosts += int64(len(roomEntries))
		messagePostIndexBytes += memsize.Slice(roomEntries)
	}

	eventIndexBytes := memsize.Slice(p.rowByEvent)
	var indexedEvents int64
	for _, row := range p.rowByEvent {
		if row != 0 {
			indexedEvents++
		}
	}
	var eventIDBytes int64
	if !p.sharedEventIDs {
		eventIDBytes = p.eventIDs.EstimatedBytes()
	}
	retainedEventIDs := p.replayGuard.retainedEventIDs()
	appliedEventIDsBytes := stringMapBytes(retainedEventIDs)
	var activeBodyReferenceBytes, activeBodyReferences, supersededSeqs int64
	countBody := func(state timelineBodyState) {
		if state.currentSequence == 0 {
			return
		}
		if state.active() {
			activeBodyReferences++
			activeBodyReferenceBytes += int64(unsafe.Sizeof(state)) + int64(state.currentEventID.Len())
		}
	}
	for _, state := range p.bodyStates {
		countBody(state)
	}
	for _, state := range p.orphanBodyStates {
		countBody(state)
	}
	supersededSeqBytes := memsize.Map(p.bodyHistory) + stringMapBytes(p.orphanBodyHistory)
	for _, history := range p.bodyHistory {
		supersededSeqs += int64(len(history))
		supersededSeqBytes += memsize.Slice(history)
	}
	for _, history := range p.orphanBodyHistory {
		supersededSeqs += int64(len(history))
		supersededSeqBytes += memsize.Slice(history)
	}
	bodyStateBytes := memsize.Slice(p.bodyStates) + p.bodyEventIDs.EstimatedBytes() + stringMapBytes(p.orphanBodyStates) + supersededSeqBytes
	retainedBodyBytes := stringMapBytes(p.retainedBodies)
	// The keys share their room and actor strings with other state.
	latestRootPostBytes := memsize.Map(p.latestRootPostAt)
	attachmentIndexBytes := stringMapBytes(p.attachmentMessageIDsByRoom) + stringMapBytes(p.attachmentMessageRoom)
	for _, messageIDs := range p.attachmentMessageIDsByRoom {
		// The strings are the keys of attachmentMessageRoom.
		attachmentIndexBytes += memsize.Slice(messageIDs)
	}
	retractedBytes := stringMapBytes(p.retractedFlags)
	tombstonedAtBytes := stringMapBytes(p.tombstonedAt)
	shreddedAtBytes := stringMapBytes(p.shreddedAt)
	hiddenEchoBytes := stringMapBytes(p.hiddenEchoes)
	echoBytes := stringMapBytes(p.echoLinks)
	var echoLinks int64
	for _, echoes := range p.echoLinks {
		echoLinks += int64(len(echoes))
		echoBytes += stringSliceBytes(echoes)
	}
	shreddedUserBytes := stringMapBytes(p.shreddedUsers)
	pinnedMessageBytes := stringMapBytes(p.pinnedMessagesByRoom)
	var pinnedMessages int64
	for _, pins := range p.pinnedMessagesByRoom {
		pinnedMessages += int64(len(pins))
		pinnedMessageBytes += stringMapBytes(pins)
		for _, pin := range pins {
			pinnedMessageBytes += int64(len(pin.PinEventID) + len(pin.RoomID) + len(pin.MessageEventID))
		}
	}
	latestPinBytes := stringMapBytes(p.latestPinByRoom)
	for _, latest := range p.latestPinByRoom {
		latestPinBytes += int64(len(latest.PinEventID))
	}

	totalBytes := rawBytes + sharedIDBytes + roomIndexBytes + messagePostIndexBytes + eventIndexBytes + eventIDBytes +
		appliedEventIDsBytes + bodyStateBytes + retainedBodyBytes + latestRootPostBytes + attachmentIndexBytes + retractedBytes +
		tombstonedAtBytes + shreddedAtBytes + hiddenEchoBytes + echoBytes + shreddedUserBytes +
		pinnedMessageBytes + latestPinBytes
	return entries, totalBytes, []ProjectionAdminMetric{
		{Name: "rooms", Value: int64(len(p.byRoom)), Bytes: 0},
		{Name: "timeline_entries", Value: entries, Bytes: rawBytes},
		{Name: "shared_room_user_ids", Value: int64(p.rooms.Len() + p.users.Len()), Bytes: sharedIDBytes},
		{Name: "room_timeline_index", Value: entries, Bytes: roomIndexBytes},
		{Name: "message_posts", Value: messagePosts, Bytes: 0},
		{Name: "message_posts_by_room_index", Value: messagePosts, Bytes: messagePostIndexBytes},
		{Name: "event_id_index", Value: indexedEvents, Bytes: eventIndexBytes},
		// Thread replies are indexed by event ID but are not room-visible rows.
		{Name: "event_id_retained_entries", Value: max(indexedEvents-entries, 0), Bytes: 0},
		{Name: "private_event_ids", Value: privateEventIDCount(p.sharedEventIDs, p.eventIDs), Bytes: eventIDBytes},
		{Name: "applied_event_ids", Value: int64(len(retainedEventIDs)), Bytes: appliedEventIDsBytes},
		{Name: "event_id_compatibility_mode", Value: p.replayGuard.compatibilityValue(), Bytes: 0},
		{Name: "body_state_index", Value: int64(len(p.bodyStates) + len(p.orphanBodyStates)), Bytes: bodyStateBytes},
		{Name: "active_body_references", Value: activeBodyReferences, Bytes: activeBodyReferenceBytes},
		{Name: "superseded_body_event_seqs", Value: supersededSeqs, Bytes: supersededSeqBytes},
		{Name: "retained_bodies", Value: int64(len(p.retainedBodies)), Bytes: retainedBodyBytes},
		{Name: "latest_root_posts", Value: int64(len(p.latestRootPostAt)), Bytes: latestRootPostBytes},
		{Name: "attachment_messages", Value: int64(len(p.attachmentMessageRoom)), Bytes: attachmentIndexBytes},
		{Name: "retracted_flags", Value: int64(len(p.retractedFlags)), Bytes: retractedBytes},
		{Name: "tombstoned_at_index", Value: int64(len(p.tombstonedAt)), Bytes: tombstonedAtBytes},
		{Name: "shredded_at_index", Value: int64(len(p.shreddedAt)), Bytes: shreddedAtBytes},
		{Name: "hidden_echoes", Value: int64(len(p.hiddenEchoes)), Bytes: hiddenEchoBytes},
		{Name: "echo_links", Value: echoLinks, Bytes: echoBytes},
		{Name: "shredded_users", Value: int64(len(p.shreddedUsers)), Bytes: shreddedUserBytes},
		{Name: "pinned_messages", Value: pinnedMessages, Bytes: pinnedMessageBytes},
		{Name: "latest_pin_by_room", Value: int64(len(p.latestPinByRoom)), Bytes: latestPinBytes},
	}
}

func (p *ThreadProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	rawBytes := memsize.Map(p.byThread)
	var entries, replies int64
	for _, threadEntries := range p.byThread {
		rawBytes += memsize.Slice(threadEntries)
		for _, entry := range threadEntries {
			entries++
			if entry.event != 0 {
				replies++
			}
		}
	}
	replyBytes := memsize.Map(p.replyRoots)
	threadSummaryBytes := memsize.Map(p.summaryByThread)
	var summaryParticipants int64
	for _, summary := range p.summaryByThread {
		if summary == nil {
			continue
		}
		summaryParticipants += int64(len(summary.participants))
		threadSummaryBytes += memsize.Value(summary) + memsize.Slice(summary.participants) + memsize.Map(summary.participantIndex)
	}
	retainedEventIDs := p.replayGuard.retainedEventIDs()
	appliedEventIDsBytes := stringMapBytes(retainedEventIDs)
	shreddedUserBytes := stringMapBytes(p.shreddedUsers)
	followStates := int64(p.follows.Len())
	followBytes := p.follows.EstimatedBytes()
	var activeFollows int64
	for user := range p.followedByUser.Keys() {
		activeFollows += int64(p.followedByUser.Count(user))
	}
	channelRoomBytes := stringMapBytes(p.channelRooms)
	dmRoomBytes := stringMapBytes(p.dmRooms)
	for _, members := range p.dmRooms {
		dmRoomBytes += stringMapBytes(members)
	}
	idTableBytes := p.principalIDs.EstimatedBytes()
	if !p.sharedEventIDs {
		idTableBytes += p.eventIDs.EstimatedBytes()
	}
	var messageRefs int64
	for _, ref := range p.messageRefs {
		if ref.room != 0 {
			messageRefs++
		}
	}
	messageRefBytes := memsize.Slice(p.messageRefs)
	interactionBytes := memsize.Map(p.interactions)
	totalEntries := entries + followStates + messageRefs + int64(len(p.interactions))
	totalBytes := rawBytes + replyBytes + threadSummaryBytes + appliedEventIDsBytes + shreddedUserBytes + followBytes + channelRoomBytes + dmRoomBytes + idTableBytes + messageRefBytes + interactionBytes
	return totalEntries, totalBytes, []ProjectionAdminMetric{
		{Name: "threads", Value: int64(len(p.byThread)), Bytes: 0},
		{Name: "thread_entries", Value: entries, Bytes: rawBytes},
		{Name: "replies", Value: replies, Bytes: 0},
		{Name: "reply_summaries", Value: int64(len(p.replyRoots)), Bytes: replyBytes},
		{Name: "thread_summary_participants", Value: summaryParticipants, Bytes: threadSummaryBytes},
		{Name: "follow_states", Value: followStates, Bytes: followBytes},
		{Name: "follower_refs", Value: activeFollows, Bytes: 0},
		{Name: "followed_thread_refs", Value: activeFollows, Bytes: 0},
		{Name: "channel_rooms", Value: int64(len(p.channelRooms)), Bytes: channelRoomBytes},
		{Name: "direct_message_rooms", Value: int64(len(p.dmRooms)), Bytes: dmRoomBytes},
		{Name: "interned_ids", Value: int64(p.principalIDs.Len()) + privateEventIDCount(p.sharedEventIDs, p.eventIDs), Bytes: idTableBytes},
		{Name: "message_thread_refs", Value: messageRefs, Bytes: messageRefBytes},
		{Name: "interaction_refs", Value: int64(len(p.interactions)), Bytes: interactionBytes},
		{Name: "applied_event_ids", Value: int64(len(retainedEventIDs)), Bytes: appliedEventIDsBytes},
		{Name: "event_id_compatibility_mode", Value: p.replayGuard.compatibilityValue(), Bytes: 0},
		{Name: "shredded_users", Value: int64(len(p.shreddedUsers)), Bytes: shreddedUserBytes},
	}
}

func (p *ReactionProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	bytes := memsize.Map(p.byMessage)
	var active, emojiGroups int64
	for _, reactions := range p.byMessage {
		active += int64(len(reactions))
		bytes += memsize.Slice(reactions)
		// Reactions are sorted by emoji, so each emoji change starts a group.
		for i, reaction := range reactions {
			bytes += int64(len(reaction.source))
			if i == 0 || reactions[i-1].emoji != reaction.emoji {
				emojiGroups++
			}
		}
	}
	idTableBytes := p.ids.EstimatedBytes()
	if !p.sharedEventIDs {
		idTableBytes += p.messages.EstimatedBytes()
	}
	echoBytes := memsize.Map(p.echoOriginal)
	retainedEventIDs := p.replayGuard.retainedEventIDs()
	seenBytes := stringMapBytes(retainedEventIDs)
	reactionBytes := bytes
	bytes += idTableBytes + echoBytes + seenBytes
	return active, bytes, []ProjectionAdminMetric{
		{Name: "messages", Value: int64(len(p.byMessage)), Bytes: 0},
		{Name: "emoji_groups", Value: emojiGroups, Bytes: 0},
		{Name: "active_reactions", Value: active, Bytes: reactionBytes},
		{Name: "echo_original_index", Value: int64(len(p.echoOriginal)), Bytes: echoBytes},
		{Name: "interned_ids", Value: int64(p.ids.Len()) + privateEventIDCount(p.sharedEventIDs, p.messages), Bytes: idTableBytes},
		{Name: "seen_event_ids", Value: int64(len(retainedEventIDs)), Bytes: seenBytes},
		{Name: "event_id_compatibility_mode", Value: p.replayGuard.compatibilityValue(), Bytes: 0},
	}
}

func projectedPIIBytes(pii *projectedUserPII) int64 {
	if pii == nil {
		return 0
	}
	return memsize.Value(pii) + int64(len(pii.eventID)) + protoBytes(pii.encrypted)
}

func (p *UserProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	bytes := stringMapBytes(p.users) + memsize.Map(p.avatarIndex)
	var users, deleted, verifiedEmails int64
	for _, user := range p.users {
		if user == nil {
			continue
		}
		if user.deleted {
			deleted++
		} else if user.user != nil {
			users++
		}
		if user.user != nil {
			value := user.user
			bytes += memsize.Value(value) + int64(len(value.Id)+len(value.Login)+len(value.DisplayName)+len(value.Bio)+len(value.BotOwnerUserId))
			bytes += memsize.Value(value.CreatedAt) + protoBytes(value.CustomStatus)
		}
		bytes += memsize.Value(user) + int64(len(user.loginHash)) + protoBytes(user.avatar) + protoBytes(user.preferences)
		bytes += projectedPIIBytes(user.login) + projectedPIIBytes(user.displayName) + projectedPIIBytes(user.bio) + stringMapBytes(user.verifiedEmail)
		for _, email := range user.verifiedEmail {
			verifiedEmails++
			bytes += projectedPIIBytes(email.pii)
		}
	}
	// The user IDs are the keys of users.
	loginBytes := stringMapBytes(p.loginIndex)
	emailBytes := p.emailClaims.estimatedBytes()
	retainedEventIDs := p.replayGuard.retainedEventIDs()
	seenBytes := stringMapBytes(retainedEventIDs)
	// Bot ownership uses the ID strings already counted in the profiles.
	keyBytes := p.deks.estimatedBytes()
	bytes += loginBytes + emailBytes + keyBytes + seenBytes + p.botOwners.EstimatedBytes()
	return users, bytes, []ProjectionAdminMetric{
		{Name: "users", Value: users, Bytes: 0},
		{Name: "deleted_users", Value: deleted, Bytes: 0},
		{Name: "verified_emails", Value: verifiedEmails, Bytes: 0},
		{Name: "login_index", Value: int64(len(p.loginIndex)), Bytes: loginBytes},
		{Name: "email_index", Value: int64(p.emailClaims.Len()), Bytes: emailBytes},
		{Name: "encryption_keys", Value: int64(p.deks.Len()), Bytes: keyBytes},
		{Name: "seen_event_ids", Value: int64(len(retainedEventIDs)), Bytes: seenBytes},
		{Name: "event_id_compatibility_mode", Value: p.replayGuard.compatibilityValue(), Bytes: 0},
	}
}

func (claims digestClaims) estimatedBytes() int64 {
	bytes := claims.EstimatedBytes()
	for claim := range claims.All() {
		bytes += int64(len(claim.digest) + len(claim.userID))
	}
	return bytes
}

func (p *UserAuthProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	bytes := stringMapBytes(p.users)
	var active, credentials, identities, consents int64
	for _, user := range p.users {
		if user == nil {
			continue
		}
		bytes += memsize.Value(user) + memsize.Slice(user.passwordHash)
		bytes += stringMapBytes(user.botAPIKeys) + stringMapBytes(user.botIncomingWebhooks) + stringMapBytes(user.externalIdentities) + stringMapBytes(user.oauthConsent)
		if !user.deleted {
			active++
		}
		if len(user.passwordHash) > 0 {
			credentials++
		}
		identities += int64(len(user.externalIdentities))
		consents += int64(len(user.oauthConsent))
		for _, identity := range user.externalIdentities {
			bytes += int64(len(identity.ProviderID) + len(identity.ProviderType) + len(identity.Issuer) + len(identity.Subject) + len(identity.SubjectHash))
		}
	}
	indexBytes := p.identityClaims.estimatedBytes()
	retainedEventIDs := p.replayGuard.retainedEventIDs()
	seenBytes := stringMapBytes(retainedEventIDs)
	bytes += indexBytes + seenBytes
	return active, bytes, []ProjectionAdminMetric{
		{Name: "active_accounts", Value: active, Bytes: 0},
		{Name: "password_credentials", Value: credentials, Bytes: 0},
		{Name: "external_identities", Value: identities, Bytes: 0},
		{Name: "oauth_consents", Value: consents, Bytes: 0},
		{Name: "external_identity_index", Value: int64(p.identityClaims.Len()), Bytes: indexBytes},
		{Name: "seen_event_ids", Value: int64(len(retainedEventIDs)), Bytes: seenBytes},
		{Name: "event_id_compatibility_mode", Value: p.replayGuard.compatibilityValue(), Bytes: 0},
	}
}

func (p *ContentKeyProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	bytes := p.users.EstimatedBytes() + p.keys.EstimatedBytes() + stringMapBytes(p.algorithms)
	purposes := make(map[contentKeyID]struct{})
	for record := range p.keys.All() {
		purposes[contentKeyID{user: record.user, purpose: record.purpose}] = struct{}{}
		bytes += int64(len(record.contentKeyRef) + len(record.wrappingKeyRef) + cap(record.wrappingMetadata))
	}
	retainedEventIDs := p.replayGuard.retainedEventIDs()
	seenBytes := stringMapBytes(retainedEventIDs)
	epochs := int64(p.keys.Len())
	shreddedUserBytes := stringMapBytes(p.shreddedUsers)
	total := bytes + shreddedUserBytes + seenBytes
	return epochs, total, []ProjectionAdminMetric{
		{Name: "users", Value: int64(p.keys.byUser.Len()), Bytes: 0},
		{Name: "purposes", Value: int64(len(purposes)), Bytes: 0},
		{Name: "dek_epochs", Value: epochs, Bytes: bytes},
		{Name: "shredded_users", Value: int64(len(p.shreddedUsers)), Bytes: shreddedUserBytes},
		{Name: "seen_event_ids", Value: int64(len(retainedEventIDs)), Bytes: seenBytes},
		{Name: "event_id_compatibility_mode", Value: p.replayGuard.compatibilityValue(), Bytes: 0},
	}
}

// privateEventIDCount returns the number of IDs in a component-owned event ID
// table. A shared table is counted once by the ServerContentView estimate.
func privateEventIDCount(shared bool, table *eventIDTable) int64 {
	if shared {
		return 0
	}
	return int64(table.Len())
}

// stringMapBytes estimates the size of m and the text of its keys. It excludes
// data that the values point to.
func stringMapBytes[V any](m map[string]V) int64 {
	bytes := memsize.Map(m)
	for key := range m {
		bytes += int64(len(key))
	}
	return bytes
}

// stringSliceBytes estimates the size of values and their text.
func stringSliceBytes(values []string) int64 {
	bytes := memsize.Slice(values)
	for _, value := range values {
		bytes += int64(len(value))
	}
	return bytes
}

// protoBytes estimates the size of a decoded message. Its structs and separate
// strings need about three times its encoded size.
func protoBytes(message proto.Message) int64 { return 3 * int64(proto.Size(message)) }
