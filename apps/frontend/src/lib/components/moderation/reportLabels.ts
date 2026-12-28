import {
  MessageReportCategory as Category,
  MessageReportAction as Action
} from '@chatto/client/api/messageReports';
import { m } from '$lib/i18n/messages';

/** Shared by the reporter and reviewer so the selected reason stays recognisable. */
export function reportCategories() {
  return [
    { value: String(Category.SPAM), tone: 'server' as const, label: m('room.moderation.spam') },
    {
      value: String(Category.HARASSMENT),
      tone: 'danger' as const,
      label: m('room.moderation.harassment')
    },
    {
      value: String(Category.ILLEGAL),
      tone: 'danger' as const,
      label: m('room.moderation.illegal')
    },
    { value: String(Category.OTHER), tone: 'neutral' as const, label: m('room.moderation.other') }
  ];
}

export function decisionLabel(action: Action) {
  switch (action) {
    case Action.DISMISS:
      return m('common.dismiss');
    case Action.DELETE_MESSAGE:
      return m('room.message.delete_title');
    case Action.REMOVE_FROM_ROOM:
      return m('room.moderation.remove_action');
    case Action.DEACTIVATE_ACCOUNT:
      return m('admin.members.deactivate');
    default:
      return '';
  }
}
