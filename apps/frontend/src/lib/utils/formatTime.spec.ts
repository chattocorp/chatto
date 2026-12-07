import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import {
  fileDateGroup,
  firstDayOfWeekForLocale,
  formatRelativeTime,
  formatMessageTime,
  formatDate,
  formatDateTime,
  formatMonthYear,
  formatDayLabel,
  formatHourDifference,
  timeZoneDifferenceMinutes,
  formatCompactDateTime,
  formatPostDateTime,
  groupByActivityDate,
  groupByActivityDay,
  isSameDay,
  type TimeFormatSettings
} from './formatTime';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';

function settings(timezone: string | undefined, hour12?: boolean): TimeFormatSettings {
  return {
    effectiveTimezone: timezone,
    effectiveHour12: hour12
  };
}

const utc12 = settings('UTC', false);
const utc12h = settings('UTC', true);

function setBrowserLocale(locale: string): void {
  vi.stubGlobal('navigator', { languages: [locale], language: locale });
}

afterEach(() => vi.unstubAllGlobals());

describe('groupByActivityDay', () => {
  it('leaves missing timestamps out of dated sections', () => {
    const dates = [null, '2026-10-12T12:00:00Z'];
    const sections = groupByActivityDay(
      dates,
      (date) => date,
      () => settings('UTC'),
      new Date('2026-10-29T12:00:00Z'),
      'en-GB'
    );
    expect(sections).toHaveLength(1);
    expect(sections[0].items).toEqual([dates[1]]);
  });
  it('keeps older days separate and groups midnight boundaries in the viewer timezone', () => {
    const dates = ['2026-10-12T22:30:00Z', '2026-10-12T21:30:00Z', '2026-10-11T22:30:00Z'];
    const sections = groupByActivityDay(
      dates,
      (date) => date,
      () => settings('Europe/Berlin'),
      new Date('2026-10-29T12:00:00Z'),
      'en-GB'
    );
    expect(sections.map(({ key, items }) => ({ key, items }))).toEqual([
      { key: '2026-10-13', items: [dates[0]] },
      { key: '2026-10-12', items: [dates[1], dates[2]] }
    ]);
    expect(sections.map(({ label }) => label)).toEqual(['13 Oct 2026', '12 Oct 2026']);
  });
});

describe('formatMessageTime', () => {
  it('uses the selected British English region for the automatic time format', () => {
    expect(formatMessageTime('2025-04-27T14:30:00Z', settings('UTC'), 'en-GB')).toBe('14:30');
  });

  it('uses the selected US English region for the automatic time format', () => {
    expect(formatMessageTime('2025-04-27T14:30:00Z', settings('UTC'), 'en-US')).toBe('02:30 PM');
  });

  it('keeps the browser time cycle when the active language differs', () => {
    setBrowserLocale('en-US');
    expect(formatMessageTime('2025-04-27T14:30:00Z', settings('UTC'), 'de')).toBe('02:30 PM');
  });

  it('formats UTC time in 24-hour format', () => {
    expect(formatMessageTime('2025-04-27T14:30:00Z', utc12, 'en-US')).toBe('14:30');
  });

  it('formats UTC time in 12-hour format with AM/PM', () => {
    expect(formatMessageTime('2025-04-27T14:30:00Z', utc12h, 'en-GB')).toBe('02:30 pm');
  });

  it('respects timezone offsets', () => {
    const tokyo = settings('Asia/Tokyo', false);
    expect(formatMessageTime('2025-04-27T14:30:00Z', tokyo)).toBe('23:30');
  });

  it('accepts a Date object', () => {
    expect(formatMessageTime(new Date('2025-04-27T14:30:00Z'), utc12)).toBe('14:30');
  });
});

describe('formatDate', () => {
  it('uses the selected regional English date order', () => {
    expect(formatDate('2025-04-27T14:30:00Z', utc12, 'en-GB')).toBe('27 Apr 2025');
  });

  it('keeps translated date text while applying the browser region', () => {
    setBrowserLocale('en-GB');
    expect(formatDate('2025-04-27T14:30:00Z', utc12, 'de')).toBe('27 Apr. 2025');
  });

  it('keeps browser date ordering when the active language differs', () => {
    setBrowserLocale('en-US');
    expect(formatDate('2025-04-27T14:30:00Z', utc12, 'de')).toBe('Apr. 27, 2025');
  });

  it('uses one calendar when combining regional patterns with translated values', () => {
    setBrowserLocale('en-US-u-ca-islamic');
    expect(formatDate('2025-04-27T14:30:00Z', utc12, 'de')).toBe('Apr. 27, 2025');
  });

  it('formats a date in long-month/short style', () => {
    expect(formatDate('2025-04-27T14:30:00Z', utc12)).toMatch(/27\s*Apr\s*2025/);
  });

  it('uses an explicit locale for visible date labels', () => {
    expect(formatDate('2025-04-27T14:30:00Z', utc12, 'de-DE')).toMatch(/27\. Apr\.? 2025/);
  });

  it('crosses midnight in non-UTC zone correctly', () => {
    // 2025-04-27T01:00Z is still 2025-04-26 in Los Angeles
    const la = settings('America/Los_Angeles', false);
    expect(formatDate('2025-04-27T01:00:00Z', la)).toMatch(/26\s*Apr/);
  });
});

describe('formatDateTime', () => {
  it('includes both date and time', () => {
    const out = formatDateTime('2025-04-27T14:30:00Z', utc12);
    expect(out).toMatch(/27\s*April\s*2025/);
    expect(out).toContain('14:30');
  });

  it('uses an explicit locale for visible date-time labels', () => {
    const out = formatDateTime('2025-04-27T14:30:00Z', utc12, 'de-DE');
    expect(out).toMatch(/27\. April 2025/);
    expect(out).toContain('14:30');
  });
});

describe('formatMonthYear', () => {
  it('formats the month and year in the user timezone', () => {
    const la = settings('America/Los_Angeles', false);
    expect(formatMonthYear('2026-06-01T01:00:00Z', la)).toMatch(/May\s*2026/);
  });

  it('uses an explicit locale for visible month-year labels', () => {
    const la = settings('America/Los_Angeles', false);
    expect(formatMonthYear('2026-06-01T01:00:00Z', la, 'de-DE')).toBe('Mai 2026');
  });
});

describe('isSameDay', () => {
  it('returns true for same UTC day', () => {
    expect(
      isSameDay(new Date('2025-04-27T01:00:00Z'), new Date('2025-04-27T23:00:00Z'), utc12)
    ).toBe(true);
  });

  it('returns false for different UTC days', () => {
    expect(
      isSameDay(new Date('2025-04-27T23:00:00Z'), new Date('2025-04-28T01:00:00Z'), utc12)
    ).toBe(false);
  });

  it('is timezone-aware: same local day across UTC midnight', () => {
    const la = settings('America/Los_Angeles', false);
    // 2025-04-27T05:00Z = 2025-04-26 22:00 LA, 2025-04-27T07:00Z = 2025-04-27 00:00 LA
    // Different local day in LA
    expect(isSameDay(new Date('2025-04-27T05:00:00Z'), new Date('2025-04-27T07:00:00Z'), la)).toBe(
      false
    );
  });
});

describe('formatCompactDateTime', () => {
  const now = new Date('2025-04-27T12:00:00Z');

  it('shows only the time for today', () => {
    expect(formatCompactDateTime('2025-04-27T08:05:00Z', utc12, 'en-GB', now)).toBe('08:05');
  });

  it('shows month and day for earlier days this year', () => {
    expect(formatCompactDateTime('2025-03-10T12:00:00Z', utc12, 'en-GB', now)).toBe('10 Mar');
  });

  it('includes the year for earlier years', () => {
    expect(formatCompactDateTime('2024-03-10T12:00:00Z', utc12, 'en-GB', now)).toBe('10 Mar 2024');
  });

  it('uses the viewer timezone for the day boundary', () => {
    const berlin = settings('Europe/Berlin', false);
    expect(formatCompactDateTime('2025-04-26T22:30:00Z', berlin, 'en-GB', now)).toBe('00:30');
  });
});

describe('formatPostDateTime', () => {
  const now = new Date('2026-12-07T12:00:00Z');

  it('names today and yesterday with the time', () => {
    expect(formatPostDateTime('2026-12-07T08:05:00Z', utc12, 'en-GB', now)).toBe('Today 08:05');
    expect(formatPostDateTime('2026-12-06T21:40:00Z', utc12h, 'en-GB', now)).toBe(
      'Yesterday 09:40 pm'
    );
  });

  it('shows the full date with the time for earlier days', () => {
    expect(formatPostDateTime('2026-12-03T12:46:00Z', utc12, 'en-GB', now)).toBe(
      '3 Dec 2026, 12:46'
    );
  });
});

describe('formatDayLabel', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2025-04-27T12:00:00Z'));
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('returns "Today" for today', () => {
    expect(formatDayLabel('2025-04-27T08:00:00Z', utc12)).toBe('Today');
  });

  it('returns "Yesterday" for yesterday', () => {
    expect(formatDayLabel('2025-04-26T08:00:00Z', utc12)).toBe('Yesterday');
  });

  it('returns weekday + month + day for same year, older than yesterday', () => {
    const out = formatDayLabel('2025-03-10T12:00:00Z', utc12);
    expect(out).toMatch(/Monday/);
    expect(out).toMatch(/March/);
    expect(out).toMatch(/10/);
    expect(out).not.toMatch(/2025/);
  });

  it('includes year for prior years', () => {
    const out = formatDayLabel('2024-03-10T12:00:00Z', utc12);
    expect(out).toMatch(/March/);
    expect(out).toMatch(/2024/);
  });

  it('uses the active locale for relative and formatted labels', async () => {
    await loadLocaleMessages('de-DE');
    setReactiveLocale('de-DE');

    try {
      expect(formatDayLabel('2025-04-27T08:00:00Z', utc12)).toBe('Heute');
      expect(formatDayLabel('2025-03-10T12:00:00Z', utc12, 'de-DE')).toMatch(/Montag/);
    } finally {
      await loadLocaleMessages('en-GB');
      setReactiveLocale('en-GB');
    }
  });
});

describe('firstDayOfWeekForLocale', () => {
  it('uses locale week information when available', () => {
    expect(firstDayOfWeekForLocale('en-US')).toBe(0);
    expect(firstDayOfWeekForLocale('de-DE')).toBe(1);
  });

  it('falls back to Monday for invalid locale input', () => {
    expect(firstDayOfWeekForLocale('invalid_locale')).toBe(1);
  });

  it('uses the active regional content locale when no explicit locale is passed', () => {
    setBrowserLocale('en-US');
    expect(firstDayOfWeekForLocale()).toBe(1);
  });

  it('combines a language-only locale with the browser region', () => {
    setBrowserLocale('en-US');
    expect(firstDayOfWeekForLocale('de')).toBe(0);
  });
});

describe('fileDateGroup', () => {
  const now = new Date('2026-06-17T12:00:00Z');

  it('groups files from today', () => {
    expect(fileDateGroup('2026-06-17T08:00:00Z', utc12, now, 'de-DE')).toEqual({
      key: 'today',
      label: 'Today'
    });
  });

  it('groups files from yesterday', () => {
    expect(fileDateGroup('2026-06-16T08:00:00Z', utc12, now, 'de-DE')).toEqual({
      key: 'yesterday',
      label: 'Yesterday'
    });
  });

  it('groups earlier files in the current locale week', () => {
    expect(fileDateGroup('2026-06-15T08:00:00Z', utc12, now, 'de-DE')).toEqual({
      key: 'this-week',
      label: 'This week'
    });
  });

  it('uses the locale week start for this-week grouping', () => {
    expect(fileDateGroup('2026-06-14T08:00:00Z', utc12, now, 'en-US')).toEqual({
      key: 'this-week',
      label: 'This week'
    });

    expect(fileDateGroup('2026-06-14T08:00:00Z', utc12, now, 'de-DE')).toEqual({
      key: 'this-month',
      label: 'This month'
    });
  });

  it('groups files from earlier in the current month', () => {
    expect(fileDateGroup('2026-06-10T08:00:00Z', utc12, now, 'de-DE')).toEqual({
      key: 'this-month',
      label: 'This month'
    });
  });

  it('lets this week take precedence across a month boundary', () => {
    expect(
      fileDateGroup('2026-05-31T08:00:00Z', utc12, new Date('2026-06-03T12:00:00Z'), 'en-US')
    ).toEqual({
      key: 'this-week',
      label: 'This week'
    });
  });

  it('groups older files by calendar month and year', () => {
    expect(fileDateGroup('2026-05-21T08:00:00Z', utc12, now, 'de-DE')).toEqual({
      key: 'month:2026-05',
      label: 'Mai 2026'
    });
  });

  it('uses the user timezone for calendar-day boundaries', () => {
    const berlin = settings('Europe/Berlin', false);

    expect(
      fileDateGroup('2026-06-16T23:30:00Z', berlin, new Date('2026-06-17T00:30:00Z'), 'de-DE')
    ).toEqual({
      key: 'today',
      label: 'Today'
    });
  });

  it('uses the active locale for group labels', async () => {
    await loadLocaleMessages('de-DE');
    setReactiveLocale('de-DE');

    try {
      expect(fileDateGroup('2026-06-16T08:00:00Z', utc12, now, 'de-DE')).toEqual({
        key: 'yesterday',
        label: 'Gestern'
      });
      expect(fileDateGroup('2026-06-15T08:00:00Z', utc12, now, 'de-DE')).toEqual({
        key: 'this-week',
        label: 'Diese Woche'
      });
    } finally {
      await loadLocaleMessages('en-GB');
      setReactiveLocale('en-GB');
    }
  });
});

describe('groupByActivityDate', () => {
  it('uses a whitespace-free key for a localized current-month heading', () => {
    const sections = groupByActivityDate(
      [{ createdAt: '2026-06-10T08:00:00Z' }],
      (item) => item.createdAt,
      () => utc12,
      new Date('2026-06-17T12:00:00Z'),
      'en-US'
    );

    expect(sections).toHaveLength(1);
    expect(sections[0]).toMatchObject({ key: 'this-month:2026-06', label: 'June 2026' });
    expect(sections[0]?.key).not.toMatch(/\s/);
  });
});

describe('groupByActivityDate', () => {
  const now = new Date('2026-06-17T12:00:00Z');

  it('keeps input order and omits records without activity', () => {
    const items = [
      { id: 'new', timestamp: '2026-06-17T08:00:00Z' },
      { id: 'missing', timestamp: null },
      { id: 'older', timestamp: '2026-06-16T08:00:00Z' }
    ];

    expect(
      groupByActivityDate(
        items,
        (item) => item.timestamp,
        () => utc12,
        now,
        'en-GB'
      )
    ).toEqual([
      { key: 'today', label: 'Today', items: [items[0]] },
      { key: 'yesterday', label: 'Yesterday', items: [items[2]] }
    ]);
  });

  it('uses a calendar label for activity from earlier in the current month', () => {
    const items = [{ timestamp: '2026-06-10T08:00:00Z' }];

    expect(
      groupByActivityDate(
        items,
        (item) => item.timestamp,
        () => utc12,
        now,
        'en-GB'
      )
    ).toEqual([{ key: 'this-month:2026-06', label: 'June 2026', items }]);
  });
});

describe('formatRelativeTime', () => {
  const now = new Date('2026-06-17T12:00:00Z');

  it.each([
    ['2026-06-17T11:59:45Z', 'Just now'],
    ['2026-06-17T11:42:00Z', '18m ago'],
    ['2026-06-17T09:00:00Z', '3h ago'],
    ['2026-06-14T12:00:00Z', '3d ago']
  ])('formats recent activity at %s', (timestamp, expected) => {
    expect(formatRelativeTime(timestamp, utc12, 'en-GB', now)).toBe(expected);
  });

  it('uses a calendar date after one week and accepts missing activity', () => {
    expect(formatRelativeTime('2026-06-09T12:00:00Z', utc12, 'en-GB', now)).toBe('9 Jun 2026');
    expect(formatRelativeTime(null, utc12, 'en-GB', now)).toBe('');
  });
});

describe('formatter cache', () => {
  it('produces consistent output across calls (cache hit path)', () => {
    const a = formatMessageTime('2025-04-27T14:30:00Z', utc12);
    const b = formatMessageTime('2025-04-27T14:30:00Z', utc12);
    expect(a).toBe(b);
  });
});

describe('timeZoneDifferenceMinutes', () => {
  const winter = new Date('2025-01-15T12:00:00Z');
  const summer = new Date('2025-07-15T12:00:00Z');

  it('reports how far a zone is ahead of the viewer', () => {
    expect(timeZoneDifferenceMinutes('Europe/Berlin', settings('UTC'), winter)).toBe(60);
    expect(timeZoneDifferenceMinutes('Asia/Kolkata', settings('Europe/London'), winter)).toBe(330);
  });

  it('reports zones behind the viewer as negative values', () => {
    expect(timeZoneDifferenceMinutes('America/New_York', settings('Europe/Berlin'), summer)).toBe(
      -360
    );
  });

  it('follows daylight saving time at the given instant', () => {
    expect(timeZoneDifferenceMinutes('Europe/Berlin', settings('UTC'), summer)).toBe(120);
  });

  it('returns null for an unknown zone', () => {
    expect(timeZoneDifferenceMinutes('Not/AZone', settings('UTC'), winter)).toBeNull();
  });
});

describe('formatHourDifference', () => {
  it('formats whole and fractional hours without a sign', () => {
    expect(formatHourDifference(-120, 'en-GB')).toBe('2 hrs');
    expect(formatHourDifference(330, 'en-GB')).toBe('5.5 hrs');
  });
});
