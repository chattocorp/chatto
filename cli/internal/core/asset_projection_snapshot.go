package core

import (
	"cmp"
	"fmt"
	"slices"

	"google.golang.org/protobuf/proto"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

var assetSnapshotContractID = snapshotContractID("v3", &projectionv1.AssetProjectionSnapshot{})

func (*AssetProjection) SnapshotContractID() string { return assetSnapshotContractID }

func (p *AssetProjection) Snapshot() ([]byte, error) {
	p.RLock()
	defer p.RUnlock()
	snapshot := &projectionv1.AssetProjectionSnapshot{ReplayGuard: snapshotReplayGuard(p.replayGuard)}
	for _, assetID := range sortedMapKeys(p.assetCreations) {
		snapshot.Creations = append(snapshot.Creations, proto.Clone(p.assetCreations[assetID]).(*evtv1.AssetCreatedEvent))
	}
	for _, parentID := range sortedMapKeys(p.assetChildren) {
		children := slices.Clone(p.assetChildren[parentID])
		slices.Sort(children)
		snapshot.Children = append(snapshot.Children, &projectionv1.AssetChildrenSnapshot{ParentAssetId: parentID, ChildAssetIds: children})
	}
	for _, assetID := range sortedMapKeys(p.videoManifests) {
		manifest := p.videoManifests[assetID]
		row := &projectionv1.AssetManifestSnapshot{AssetId: assetID}
		if manifest.Started != nil {
			row.Started = proto.Clone(manifest.Started).(*evtv1.AssetProcessingStartedEvent)
		}
		if manifest.Succeeded != nil {
			row.Succeeded = proto.Clone(manifest.Succeeded).(*evtv1.AssetProcessingSucceededEvent)
		}
		if manifest.Failed != nil {
			row.Failed = proto.Clone(manifest.Failed).(*evtv1.AssetProcessingFailedEvent)
		}
		snapshot.Manifests = append(snapshot.Manifests, row)
	}
	for _, assetID := range sortedMapKeys(p.deletedAssets) {
		snapshot.DeletedAssets = append(snapshot.DeletedAssets, &projectionv1.DeletedAssetSnapshot{AssetId: assetID, RoomId: p.deletedAssets[assetID]})
	}
	owners := &p.messageOwners
	snapshot.MessageOwners = make([]*projectionv1.AssetMessageOwnerSnapshot, 0, owners.rows.Len())
	for owner := range owners.rows.All() {
		snapshot.MessageOwners = append(snapshot.MessageOwners, &projectionv1.AssetMessageOwnerSnapshot{
			AssetId:        owner.assetID,
			RoomId:         owners.rooms.Resolve(owner.room),
			MessageEventId: owner.messageEventID,
			AuthorId:       owners.authors.Resolve(owner.author),
		})
	}
	slices.SortFunc(snapshot.MessageOwners, func(a, b *projectionv1.AssetMessageOwnerSnapshot) int {
		return cmp.Compare(a.GetAssetId(), b.GetAssetId())
	})
	snapshot.PublicLinkPreviewAssetIds = sortedMapKeys(p.publicLinkPreviewAssets)
	return proto.MarshalOptions{Deterministic: true}.Marshal(snapshot)
}

func (p *AssetProjection) Restore(data []byte) error {
	snapshot := &projectionv1.AssetProjectionSnapshot{}
	if len(data) > 0 {
		if err := proto.Unmarshal(data, snapshot); err != nil {
			return fmt.Errorf("unmarshal asset snapshot: %w", err)
		}
	}
	guard, err := restoreReplayGuard(snapshot.GetReplayGuard())
	if err != nil {
		return fmt.Errorf("asset snapshot replay guard: %w", err)
	}
	creations := make(map[string]*evtv1.AssetCreatedEvent, len(snapshot.GetCreations()))
	for _, creation := range snapshot.GetCreations() {
		assetID := creation.GetAsset().GetId()
		if assetID == "" {
			return fmt.Errorf("asset snapshot has creation without asset ID")
		}
		if _, duplicate := creations[assetID]; duplicate {
			return fmt.Errorf("asset snapshot repeats asset %q", assetID)
		}
		creations[assetID] = proto.Clone(creation).(*evtv1.AssetCreatedEvent)
	}
	children := make(map[string][]string, len(snapshot.GetChildren()))
	for _, row := range snapshot.GetChildren() {
		if row.GetParentAssetId() == "" {
			return fmt.Errorf("asset snapshot has empty parent ID")
		}
		if _, duplicate := children[row.GetParentAssetId()]; duplicate {
			return fmt.Errorf("asset snapshot repeats parent %q", row.GetParentAssetId())
		}
		seen := make(map[string]struct{}, len(row.GetChildAssetIds()))
		for _, childID := range row.GetChildAssetIds() {
			if childID == "" {
				return fmt.Errorf("asset snapshot has empty child ID")
			}
			if _, duplicate := seen[childID]; duplicate {
				return fmt.Errorf("asset snapshot repeats child %q", childID)
			}
			seen[childID] = struct{}{}
		}
		children[row.GetParentAssetId()] = slices.Clone(row.GetChildAssetIds())
	}
	manifests := make(map[string]*VideoAttachmentManifest, len(snapshot.GetManifests()))
	for _, row := range snapshot.GetManifests() {
		if row.GetAssetId() == "" {
			return fmt.Errorf("asset snapshot has empty manifest asset ID")
		}
		if _, duplicate := manifests[row.GetAssetId()]; duplicate {
			return fmt.Errorf("asset snapshot repeats manifest %q", row.GetAssetId())
		}
		if row.GetSucceeded() != nil && row.GetFailed() != nil {
			return fmt.Errorf("asset snapshot manifest %q has two terminal outcomes", row.GetAssetId())
		}
		manifest := &VideoAttachmentManifest{}
		if row.GetStarted() != nil {
			manifest.Started = proto.Clone(row.GetStarted()).(*evtv1.AssetProcessingStartedEvent)
		}
		if row.GetSucceeded() != nil {
			manifest.Succeeded = proto.Clone(row.GetSucceeded()).(*evtv1.AssetProcessingSucceededEvent)
		}
		if row.GetFailed() != nil {
			manifest.Failed = proto.Clone(row.GetFailed()).(*evtv1.AssetProcessingFailedEvent)
		}
		manifests[row.GetAssetId()] = manifest
	}
	deleted := make(map[string]string, len(snapshot.GetDeletedAssets()))
	for _, row := range snapshot.GetDeletedAssets() {
		if row.GetAssetId() == "" {
			return fmt.Errorf("asset snapshot has empty deleted asset ID")
		}
		if _, duplicate := deleted[row.GetAssetId()]; duplicate {
			return fmt.Errorf("asset snapshot repeats deleted asset %q", row.GetAssetId())
		}
		if creations[row.GetAssetId()] != nil || manifests[row.GetAssetId()] != nil {
			return fmt.Errorf("asset snapshot retains deleted asset %q", row.GetAssetId())
		}
		deleted[row.GetAssetId()] = row.GetRoomId()
	}
	messageOwners := newAssetOwners()
	for _, row := range snapshot.GetMessageOwners() {
		if row.GetAssetId() == "" || row.GetRoomId() == "" || row.GetMessageEventId() == "" {
			return fmt.Errorf("asset snapshot has invalid message owner")
		}
		if !messageOwners.insert(row.GetAssetId(), row.GetRoomId(), row.GetMessageEventId(), row.GetAuthorId()) {
			return fmt.Errorf("asset snapshot repeats message owner %q", row.GetAssetId())
		}
	}
	publicLinkPreviewAssets := make(map[string]struct{}, len(snapshot.GetPublicLinkPreviewAssetIds()))
	for _, assetID := range snapshot.GetPublicLinkPreviewAssetIds() {
		if assetID == "" {
			return fmt.Errorf("asset snapshot has empty public link preview asset ID")
		}
		if _, duplicate := publicLinkPreviewAssets[assetID]; duplicate {
			return fmt.Errorf("asset snapshot repeats public link preview asset %q", assetID)
		}
		publicLinkPreviewAssets[assetID] = struct{}{}
	}
	p.Lock()
	p.assetCreations, p.assetChildren = creations, children
	p.videoManifests, p.deletedAssets = manifests, deleted
	p.messageOwners, p.publicLinkPreviewAssets = messageOwners, publicLinkPreviewAssets
	p.replayGuard = guard
	p.Unlock()
	return nil
}
