package core

import (
	"fmt"

	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"

	"google.golang.org/protobuf/proto"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

var configSnapshotContractID = snapshotContractID("v4", &projectionv1.ConfigProjectionSnapshot{})

func (*ConfigProjection) SnapshotContractID() string { return configSnapshotContractID }

func (p *ConfigProjection) Snapshot() ([]byte, error) {
	p.RLock()
	defer p.RUnlock()
	snapshot := &projectionv1.ConfigProjectionSnapshot{RegistrationAdmission: p.server.registrationAdmission, ServerName: p.server.serverName, Description: p.server.description, WelcomeMessage: p.server.welcomeMessage, Motd: p.server.motd, Logo: cloneAssetRecord(p.server.logo), Banner: cloneAssetRecord(p.server.banner), DeletedUserIds: sortedMapKeys(p.deletedUsers)}
	for _, id := range p.server.emojis.ids {
		snapshot.CustomEmojis = append(snapshot.CustomEmojis, p.server.emojis.rows[id])
	}
	if p.server.blockedUsernames != nil {
		value := *p.server.blockedUsernames
		snapshot.BlockedUsernames = &value
	}
	for _, neighborID := range sortedMapKeys(p.server.neighbors) {
		neighbor := p.server.neighbors[neighborID]
		snapshot.Neighbors = append(snapshot.Neighbors, &projectionv1.ServerNeighborSnapshot{
			Id: neighbor.ID, Origin: neighbor.Origin, Revision: neighbor.Revision,
		})
	}
	for _, userID := range sortedMapKeys(p.users) {
		user := p.users[userID]
		row := &projectionv1.UserConfigSnapshot{UserId: userID}
		row.ShareTimezone = user.shareTimezone
		if user.timezone != nil {
			value := *user.timezone
			row.Timezone = &value
		}
		if user.timeFormat != nil {
			value := *user.timeFormat
			row.TimeFormat = &value
		}
		row.ServerNotificationModes = cloneNotificationDeliveryModes(user.serverModes)
		for _, groupID := range sortedMapKeys(user.roomGroupModesByGroup) {
			row.RoomGroupNotificationModes = append(row.RoomGroupNotificationModes, &projectionv1.RoomGroupNotificationModesSnapshot{
				RoomGroupId: groupID,
				Modes:       cloneNotificationDeliveryModes(user.roomGroupModesByGroup[groupID]),
			})
		}
		for _, roomID := range sortedMapKeys(user.roomModesByRoom) {
			row.RoomNotificationModes = append(row.RoomNotificationModes, &projectionv1.RoomNotificationModesSnapshot{
				RoomId: roomID,
				Modes:  cloneNotificationDeliveryModes(user.roomModesByRoom[roomID]),
			})
		}
		snapshot.Users = append(snapshot.Users, row)
	}
	return proto.MarshalOptions{Deterministic: true}.Marshal(snapshot)
}

func (p *ConfigProjection) Restore(data []byte) error {
	snapshot := &projectionv1.ConfigProjectionSnapshot{}
	if len(data) > 0 {
		if err := proto.Unmarshal(data, snapshot); err != nil {
			return fmt.Errorf("unmarshal config snapshot: %w", err)
		}
	}
	server := serverConfigState{registrationAdmission: snapshot.GetRegistrationAdmission(), serverName: snapshot.GetServerName(), description: snapshot.GetDescription(), welcomeMessage: snapshot.GetWelcomeMessage(), motd: snapshot.GetMotd(), logo: cloneAssetRecord(snapshot.GetLogo()), banner: cloneAssetRecord(snapshot.GetBanner()), neighbors: make(map[string]Neighbor, len(snapshot.GetNeighbors()))}
	if snapshot.BlockedUsernames != nil {
		value := snapshot.GetBlockedUsernames()
		server.blockedUsernames = &value
	}
	for _, row := range snapshot.GetCustomEmojis() {
		if err := server.emojis.validateInsert(row); err != nil {
			return err
		}
		server.emojis.insert(row)
	}
	for _, row := range snapshot.GetNeighbors() {
		if row.GetId() == "" || row.GetOrigin() == "" || row.GetRevision() == "" {
			return fmt.Errorf("config snapshot has incomplete Neighbor")
		}
		if _, duplicate := server.neighbors[row.GetId()]; duplicate {
			return fmt.Errorf("config snapshot repeats Neighbor %q", row.GetId())
		}
		server.neighbors[row.GetId()] = Neighbor{ID: row.GetId(), Origin: row.GetOrigin(), Revision: row.GetRevision()}
	}
	deletedUsers := make(map[string]struct{}, len(snapshot.GetDeletedUserIds()))
	if err := insertUniqueIDs(deletedUsers, snapshot.GetDeletedUserIds(),
		"config snapshot has empty deleted user ID", "config snapshot repeats deleted user"); err != nil {
		return err
	}
	users := make(map[string]*userConfigState, len(snapshot.GetUsers()))
	for _, row := range snapshot.GetUsers() {
		if row.GetUserId() == "" {
			return fmt.Errorf("config snapshot has empty user ID")
		}
		if _, duplicate := users[row.GetUserId()]; duplicate {
			return fmt.Errorf("config snapshot repeats user %q", row.GetUserId())
		}
		if _, deleted := deletedUsers[row.GetUserId()]; deleted {
			return fmt.Errorf("config snapshot has settings of deleted user %q", row.GetUserId())
		}
		user := &userConfigState{
			roomGroupModesByGroup: make(map[string]*evtv1.NotificationDeliveryModes),
			roomModesByRoom:       make(map[string]*evtv1.NotificationDeliveryModes),
		}
		if row.Timezone != nil {
			value := row.GetTimezone()
			user.timezone = &value
		}
		if row.TimeFormat != nil {
			value := row.GetTimeFormat()
			user.timeFormat = &value
		}
		user.shareTimezone = row.GetShareTimezone()
		user.serverModes = cloneNotificationDeliveryModes(row.GetServerNotificationModes())
		for _, group := range row.GetRoomGroupNotificationModes() {
			if group.GetRoomGroupId() == "" {
				return fmt.Errorf("config snapshot has empty notification preference room group ID")
			}
			if !insertUnique(user.roomGroupModesByGroup, group.GetRoomGroupId(), cloneNotificationDeliveryModes(group.GetModes())) {
				return fmt.Errorf("config snapshot repeats room group notification preferences")
			}
		}
		for _, room := range row.GetRoomNotificationModes() {
			if room.GetRoomId() == "" {
				return fmt.Errorf("config snapshot has empty notification preference room ID")
			}
			if !insertUnique(user.roomModesByRoom, room.GetRoomId(), cloneNotificationDeliveryModes(room.GetModes())) {
				return fmt.Errorf("config snapshot repeats room notification preferences")
			}
		}
		users[row.GetUserId()] = user
	}
	p.Lock()
	p.server, p.users, p.deletedUsers = server, users, deletedUsers
	p.Unlock()
	return nil
}
