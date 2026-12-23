import '../../../app.css';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import ComposerTimestampPicker from './ComposerTimestampPicker.svelte';

const berlin = { effectiveTimezone: 'Europe/Berlin', effectiveHour12: undefined };

async function openPicker() {
  await page.getByRole('button', { name: 'Insert timestamp', exact: true }).click();
}

async function expectWallTime(date: string, hour: string, minute: string) {
  await expect.element(page.getByLabelText('Date', { exact: true })).toHaveValue(date);
  await expect.element(page.getByRole('combobox', { name: 'Hour' })).toHaveValue(hour);
  await expect.element(page.getByRole('combobox', { name: 'Minute' })).toHaveValue(minute);
}

function hourLabels(): string[] {
  const select = page.getByRole('combobox', { name: 'Hour' }).element() as HTMLSelectElement;
  return Array.from(select.options, (option) => option.textContent ?? '');
}

describe('timestamp picker defaults', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date('2026-10-15T22:37:49Z'));
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('opens at the current minute in the preferred timezone', async () => {
    render(ComposerTimestampPicker, {
      props: { disabled: false, editorApi: null, timeSettings: berlin }
    });

    await openPicker();

    await expectWallTime('2026-10-16', '00', '37');
    await expect
      .element(page.getByLabelText('Time zone', { exact: true }))
      .toHaveValue('Europe/Berlin');
  });

  it('uses the browser timezone when no preference is set', async () => {
    render(ComposerTimestampPicker, { props: { disabled: false, editorApi: null } });
    const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    const parts = new Intl.DateTimeFormat('en-CA', {
      timeZone: timezone,
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      hourCycle: 'h23'
    }).formatToParts(new Date());
    const part = (type: Intl.DateTimeFormatPartTypes) =>
      parts.find((entry) => entry.type === type)?.value;
    await openPicker();

    await expectWallTime(
      `${part('year')}-${part('month')}-${part('day')}`,
      part('hour')!,
      part('minute')!
    );
    await expect.element(page.getByLabelText('Time zone', { exact: true })).toHaveValue(timezone);
  });

  it('reads the current time again when reopened', async () => {
    render(ComposerTimestampPicker, {
      props: { disabled: false, editorApi: null, timeSettings: berlin }
    });
    await openPicker();
    await expectWallTime('2026-10-16', '00', '37');
    await page.getByRole('button', { name: 'Cancel', exact: true }).click();

    vi.setSystemTime(new Date('2026-10-15T22:42:03Z'));
    await openPicker();

    await expectWallTime('2026-10-16', '00', '42');
  });
});

describe('timestamp picker clock', () => {
  it('labels hours on the 24-hour clock when the viewer chose it', async () => {
    render(ComposerTimestampPicker, {
      props: {
        disabled: false,
        editorApi: null,
        timeSettings: { ...berlin, effectiveHour12: false }
      }
    });
    await openPicker();

    const labels = hourLabels();
    expect(labels).toHaveLength(24);
    expect(labels[0]).toBe('00');
    expect(labels[14]).toBe('14');
    expect(labels.join(' ')).not.toMatch(/am|pm/i);
  });

  it('labels hours on the 12-hour clock when the viewer chose it', async () => {
    render(ComposerTimestampPicker, {
      props: {
        disabled: false,
        editorApi: null,
        timeSettings: { ...berlin, effectiveHour12: true }
      }
    });
    await openPicker();

    const labels = hourLabels();
    expect(labels[0]).toMatch(/^12\s?am$/i);
    expect(labels[14]).toMatch(/^02\s?pm$/i);
    // The value stays on the 24-hour clock, so the emitted token does not change.
    await page.getByRole('combobox', { name: 'Hour' }).selectOptions('14');
    await expect.element(page.getByRole('combobox', { name: 'Hour' })).toHaveValue('14');
  });
});
