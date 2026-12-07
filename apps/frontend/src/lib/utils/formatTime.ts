/**
 * Centralized time formatting utilities that respect user settings.
 *
 * All functions accept either a Date object or an ISO string.
 * When timezone/timeFormat are unset, browser defaults are used.
 *
 * Intl.DateTimeFormat instances are cached because construction is expensive
 * (parses locale + timezone data). The cache is keyed by serialized options,
 * so formatters are reused across calls with the same settings.
 */

import { TimeFormat } from '@chatto/api-types/api/v1/viewer_pb';
import { getBrowserLocale, getFormattingLocale, getLocale } from '$lib/i18n/runtime';
import { m } from '$lib/i18n/messages';

const DAY_MS = 24 * 60 * 60 * 1000;

export type TimeFormatSettings = {
  effectiveTimezone: string | undefined;
  effectiveHour12: boolean | undefined;
};

export type ViewerTimeSettings = {
  timezone?: string | null;
  timeFormat: TimeFormat;
};

export function hour12ForTimeFormat(timeFormat: TimeFormat): boolean | undefined {
  if (timeFormat === TimeFormat.TIME_FORMAT_12_HOUR) return true;
  if (timeFormat === TimeFormat.TIME_FORMAT_24_HOUR) return false;
  return undefined;
}

/** Convert the canonical per-server viewer settings into display formatting options. */
export function timeFormatSettingsFor(
  settings: ViewerTimeSettings | null | undefined
): TimeFormatSettings {
  return {
    effectiveTimezone: settings?.timezone || undefined,
    effectiveHour12:
      settings?.timeFormat === undefined ? undefined : hour12ForTimeFormat(settings.timeFormat)
  };
}

function toDate(date: Date | string): Date {
  return typeof date === 'string' ? new Date(date) : date;
}

/** Cache of Intl.DateTimeFormat instances keyed by locale + options. */
const formatterCache = new Map<string, Intl.DateTimeFormat>();

function getFormatter(
  locale: string | undefined,
  options: Intl.DateTimeFormatOptions
): Intl.DateTimeFormat {
  const key = `${locale ?? ''}:${JSON.stringify(options)}`;
  let fmt = formatterCache.get(key);
  if (!fmt) {
    fmt = new Intl.DateTimeFormat(locale, options);
    formatterCache.set(key, fmt);
  }
  return fmt;
}

function regionalLocale(locale: string): string {
  try {
    return new Intl.Locale(locale).region ? locale : getBrowserLocale();
  } catch {
    return locale;
  }
}

/** Format translated values using the browser region's field order and punctuation. */
function formatVisibleDateTime(
  date: Date,
  locale: string,
  options: Intl.DateTimeFormatOptions
): string {
  const calendar = getFormatter(locale, options).resolvedOptions().calendar;
  const sharedOptions = { ...options, calendar };
  const regionalFormatter = getFormatter(regionalLocale(locale), sharedOptions);
  const localizedOptions =
    options.hour !== undefined && options.hour12 === undefined
      ? { ...sharedOptions, hour12: regionalFormatter.resolvedOptions().hour12 }
      : sharedOptions;
  const localizedParts = getFormatter(locale, localizedOptions).formatToParts(date);
  const localizedValues = new Map(
    localizedParts.filter((part) => part.type !== 'literal').map((part) => [part.type, part.value])
  );

  return regionalFormatter
    .formatToParts(date)
    .map((part) =>
      part.type === 'literal' ? part.value : (localizedValues.get(part.type) ?? part.value)
    )
    .join('')
    .replace(/[\u00a0\u202f]/g, ' ');
}

function activeLocale(): string {
  return getLocale();
}

type DateParts = {
  year: number;
  month: number;
  day: number;
};

type WeekInfo = {
  firstDay?: number;
};

type LocaleWithWeekInfo = {
  weekInfo?: WeekInfo;
  getWeekInfo?: () => WeekInfo;
};

export type FileDateGroup = {
  key: string;
  label: string;
};

export type ActivityDateSection<T> = {
  key: string;
  label: string;
  items: T[];
};

function dateParts(date: Date, settings: TimeFormatSettings): DateParts {
  const fmt = getFormatter('en-US', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    timeZone: settings.effectiveTimezone
  });
  const parts = fmt.formatToParts(date);
  const value = (type: string) => Number(parts.find((part) => part.type === type)?.value ?? 0);
  return {
    year: value('year'),
    month: value('month'),
    day: value('day')
  };
}

function daySerial(parts: DateParts): number {
  return Math.floor(Date.UTC(parts.year, parts.month - 1, parts.day) / DAY_MS);
}

function weekday(parts: DateParts): number {
  return new Date(Date.UTC(parts.year, parts.month - 1, parts.day)).getUTCDay();
}

function normalizeFirstDay(firstDay: number | undefined): number | null {
  if (typeof firstDay !== 'number' || !Number.isInteger(firstDay)) return null;
  if (firstDay === 7) return 0;
  if (firstDay >= 1 && firstDay <= 6) return firstDay;
  if (firstDay === 0) return 0;
  return null;
}

export function firstDayOfWeekForLocale(locale?: string): number {
  const fallback = 1;
  const localeName = getFormattingLocale(locale ?? activeLocale());
  if (!localeName || typeof Intl.Locale !== 'function') return fallback;

  try {
    const intlLocale = new Intl.Locale(localeName) as LocaleWithWeekInfo;
    const info = intlLocale.weekInfo ?? intlLocale.getWeekInfo?.();
    return normalizeFirstDay(info?.firstDay) ?? fallback;
  } catch {
    return fallback;
  }
}

function startOfWeekSerial(parts: DateParts, firstDay: number): number {
  const currentWeekday = weekday(parts);
  const offset = (currentWeekday - firstDay + 7) % 7;
  return daySerial(parts) - offset;
}

/**
 * Format a message timestamp (e.g., "2:30 PM" or "14:30").
 */
export function formatMessageTime(
  date: Date | string,
  settings: TimeFormatSettings,
  locale: string = activeLocale()
): string {
  return formatVisibleDateTime(toDate(date), locale, {
    hour: '2-digit',
    minute: '2-digit',
    hour12: settings.effectiveHour12,
    timeZone: settings.effectiveTimezone
  });
}

/**
 * Format one hour of the day (0–23) as message times show it (e.g., "14" or "02 PM").
 * Use it to label hour choices so that they follow the viewer's 12/24-hour setting.
 */
export function formatHourOfDay(
  hour: number,
  settings: Pick<TimeFormatSettings, 'effectiveHour12'>,
  locale: string = activeLocale()
): string {
  return formatVisibleDateTime(new Date(Date.UTC(2000, 0, 1, hour)), locale, {
    hour: '2-digit',
    hour12: settings.effectiveHour12,
    timeZone: 'UTC'
  });
}

/**
 * Format a date for display (e.g., "Jan 15, 2025").
 */
export function formatDate(
  date: Date | string,
  settings: TimeFormatSettings,
  locale: string = activeLocale()
): string {
  return formatVisibleDateTime(toDate(date), locale, {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    timeZone: settings.effectiveTimezone
  });
}

/**
 * Format a date with time for display (e.g., "November 15, 2025, 02:30 PM").
 */
export function formatDateTime(
  date: Date | string,
  settings: TimeFormatSettings,
  locale: string = activeLocale()
): string {
  return formatVisibleDateTime(toDate(date), locale, {
    year: 'numeric',
    month: 'long',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    hour12: settings.effectiveHour12,
    timeZone: settings.effectiveTimezone
  });
}

/**
 * Format a compact timestamp for dense UI: the time for today, the month and
 * day for this year, and the full short date for earlier years. Pair it with
 * {@link formatDateTime} as the accessible full value.
 */
export function formatCompactDateTime(
  date: Date | string,
  settings: TimeFormatSettings,
  locale: string = activeLocale(),
  now: Date = new Date()
): string {
  const d = toDate(date);
  if (isSameDay(d, now, settings)) return formatMessageTime(d, settings, locale);
  const yearFmt = getFormatter('en-US', { year: 'numeric', timeZone: settings.effectiveTimezone });
  if (yearFmt.format(d) !== yearFmt.format(now)) return formatDate(d, settings, locale);
  return formatVisibleDateTime(d, locale, {
    month: 'short',
    day: 'numeric',
    timeZone: settings.effectiveTimezone
  });
}

/**
 * Format the date and time of a post on a page without day separators, such
 * as a Forum topic: "Today 12:46", "Yesterday 12:46", or "3 Dec 2026, 12:46".
 * Pair it with {@link formatDateTime} as the accessible full value.
 */
export function formatPostDateTime(
  date: Date | string,
  settings: TimeFormatSettings,
  locale: string = activeLocale(),
  now: Date = new Date()
): string {
  const d = toDate(date);
  const time = formatMessageTime(d, settings, locale);
  if (isSameDay(d, now, settings)) return m('ui.dates.today_at', { time });
  const yesterday = new Date(now);
  yesterday.setDate(yesterday.getDate() - 1);
  if (isSameDay(d, yesterday, settings)) return m('ui.dates.yesterday_at', { time });
  return formatVisibleDateTime(d, locale, {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    hour12: settings.effectiveHour12,
    timeZone: settings.effectiveTimezone
  });
}

/**
 * Check if two dates fall on the same calendar day in the user's timezone.
 */
export function isSameDay(date1: Date, date2: Date, settings: TimeFormatSettings): boolean {
  const fmt = getFormatter('en-US', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    timeZone: settings.effectiveTimezone
  });
  return fmt.format(date1) === fmt.format(date2);
}

/**
 * Format a day separator label ("Today", "Yesterday", or a full date).
 */
export function formatDayLabel(
  date: Date | string,
  settings: TimeFormatSettings,
  locale: string = activeLocale()
): string {
  const d = toDate(date);
  const now = new Date();

  if (isSameDay(d, now, settings)) {
    return m('ui.dates.today');
  }

  const yesterday = new Date(now);
  yesterday.setDate(yesterday.getDate() - 1);
  if (isSameDay(d, yesterday, settings)) {
    return m('ui.dates.yesterday');
  }

  const tz = settings.effectiveTimezone;
  const yearFmt = getFormatter('en-US', { year: 'numeric', timeZone: tz });
  const sameYear = yearFmt.format(d) === yearFmt.format(now);

  return formatVisibleDateTime(d, locale, {
    weekday: 'long',
    month: 'long',
    day: 'numeric',
    year: sameYear ? undefined : 'numeric',
    timeZone: tz
  });
}

export function formatMonthYear(
  date: Date | string,
  settings: TimeFormatSettings,
  locale: string = activeLocale()
): string {
  return formatVisibleDateTime(toDate(date), locale, {
    month: 'long',
    year: 'numeric',
    timeZone: settings.effectiveTimezone
  });
}

export function fileDateGroup(
  date: Date | string,
  settings: TimeFormatSettings,
  now: Date = new Date(),
  locale: string = activeLocale()
): FileDateGroup {
  const d = toDate(date);
  const itemParts = dateParts(d, settings);
  const nowParts = dateParts(now, settings);
  const daysAgo = daySerial(nowParts) - daySerial(itemParts);

  if (daysAgo === 0) return { key: 'today', label: m('ui.dates.today') };
  if (daysAgo === 1) return { key: 'yesterday', label: m('ui.dates.yesterday') };

  const firstDay = firstDayOfWeekForLocale(locale);
  if (startOfWeekSerial(itemParts, firstDay) === startOfWeekSerial(nowParts, firstDay)) {
    return { key: 'this-week', label: m('ui.dates.this_week') };
  }

  if (itemParts.year === nowParts.year && itemParts.month === nowParts.month) {
    return { key: 'this-month', label: m('ui.dates.this_month') };
  }

  return {
    key: `month:${itemParts.year}-${String(itemParts.month).padStart(2, '0')}`,
    label: formatMonthYear(d, settings, locale)
  };
}

/**
 * Group newest-first activity records under stable, localized date headings.
 * Records without an activity timestamp are omitted.
 */
export function groupByActivityDate<T>(
  items: readonly T[],
  activityAt: (item: T) => Date | string | null | undefined,
  settingsFor: (item: T) => TimeFormatSettings,
  now: Date = new Date(),
  locale: string = activeLocale()
): ActivityDateSection<T>[] {
  const sections: ActivityDateSection<T>[] = [];

  for (const item of items) {
    const timestamp = activityAt(item);
    if (!timestamp) continue;

    const settings = settingsFor(item);
    const dateGroup = fileDateGroup(timestamp, settings, now, locale);
    const label =
      dateGroup.key === 'this-month'
        ? formatMonthYear(timestamp, settings, locale)
        : dateGroup.label;
    const itemParts = dateParts(toDate(timestamp), settings);
    const key =
      dateGroup.key === 'this-month'
        ? `this-month:${itemParts.year}-${String(itemParts.month).padStart(2, '0')}`
        : dateGroup.key;
    let section = sections.find((candidate) => candidate.key === key);
    if (!section) {
      section = { key, label, items: [] };
      sections.push(section);
    }
    section.items.push(item);
  }

  return sections;
}

/** Group dated activity by calendar day in each item's viewer timezone, retaining input order. */
export function groupByActivityDay<T>(
  items: readonly T[],
  activityAt: (item: T) => Date | string | null,
  settingsFor: (item: T) => TimeFormatSettings,
  now: Date = new Date(),
  locale: string = activeLocale()
): ActivityDateSection<T>[] {
  const sections = new Map<string, ActivityDateSection<T>>();
  for (const item of items) {
    const timestamp = activityAt(item);
    if (!timestamp) continue;
    const settings = settingsFor(item);
    const parts = dateParts(toDate(timestamp), settings);
    const daysAgo = daySerial(dateParts(now, settings)) - daySerial(parts);
    const key =
      daysAgo === 0
        ? 'today'
        : daysAgo === 1
          ? 'yesterday'
          : `${parts.year}-${parts.month}-${parts.day}`;
    let section = sections.get(key);
    if (!section) {
      const label =
        daysAgo === 0
          ? m('ui.dates.today')
          : daysAgo === 1
            ? m('ui.dates.yesterday')
            : formatDate(timestamp, settings, locale);
      section = { key, label, items: [] };
      sections.set(key, section);
    }
    section.items.push(item);
  }
  return [...sections.values()];
}

/** Format recent activity as elapsed time and older activity as a calendar date. */
export function formatRelativeTime(
  timestamp: Date | string | null | undefined,
  settings: TimeFormatSettings,
  locale: string = activeLocale(),
  now: Date = new Date()
): string {
  if (!timestamp) return '';

  const date = toDate(timestamp);
  const diffMinutes = Math.floor((now.getTime() - date.getTime()) / 60_000);
  const diffHours = Math.floor(diffMinutes / 60);
  const diffDays = Math.floor(diffHours / 24);

  if (diffMinutes < 1) return m('chat.notifications.time_now');
  if (diffMinutes < 60) return m('chat.notifications.time_minutes', { count: diffMinutes });
  if (diffHours < 24) return m('chat.notifications.time_hours', { count: diffHours });
  if (diffDays < 7) return m('chat.notifications.time_days', { count: diffDays });
  return formatDate(date, settings, locale);
}

/** UTC offset of a time zone at one instant, in minutes. Undefined is the browser zone. */
function utcOffsetMinutes(at: Date, timeZone: string | undefined): number | null {
  const name = getFormatter('en-US', { timeZone, timeZoneName: 'longOffset' })
    .formatToParts(at)
    .find((part) => part.type === 'timeZoneName')?.value;
  if (name === 'GMT') return 0;
  const match = name?.match(/^GMT([+-])(\d{2}):(\d{2})$/);
  if (!match) return null;
  const minutes = Number(match[2]) * 60 + Number(match[3]);
  return match[1] === '-' ? -minutes : minutes;
}

/**
 * Minutes that a shared profile time zone is ahead of the viewer's effective
 * zone at one instant. Negative values are behind. Returns null for an unknown zone.
 */
export function timeZoneDifferenceMinutes(
  zone: string,
  settings: TimeFormatSettings,
  at: Date = new Date()
): number | null {
  try {
    const target = utcOffsetMinutes(at, zone);
    const viewer = utcOffsetMinutes(at, settings.effectiveTimezone);
    return target === null || viewer === null ? null : target - viewer;
  } catch {
    return null;
  }
}

/** Format an absolute number of minutes as hours in the active locale, such as "5.5 hrs". */
export function formatHourDifference(minutes: number, locale: string = activeLocale()): string {
  return new Intl.NumberFormat(locale, {
    style: 'unit',
    unit: 'hour',
    unitDisplay: 'short',
    maximumFractionDigits: 2
  }).format(Math.abs(minutes) / 60);
}
