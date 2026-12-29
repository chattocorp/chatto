import { expect, it } from 'vitest';
import { canonicalRoomName, hasDuplicateRoomName } from './roomName.js';

it.each([
  [' Straße ', 'strasse'],
  ['STRAẞE', 'strasse'],
  ['ΣΟΣ', 'σος'],
  ['ＣＡＦＥ́', 'Café']
])('folds equivalent room names %s and %s', (left, right) => {
  expect(canonicalRoomName(left)).toEqual(canonicalRoomName(right));
});

it('preserves accents and dotless i in room names', () => {
  expect(canonicalRoomName('Café')).not.toBe(canonicalRoomName('cafe'));
  expect(canonicalRoomName('Ꭰꭰ')).toBe('ꭰᎠ');
  expect(canonicalRoomName('ı')).not.toBe(canonicalRoomName('i'));
});

it('compares only visible named siblings and never the room itself', () => {
  const list = {
    rooms: [
      { id: 'self', name: 'Tea' },
      { id: 'other', name: 'Team  chat' },
      { id: 'empty', name: '' },
      { id: 'outside', name: 'Coffee' }
    ],
    roomGroups: [
      { id: 'one', roomIds: ['self', 'other', 'empty', 'hidden'] },
      { id: 'two', roomIds: ['outside'] }
    ]
  };
  const target = { roomId: 'self' };
  expect(hasDuplicateRoomName(list, 'TEA', target)).toBe(false);
  expect(hasDuplicateRoomName(list, 'Coffee', target)).toBe(false);
  expect(hasDuplicateRoomName(list, '', target)).toBe(false);
  expect(hasDuplicateRoomName(list, 'Team chat', target)).toBe(true);
  expect(hasDuplicateRoomName(list, 'Tea', { groupId: 'one' })).toBe(true);
  expect(hasDuplicateRoomName(list, 'Tea', { roomId: 'absent' })).toBe(false);
});
