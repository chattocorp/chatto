package core

// LegacyDMRoomSpaceID is the wire-frozen space_id value that older event
// payloads and a few compatibility APIs still use to mean "DM room".
const LegacyDMRoomSpaceID = "DM"

// LegacyServerSpaceID is the wire-frozen space_id value used by channel-room
// payloads and compatibility APIs after the Space tier was retired.
const LegacyServerSpaceID = "server"

// LegacySpaceIDForRoomKind returns the wire-format-frozen `space_id` value for
// a room kind. Use this only when filling legacy payload fields or calling APIs
// whose storage keys still include `space_id`.
func LegacySpaceIDForRoomKind(kind RoomKind) string {
	if kind == KindDM {
		return LegacyDMRoomSpaceID
	}
	return LegacyServerSpaceID
}
