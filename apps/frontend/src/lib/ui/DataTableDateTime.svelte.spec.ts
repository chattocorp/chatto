import '../../app.css';
import { expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';
import DataTableDateTime from './DataTableDateTime.svelte';

const settings = { effectiveTimezone: 'UTC', effectiveHour12: false };

it.each([
  ['an ISO string', '2026-12-21T11:50:00.000Z'],
  ['a Date', new Date('2026-12-21T11:50:00.000Z')]
])('keeps the date and the time on one line each for %s', async (_, value) => {
  const { container } = await render(DataTableDateTime, { props: { value, settings } });
  container.style.width = '1rem';
  const time = container.querySelector('time')!;
  const [date, clock] = time.querySelectorAll('span');

  expect(time.dateTime).toBe('2026-12-21T11:50:00.000Z');
  expect(date.textContent).toContain('2026');
  expect(clock.textContent).toBe('11:50');
  for (const line of [date, clock]) {
    expect(line.offsetHeight).toBeLessThan(2 * parseFloat(getComputedStyle(line).lineHeight));
  }
});
