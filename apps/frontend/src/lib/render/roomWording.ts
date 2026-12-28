import { createContext } from 'svelte';
import { m } from '$lib/i18n/messages';

/** The header, sidebar and link menu all name the same target. */
export function roomActionsLabel(room: string, isConversation = false): string {
  return m(isConversation ? 'room.conversation.actions' : 'room_list.room_actions', { room });
}

export function archiveRoomLabel(isConversation = false): string {
  return m(isConversation ? 'room.conversation.archive' : 'room.management.archive_room');
}

type RoomTarget = { name: string; isConversation?: boolean };

/** A plain-text reference for actions with no room icon. */
export function roomReference(name: string, isConversation = false): string {
  if (!name) return m('common.group_conversation');
  return isConversation ? name : `#${name}`;
}

/** Keep account actions identical in the permission cell and confirmation. */
export function accountMembershipLabel(join: boolean, name: string, isConversation = false) {
  return m(join ? 'rbac.permissions.membership.join' : 'rbac.permissions.membership.leave', {
    room: roomReference(name, isConversation)
  });
}

/** Describe a list of people as the participants, never as the object of "leave". */
export function usesMemberNames(target: RoomTarget | undefined, label: string) {
  return (
    !!target?.isConversation && !target.name && !!label && label !== m('common.group_conversation')
  );
}

export function conversationLeavePrompt(room: string, memberNames = false): string {
  return memberNames
    ? m('room.conversation.leave_members_prompt', { members: room })
    : m('room.conversation.leave_prompt', { room });
}

export function removeMemberPrompt(
  name: string,
  room: string,
  isConversation: boolean,
  memberNames: boolean
): string {
  if (memberNames) return m('room.conversation.remove_members_prompt', { name, members: room });
  return m(
    isConversation ? 'room.conversation.remove_prompt' : 'admin.rooms_admin.remove_member_prompt',
    { name, room: roomReference(room, isConversation) }
  );
}

export function archiveRoomPrompt(target: RoomTarget, room: string): string {
  if (usesMemberNames(target, room))
    return m('room.conversation.archive_members_prompt', { members: room });
  const isConversation = target.isConversation;
  return m(
    isConversation ? 'room.conversation.archive_prompt' : 'room.management.archive_room_prompt',
    { room }
  );
}

/** Single and grouped activity rows use the same localised plural forms. */
function membershipActivity(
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

// Resolve each label on demand so both room changes and locale changes stay reactive.
function roomWording(isConversation: () => boolean | undefined) {
  return {
    get isConversation() {
      return isConversation() ?? false;
    },
    actions(room: string) {
      return roomActionsLabel(room, isConversation());
    },
    membership(kind: 'join' | 'leave', count = 1) {
      return membershipActivity(kind, count, this.isConversation);
    },
    invitation(sender: string, recipient: string) {
      return m(
        isConversation() ? 'room.conversation.invited' : 'room.system_events.invited_member',
        { sender, recipient }
      );
    },
    get notice() {
      return m(isConversation() ? 'room.conversation.notice' : 'room.notice.title');
    },
    get info() {
      return m(isConversation() ? 'room.conversation.info' : 'room.information.title');
    },
    get search() {
      return m(isConversation() ? 'room.conversation.search' : 'search.in_room');
    },
    get extras() {
      return m(isConversation() ? 'room.conversation.extras' : 'room.sidebar.extras');
    },
    get resize() {
      return m(isConversation() ? 'room.conversation.resize' : 'room.sidebar.resize');
    },
    get hide() {
      return m(isConversation() ? 'common.close_sidebar' : 'room.sidebar.hide');
    },
    get closeExtras() {
      return m(isConversation() ? 'common.close_sidebar' : 'room.close_extras');
    },
    get noFiles() {
      return m(isConversation() ? 'room.conversation.no_files' : 'room.sidebar.no_files');
    },
    get clearNotice() {
      return m(
        isConversation() ? 'room.conversation.clear_notice' : 'room.notice.clear_confirm_title'
      );
    },
    get clearDescription() {
      return m(
        isConversation()
          ? 'room.conversation.clear_description'
          : 'room.notice.clear_confirm_description'
      );
    },
    get reply() {
      return m(isConversation() ? 'room.conversation.reply' : 'room.message.actions.reply_room');
    },
    get back() {
      return m(isConversation() ? 'common.back' : 'room.thread.back_to_room');
    },
    get archived() {
      return m(isConversation() ? 'room.conversation.archived' : 'room.system_events.archived');
    },
    get unarchived() {
      return m(isConversation() ? 'room.conversation.unarchived' : 'room.system_events.unarchived');
    },
    get callStarted() {
      return m(
        isConversation() ? 'room.conversation.call_started' : 'room.system_events.call_started'
      );
    },
    get readDenied() {
      return m(isConversation() ? 'room.conversation.read_denied' : 'room.timeline.read_denied');
    },
    get allMembers() {
      return m(
        isConversation() ? 'room.conversation.all_members' : 'composer.mention.all_room_members'
      );
    },
    get threads() {
      return m(isConversation() ? 'room.conversation.threads' : 'composer.threads_encouraged');
    },
    get searchMembers() {
      return m(
        isConversation() ? 'room.sidebar.search_members_placeholder' : 'room.sidebar.search_members'
      );
    },
    get leave() {
      return m(isConversation() ? 'room.conversation.leave' : 'room.leave.title');
    },
    get invite() {
      return m(isConversation() ? 'room.create.add_people' : 'room.invitation.invite');
    }
  };
}

const [getWording, setWording, hasWording] = createContext<ReturnType<typeof roomWording>>();
const defaultWording = roomWording(() => false);

/** Provide the room route's wording to its timeline, panels and composers. */
export function provideRoomWording(isConversation: () => boolean | undefined) {
  return setWording(roomWording(isConversation));
}

/** Standalone components use the standard room labels. */
export function useRoomWording() {
  return hasWording() ? getWording() : defaultWording;
}
