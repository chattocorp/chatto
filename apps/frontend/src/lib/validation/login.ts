/**
 * Login/username validation matching the backend rules.
 *
 * Allowed: ASCII letters, digits, periods, underscores, hyphens.
 * Must start with a letter or digit and cannot contain consecutive or trailing periods.
 * Each server enforces its configured maximum when assigning a username.
 * Mixed case is preserved; uniqueness and login are case-insensitive.
 */

import { m } from '$lib/i18n/messages';
import { getLocale } from '$lib/i18n/runtime';
import type { ValidationResult } from './displayName';

/** Maximum supported by the protocol. A server can enforce a lower limit. */
export const MAX_LOGIN_LENGTH = 254;

/** Minimum login length in characters (matching backend) */
const MIN_LOGIN_LENGTH = 2;

/** Cooldown duration in milliseconds (30 days, matching backend) */
export const LOGIN_CHANGE_COOLDOWN_MS = 30 * 24 * 60 * 60 * 1000;

/**
 * Validate a new or changed username. Returns a localized error for invalid input.
 */
export function validateLogin(login: string): ValidationResult {
  if (login.length < MIN_LOGIN_LENGTH) {
    return { valid: false, error: m('common.validation.username_min') };
  }
  if (login.length > MAX_LOGIN_LENGTH) {
    return { valid: false, error: m('common.validation.username_max', { max: MAX_LOGIN_LENGTH }) };
  }
  if (/[^a-zA-Z0-9._-]/.test(login)) {
    return { valid: false, error: m('common.validation.username_charset') };
  }
  if (!/^[a-zA-Z0-9]/.test(login)) {
    return { valid: false, error: m('common.validation.username_start_alphanumeric') };
  }
  if (login.includes('..')) {
    return { valid: false, error: m('common.validation.username_no_consecutive_periods') };
  }
  if (login.endsWith('.')) {
    return { valid: false, error: m('common.validation.username_no_trailing_period') };
  }
  return { valid: true };
}

/**
 * Validate and normalize a login.
 * Returns the validation result. If valid, the normalized login is in the result.
 */
export function validateAndNormalizeLogin(
  login: string
): ValidationResult & { normalized?: string } {
  const normalized = login.trim();
  const result = validateLogin(normalized);
  if (result.valid) {
    return { ...result, normalized };
  }
  return result;
}

/**
 * Get the remaining cooldown time in milliseconds.
 * Returns 0 if no cooldown is active.
 */
export function getLoginChangeCooldownRemaining(lastChangeDate: Date | null): number {
  if (!lastChangeDate) return 0;
  const elapsed = Date.now() - lastChangeDate.getTime();
  const remaining = LOGIN_CHANGE_COOLDOWN_MS - elapsed;
  return remaining > 0 ? remaining : 0;
}

/**
 * Format a cooldown duration in milliseconds as a localized duration, such as
 * "5 days" or "5 Tage". The result is interpolated into translated messages.
 */
export function formatCooldownRemaining(ms: number, locale: string = getLocale()): string {
  if (ms <= 0) return '';
  const format = (value: number, unit: 'day' | 'hour' | 'minute') =>
    new Intl.NumberFormat(locale, { style: 'unit', unit, unitDisplay: 'long' }).format(value);

  const days = Math.ceil(ms / (24 * 60 * 60 * 1000));
  if (days > 1) return format(days, 'day');

  const hours = Math.ceil(ms / (60 * 60 * 1000));
  if (hours > 1) return format(hours, 'hour');

  return format(Math.ceil(ms / (60 * 1000)), 'minute');
}

/**
 * True when changing `previous` to `next` starts the login cooldown. Case-only
 * changes keep the same identity, so the server neither checks nor starts it.
 */
export function startsLoginCooldown(previous: string, next: string): boolean {
  return previous.toLowerCase() !== next.toLowerCase();
}
