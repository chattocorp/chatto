import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { m } from '$lib/i18n/messages';

/** Fill colour of the presence dot for an effective presence status. */
export const presenceDotColorClasses: Record<PresenceStatus, string> = {
  [PresenceStatus.UNSPECIFIED]: 'bg-presence-offline',
  [PresenceStatus.ONLINE]: 'bg-presence-online',
  [PresenceStatus.AWAY]: 'bg-presence-away',
  [PresenceStatus.DO_NOT_DISTURB]: 'bg-presence-do-not-disturb',
  [PresenceStatus.OFFLINE]: 'bg-presence-offline'
};

/**
 * Localized name of an effective presence status, as other users see it.
 * Unspecified presence reads as online, as in the current-user bar.
 */
export function presenceStatusLabel(status: PresenceStatus): string {
  switch (status) {
    case PresenceStatus.AWAY:
      return m('settings.profile.presence.away');
    case PresenceStatus.DO_NOT_DISTURB:
      return m('settings.profile.presence.do_not_disturb');
    case PresenceStatus.OFFLINE:
      return m('settings.profile.presence.offline');
    default:
      return m('settings.profile.presence.online');
  }
}
