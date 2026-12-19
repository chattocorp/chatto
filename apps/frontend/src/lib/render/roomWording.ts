import { m } from '$lib/i18n/messages';

/** The header, sidebar and link menu all name the same target. */
export function roomActionsLabel(room: string, isConversation = false): string {
  return m(isConversation ? 'room.conversation.actions' : 'room_list.room_actions', { room });
}

export function archiveRoomLabel(isConversation = false): string {
  return m(isConversation ? 'room.conversation.archive' : 'room.management.archive_room');
}

export function archiveRoomPrompt(room: string, isConversation = false): string {
  return m(
    isConversation ? 'room.conversation.archive_prompt' : 'room.management.archive_room_prompt',
    { room }
  );
}

/** Single and grouped activity rows use the same localised plural forms. */
export function membershipActivity(
  kind: 'join' | 'leave',
  count: number,
  isConversation: boolean
): string {
  return kind === 'join'
    ? m(isConversation ? 'room.conversation.joined_count' : 'room.system_events.joined_count', {
        count
      })
    : m(isConversation ? 'room.conversation.left_count' : 'room.system_events.left_count', {
        count
      });
}
