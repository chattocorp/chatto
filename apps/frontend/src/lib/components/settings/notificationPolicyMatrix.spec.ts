import { describe, expect, it } from 'vitest';
import { RoomKind } from '@chatto/client/api/roomDirectory';
import {
  notificationPolicyCellApplicable,
  notificationPolicyColumns
} from './notificationPolicyMatrix';

const rooms = [
  { id: 'r1', name: 'general', viewerIsMember: true, type: RoomKind.CHANNEL },
  { id: 'r2', name: 'support', viewerIsMember: true, type: RoomKind.CHANNEL },
  { id: 'r3', name: 'hidden', viewerIsMember: false, type: RoomKind.CHANNEL },
  { id: 'd1', name: 'Morgan', viewerIsMember: true, type: RoomKind.DM }
] as Parameters<typeof notificationPolicyColumns>[2];
const groups = [
  { id: 'g1', name: 'Community', roomIds: ['r1', 'r3'] },
  { id: 'g2', name: 'Help', roomIds: ['r2'] }
] as Parameters<typeof notificationPolicyColumns>[1];

describe('notificationPolicyColumns', () => {
  it('includes invited channels for room invitation preferences without exposing uninvited rooms', () => {
    const invited = {
      ...rooms[2]!,
      viewerInvitation: {
        id: 'invite',
        senderId: 'sender',
        expiresAt: new Date(),
        viewerCanAccept: true
      }
    };
    const columns = notificationPolicyColumns(
      'Server',
      groups,
      [rooms[0]!, rooms[1]!, invited, rooms[3]!],
      ''
    );
    expect(columns.map((column) => column.key)).toContain('room:r3');
    expect(
      notificationPolicyCellApplicable(
        'roomInvitations',
        columns.find((column) => column.key === 'room:r3')!
      )
    ).toBe(true);
    expect(
      notificationPolicyCellApplicable(
        'roomInvitations',
        columns.find((column) => column.key === 'room:d1')!
      )
    ).toBe(false);
  });

  it('orders server, groups with member channels, ungrouped channels, then DMs', () => {
    expect(
      notificationPolicyColumns('Server', groups, rooms, '').map((column) => column.key)
    ).toEqual(['server', 'roomGroup:g1', 'room:r1', 'roomGroup:g2', 'room:r2', 'room:d1']);
  });

  it('retains the parent for a room match and all children for a group match', () => {
    expect(
      notificationPolicyColumns('Server', groups, rooms, 'general').map((column) => column.key)
    ).toEqual(['server', 'roomGroup:g1', 'room:r1']);
    expect(
      notificationPolicyColumns('Server', groups, rooms, 'help').map((column) => column.key)
    ).toEqual(['server', 'roomGroup:g2', 'room:r2']);
  });

  it.each(['directMessages', 'directCalls'] as const)(
    'limits %s to the server and DM conversations',
    (field) => {
      const columns = notificationPolicyColumns('Server', groups, rooms, '');
      const applicability = Object.fromEntries(
        columns.map((column) => [column.key, notificationPolicyCellApplicable(field, column)])
      );

      expect(applicability).toEqual({
        server: true,
        'roomGroup:g1': false,
        'room:r1': false,
        'roomGroup:g2': false,
        'room:r2': false,
        'room:d1': true
      });
      expect(
        columns.every((column) => notificationPolicyCellApplicable('directMentions', column))
      ).toBe(true);
    }
  );

  it.each(['roomMessages', 'roomCalls'] as const)(
    'limits %s to the server, groups, and channel rooms',
    (field) => {
      const columns = notificationPolicyColumns('Server', groups, rooms, '');
      const applicability = Object.fromEntries(
        columns.map((column) => [column.key, notificationPolicyCellApplicable(field, column)])
      );

      expect(applicability).toEqual({
        server: true,
        'roomGroup:g1': true,
        'room:r1': true,
        'roomGroup:g2': true,
        'room:r2': true,
        'room:d1': false
      });
    }
  );

  it('gives a conversation the direct-message row and keeps its calls and invitations', () => {
    const withConversation = [
      ...rooms,
      {
        id: 'c1',
        name: 'Weekend trip',
        viewerIsMember: true,
        type: RoomKind.CHANNEL,
        isPrivate: true,
        isConversation: true
      }
    ] as Parameters<typeof notificationPolicyColumns>[2];
    const conversation = notificationPolicyColumns('Server', groups, withConversation, '').find(
      (column) => column.key === 'room:c1'
    )!;

    expect(notificationPolicyCellApplicable('directMessages', conversation)).toBe(true);
    expect(notificationPolicyCellApplicable('roomMessages', conversation)).toBe(false);
    expect(notificationPolicyCellApplicable('directCalls', conversation)).toBe(false);
    expect(notificationPolicyCellApplicable('roomCalls', conversation)).toBe(true);
    expect(notificationPolicyCellApplicable('roomInvitations', conversation)).toBe(true);
  });
});
