import { describe, expect, it } from 'vitest';
import {
  NotificationDeliveryMode as Mode,
  type NotificationPolicyOverrides
} from './notifications.js';
import {
  notificationPreset,
  notificationPresetPatch,
  notificationPresets,
  messagePolicySource
} from './notificationPresets.js';

const empty: NotificationPolicyOverrides = {
  directMessages: null,
  roomMessages: null,
  directCalls: null,
  roomCalls: null,
  roomInvitations: null,
  replies: null,
  directMentions: null,
  roleMentions: null,
  allMentions: null,
  hereMentions: null,
  followedThreads: null,
  followedRooms: null,
  reactions: null
};

describe('room delivery shortcuts', () => {
  it.each(['roomMessages', 'directMessages'] as const)(
    'round trips the applicable %s fields only',
    (root) => {
      for (const preset of notificationPresets) {
        const patch = notificationPresetPatch(root, preset);
        expect(Object.keys(patch).sort()).toEqual(
          [
            root,
            'directMentions',
            'replies',
            'roleMentions',
            'hereMentions',
            'allMentions',
            'followedThreads',
            'reactions'
          ].sort()
        );
        expect(notificationPreset(root, { ...empty, ...patch, roomCalls: Mode.OFF })).toBe(preset);
        const { reactions, ...messages } = patch;
        if (preset === 'all') {
          expect(reactions).toBe(Mode.IN_APP_NOTIFICATION);
          expect(Object.values(messages).every((value) => value === Mode.PUSH_NOTIFICATION)).toBe(
            true
          );
        }
        if (preset === 'dot') {
          expect(reactions).toBe(Mode.OFF);
          expect(Object.values(messages).every((value) => value === Mode.UNREAD_BADGE)).toBe(true);
        }
        if (preset === 'inherit')
          expect(Object.values(patch).every((value) => value === null)).toBe(true);
        if (preset === 'off')
          expect(Object.values(patch).every((value) => value === Mode.OFF)).toBe(true);
      }
    }
  );
  it('only pushes personal mentions and replies in the mentions preset', () => {
    expect(notificationPresetPatch('directMessages', 'mentions')).toEqual({
      directMessages: Mode.UNREAD_BADGE,
      directMentions: Mode.PUSH_NOTIFICATION,
      replies: Mode.PUSH_NOTIFICATION,
      roleMentions: Mode.UNREAD_BADGE,
      hereMentions: Mode.UNREAD_BADGE,
      allMentions: Mode.UNREAD_BADGE,
      followedThreads: Mode.UNREAD_BADGE,
      reactions: Mode.OFF
    });
  });
  it('distinguishes partial overrides from explicit presets and inheritance', () => {
    const root = 'roomMessages';
    const overrides = { ...empty, roomMessages: Mode.OFF };
    expect(notificationPreset(root, overrides)).toBe('custom');
    expect(messagePolicySource(root)).toBe('server');
    expect(messagePolicySource(root, { overrides })).toBe('mixed');
    expect(messagePolicySource(root, { overrides: { ...empty, roomCalls: Mode.OFF } })).toBe(
      'server'
    );
    expect(
      messagePolicySource(root, {
        overrides: { ...empty, ...notificationPresetPatch(root, 'all') }
      })
    ).toBe('group');
  });
});
