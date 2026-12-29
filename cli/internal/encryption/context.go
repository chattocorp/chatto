package encryption

import (
	"fmt"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// MessageBodyAAD returns the authenticated context for a persisted v2 message
// body. Projections that decrypt EVT bodies must use this exact construction.
func MessageBodyAAD(eventID, bodyEventID, roomID, authorID string, epoch int32) []byte {
	if bodyEventID == "" {
		return []byte(fmt.Sprintf("chatto:message-body-context:v2\x00event_type=message_body\x00event_id=%s\x00room_id=%s\x00author_id=%s\x00content_key_epoch=%d", eventID, roomID, authorID, epoch))
	}
	return []byte(fmt.Sprintf("chatto:message-body-context:v2\x00event_type=message_body\x00event_id=%s\x00body_event_id=%s\x00room_id=%s\x00author_id=%s\x00content_key_epoch=%d", eventID, bodyEventID, roomID, authorID, epoch))
}

// AttachmentDescriptionAAD returns the authenticated context for one
// encrypted attachment description in a persisted message body.
func AttachmentDescriptionAAD(canonicalMessageEventID, bodyEventID, roomID, authorID, assetID string, epoch int32) []byte {
	return []byte(fmt.Sprintf("chatto:attachment-description-context:v1\x00purpose=attachment_description\x00event_type=message_body\x00canonical_message_event_id=%s\x00body_event_id=%s\x00room_id=%s\x00author_id=%s\x00asset_id=%s\x00content_key_epoch=%d", canonicalMessageEventID, bodyEventID, roomID, authorID, assetID, epoch))
}

// ThreadTitleAAD returns the authenticated context for one encrypted thread
// title. The title event ID binds the ciphertext to its event, so a payload
// cannot be replayed under another title event or thread.
func ThreadTitleAAD(titleEventID, roomID, threadRootEventID, keyOwnerID string, epoch int32) []byte {
	return []byte(fmt.Sprintf("chatto:thread-title-context:v1\x00purpose=thread_title\x00event_type=thread_title_changed\x00event_id=%s\x00room_id=%s\x00thread_root_event_id=%s\x00key_owner_id=%s\x00content_key_epoch=%d", titleEventID, roomID, threadRootEventID, keyOwnerID, epoch))
}

// UserDEKAAD returns the authenticated context used to wrap a persisted user
// data-encryption key, including compatibility with legacy unspecified-purpose
// content keys.
func UserDEKAAD(userID string, purpose evtv1.UserDEKPurpose, epoch int32) []byte {
	if purpose == evtv1.UserDEKPurpose_USER_DEK_PURPOSE_UNSPECIFIED {
		return []byte(fmt.Sprintf("chatto:content-key-context:v2\x00user_id=%s\x00epoch=%d", userID, epoch))
	}
	return []byte(fmt.Sprintf("chatto:user-dek-context:v1\x00user_id=%s\x00purpose=%d\x00epoch=%d", userID, purpose, epoch))
}
