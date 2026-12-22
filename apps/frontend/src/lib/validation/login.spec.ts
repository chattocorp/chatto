import { describe, it, expect } from 'vitest';
import {
  validateLogin,
  validateAndNormalizeLogin,
  getLoginChangeCooldownRemaining,
  formatCooldownRemaining,
  startsLoginCooldown,
  MAX_LOGIN_LENGTH,
  LOGIN_CHANGE_COOLDOWN_MS
} from './login';

describe('validateLogin', () => {
  const formatError =
    'Start and end with a letter or number. Separate blocks with a single dot, underscore or hyphen.';
  const characterError = 'Only letters, numbers, dots, dashes, underscores';

  it.each([
    'alice',
    'alice123',
    'alice.bob',
    'alice_bob',
    'alice-bob',
    'Alice',
    'a1234567890',
    '1alice',
    'ab',
    'a.b_c-3',
    '7-8',
    'a'.repeat(MAX_LOGIN_LENGTH)
  ])('accepts %j', (login) => {
    expect(validateLogin(login)).toEqual({ valid: true });
  });

  it.each([
    ['', 'Must be at least 2 characters'],
    ['a', 'Must be at least 2 characters'],
    ['a'.repeat(MAX_LOGIN_LENGTH + 1), 'Must be at most 254 characters'],
    ['.alice', formatError],
    ['_alice', formatError],
    ['-alice', formatError],
    ['alice.', formatError],
    ['alice..', formatError],
    ['a..b', formatError],
    ['a.', formatError],
    ['a...b', formatError],
    ['a--b', formatError],
    ['a__b', formatError],
    ['a.-b', formatError],
    ['a_-b', formatError],
    ['alice-', formatError],
    ['alice_', formatError],
    ['a-_b', formatError],
    ['alice bob', characterError],
    ['alice@bob', characterError],
    ['alice!', characterError],
    ['alice/bob', characterError],
    ['alice😀', characterError],
    ['алиса', characterError],
    ['álîce', characterError],
    ['#alice', characterError],
    ['alice\n', characterError]
  ])('rejects %j with a localized error', (login, error) => {
    expect(validateLogin(login)).toEqual({ valid: false, error });
  });
});

describe('validateAndNormalizeLogin', () => {
  it('returns normalized value on success preserving case', () => {
    const result = validateAndNormalizeLogin('  Alice  ');
    expect(result.valid).toBe(true);
    expect(result.normalized).toBe('Alice');
  });

  it('returns error on failure', () => {
    const result = validateAndNormalizeLogin('');
    expect(result.valid).toBe(false);
    expect(result.normalized).toBeUndefined();
  });
});

describe('getLoginChangeCooldownRemaining', () => {
  it('returns 0 when no last change date', () => {
    expect(getLoginChangeCooldownRemaining(null)).toBe(0);
  });

  it('returns 0 when cooldown has expired', () => {
    const thirtyOneDaysAgo = new Date(Date.now() - 31 * 24 * 60 * 60 * 1000);
    expect(getLoginChangeCooldownRemaining(thirtyOneDaysAgo)).toBe(0);
  });

  it('returns remaining time when cooldown is active', () => {
    const fiveDaysAgo = new Date(Date.now() - 5 * 24 * 60 * 60 * 1000);
    const remaining = getLoginChangeCooldownRemaining(fiveDaysAgo);
    // Should be approximately 25 days in ms
    expect(remaining).toBeGreaterThan(24 * 24 * 60 * 60 * 1000);
    expect(remaining).toBeLessThan(LOGIN_CHANGE_COOLDOWN_MS);
  });

  it('returns full cooldown when just changed', () => {
    const justNow = new Date();
    const remaining = getLoginChangeCooldownRemaining(justNow);
    // Should be close to full 30 days
    expect(remaining).toBeGreaterThan(LOGIN_CHANGE_COOLDOWN_MS - 1000);
  });
});

describe('formatCooldownRemaining', () => {
  it('returns empty string for zero', () => {
    expect(formatCooldownRemaining(0)).toBe('');
  });

  it('formats days', () => {
    expect(formatCooldownRemaining(5 * 24 * 60 * 60 * 1000)).toBe('5 days');
  });

  it('formats hours', () => {
    expect(formatCooldownRemaining(3 * 60 * 60 * 1000)).toBe('3 hours');
  });

  it('formats minutes', () => {
    expect(formatCooldownRemaining(15 * 60 * 1000)).toBe('15 minutes');
  });

  it('formats the duration for the requested locale', () => {
    expect(formatCooldownRemaining(5 * 24 * 60 * 60 * 1000, 'de-DE')).toBe('5 Tage');
    expect(formatCooldownRemaining(60 * 1000, 'en-GB')).toBe('1 minute');
  });

  it('formats single minute', () => {
    expect(formatCooldownRemaining(60 * 1000)).toBe('1 minute');
  });
});

describe('startsLoginCooldown', () => {
  it('starts the cooldown for a different login', () => {
    expect(startsLoginCooldown('helper_bot', 'renamed_bot')).toBe(true);
  });

  it('does not start the cooldown for a case-only change', () => {
    expect(startsLoginCooldown('helper_bot', 'Helper_Bot')).toBe(false);
  });
});
