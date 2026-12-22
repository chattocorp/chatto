import { expect, it } from 'vitest';
import { canonicalRoomName } from './roomName.js';

it.each([
  [' Straße ', 'strasse'],
  ['STRAẞE', 'strasse'],
  ['ΣΟΣ', 'σος'],
  ['ＣＡＦＥ́', 'Café']
])('folds equivalent public room names %s and %s', (left, right) => {
  expect(canonicalRoomName(left)).toEqual(canonicalRoomName(right));
});

it('preserves accents and dotless i in public room names', () => {
  expect(canonicalRoomName('Café')).not.toBe(canonicalRoomName('cafe'));
  expect(canonicalRoomName('Ꭰꭰ')).toBe('ꭰᎠ');
  expect(canonicalRoomName('ı')).not.toBe(canonicalRoomName('i'));
});
