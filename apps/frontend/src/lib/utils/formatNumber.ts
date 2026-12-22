import { getLocale } from '$lib/i18n/runtime';

/** Format a number or an integer count from the server in the active app locale. */
export function formatNumber(value: number | bigint | string): string {
  if (typeof value === 'string') {
    if (!/^[+-]?\d+$/.test(value)) return value;
    value = BigInt(value);
  }
  return new Intl.NumberFormat(getLocale()).format(value);
}

const byteUnits = ['B', 'KB', 'MB', 'GB', 'TB'];

/**
 * Format bytes in 1024 steps with at most one decimal, capping the unit at TB.
 * A rounded value carries to the next unit. Exact mode keeps the byte count for
 * comparisons where rounding would make two different sizes look equal.
 */
export function formatBytes(bytes: number, { exact = false } = {}): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '—';
  if (exact) return `${formatNumber(bytes)} B`;

  let unit = 0;
  let value = bytes;
  // 1023.95 rounds to 1024 with one decimal place.
  while (unit < byteUnits.length - 1 && value >= 1023.95) {
    value /= 1024;
    unit++;
  }

  return `${new Intl.NumberFormat(getLocale(), { maximumFractionDigits: 1 }).format(value)} ${byteUnits[unit]}`;
}
