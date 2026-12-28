/** Room shortcuts are projections of the ordinary delivery fields (FDR-012).
 * A preset has no stored identity. Calls, invitations and subscriptions stay independent.
 */
import {
  NotificationDeliveryMode as Mode,
  type NotificationPolicy,
  type NotificationPolicyPatch
} from './notifications.js';

/** The root cause in a DM or conversation is directMessages (ADR-134). */
export type MessagePolicyField = 'directMessages' | 'roomMessages';
export const notificationPresets = ['inherit', 'all', 'mentions', 'dot', 'off'] as const;
export type NotificationPreset = (typeof notificationPresets)[number];

/** Patch all applicable message causes in one write. Null removes an override. */
export function notificationPresetPatch(
  root: MessagePolicyField,
  preset: NotificationPreset
): NotificationPolicyPatch {
  const ordinary =
    preset === 'inherit'
      ? null
      : preset === 'all'
        ? Mode.PUSH_NOTIFICATION
        : preset === 'off'
          ? Mode.OFF
          : Mode.UNREAD_BADGE;
  const personal = preset === 'mentions' ? Mode.PUSH_NOTIFICATION : ordinary;
  return {
    [root]: ordinary,
    directMentions: personal,
    replies: personal,
    roleMentions: ordinary,
    hereMentions: ordinary,
    allMentions: ordinary,
    followedThreads: ordinary,
    reactions: preset === 'inherit' ? null : preset === 'all' ? Mode.IN_APP_NOTIFICATION : Mode.OFF
  };
}

/** A partial override stays custom even when inherited fields complete a preset. */
export function notificationPreset(
  root: MessagePolicyField,
  values: NotificationPolicy['overrides']
): NotificationPreset | 'custom' {
  return (
    notificationPresets.find((preset) =>
      Object.entries(notificationPresetPatch(root, preset)).every(
        ([field, mode]) => values[field as keyof typeof values] === mode
      )
    ) ?? 'custom'
  );
}

/** Identify the source of the default when the room overrides are cleared. */
export function messagePolicySource(
  root: MessagePolicyField,
  group?: Pick<NotificationPolicy, 'overrides'>
) {
  if (!group) return 'server';
  const fields = Object.keys(
    notificationPresetPatch(root, 'inherit')
  ) as (keyof NotificationPolicyPatch)[];
  const count = fields.filter((field) => group.overrides[field] !== null).length;
  return count === 0 ? 'server' : count === fields.length ? 'group' : 'mixed';
}
