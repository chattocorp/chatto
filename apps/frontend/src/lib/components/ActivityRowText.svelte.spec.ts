import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { testSnippet } from '$lib/test-utils';
import '../../app.css';
import ActivityRowText from './ActivityRowText.svelte';

describe('ActivityRowText', () => {
  it.each([false, true])(
    'gives narrow rows to the title and keeps the time for screen readers (location=%s)',
    async (hasLocation) => {
      const { container, getByText } = await render(ActivityRowText, {
        title: testSnippet('<span>Release plan</span>'),
        location: hasLocation ? testSnippet('<bdi>general</bdi>') : undefined,
        time: '10:30 AM'
      });
      container.classList.add('@container/activity');
      const row = container.firstElementChild as HTMLElement;
      const title = getByText('Release plan').element().closest('bdi')!;
      const time = getByText('10:30 AM').element() as HTMLElement;

      container.style.width = '340px';
      expect(title.clientWidth).toBe(row.clientWidth);
      expect(time.offsetWidth).toBe(1);
      expect(getComputedStyle(time).display).not.toBe('none');

      container.style.width = '700px';
      expect(time.offsetWidth).toBeGreaterThan(40);
      expect(time.getBoundingClientRect().left).toBeGreaterThan(
        title.getBoundingClientRect().right
      );
    }
  );
});
