package core

import (
	"fmt"
	"slices"

	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"google.golang.org/protobuf/proto"
)

// v2: RoomAddedToGroup replaces an earlier assignment, and reorder facts
// cannot restore a replaced room (#2830).
var roomGroupLayoutSnapshotContractID = snapshotContractID("v2", &projectionv1.RoomGroupLayoutProjectionSnapshot{})

func (*RoomGroupLayoutProjection) SnapshotContractID() string {
	return roomGroupLayoutSnapshotContractID
}

func (p *RoomGroupLayoutProjection) Snapshot() ([]byte, error) {
	p.Groups.RLock()
	p.Layout.RLock()
	defer p.Groups.RUnlock()
	defer p.Layout.RUnlock()
	snapshot := &projectionv1.RoomGroupLayoutProjectionSnapshot{GroupIds: slices.Clone(p.Layout.groupIDs), Sequence: p.Groups.seq}
	for _, groupID := range sortedMapKeys(p.Groups.groups) {
		entry := p.Groups.groups[groupID]
		snapshot.Groups = append(snapshot.Groups, &projectionv1.RoomGroupStateSnapshot{
			Group: &projectionv1.RoomGroupSnapshot{
				Id: groupID, Name: entry.name, Description: entry.description,
				RoomIds: slices.Clone(entry.roomIDs), Entries: entry.clonedEntries(),
				SidebarLinks: snapshotSidebarLinks(entry),
			},
		})
	}
	return proto.MarshalOptions{Deterministic: true}.Marshal(snapshot)
}

func (p *RoomGroupLayoutProjection) Restore(data []byte) error {
	snapshot := &projectionv1.RoomGroupLayoutProjectionSnapshot{}
	if len(data) > 0 {
		if err := proto.Unmarshal(data, snapshot); err != nil {
			return fmt.Errorf("unmarshal room group layout snapshot: %w", err)
		}
	}
	groups := make(map[string]*roomGroupEntry, len(snapshot.GetGroups()))
	assignments := make(map[string]string)
	for _, state := range snapshot.GetGroups() {
		group := state.GetGroup()
		if group.GetId() == "" {
			return fmt.Errorf("room group layout snapshot has empty group ID")
		}
		if _, duplicate := groups[group.GetId()]; duplicate {
			return fmt.Errorf("room group layout snapshot repeats group %q", group.GetId())
		}
		entry := &roomGroupEntry{name: group.GetName(), description: group.GetDescription(), roomIDs: slices.Clone(group.GetRoomIds()), entries: cloneSidebarEntries(group.GetEntries()), links: make(map[string]*readmodel.SidebarLink)}
		links := group.GetSidebarLinks()
		for _, link := range links {
			if link.GetId() == "" {
				return fmt.Errorf("room group layout snapshot has empty link ID in group %q", group.GetId())
			}
			if _, duplicate := entry.links[link.GetId()]; duplicate {
				return fmt.Errorf("room group layout snapshot repeats link %q", link.GetId())
			}
			entry.links[link.GetId()] = restoreSidebarLink(link)
		}
		for _, roomID := range entry.roomIDs {
			if other, assigned := assignments[roomID]; assigned {
				return fmt.Errorf("room group layout snapshot assigns room %q to groups %q and %q", roomID, other, group.GetId())
			}
			assignments[roomID] = group.GetId()
		}
		groups[group.GetId()] = entry
	}
	seenLayout := make(map[string]struct{}, len(snapshot.GetGroupIds()))
	for _, groupID := range snapshot.GetGroupIds() {
		if groupID == "" {
			return fmt.Errorf("room group layout snapshot has empty layout group ID")
		}
		if _, duplicate := seenLayout[groupID]; duplicate {
			return fmt.Errorf("room group layout snapshot repeats layout group %q", groupID)
		}
		seenLayout[groupID] = struct{}{}
	}
	p.Groups.Lock()
	p.Layout.Lock()
	p.Groups.groups, p.Groups.assignments, p.Groups.seq = groups, assignments, snapshot.GetSequence()
	p.Layout.groupIDs = slices.Clone(snapshot.GetGroupIds())
	p.Layout.Unlock()
	p.Groups.Unlock()
	return nil
}

// snapshotSidebarLinks serializes links by ID while the projection lock is held.
// Display order is stored separately in the group's entries.
func snapshotSidebarLinks(entry *roomGroupEntry) []*projectionv1.SidebarLinkSnapshot {
	links := make([]*projectionv1.SidebarLinkSnapshot, 0, len(entry.links))
	for _, id := range sortedMapKeys(entry.links) {
		links = append(links, snapshotSidebarLink(entry.links[id]))
	}
	return links
}
