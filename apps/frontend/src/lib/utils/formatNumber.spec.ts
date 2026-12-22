import { afterEach, describe, expect, it } from 'vitest';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import { formatBytes, formatNumber } from './formatNumber';

afterEach(() => setReactiveLocale('en-GB'));

describe('formatBytes', () => {
  it.each([
    [0, '0 B'],
    [1023, '1,023 B'],
    [1024, '1 KB'],
    [1536, '1.5 KB'],
    [1023.94 * 1024, '1,023.9 KB'],
    [1023.99 * 1024, '1 MB'],
    [2 * 1024 ** 3, '2 GB'],
    [1024 ** 5, '1,024 TB']
  ])('formats %s bytes as %s', (bytes, expected) => {
    expect(formatBytes(bytes)).toBe(expected);
  });

  it('uses the app locale for decimals and grouping', () => {
    setReactiveLocale('de-DE');
    expect(formatBytes(1536)).toBe('1,5 KB');
    expect(formatBytes(1536, { exact: true })).toBe('1.536 B');
  });
});

describe('formatNumber', () => {
  it('formats numbers and keeps large integer counts exact in the app locale', () => {
    setReactiveLocale('de-DE');
    expect(formatNumber(1234.5)).toBe('1.234,5');
    expect(formatNumber(9007199254740993n)).toBe('9.007.199.254.740.993');
    expect(formatNumber('9007199254740993')).toBe('9.007.199.254.740.993');
    expect(formatNumber('unavailable')).toBe('unavailable');
  });
});
