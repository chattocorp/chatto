package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	pubsubv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/nats-io/nats.go"
	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/proto"
)

const (
	myEventsIngressBuffer       = 256
	myEventsSubscriberBuffer    = 256
	myEventsSubscriberByteLimit = 2 << 20
	myEventsVisibilityWorkers   = 16
	myEventsIngressFlushTimeout = 5 * time.Second
)

type myEventsDelivery struct {
	event EventEnvelope
	bytes int64
}

// myEventsPrincipal identifies the sessions that share one room-visibility
// state. Privileged mode changes an owner's effective room access, so sessions
// of one user with different privileged-mode states never share state.
type myEventsPrincipal struct {
	userID       string
	privileged   bool
	selectionKey string
	allRoles     bool
}

// myEventsPrincipalForContext derives the principal from the subscribing
// request. Contexts without a human credential keep entitlement semantics.
func myEventsPrincipalForContext(ctx context.Context, userID string) (myEventsPrincipal, readmodel.PrivilegedSelection) {
	p := myEventsPrincipal{userID: userID, privileged: privilegedModeAllows(ctx, userID, time.Now())}
	var selection readmodel.PrivilegedSelection
	if p.privileged {
		if fixed, ok := ctx.Value(privilegedModeEvaluationKey{}).(privilegedModeEvaluation); ok {
			p.allRoles, selection = fixed.allRoles, fixed.selection
		} else if credential, ok := authctx.CredentialForContext(ctx); ok {
			selection = credential.PrivilegedSelection
		} else {
			p.allRoles = true
		}
		p.selectionKey = selection.Key()
	}
	return p, selection
}

// authorizationContext evaluates decisions for the principal's sessions with
// their privileged-mode state instead of the caller's credential.
func (p myEventsPrincipal) authorizationContext(ctx context.Context, selection readmodel.PrivilegedSelection) context.Context {
	if p.allRoles {
		return withRoleEntitlement(ctx, p.userID)
	}
	return withPrivilegedSelection(ctx, p.userID, p.privileged, selection)
}

type myEventsSubscription struct {
	C         <-chan myEventsDelivery
	ch        chan myEventsDelivery
	Done      <-chan struct{}
	done      chan struct{}
	id        uint64
	principal myEventsPrincipal

	queuedBytes atomic.Int64
}

type myEventsUserState struct {
	// Keep the original selection to avoid decoding the map key for every delivery.
	selection       readmodel.PrivilegedSelection
	memberRooms     map[string]struct{}
	visibleRooms    map[string]struct{}
	roomSnapshotSeq uint64
	subscribers     map[uint64]*myEventsSubscription
}

var errMyEventsIngressChanged = errors.New("myEvents ingress generation changed")

type myEventsRegistration struct {
	generation        uint64
	visibilityVersion uint64
	roomSnapshotSeq   uint64
	principal         myEventsPrincipal
	memberRooms       map[string]struct{}
	visibleRooms      map[string]struct{}
	sub               *myEventsSubscription
	ctx               context.Context
	result            chan error
}

// MyEventsHub owns the process-wide NATS ingress for realtime events. It
// classifies and decodes each message once, waits for local projections once,
// and then fans immutable event envelopes out through per-session queues.
// Room visibility is shared by all sessions of one principal: the same user
// with the same privileged-mode state.
type MyEventsHub struct {
	model *MyEventsModel

	mu    sync.Mutex
	users map[myEventsPrincipal]*myEventsUserState
	// roomMembers indexes users by the rooms in their memberRooms. Invariant
	// under mu: principal p is in roomMembers[r] exactly when users[p] exists
	// and r is in users[p].memberRooms. Change users and memberRooms only
	// through the *Locked helpers below, so that the index stays exact.
	roomMembers map[string]map[myEventsPrincipal]struct{}
	subscribers map[uint64]*myEventsSubscription
	nextID      uint64
	ready       chan struct{}
	readyOnce   sync.Once
	decoded     atomic.Uint64
	prefiltered atomic.Uint64

	accepting         bool
	generation        uint64
	visibilityVersion uint64
	stateChanged      chan struct{}
	registrations     chan *myEventsRegistration
}

func NewMyEventsHub(model *MyEventsModel) *MyEventsHub {
	return &MyEventsHub{
		model:         model,
		users:         make(map[myEventsPrincipal]*myEventsUserState),
		roomMembers:   make(map[string]map[myEventsPrincipal]struct{}),
		subscribers:   make(map[uint64]*myEventsSubscription),
		ready:         make(chan struct{}),
		stateChanged:  make(chan struct{}),
		registrations: make(chan *myEventsRegistration, myEventsIngressBuffer),
	}
}

// myEventsIngressSubject matches both internal live-delivery roots:
// live.sync.> (core pubsub) and live.evt.> (EVT republish). One subscription
// keeps the arrival order of the two roots.
const myEventsIngressSubject = "live.>"

// myEventsIngressPendingBytes bounds the messages that the NATS client holds
// for the hub while the hub processes earlier messages. One message post can
// publish one live sync hint for each room member, so the queue must hold
// bursts that are much larger than one room. Only a backlog over this limit
// drops a message. A test can lower the limit to force a gap.
var myEventsIngressPendingBytes = 64 << 20

// Run subscribes to the internal live-delivery roots and processes their
// messages in arrival order. It is started once by ChattoCore.Run.
//
// The subscription uses the NATS client's pending queue, not a Go channel
// that NATS writes to without waiting: a full channel makes NATS drop the
// message at once. The subscription callback waits for the hub instead, so a
// burst waits in the pending queue. NATS drops a message only when the queue
// exceeds myEventsIngressPendingBytes. A dropped message can be a durable
// fact or a security control, such as session termination, so the hub then
// closes every subscriber. Clients reconnect and catch up.
func (h *MyEventsHub) Run(ctx context.Context) error {
	defer func() {
		h.quarantine("hub stopped")
		h.model.core.logger.Debug("myEvents hub stopped")
	}()

	for {
		// Each generation has its own channel. A callback that returns after
		// the generation ends cannot put a stale message into the next one.
		msgChan := make(chan *nats.Msg, myEventsIngressBuffer)
		stop := make(chan struct{})
		ingressSub, err := h.model.core.nc.Subscribe(myEventsIngressSubject, func(msg *nats.Msg) {
			select {
			case msgChan <- msg:
			case <-stop:
			}
		})
		if err != nil {
			return fmt.Errorf("myEvents hub: subscribe to live events: %w", err)
		}
		// Listen before the first message can arrive. NATS clears the slow
		// consumer status at the next successful enqueue, so a later listener
		// can miss an early drop.
		slowConsumerCh := ingressSub.StatusChanged(nats.SubscriptionSlowConsumer)
		end := func() {
			close(stop)
			ingressSub.Unsubscribe()
		}
		if err := ingressSub.SetPendingLimits(-1, myEventsIngressPendingBytes); err != nil {
			end()
			return fmt.Errorf("myEvents hub: set ingress pending limits: %w", err)
		}
		if err := h.flushIngress(ctx); err != nil {
			end()
			return fmt.Errorf("myEvents hub: activate ingress: %w", err)
		}
		if dropped, _ := ingressSub.Dropped(); dropped > 0 {
			// The subscription lost a message before the listener existed.
			// Admission is still closed, so start again with a new one.
			h.model.core.logger.Warn("Slow consumer on process-wide live subscription during activation", "dropped", dropped)
			end()
			continue
		}
		h.beginGeneration()
		h.readyOnce.Do(func() { close(h.ready) })

		reason, runErr := h.runGeneration(ctx, msgChan, ingressSub, slowConsumerCh)
		if runErr != nil {
			end()
			return runErr
		}
		h.quarantine(reason)
		end()
	}
}

func (h *MyEventsHub) flushIngress(ctx context.Context) error {
	flushCtx, cancel := context.WithTimeout(ctx, myEventsIngressFlushTimeout)
	defer cancel()
	return h.model.core.nc.FlushWithContext(flushCtx)
}

func (h *MyEventsHub) runGeneration(
	ctx context.Context,
	msgChan <-chan *nats.Msg,
	ingressSub *nats.Subscription,
	slowConsumerCh <-chan nats.SubStatus,
) (string, error) {
	for {
		select {
		case <-ctx.Done():
			return "hub stopped", ctx.Err()
		case <-slowConsumerCh:
			dropped, _ := ingressSub.Dropped()
			h.model.core.logger.Warn("Slow consumer on process-wide live subscription", "dropped", dropped)
			return "live ingress discontinuity", nil
		case request := <-h.registrations:
			// Preserve the old per-subscription live boundary: anything the
			// process had already received before admission is not delivered to
			// the new session.
			if reason, discontinuous, err := h.drainIngressBacklog(ctx, msgChan, ingressSub); discontinuous || err != nil {
				return reason, err
			}
			h.handleRegistration(request)
		case msg := <-msgChan:
			if msg == nil {
				continue
			}
			if h.handleMessage(ctx, msg) {
				return "projection readiness discontinuity", nil
			}
		}
	}
}

// drainIngressBacklog processes the messages that the process received
// before the call, so that a new session does not get them. The messages are
// in msgChan or in the NATS pending queue of sub. The count reads the pending
// queue first and never counts too few. It can count too many: a message
// that the callback moves into msgChan between the two reads, or the message
// that the callback just forwarded, counts twice. The drain therefore stops
// early when no received message remains. Messages that arrive during the
// drain can also be processed before admission. This is safe because the
// session captures its resume cutoff or snapshot after admission. The count
// is fixed, so sustained traffic cannot starve registration.
func (h *MyEventsHub) drainIngressBacklog(ctx context.Context, msgChan <-chan *nats.Msg, sub *nats.Subscription) (string, bool, error) {
	pending := func() int {
		n, _, err := sub.Pending()
		if err != nil {
			return 0
		}
		return n
	}
	remaining := pending() + len(msgChan)
	for remaining > 0 {
		// Read the pending queue first, for the same reason as above.
		if pending() == 0 && len(msgChan) == 0 {
			return "", false, nil
		}
		select {
		case msg := <-msgChan:
			remaining--
			if msg != nil && h.handleMessage(ctx, msg) {
				return "projection readiness discontinuity", true, nil
			}
		case <-ctx.Done():
			return "hub stopped", true, ctx.Err()
		case <-time.After(time.Millisecond):
			// The pending count can include the message that the callback
			// has forwarded but not yet returned from. Check again.
		}
	}
	return "", false, nil
}

func (h *MyEventsHub) Subscribe(ctx context.Context, userID string) (*myEventsSubscription, error) {
	select {
	case <-h.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	principal, selection := myEventsPrincipalForContext(ctx, userID)
	authCtx := principal.authorizationContext(ctx, selection)
	for {
		h.mu.Lock()
		visibilityVersion := h.visibilityVersion
		state, existingUser := h.users[principal]
		needsVisibleRooms := state == nil || state.visibleRooms == nil
		h.mu.Unlock()
		if existingUser {
			var visibleRooms map[string]struct{}
			if needsVisibleRooms {
				var err error
				visibleRooms, err = h.captureVisibleRooms(authCtx, userID)
				if err != nil {
					return nil, err
				}
			}
			sub := newMyEventsSubscription(principal)
			if err := h.registerAtIngressBoundary(authCtx, sub, nil, visibleRooms, 0, visibilityVersion); err != nil {
				if errors.Is(err, errMyEventsIngressChanged) {
					continue
				}
				return nil, err
			}
			return sub, nil
		}
		memberRooms, roomSnapshotSeq, err := h.captureVisibilitySnapshot(authCtx, userID)
		if err != nil {
			return nil, err
		}
		visibleRooms, err := h.captureVisibleRooms(authCtx, userID)
		if err != nil {
			return nil, err
		}
		sub := newMyEventsSubscription(principal)
		if err := h.registerAtIngressBoundary(authCtx, sub, memberRooms, visibleRooms, roomSnapshotSeq, visibilityVersion); err != nil {
			if errors.Is(err, errMyEventsIngressChanged) {
				continue
			}
			return nil, err
		}
		return sub, nil
	}
}

func newMyEventsSubscription(principal myEventsPrincipal) *myEventsSubscription {
	ch := make(chan myEventsDelivery, myEventsSubscriberBuffer)
	done := make(chan struct{})
	return &myEventsSubscription{C: ch, ch: ch, Done: done, done: done, principal: principal}
}

func (h *MyEventsHub) registerAtIngressBoundary(ctx context.Context, sub *myEventsSubscription, memberRooms, visibleRooms map[string]struct{}, roomSnapshotSeq, visibilityVersion uint64) error {
	for {
		h.mu.Lock()
		if !h.accepting {
			changed := h.stateChanged
			h.mu.Unlock()
			select {
			case <-changed:
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		request := &myEventsRegistration{
			generation:        h.generation,
			visibilityVersion: visibilityVersion,
			roomSnapshotSeq:   roomSnapshotSeq,
			principal:         sub.principal,
			memberRooms:       memberRooms,
			visibleRooms:      visibleRooms,
			sub:               sub,
			ctx:               ctx,
			result:            make(chan error, 1),
		}
		changed := h.stateChanged
		h.mu.Unlock()

		select {
		case h.registrations <- request:
		case <-changed:
			return errMyEventsIngressChanged
		case <-ctx.Done():
			return ctx.Err()
		}
		select {
		case err := <-request.result:
			return err
		case <-changed:
			h.Unsubscribe(sub)
			return errMyEventsIngressChanged
		case <-ctx.Done():
			h.Unsubscribe(sub)
			return ctx.Err()
		}
	}
}

func (h *MyEventsHub) Unsubscribe(sub *myEventsSubscription) {
	if sub == nil {
		return
	}
	h.mu.Lock()
	h.removeSubscriberLocked(sub)
	h.mu.Unlock()
}

func (h *MyEventsHub) handleRegistration(request *myEventsRegistration) {
	if request == nil {
		return
	}
	h.mu.Lock()
	if request.ctx.Err() != nil {
		h.mu.Unlock()
		request.result <- request.ctx.Err()
		return
	}
	if !h.accepting || request.generation != h.generation || request.visibilityVersion != h.visibilityVersion {
		h.mu.Unlock()
		request.result <- errMyEventsIngressChanged
		return
	}
	state := h.users[request.principal]
	if state == nil {
		if request.memberRooms == nil {
			h.mu.Unlock()
			request.result <- errMyEventsIngressChanged
			return
		}
		fixed, _ := request.ctx.Value(privilegedModeEvaluationKey{}).(privilegedModeEvaluation)
		state = &myEventsUserState{
			selection:       fixed.selection,
			memberRooms:     request.memberRooms,
			visibleRooms:    request.visibleRooms,
			roomSnapshotSeq: request.roomSnapshotSeq,
			subscribers:     make(map[uint64]*myEventsSubscription),
		}
		h.addUserLocked(request.principal, state)
	} else if request.visibleRooms != nil {
		state.visibleRooms = request.visibleRooms
	}
	h.nextID++
	request.sub.id = h.nextID
	state.subscribers[request.sub.id] = request.sub
	h.subscribers[request.sub.id] = request.sub
	h.mu.Unlock()
	request.result <- nil
}

func (h *MyEventsHub) consume(sub *myEventsSubscription, delivery myEventsDelivery) {
	if sub != nil && delivery.bytes > 0 {
		sub.queuedBytes.Add(-delivery.bytes)
	}
}

// handleMessage returns true when projection-safe delivery could not be
// established and every current subscriber must reconnect and catch up.
func (h *MyEventsHub) handleMessage(ctx context.Context, msg *nats.Msg) bool {
	if strings.HasPrefix(msg.Subject, "live.sync.") {
		return h.handlePubSub(ctx, msg)
	}
	if strings.HasPrefix(msg.Subject, evtstream.LiveSubjectRoot) {
		return h.handleLiveEVT(ctx, msg)
	}
	h.model.core.logger.Warn("Unknown live event subject root", "subject", msg.Subject)
	return false
}

func (h *MyEventsHub) handlePubSub(ctx context.Context, msg *nats.Msg) bool {
	h.decoded.Add(1)
	event := new(pubsubv1.PubSubEvent)
	if err := proto.Unmarshal(msg.Data, event); err != nil {
		h.model.core.logger.Warn("Failed to unmarshal live sync event", "subject", msg.Subject, "error", err)
		return false
	}
	delivery, ok := h.model.preparePubSubEvent(msg, event)
	if !ok {
		return false
	}
	if event.GetMessageUiChanged() != nil || event.GetMessageUiInteractionRequested() != nil {
		if !h.hasUIAudience(delivery) || !h.model.prepareUIChange(ctx, &delivery) {
			return false
		}
	}

	// The privacy check reads the authoritative NATS record. Run it once per
	// event, only when a local member other than the sender exists, and
	// without holding h.mu, so that Unsubscribe and other h.mu callers do not
	// wait for the read.
	if delivery.roomID != "" && event.GetUserTyping() != nil {
		if !h.hasTypingAudience(delivery.roomID, event.ActorId) || !h.model.typingSenderVisible(ctx, event.ActorId) {
			return false
		}
	}

	bytes := int64(len(msg.Data))
	h.mu.Lock()
	defer h.mu.Unlock()
	h.forEachPubSubCandidateLocked(delivery, func(principal myEventsPrincipal, state *myEventsUserState) {
		authorized, ok := h.model.filterPreparedPubSubEvent(principal.authorizationContext(ctx, state.selection), principal.userID, state.memberRooms, delivery)
		if ok {
			h.enqueueUserLocked(state, authorized, bytes)
		}
	})
	return false
}

// forEachPubSubCandidateLocked visits the users that can receive a pubsub
// event, as filterPreparedPubSubEvent decides. A room-scoped (typing) event
// goes only to room members, so it visits only the members of the room. A
// user-scoped event goes only to the sessions of the target user.
func (h *MyEventsHub) forEachPubSubCandidateLocked(delivery pubSubDelivery, visit func(myEventsPrincipal, *myEventsUserState)) {
	if delivery.roomID != "" {
		h.forEachRoomMemberLocked(delivery.roomID, visit)
		return
	}
	for principal, state := range h.users {
		if principal.userID == delivery.targetUserID {
			visit(principal, state)
		}
	}
}

// Skip authorization work on replicas without a local recipient. Fan-out
// still checks each session after any projection wait.
func (h *MyEventsHub) hasUIAudience(d pubSubDelivery) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if d.roomID != "" {
		return len(h.roomMembers[d.roomID]) > 0
	}
	for principal := range h.users {
		if principal.userID == d.targetUserID {
			return true
		}
	}
	return false
}

// hasTypingAudience reports whether a local user other than the sender is a
// member of roomID. The fan-out checks membership again for each recipient.
func (h *MyEventsHub) hasTypingAudience(roomID, senderID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for principal := range h.roomMembers[roomID] {
		if principal.userID != senderID {
			return true
		}
	}
	return false
}

// handleLiveEVT authorizes and fans out one live EVT fact. It returns true, so
// that every current subscriber reconnects, when the hub cannot prove that the
// subscribers stay correct: an unknown aggregate, a key-shredding fact, or a
// failed projection wait. Role and permission facts do not close connections;
// the client decides when to rebuild its data.
func (h *MyEventsHub) handleLiveEVT(ctx context.Context, msg *nats.Msg) bool {
	evtSubject := evtstream.SubjectRoot + strings.TrimPrefix(msg.Subject, evtstream.LiveSubjectRoot)
	isRBACSubject := strings.HasPrefix(evtSubject, strings.TrimSuffix(evtstream.RBACSubjectFilter(), ">"))
	if !isRBACSubject {
		eventType := liveEventType(msg.Subject)
		if realtimeEVTRequiresSnapshot(evtSubject, eventType) {
			// These content facts do not yet have a safe public event projection.
			// Reconnect projection clients so the next exact snapshot includes the
			// fact instead of relying only on a racy transient invalidation.
			return true
		}
		_, roomSubject := evtstream.ParseRoomSubject(msg.Subject)
		_, assetSubject := evtstream.ParseAssetSubject(msg.Subject)
		_, userSubject := evtstream.ParseUserSubject(msg.Subject)
		_, groupSubject := evtstream.ParseGroupSubject(msg.Subject)
		layoutSubject := strings.HasPrefix(evtSubject, strings.TrimSuffix(evtstream.LayoutSubjectFilter(), ">"))
		configSubjectID, configSubject := liveEVTConfigSubjectID(evtSubject)
		serverConfigSubject := configSubject && configSubjectID == evtstream.ConfigSingletonID
		if roomSubject && isKnownPrivateLiveEVTRoomEventType(eventType) {
			h.prefiltered.Add(1)
			return false
		}
		if assetSubject && isKnownPrivateLiveEVTAssetEventType(eventType) {
			h.prefiltered.Add(1)
			return false
		}
		if serverConfigSubject && !isDeliverableLiveEVTServerConfigEventType(eventType) {
			h.prefiltered.Add(1)
			return false
		}
		if configSubject && !serverConfigSubject && !isDeliverableLiveEVTUserConfigEventType(eventType) {
			h.prefiltered.Add(1)
			return false
		}
		if !roomSubject && !assetSubject && !userSubject && !groupSubject && !layoutSubject && !configSubject {
			if isKnownNonRealtimeEVTSubject(evtSubject) {
				h.prefiltered.Add(1)
				return false
			}
			// A newer server can introduce an aggregate that contributes to the
			// exact snapshot. An older replica cannot classify that fact safely.
			return true
		}
	}

	seq := liveEVTMsgSeq(msg)
	if seq == 0 {
		h.model.core.logger.Warn("Deliverable live EVT message missing stream sequence", "subject", msg.Subject, "sequence", msg.Header.Get(nats.JSSequence))
		return true
	}

	if isRBACSubject {
		waitCtx, cancel := context.WithTimeout(ctx, liveEVTProjectionWaitTimeout)
		defer cancel()
		if err := h.model.core.rbacModel.waitFor(waitCtx, events.SubjectPosition(evtstream.RBACSubjectFilter(), seq)); err != nil {
			h.model.core.logger.Warn("Live EVT RBAC projection readiness failed", "subject", msg.Subject, "sequence", seq, "error", err)
			return true
		}
		if err := h.refreshMemberRooms(waitCtx); err != nil {
			h.model.core.logger.Warn("Live EVT room visibility refresh failed", "subject", msg.Subject, "sequence", seq, "error", err)
			return true
		}
		var event evtv1.Event
		if err := evtstream.DecodeEvent(msg.Data, &event); err != nil {
			h.model.core.logger.Warn("Failed to unmarshal live RBAC event", "subject", msg.Subject, "error", err)
			return true
		}
		// The protocol mapper emits public role events and viewer-only permission
		// events without exposing private permission scopes or decisions.
		h.fanoutAll(NewEVTEventEnvelopeWithDeliverySeq(&event, seq), int64(len(msg.Data)))
		return false
	}

	eventType := liveEventType(msg.Subject)
	roomID, roomSubject := evtstream.ParseRoomSubject(msg.Subject)
	_, assetSubject := evtstream.ParseAssetSubject(msg.Subject)
	userID, userSubject := evtstream.ParseUserSubject(msg.Subject)
	configSubjectID, configSubject := liveEVTConfigSubjectID(evtSubject)
	serverConfigSubject := configSubject && configSubjectID == evtstream.ConfigSingletonID
	_, groupSubject := evtstream.ParseGroupSubject(msg.Subject)
	layoutSubject := strings.HasPrefix(evtSubject, strings.TrimSuffix(evtstream.LayoutSubjectFilter(), ">"))

	h.decoded.Add(1)
	var event evtv1.Event
	if err := evtstream.DecodeEvent(msg.Data, &event); err != nil {
		h.model.core.logger.Warn("Failed to unmarshal live event", "subject", msg.Subject, "error", err)
		return true
	}
	if payloadType := evtstream.EventTypeOf(&event); payloadType != eventType {
		h.model.core.logger.Warn("Live EVT subject and payload types disagree", "subject", msg.Subject, "subject_type", eventType, "payload_type", payloadType)
		return true
	}
	bytes := int64(len(msg.Data))
	if groupSubject || layoutSubject {
		waitCtx, cancel := context.WithTimeout(ctx, liveEVTProjectionWaitTimeout)
		defer cancel()
		if err := h.model.core.roomModel.waitForGroupLayout(waitCtx, events.SubjectPosition(evtSubject, seq)); err != nil {
			h.model.core.logger.Warn("Live EVT room-group projection readiness failed", "subject", msg.Subject, "sequence", seq, "error", err)
			return true
		}
		// Moving a universal room can change effective membership without
		// a join or leave. Replace the index before the next room event.
		if event.GetRoomAddedToGroup() != nil || event.GetRoomRemovedFromGroup() != nil {
			if err := h.refreshMemberRooms(waitCtx); err != nil {
				h.model.core.logger.Warn("Live room move visibility refresh failed", "sequence", seq, "error", err)
				return true
			}
		}
		h.fanoutAll(NewEVTEventEnvelopeWithDeliverySeq(&event, seq), bytes)
		return false
	}
	if configSubject {
		if serverConfigSubject {
			if !isDeliverableLiveEVTServerConfigEvent(&event) {
				return true
			}
		} else if !isDeliverableLiveEVTUserConfigEvent(&event) || userIDOfUserConfigEvent(&event) != configSubjectID {
			return true
		}
		waitCtx, cancel := context.WithTimeout(ctx, liveEVTProjectionWaitTimeout)
		defer cancel()
		if err := h.model.core.configModel.waitFor(waitCtx, events.SubjectPosition(evtSubject, seq)); err != nil {
			h.model.core.logger.Warn("Live EVT config projection readiness failed", "subject", msg.Subject, "sequence", seq, "error", err)
			return true
		}
		h.fanoutAll(NewEVTEventEnvelopeWithDeliverySeq(&event, seq), bytes)
		return false
	}

	if roomSubject {
		if !isDeliverableLiveEVTRoomEvent(&event) {
			return false
		}
		waitCtx, cancel := context.WithTimeout(ctx, liveEVTProjectionWaitTimeout)
		defer cancel()
		if err := h.model.waitForLiveEVTRoomEvent(waitCtx, evtSubject, &event, seq); err != nil {
			h.model.core.logger.Warn("Live EVT projection readiness failed", "subject", msg.Subject, "sequence", seq, "error", err)
			return true
		}
		h.fanoutReadyRoomEvent(ctx, roomID, &event, seq, bytes)
		return false
	}

	if assetSubject {
		if !isDeliverableLiveEVTAssetEvent(&event) {
			return false
		}
		waitCtx, cancel := context.WithTimeout(ctx, liveEVTProjectionWaitTimeout)
		defer cancel()
		if err := h.model.waitForLiveEVTAssetEvent(waitCtx, evtSubject, &event, seq); err != nil {
			h.model.core.logger.Warn("Live EVT asset projection readiness failed", "subject", msg.Subject, "sequence", seq, "error", err)
			return true
		}
		assetID := assetIDOfLifecycleEvent(&event)
		assetRoomID, ok := h.model.core.assetModel.AssetRoomID(assetID)
		if ok {
			h.fanoutReadyAssetEvent(assetRoomID, &event, seq, bytes)
		}
		return false
	}

	if !isDeliverableLiveEVTUserEvent(&event) {
		return false
	}
	if !userSubject || userIDOfUserEvent(&event) != userID {
		h.model.core.logger.Warn("Live EVT user subject and payload IDs disagree", "subject", msg.Subject)
		return true
	}
	waitCtx, cancel := context.WithTimeout(ctx, liveEVTProjectionWaitTimeout)
	defer cancel()
	if err := h.model.waitForLiveEVTUserEvent(waitCtx, evtSubject, seq); err != nil {
		h.model.core.logger.Warn("Live EVT user projection readiness failed", "subject", msg.Subject, "sequence", seq, "error", err)
		return true
	}
	if event.GetUserServerPreferencesChanged() != nil {
		if err := h.model.core.configModel.waitFor(waitCtx, events.SubjectPosition(evtSubject, seq)); err != nil {
			h.model.core.logger.Warn("Live EVT legacy preference projection readiness failed", "subject", msg.Subject, "sequence", seq, "error", err)
			return true
		}
	}
	// A key-shredding request is delivered like other user facts. The public
	// mapper reports it as an account deletion, and each client discards the
	// content of that user. The hub does not close sessions for it: one account
	// deletion must not make every client of the server synchronize again.
	// Clients read their loaded timelines again after this event. The wait for
	// the Users projection above covers that: the room timeline and threads are
	// components of the same Server Content View projector, which applies one
	// fact to all its components together. This replica thus returns the
	// tombstones before the event leaves.
	h.fanoutAll(NewEVTEventEnvelopeWithDeliverySeq(&event, seq), bytes)
	return false
}

func realtimeEVTRequiresSnapshot(subject, eventType string) bool {
	parts := strings.Split(subject, ".")
	if len(parts) < 2 || parts[0] != strings.TrimSuffix(evtstream.SubjectRoot, ".") {
		return false
	}
	switch parts[1] {
	case evtstream.AggregateGroup, evtstream.AggregateLayout:
		return false
	case evtstream.AggregateConfig:
		return len(parts) == 4 && parts[2] == evtstream.ConfigSingletonID &&
			!isDeliverableLiveEVTServerConfigEventType(eventType) &&
			!isKnownNonSnapshotServerConfigEventType(eventType)
	default:
		return false
	}
}

// isKnownNonSnapshotServerConfigEventType reports server configuration facts
// that do not contribute to the realtime snapshot resource families. These
// facts do not disconnect a new stream if their live republish arrives
// after the originating mutation returns.
func isKnownNonSnapshotServerConfigEventType(eventType string) bool {
	switch eventType {
	case evtstream.EventServerBlockedUsernamesChanged,
		evtstream.EventServerRegistrationAdmissionChanged,
		evtstream.EventServerNeighborCreated,
		evtstream.EventServerNeighborOriginChanged,
		evtstream.EventServerNeighborTestimonialChanged,
		evtstream.EventServerNeighborDeleted:
		return true
	default:
		return false
	}
}

func liveEVTConfigSubjectID(subject string) (string, bool) {
	parts := strings.Split(subject, ".")
	if len(parts) != 4 || parts[0] != "evt" || parts[1] != evtstream.AggregateConfig || parts[2] == "" || parts[3] == "" {
		return "", false
	}
	return parts[2], true
}

// isKnownPrivateLiveEVTRoomEventType reports room facts that this server
// understands but intentionally excludes from the public realtime catalogue.
// The live hub can skip these facts before it decodes potentially large stored
// payloads. An unrecognized type is decoded and fails closed to a snapshot.
func isKnownPrivateLiveEVTRoomEventType(eventType string) bool {
	switch eventType {
	case evtstream.EventMessageBody,
		evtstream.EventRoomMemberAdded,
		evtstream.EventRoomMemberBanned,
		evtstream.EventAssetCreated,
		evtstream.EventAssetAttached:
		return true
	default:
		return false
	}
}

func isKnownPrivateLiveEVTAssetEventType(eventType string) bool {
	switch eventType {
	case evtstream.EventAssetCreated, evtstream.EventAssetAttached:
		return true
	default:
		return false
	}
}

// isKnownNonRealtimeEVTSubject reports durable namespaces that do not
// contribute to the public snapshot or event projection. Unknown namespaces
// fail closed because a mixed-version replica cannot know their state impact.
func isKnownNonRealtimeEVTSubject(subject string) bool {
	parts := strings.Split(subject, ".")
	if len(parts) != 4 || parts[0] != strings.TrimSuffix(evtstream.SubjectRoot, ".") {
		return false
	}
	switch parts[1] {
	case evtstream.AggregateAuthorization,
		evtstream.AggregateAuth,
		evtstream.AggregateInvitation,
		evtstream.AggregateOAuthClient:
		return true
	case evtstream.AggregateConfig:
		return parts[2] != evtstream.ConfigSingletonID
	default:
		return false
	}
}

type roomProjectionFanoutCandidate struct {
	principal  myEventsPrincipal
	state      *myEventsUserState
	wasVisible bool
	visible    bool
	err        error
}

func (h *MyEventsHub) fanoutReadyRoomEvent(ctx context.Context, roomID string, event *evtv1.Event, seq uint64, bytes int64) {
	// Every recipient gets the same envelope, so that per-event work on it,
	// such as the realtime mapping, runs once for all users.
	envelope := NewEVTEventEnvelopeWithDeliverySeq(event, seq)
	h.mu.Lock()
	if eventChangesRoomVisibility(event) {
		h.visibilityVersion++
	}
	if !eventChangesRoomVisibility(event) && !isRoomDirectoryProjectionEvent(event) {
		// Fast path. This event cannot change memberRooms, is not an
		// invitation, and does not use the visibleRooms candidate path, so
		// filterReadyEVTRoomSubjectEvent rejects every non-member. Visit only
		// the members of the room.
		h.forEachRoomMemberLocked(roomID, func(principal myEventsPrincipal, state *myEventsUserState) {
			if seq <= state.roomSnapshotSeq {
				return
			}
			if h.model.filterReadyEVTRoomSubjectEvent(principal.authorizationContext(context.Background(), state.selection), principal.userID, state.memberRooms, roomID, event, seq) {
				h.enqueueUserLocked(state, envelope, bytes)
			}
		})
		h.mu.Unlock()
		return
	}
	candidates := make([]roomProjectionFanoutCandidate, 0, len(h.users))
	for principal, state := range h.users {
		if seq <= state.roomSnapshotSeq {
			continue
		}
		ok := h.model.filterReadyEVTRoomSubjectEvent(principal.authorizationContext(context.Background(), state.selection), principal.userID, state.memberRooms, roomID, event, seq)
		// The filter can add or remove roomID in state.memberRooms.
		h.syncRoomMemberLocked(principal, state, roomID)
		projectionVisibilityChange := eventChangesUserRoomVisibility(event, principal.userID)
		if !isRoomDirectoryProjectionEvent(event) && !projectionVisibilityChange {
			if ok {
				h.enqueueUserLocked(state, envelope, bytes)
			}
			continue
		}

		if state.visibleRooms == nil {
			continue
		}
		_, wasVisible := state.visibleRooms[roomID]
		candidates = append(candidates, roomProjectionFanoutCandidate{
			principal: principal, state: state, wasVisible: wasVisible,
		})
	}
	h.mu.Unlock()

	visibilityCtx, cancel := context.WithTimeout(ctx, liveEVTProjectionWaitTimeout)
	defer cancel()
	g, visibilityCtx := errgroup.WithContext(visibilityCtx)
	g.SetLimit(myEventsVisibilityWorkers)
	for i := range candidates {
		g.Go(func() error {
			principal := candidates[i].principal
			candidates[i].visible, candidates[i].err = h.canSeeProjectionRoom(principal.authorizationContext(visibilityCtx, candidates[i].state.selection), principal.userID, roomID, event)
			return nil
		})
	}
	_ = g.Wait()

	h.mu.Lock()
	defer h.mu.Unlock()
	for _, candidate := range candidates {
		state := h.users[candidate.principal]
		if state == nil || state != candidate.state || state.visibleRooms == nil {
			continue
		}
		switch {
		case candidate.visible:
			state.visibleRooms[roomID] = struct{}{}
		case candidate.err == nil || errors.Is(candidate.err, ErrNotFound) || errors.Is(candidate.err, ErrPermissionDenied):
			if !candidate.wasVisible {
				continue
			}
			delete(state.visibleRooms, roomID)
		default:
			// An uncertain visibility decision must never disclose a room fact.
			// Reconnect this user's sessions rather than risk disclosing a room.
			for _, sub := range state.subscribers {
				h.removeSubscriberLocked(sub)
			}
			continue
		}

		for _, sub := range state.subscribers {
			h.enqueueSubscriberLocked(sub, envelope, bytes)
		}
	}
}

func (h *MyEventsHub) canSeeProjectionRoom(ctx context.Context, userID, roomID string, event *evtv1.Event) (bool, error) {
	if event.GetRoomDeleted() != nil || event.GetRoomArchived() != nil {
		return false, nil
	}
	room, err := h.model.core.FindRoomByID(ctx, roomID)
	if err != nil {
		return false, err
	}
	if room.GetArchived() {
		return false, nil
	}
	kind := KindOfRoom(room)
	if kind == KindDM {
		return h.model.core.RoomMembershipExists(ctx, kind, userID, roomID)
	}
	return h.model.core.roomDirectoryReads.canSeeRoom(ctx, userID, kind, roomID)
}

func (h *MyEventsHub) fanoutReadyAssetEvent(roomID string, event *evtv1.Event, seq uint64, bytes int64) {
	envelope := NewEVTEventEnvelopeWithDeliverySeq(event, seq)
	h.mu.Lock()
	defer h.mu.Unlock()
	// The asset filter rejects every non-member of roomID.
	h.forEachRoomMemberLocked(roomID, func(principal myEventsPrincipal, state *myEventsUserState) {
		if h.model.filterReadyEVTAssetSubjectEvent(principal.authorizationContext(context.Background(), state.selection), principal.userID, state.memberRooms, roomID, event, seq) {
			h.enqueueUserLocked(state, envelope, bytes)
		}
	})
}

func (h *MyEventsHub) fanoutAll(event EventEnvelope, bytes int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, state := range h.users {
		h.enqueueUserLocked(state, event, bytes)
	}
}

func (h *MyEventsHub) enqueueUserLocked(state *myEventsUserState, event EventEnvelope, bytes int64) {
	for _, sub := range state.subscribers {
		h.enqueueSubscriberLocked(sub, event, bytes)
	}
}

func (h *MyEventsHub) enqueueSubscriberLocked(sub *myEventsSubscription, event EventEnvelope, bytes int64) {
	queuedBytes := sub.queuedBytes.Load()
	if queuedBytes+bytes > myEventsSubscriberByteLimit {
		h.model.slowDisconnects.Add(1)
		h.model.core.logger.Warn("Slow myEvents subscriber exceeded byte limit - tearing down", "user_id", sub.principal.userID, "queued_bytes", queuedBytes, "event_bytes", bytes)
		h.removeSubscriberLocked(sub)
		return
	}
	delivery := myEventsDelivery{event: event, bytes: bytes}
	sub.queuedBytes.Add(bytes)
	select {
	case sub.ch <- delivery:
	default:
		sub.queuedBytes.Add(-bytes)
		h.model.slowDisconnects.Add(1)
		h.model.core.logger.Warn("Slow myEvents subscriber filled event queue - tearing down", "user_id", sub.principal.userID, "queued_bytes", sub.queuedBytes.Load())
		h.removeSubscriberLocked(sub)
	}
}

func (h *MyEventsHub) refreshMemberRooms(ctx context.Context) error {
	h.mu.Lock()
	principals := make([]myEventsPrincipal, 0, len(h.users))
	selections := make([]readmodel.PrivilegedSelection, 0, len(h.users))
	for principal, state := range h.users {
		selections = append(selections, state.selection)
		principals = append(principals, principal)
	}
	h.mu.Unlock()

	refreshed := make([]map[string]struct{}, len(principals))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(myEventsVisibilityWorkers)
	for i, principal := range principals {
		g.Go(func() error {
			rooms := make(map[string]struct{})
			if err := h.model.populateMemberRoomsCache(principal.authorizationContext(gctx, selections[i]), principal.userID, rooms); err != nil {
				return err
			}
			refreshed[i] = rooms
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}

	h.mu.Lock()
	for i, principal := range principals {
		if state := h.users[principal]; state != nil {
			h.setMemberRoomsLocked(principal, state, refreshed[i])
		}
	}
	h.visibilityVersion++
	h.mu.Unlock()
	return nil
}

// captureVisibilitySnapshot returns a membership snapshot tied to a stable
// authoritative EVT tail. A second tail read detects facts committed while the
// projections were being read; callers retry until the read is stable.
func (h *MyEventsHub) captureVisibilitySnapshot(ctx context.Context, userID string) (map[string]struct{}, uint64, error) {
	for {
		roomSeqs, roomTail, err := h.roomVisibilityTails(ctx)
		if err != nil {
			return nil, 0, err
		}
		rbacPos, err := h.model.core.EventPublisher.LastSubjectPosition(ctx, evtstream.RBACSubjectFilter())
		if err != nil {
			return nil, 0, fmt.Errorf("read RBAC visibility tail: %w", err)
		}
		groupPos, err := h.model.core.EventPublisher.LastSubjectPosition(ctx, evtstream.GroupSubjectFilter())
		if err != nil {
			return nil, 0, fmt.Errorf("read group visibility tail: %w", err)
		}
		if !groupPos.IsZero() {
			if err := h.model.core.roomModel.waitForGroupLayout(ctx, groupPos); err != nil {
				return nil, 0, fmt.Errorf("wait for group visibility snapshot: %w", err)
			}
		}
		if roomTail > 0 {
			if err := h.model.core.roomModel.waitForDirectory(ctx, events.SubjectPosition(evtstream.RoomSubjectFilter(), roomTail)); err != nil {
				return nil, 0, fmt.Errorf("wait for room visibility snapshot: %w", err)
			}
		}
		if !rbacPos.IsZero() {
			if err := h.model.core.rbacModel.waitFor(ctx, rbacPos); err != nil {
				return nil, 0, fmt.Errorf("wait for RBAC visibility snapshot: %w", err)
			}
		}

		memberRooms := make(map[string]struct{})
		if err := h.model.populateMemberRoomsCache(ctx, userID, memberRooms); err != nil {
			return nil, 0, err
		}

		verifiedRoomSeqs, verifiedRoomTail, err := h.roomVisibilityTails(ctx)
		if err != nil {
			return nil, 0, err
		}
		rbacTail, err := h.model.core.EventPublisher.LastSubjectSeq(ctx, evtstream.RBACSubjectFilter())
		if err != nil {
			return nil, 0, fmt.Errorf("verify RBAC visibility tail: %w", err)
		}
		groupTail, err := h.model.core.EventPublisher.LastSubjectSeq(ctx, evtstream.GroupSubjectFilter())
		if err != nil {
			return nil, 0, fmt.Errorf("verify group visibility tail: %w", err)
		}
		if roomSeqs == verifiedRoomSeqs && rbacTail == rbacPos.Seq && groupTail == groupPos.Seq {
			return memberRooms, verifiedRoomTail, nil
		}
	}
}

func (h *MyEventsHub) captureVisibleRooms(ctx context.Context, userID string) (map[string]struct{}, error) {
	rooms, err := h.model.core.RoomDirectoryReads().ListRooms(ctx, userID, RoomDirectoryListOptions{
		IncludeChannels: true,
		IncludeDMs:      true,
		IncludeEmptyDMs: true,
	})
	if err != nil {
		return nil, fmt.Errorf("capture visible rooms: %w", err)
	}
	visibleRooms := make(map[string]struct{}, len(rooms))
	for _, room := range rooms {
		if room != nil && room.Room != nil {
			visibleRooms[room.Room.Id] = struct{}{}
		}
	}
	return visibleRooms, nil
}

type roomVisibilitySeqs [12]uint64

func (h *MyEventsHub) roomVisibilityTails(ctx context.Context) (roomVisibilitySeqs, uint64, error) {
	filters := [...]string{
		evtstream.RoomEventTypeFilter(evtstream.EventRoomCreated),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomDeleted),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomUniversalChanged),
		evtstream.RoomEventTypeFilter(evtstream.EventUserJoinedRoom),
		evtstream.RoomEventTypeFilter(evtstream.EventUserLeftRoom),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomMemberAdded),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomMemberRemoved),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomMemberBanned),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomMemberUnbanned),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomInvitationCreated),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomInvitationAccepted),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomInvitationDeclined),
	}
	var seqs roomVisibilitySeqs
	var tail uint64
	for i, filter := range filters {
		seq, err := h.model.core.EventPublisher.LastSubjectSeq(ctx, filter)
		if err != nil {
			return roomVisibilitySeqs{}, 0, fmt.Errorf("read room visibility tail for %s: %w", filter, err)
		}
		seqs[i] = seq
		if seq > tail {
			tail = seq
		}
	}
	return seqs, tail, nil
}

func (h *MyEventsHub) beginGeneration() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.generation++
	h.accepting = true
	h.signalStateChangedLocked()
}

func (h *MyEventsHub) quarantine(reason string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.accepting = false
	h.signalStateChangedLocked()
	if len(h.subscribers) > 0 {
		h.model.core.logger.Warn("Closing all myEvents subscribers", "reason", reason, "subscribers", len(h.subscribers))
	}
	for _, sub := range h.subscribers {
		close(sub.done)
		close(sub.ch)
	}
	h.subscribers = make(map[uint64]*myEventsSubscription)
	h.users = make(map[myEventsPrincipal]*myEventsUserState)
	h.roomMembers = make(map[string]map[myEventsPrincipal]struct{})
}

func (h *MyEventsHub) signalStateChangedLocked() {
	close(h.stateChanged)
	h.stateChanged = make(chan struct{})
}

func (h *MyEventsHub) removeSubscriberLocked(sub *myEventsSubscription) {
	if _, ok := h.subscribers[sub.id]; !ok {
		return
	}
	delete(h.subscribers, sub.id)
	if state := h.users[sub.principal]; state != nil {
		delete(state.subscribers, sub.id)
		if len(state.subscribers) == 0 {
			h.removeUserLocked(sub.principal, state)
		}
	}
	close(sub.done)
	close(sub.ch)
}

// addUserLocked adds the state of a principal and indexes its memberRooms.
func (h *MyEventsHub) addUserLocked(principal myEventsPrincipal, state *myEventsUserState) {
	h.users[principal] = state
	for roomID := range state.memberRooms {
		h.indexRoomMemberLocked(principal, roomID)
	}
}

// removeUserLocked removes the state of a principal and its index entries.
func (h *MyEventsHub) removeUserLocked(principal myEventsPrincipal, state *myEventsUserState) {
	delete(h.users, principal)
	for roomID := range state.memberRooms {
		h.unindexRoomMemberLocked(principal, roomID)
	}
}

// setMemberRoomsLocked replaces the memberRooms of a registered principal.
func (h *MyEventsHub) setMemberRoomsLocked(principal myEventsPrincipal, state *myEventsUserState, memberRooms map[string]struct{}) {
	for roomID := range state.memberRooms {
		h.unindexRoomMemberLocked(principal, roomID)
	}
	state.memberRooms = memberRooms
	for roomID := range memberRooms {
		h.indexRoomMemberLocked(principal, roomID)
	}
}

// syncRoomMemberLocked updates the index for one room after code outside the
// hub, such as filterReadyEVTRoomSubjectEvent, changed state.memberRooms.
func (h *MyEventsHub) syncRoomMemberLocked(principal myEventsPrincipal, state *myEventsUserState, roomID string) {
	if _, ok := state.memberRooms[roomID]; ok {
		h.indexRoomMemberLocked(principal, roomID)
	} else {
		h.unindexRoomMemberLocked(principal, roomID)
	}
}

func (h *MyEventsHub) indexRoomMemberLocked(principal myEventsPrincipal, roomID string) {
	members := h.roomMembers[roomID]
	if members == nil {
		members = make(map[myEventsPrincipal]struct{})
		h.roomMembers[roomID] = members
	}
	members[principal] = struct{}{}
}

func (h *MyEventsHub) unindexRoomMemberLocked(principal myEventsPrincipal, roomID string) {
	members := h.roomMembers[roomID]
	delete(members, principal)
	if len(members) == 0 {
		delete(h.roomMembers, roomID)
	}
}

// forEachRoomMemberLocked visits the registered users whose memberRooms
// contain roomID. visit can remove users, for example through a slow-consumer
// disconnect; Go map iteration does not visit removed entries.
func (h *MyEventsHub) forEachRoomMemberLocked(roomID string, visit func(myEventsPrincipal, *myEventsUserState)) {
	for principal := range h.roomMembers[roomID] {
		if state := h.users[principal]; state != nil {
			visit(principal, state)
		}
	}
}

func liveEventType(subject string) string {
	if i := strings.LastIndexByte(subject, '.'); i >= 0 && i < len(subject)-1 {
		return subject[i+1:]
	}
	return ""
}

func eventChangesRoomVisibility(event *evtv1.Event) bool {
	if event == nil {
		return false
	}
	switch event.Event.(type) {
	case *evtv1.Event_RoomInvitationCreated, *evtv1.Event_RoomInvitationAccepted, *evtv1.Event_RoomInvitationDeclined, *evtv1.Event_RoomCreated,
		*evtv1.Event_RoomDeleted,
		*evtv1.Event_RoomArchived,
		*evtv1.Event_RoomUnarchived,
		*evtv1.Event_RoomUniversalChanged,
		*evtv1.Event_UserJoinedRoom,
		*evtv1.Event_UserLeftRoom,
		*evtv1.Event_RoomMemberAdded,
		*evtv1.Event_RoomMemberRemoved,
		*evtv1.Event_RoomMemberBanned,
		*evtv1.Event_RoomMemberUnbanned:
		return true
	default:
		return false
	}
}

func eventChangesUserRoomVisibility(event *evtv1.Event, userID string) bool {
	if event == nil {
		return false
	}
	if _, recipient, ok := roomInvitationParticipants(event); ok {
		return recipient == userID
	}
	switch payload := event.Event.(type) {
	case *evtv1.Event_RoomCreated,
		*evtv1.Event_RoomDeleted,
		*evtv1.Event_RoomArchived,
		*evtv1.Event_RoomUnarchived,
		*evtv1.Event_RoomUniversalChanged:
		return true
	case *evtv1.Event_UserJoinedRoom, *evtv1.Event_UserLeftRoom:
		return event.GetActorId() == userID
	case *evtv1.Event_RoomMemberAdded:
		return payload.RoomMemberAdded.GetUserId() == userID
	case *evtv1.Event_RoomMemberRemoved:
		return payload.RoomMemberRemoved.GetUserId() == userID
	case *evtv1.Event_RoomMemberBanned:
		return payload.RoomMemberBanned.GetUserId() == userID
	case *evtv1.Event_RoomMemberUnbanned:
		return payload.RoomMemberUnbanned.GetUserId() == userID
	default:
		return false
	}
}

func isRoomDirectoryProjectionEvent(event *evtv1.Event) bool {
	if event == nil {
		return false
	}
	switch event.Event.(type) {
	case *evtv1.Event_RoomCreated,
		*evtv1.Event_RoomUpdated,
		*evtv1.Event_RoomDeleted,
		*evtv1.Event_RoomArchived,
		*evtv1.Event_RoomUnarchived,
		*evtv1.Event_RoomUniversalChanged,
		*evtv1.Event_RoomSlowModeChanged,
		*evtv1.Event_RoomThreadingModeChanged,
		*evtv1.Event_RoomFormatChanged,
		*evtv1.Event_RoomDefaultChanged,
		*evtv1.Event_RoomMembershipEventsVisibilityChanged:
		return true
	default:
		return false
	}
}
