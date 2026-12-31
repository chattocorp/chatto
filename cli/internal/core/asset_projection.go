package core

import (
	"iter"
	"slices"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/events/memsize"
	"github.com/chattocorp/chatto/pkg/events/table"
	"google.golang.org/protobuf/proto"
)

// AssetProjection owns durable asset lifecycle and message-ownership state.
// New lifecycle writes live under evt.asset.{assetId}.*, including the
// exclusive message attachment. Message bodies remain a first-reference
// fallback for histories written before attachment events existed. The projection also
// consumes legacy evt.room.*.asset_* lanes so beta histories replay.
type AssetProjection struct {
	events.MemoryProjection
	replayGuard    projectionReplayGuard
	assetCreations map[string]*evtv1.AssetCreatedEvent
	// pendingUploads contains only declarations with an expiry and no
	// message owner. Rebuild it on restore from the two authoritative maps.
	pendingUploads map[string]struct{}
	// Child lists are separate snapshot state. Deleting a parent clears
	// its list but leaves its children declared. Deleting the last child
	// leaves an empty list that must still appear in the snapshot.
	assetChildren           map[string][]string
	videoManifests          map[string]*VideoAttachmentManifest
	deletedAssets           map[string]string // A tombstone can have an empty room ID.
	messageOwners           assetOwners
	publicLinkPreviewAssets map[string]struct{}
}

type assetOwner struct {
	assetID, messageEventID string
	room                    roomHandle
	author                  userHandle
}

// The first attachment wins, including a legacy message body. Deleting
// the asset never removes its owner or its entry in the author index.
type assetOwners struct {
	rooms    projectionIDTable[roomIDKind]
	authors  projectionIDTable[userIDKind]
	rows     *table.Table[string, assetOwner]
	byAuthor *table.Index[userHandle, assetOwner]
}

func newAssetOwners() assetOwners {
	rows := table.New(func(o assetOwner) string { return o.assetID })
	return assetOwners{
		rows:     rows,
		byAuthor: table.NewIndex(rows, func(o assetOwner) (userHandle, bool) { return o.author, o.author != 0 }),
	}
}

// Apply and snapshot restore must agree on which uploads can expire.
func (o *assetOwners) isPendingUpload(creation *evtv1.AssetCreatedEvent) bool {
	if creation.GetPendingExpiresAt() == nil {
		return false
	}
	_, owned := o.rows.Get(creation.GetAsset().GetId())
	return !owned
}

func (o *assetOwners) insert(assetID, roomID, messageEventID, authorID string) bool {
	if _, exists := o.rows.Get(assetID); exists {
		return false
	}
	return o.rows.Insert(assetOwner{
		assetID:        assetID,
		messageEventID: messageEventID,
		room:           o.rooms.Intern(roomID),
		author:         o.authors.Intern(authorID),
	})
}

// AssetState is one detached, generation-consistent view of projected asset
// lifecycle state. Callers cannot observe a declaration from one projection
// generation and room or processing state from another.
type AssetState struct {
	// Creation is the current declaration, or nil after deletion.
	Creation *evtv1.AssetCreatedEvent
	// RoomID remains available for a projected tombstone.
	RoomID string
	// VideoManifest is the current processing state, if processing started.
	VideoManifest *VideoAttachmentManifest
	// Deleted reports whether the latest lifecycle fact is a tombstone.
	Deleted bool
	// PublicLinkPreview reports a positive durable public-preview reference.
	PublicLinkPreview bool
}

func NewAssetProjection() *AssetProjection {
	return &AssetProjection{
		replayGuard:             newProjectionReplayGuard(),
		assetCreations:          make(map[string]*evtv1.AssetCreatedEvent),
		pendingUploads:          make(map[string]struct{}),
		assetChildren:           make(map[string][]string),
		videoManifests:          make(map[string]*VideoAttachmentManifest),
		deletedAssets:           make(map[string]string),
		messageOwners:           newAssetOwners(),
		publicLinkPreviewAssets: make(map[string]struct{}),
	}
}

func (p *AssetProjection) Subjects() []string {
	return []string{
		evtstream.AssetSubjectFilter(),
		evtstream.RoomEventTypeFilter(evtstream.EventAssetCreated),
		evtstream.RoomEventTypeFilter(evtstream.EventAssetProcessingStarted),
		evtstream.RoomEventTypeFilter(evtstream.EventAssetProcessingSucceeded),
		evtstream.RoomEventTypeFilter(evtstream.EventAssetProcessingFailed),
		evtstream.RoomEventTypeFilter(evtstream.EventAssetDeleted),
		evtstream.RoomEventTypeFilter(evtstream.EventMessageBody),
	}
}

// ReplaySubjects uses one stream-wide physical filter for the projection's
// canonical, legacy, and message-body lanes. Projector filters unrelated
// subjects before decoding them.
func (p *AssetProjection) ReplaySubjects() []string {
	return []string{evtstream.EventSubjectFilter()}
}

func (p *AssetProjection) Apply(event *evtv1.Event, seq uint64) error {
	if event == nil || (event.GetMessageBody() == nil && !isAssetLifecycleEvent(event)) {
		return nil
	}
	p.Lock()
	defer p.Unlock()

	if p.replayGuard.seenOrMark(event, seq) {
		return nil
	}

	if bodyEvent := event.GetMessageBody(); bodyEvent != nil {
		body := bodyEvent.GetBody()
		if body != nil && body.GetBodyEventId() != "" && body.GetBodyEventId() != event.GetId() {
			return nil
		}
		p.rememberMessageBodyAssetsLocked(bodyEvent.GetRoomId(), bodyEvent.GetEventId(), body, event.GetActorId())
		return nil
	}

	switch ev := event.GetEvent().(type) {
	case *evtv1.Event_AssetCreated:
		assetID := ev.AssetCreated.GetAsset().GetId()
		if assetID != "" {
			p.assetCreations[assetID] = proto.Clone(ev.AssetCreated).(*evtv1.AssetCreatedEvent)
			delete(p.deletedAssets, assetID)
			if p.messageOwners.isPendingUpload(ev.AssetCreated) {
				p.pendingUploads[assetID] = struct{}{}
			} else {
				delete(p.pendingUploads, assetID)
			}
			if parentID := ev.AssetCreated.GetParentAssetId(); parentID != "" && !slices.Contains(p.assetChildren[parentID], assetID) {
				p.assetChildren[parentID] = append(p.assetChildren[parentID], assetID)
			}
		}
	case *evtv1.Event_AssetAttached:
		attached := ev.AssetAttached
		assetID := attached.GetAssetId()
		if assetID != "" {
			p.recordMessageOwnerLocked(assetID, attached.GetRoomId(), attached.GetMessageEventId(), attached.GetUserId())
		}
	case *evtv1.Event_AssetProcessingStarted:
		assetID := ev.AssetProcessingStarted.GetAssetId()
		if assetID != "" {
			if _, deleted := p.deletedAssets[assetID]; deleted {
				return nil
			}
			if manifest := p.videoManifests[assetID]; manifest != nil && (manifest.Succeeded != nil || manifest.Failed != nil) {
				return nil
			}
			p.videoManifests[assetID] = &VideoAttachmentManifest{
				Started: proto.Clone(ev.AssetProcessingStarted).(*evtv1.AssetProcessingStartedEvent),
			}
		}
	case *evtv1.Event_AssetProcessingSucceeded:
		assetID := ev.AssetProcessingSucceeded.GetAssetId()
		if assetID != "" {
			if _, deleted := p.deletedAssets[assetID]; deleted {
				return nil
			}
			manifest := p.videoManifests[assetID]
			if manifest == nil {
				manifest = &VideoAttachmentManifest{}
			}
			if manifest.Succeeded != nil || manifest.Failed != nil {
				return nil
			}
			manifest.Succeeded = proto.Clone(ev.AssetProcessingSucceeded).(*evtv1.AssetProcessingSucceededEvent)
			manifest.Failed = nil
			p.videoManifests[assetID] = manifest
		}
	case *evtv1.Event_AssetProcessingFailed:
		assetID := ev.AssetProcessingFailed.GetAssetId()
		if assetID != "" {
			if _, deleted := p.deletedAssets[assetID]; deleted {
				return nil
			}
			manifest := p.videoManifests[assetID]
			if manifest == nil {
				manifest = &VideoAttachmentManifest{}
			}
			if manifest.Succeeded != nil || manifest.Failed != nil {
				return nil
			}
			manifest.Failed = proto.Clone(ev.AssetProcessingFailed).(*evtv1.AssetProcessingFailedEvent)
			manifest.Succeeded = nil
			p.videoManifests[assetID] = manifest
		}
	case *evtv1.Event_AssetDeleted:
		assetID := ev.AssetDeleted.GetAssetId()
		if assetID != "" {
			p.deletedAssets[assetID] = p.assetRoomIDLocked(assetID)
			if declared := p.assetCreations[assetID]; declared != nil {
				if parentID := declared.GetParentAssetId(); parentID != "" {
					p.assetChildren[parentID] = slices.DeleteFunc(p.assetChildren[parentID], func(id string) bool { return id == assetID })
				}
			}
			delete(p.assetCreations, assetID)
			delete(p.pendingUploads, assetID)
			delete(p.assetChildren, assetID)
			delete(p.videoManifests, assetID)
		}
	}
	return nil
}

func (p *AssetProjection) recordMessageOwnerLocked(assetID, roomID, messageID, authorID string) {
	p.messageOwners.insert(assetID, roomID, messageID, authorID)
	delete(p.pendingUploads, assetID)
}

func (p *AssetProjection) rememberMessageBodyAssetsLocked(roomID, messageEventID string, body *evtv1.MessageBody, actorID string) {
	if roomID == "" || messageEventID == "" || body == nil {
		return
	}
	authorID := body.GetAuthorId()
	if authorID == "" {
		authorID = actorID
	}
	for _, assetID := range ownedAssetIDsFromBody(body) {
		if assetID == "" {
			continue
		}
		// Pre-attachment histories derive ownership from message bodies. When the
		// durable creation identifies an ordinary uploader, an alias authored by
		// somebody else must never become the fallback owner during cold replay.
		if creation := p.assetCreations[assetID]; creation != nil {
			uploaderID := creation.GetUserId()
			if uploaderID != "" && uploaderID != SystemActorID && uploaderID != authorID {
				continue
			}
		}
		p.recordMessageOwnerLocked(assetID, roomID, messageEventID, authorID)
	}
	if preview := body.GetLinkPreview(); preview != nil {
		assetID := preview.GetImageAssetId()
		if embedded := preview.GetImageAsset(); embedded != nil && embedded.GetId() != "" {
			assetID = embedded.GetId()
		}
		if assetID != "" {
			p.publicLinkPreviewAssets[assetID] = struct{}{}
		}
	}
}

func (p *AssetProjection) CompleteStartupReplay() {
	p.Lock()
	defer p.Unlock()
	p.replayGuard.completeReplay()
}

func (p *AssetProjection) AssetCreation(assetID string) (*evtv1.AssetCreatedEvent, bool) {
	p.RLock()
	defer p.RUnlock()
	if assetID == "" {
		return nil, false
	}
	declared, ok := p.assetCreations[assetID]
	if !ok || declared == nil {
		return nil, false
	}
	return proto.Clone(declared).(*evtv1.AssetCreatedEvent), true
}

func (p *AssetProjection) AssetState(assetID string) AssetState {
	p.RLock()
	defer p.RUnlock()
	if assetID == "" {
		return AssetState{}
	}

	state := AssetState{RoomID: p.assetRoomIDLocked(assetID)}
	if declared := p.assetCreations[assetID]; declared != nil {
		state.Creation = proto.Clone(declared).(*evtv1.AssetCreatedEvent)
	}
	if manifest := p.videoManifests[assetID]; manifest != nil {
		state.VideoManifest = cloneVideoAttachmentManifest(manifest)
	}
	_, state.Deleted = p.deletedAssets[assetID]
	_, state.PublicLinkPreview = p.publicLinkPreviewAssets[assetID]
	return state
}

func (p *AssetProjection) AssetRoomID(assetID string) (string, bool) {
	p.RLock()
	defer p.RUnlock()
	if assetID == "" {
		return "", false
	}
	roomID := p.assetRoomIDLocked(assetID)
	return roomID, roomID != ""
}

func (p *AssetProjection) VideoAttachmentManifest(assetID string) (*VideoAttachmentManifest, bool) {
	p.RLock()
	defer p.RUnlock()
	if assetID == "" {
		return nil, false
	}
	manifest, ok := p.videoManifests[assetID]
	if !ok || manifest == nil {
		return nil, false
	}
	return cloneVideoAttachmentManifest(manifest), true
}

func cloneVideoAttachmentManifest(manifest *VideoAttachmentManifest) *VideoAttachmentManifest {
	if manifest == nil {
		return nil
	}
	out := &VideoAttachmentManifest{}
	if manifest.Started != nil {
		out.Started = proto.Clone(manifest.Started).(*evtv1.AssetProcessingStartedEvent)
	}
	if manifest.Succeeded != nil {
		out.Succeeded = proto.Clone(manifest.Succeeded).(*evtv1.AssetProcessingSucceededEvent)
	}
	if manifest.Failed != nil {
		out.Failed = proto.Clone(manifest.Failed).(*evtv1.AssetProcessingFailedEvent)
	}
	return out
}

func (p *AssetProjection) AssetDeleted(assetID string) bool {
	p.RLock()
	defer p.RUnlock()
	if assetID == "" {
		return false
	}
	_, deleted := p.deletedAssets[assetID]
	return deleted
}

// AssetMessageOwner returns the room and message to which assetID was first
// attached in durable message history. Ownership survives asset deletion so a
// deletion event can still be routed to the timeline row whose attachment changed.
func (p *AssetProjection) AssetMessageOwner(assetID string) (roomID, messageEventID string, ok bool) {
	owner, ok := p.assetMessageAttachment(assetID)
	return owner.roomID, owner.messageEventID, ok
}

func (p *AssetProjection) assetMessageAttachment(assetID string) (assetMessageRef, bool) {
	p.RLock()
	defer p.RUnlock()
	owners := &p.messageOwners
	row, ok := owners.rows.Get(assetID)
	return assetMessageRef{
		roomID:         owners.rooms.Resolve(row.room),
		messageEventID: row.messageEventID,
		authorID:       owners.authors.Resolve(row.author),
	}, ok
}

// MessageAssetsByAuthor returns message-owned assets attributed to userID.
func (p *AssetProjection) MessageAssetsByAuthor(userID string) []MessageAssetRef {
	p.RLock()
	defer p.RUnlock()
	owners := &p.messageOwners
	author, ok := owners.authors.Lookup(userID)
	if !ok {
		return nil
	}
	return owners.refs(owners.byAuthor.Find(author), owners.byAuthor.Count(author))
}

// MessageAssetOwners returns every projected message-to-asset relationship.
func (p *AssetProjection) MessageAssetOwners() []MessageAssetRef {
	p.RLock()
	defer p.RUnlock()
	owners := &p.messageOwners
	return owners.refs(owners.rows.All(), owners.rows.Len())
}

func (o *assetOwners) refs(rows iter.Seq[assetOwner], count int) []MessageAssetRef {
	out := make([]MessageAssetRef, 0, count)
	for row := range rows {
		out = append(out, MessageAssetRef{
			RoomID:         o.rooms.Resolve(row.room),
			MessageEventID: row.messageEventID,
			AssetID:        row.assetID,
		})
	}
	return out
}

// IsPublicLinkPreviewAsset reports whether durable message history references
// assetID as a server-fetched public link-preview image.
func (p *AssetProjection) IsPublicLinkPreviewAsset(assetID string) bool {
	p.RLock()
	defer p.RUnlock()
	_, ok := p.publicLinkPreviewAssets[assetID]
	return ok
}

// PendingExpiredAssets copies expired upload candidates. The command must
// still check ownership against the latest asset version before deletion.
func (p *AssetProjection) PendingExpiredAssets(now time.Time) []*evtv1.AssetCreatedEvent {
	p.RLock()
	defer p.RUnlock()
	var out []*evtv1.AssetCreatedEvent
	for id := range p.pendingUploads {
		declared := p.assetCreations[id]
		if declared.GetPendingExpiresAt().AsTime().After(now) {
			continue
		}
		out = append(out, proto.Clone(declared).(*evtv1.AssetCreatedEvent))
	}
	return out
}

func (p *AssetProjection) AssetSubtreeIDs(assetID string) []string {
	p.RLock()
	defer p.RUnlock()
	if assetID == "" || p.assetCreations[assetID] == nil {
		return nil
	}
	var out []string
	queue := []string{assetID}
	seen := make(map[string]struct{})
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if p.assetCreations[id] == nil {
			continue
		}
		out = append(out, id)
		queue = append(queue, p.assetChildren[id]...)
	}
	return out
}

func (p *AssetProjection) assetRoomIDLocked(assetID string) string {
	if roomID, deleted := p.deletedAssets[assetID]; deleted {
		return roomID
	}
	declared := p.assetCreations[assetID]
	return p.roomIDOfAssetCreatedLocked(declared)
}

func (p *AssetProjection) roomIDOfAssetCreatedLocked(event *evtv1.AssetCreatedEvent) string {
	seen := map[string]struct{}{}
	for event != nil {
		if roomID := event.GetRoomId(); roomID != "" {
			return roomID
		}
		parentID := event.GetParentAssetId()
		if parentID == "" {
			return ""
		}
		if _, looped := seen[parentID]; looped {
			return ""
		}
		seen[parentID] = struct{}{}
		event = p.assetCreations[parentID]
	}
	return ""
}

func (p *AssetProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	bytes := stringMapBytes(p.assetCreations) + stringMapBytes(p.assetChildren) + memsize.Map(p.pendingUploads)
	for _, created := range p.assetCreations {
		bytes += protoBytes(created)
	}
	var derivatives int64
	for _, children := range p.assetChildren {
		derivatives += int64(len(children))
		// The strings are the keys of assetCreations.
		bytes += memsize.Slice(children)
	}
	manifestBytes := stringMapBytes(p.videoManifests)
	for _, manifest := range p.videoManifests {
		manifestBytes += memsize.Value(manifest) + protoBytes(manifest.Started) + protoBytes(manifest.Succeeded) + protoBytes(manifest.Failed)
	}
	bytes += manifestBytes
	deletedBytes := stringMapBytes(p.deletedAssets)
	for _, roomID := range p.deletedAssets {
		deletedBytes += int64(len(roomID))
	}
	bytes += deletedBytes
	owners := &p.messageOwners
	messageOwnerBytes := owners.rows.EstimatedBytes() + owners.rooms.EstimatedBytes() + owners.authors.EstimatedBytes()
	for owner := range owners.rows.All() {
		messageOwnerBytes += int64(len(owner.assetID) + len(owner.messageEventID))
	}
	bytes += messageOwnerBytes
	publicPreviewBytes := stringMapBytes(p.publicLinkPreviewAssets)
	bytes += publicPreviewBytes
	retainedEventIDs := p.replayGuard.retainedEventIDs()
	retainedEventIDsBytes := stringMapBytes(retainedEventIDs)
	bytes += retainedEventIDsBytes
	return int64(len(p.assetCreations) + len(p.videoManifests) + len(p.deletedAssets)), bytes, []ProjectionAdminMetric{
		{Name: "assets", Value: int64(len(p.assetCreations)), Bytes: bytes - manifestBytes - deletedBytes - messageOwnerBytes - publicPreviewBytes - retainedEventIDsBytes},
		{Name: "derivatives", Value: derivatives, Bytes: 0},
		{Name: "video_manifests", Value: int64(len(p.videoManifests)), Bytes: manifestBytes},
		{Name: "deleted_assets", Value: int64(len(p.deletedAssets)), Bytes: deletedBytes},
		{Name: "message_owners", Value: int64(owners.rows.Len()), Bytes: messageOwnerBytes},
		{Name: "public_link_preview_assets", Value: int64(len(p.publicLinkPreviewAssets)), Bytes: publicPreviewBytes},
		{Name: "applied_event_ids", Value: int64(len(retainedEventIDs)), Bytes: retainedEventIDsBytes},
		{Name: "event_id_compatibility_mode", Value: p.replayGuard.compatibilityValue(), Bytes: 0},
	}
}
