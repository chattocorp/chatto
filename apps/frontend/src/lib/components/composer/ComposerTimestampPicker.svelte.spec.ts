import '../../../app.css';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import ComposerTimestampPicker from './ComposerTimestampPicker.svelte';

const inputCapabilities = vi.hoisted(() => ({
  prefersTouchActions: vi.fn(() => false),
  supportsHoverActions: vi.fn(() => true)
}));

vi.mock('$lib/utils/inputCapabilities', async (importOriginal) => ({
  ...(await importOriginal<typeof import('$lib/utils/inputCapabilities')>()),
  ...inputCapabilities
}));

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
    await render(ComposerTimestampPicker, {
      props: { disabled: false, editorApi: null, timeSettings: berlin }
    });

    await openPicker();

    await expectWallTime('2026-10-16', '00', '37');
    await expect
      .element(page.getByLabelText('Time zone', { exact: true }))
      .toHaveValue('Europe/Berlin');
  });

  it('uses the browser timezone when no preference is set', async () => {
    await render(ComposerTimestampPicker, { props: { disabled: false, editorApi: null } });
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
    await render(ComposerTimestampPicker, {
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
    await render(ComposerTimestampPicker, {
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
    await render(ComposerTimestampPicker, {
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

describe('timestamp picker actions', () => {
  afterEach(() => {
    inputCapabilities.prefersTouchActions.mockReturnValue(false);
    inputCapabilities.supportsHoverActions.mockReturnValue(true);
  });

  async function openActions() {
    await render(ComposerTimestampPicker, { props: { disabled: false, editorApi: null } });
    await openPicker();
    const insert = page.getByRole('button', { name: 'Insert', exact: true });
    await expect.element(insert).toBeVisible();
    const footer = insert.element().closest('footer')!;
    return { footer, buttons: Array.from(footer.querySelectorAll('button')) };
  }

  it('shows Cancel before Insert in one row in the floating picker', async () => {
    const { buttons } = await openActions();

    expect(buttons.map((button) => button.textContent?.trim())).toEqual(['Cancel', 'Insert']);
    const [cancel, insert] = buttons.map((button) => button.getBoundingClientRect());
    expect(insert.top).toBe(cancel.top);
  });

  it('stacks full-width actions with Insert first in a touch sheet', async () => {
    inputCapabilities.prefersTouchActions.mockReturnValue(true);
    inputCapabilities.supportsHoverActions.mockReturnValue(false);
    const { footer, buttons } = await openActions();

    expect(buttons.map((button) => button.textContent?.trim())).toEqual(['Insert', 'Cancel']);
    const [insert, cancel] = buttons;
    expect(cancel.offsetTop).toBeGreaterThanOrEqual(insert.offsetTop + insert.offsetHeight);
    const style = getComputedStyle(footer);
    const contentWidth =
      footer.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight);
    for (const button of buttons) {
      expect(button.offsetWidth).toBeCloseTo(contentWidth, 0);
      expect(button.offsetHeight).toBeGreaterThanOrEqual(48);
    }
  });
});
