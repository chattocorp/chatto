import { describe, expect, it, vi } from 'vitest';
import { userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import SegmentedControl from './SegmentedControl.svelte';
import '../../app.css';

describe('SegmentedControl', () => {
  const options = [
    { value: 'relevance', label: 'Most relevant' },
    { value: 'newest', label: 'Newest' }
  ] as const;

  it('renders one native radio group and reports selection changes', async () => {
    const onchange = vi.fn();
    const { container } = await render(SegmentedControl, {
      props: { label: 'Sort messages', options, value: 'relevance', onchange }
    });
    const radios = [...container.querySelectorAll<HTMLInputElement>('input[type="radio"]')];

    expect(container.querySelector('[role="radiogroup"]')?.getAttribute('aria-label')).toBe(
      'Sort messages'
    );
    expect(radios).toHaveLength(2);
    expect(radios[0]?.name).toBe(radios[1]?.name);
    expect(radios[0]?.checked).toBe(true);

    await userEvent.click(container.querySelector('label:last-child')!);

    expect(onchange).toHaveBeenCalledWith('newest');
  });

  it('disables every option with the group', async () => {
    const { container } = await render(SegmentedControl, {
      props: {
        label: 'Sort messages',
        options,
        value: 'newest',
        onchange: vi.fn(),
        disabled: true
      }
    });

    expect(
      [...container.querySelectorAll<HTMLInputElement>('input[type="radio"]')].every(
        (radio) => radio.disabled
      )
    ).toBe(true);
  });

  it('moves the selected indicator between unequal options', async () => {
    const onchange = vi.fn();
    const rendered = await render(SegmentedControl, {
      props: { label: 'Sort messages', options, value: 'relevance', onchange }
    });
    const fieldset = rendered.container.querySelector<HTMLElement>('[role="radiogroup"]')!;

    await vi.waitFor(() => expect(fieldset.dataset.indicatorReady).toBe('true'));
    const initialX = fieldset.style.getPropertyValue('--segmented-indicator-x');
    const initialWidth = fieldset.style.getPropertyValue('--segmented-indicator-width');

    await rendered.rerender({ label: 'Sort messages', options, value: 'newest', onchange });

    await vi.waitFor(() => {
      expect(fieldset.style.getPropertyValue('--segmented-indicator-x')).not.toBe(initialX);
    });
    expect(fieldset.style.getPropertyValue('--segmented-indicator-width')).not.toBe(initialWidth);
  });

  it('centres the option faces and selected indicator vertically in the track', async () => {
    const { container } = await render(SegmentedControl, {
      props: { label: 'Sort messages', options, value: 'relevance', onchange: vi.fn() }
    });
    const group = container.querySelector<HTMLElement>('[role="radiogroup"]')!;
    await vi.waitFor(() => expect(group.dataset.indicatorReady).toBe('true'));
    const track = group.getBoundingClientRect();
    const faces = [
      ...group.querySelectorAll('label > span'),
      group.querySelector('.segmented-selection')!
    ];
    for (const face of faces) {
      const rect = face.getBoundingClientRect();
      expect(rect.top - track.top).toBeCloseTo(track.bottom - rect.bottom);
      expect(rect.height).toBeGreaterThan(track.height / 2);
    }
  });

  it('keeps native radio arrow-key navigation', async () => {
    const onchange = vi.fn();
    const { container } = await render(SegmentedControl, {
      props: { label: 'Sort messages', options, value: 'relevance', onchange }
    });
    container.querySelector<HTMLInputElement>('input')!.focus();
    await userEvent.keyboard('{ArrowRight}');
    expect(onchange).toHaveBeenCalledWith('newest');
  });

  it.each(['ltr', 'rtl'])('keeps the selected option in view in a narrow %s track', async (dir) => {
    const long = ['First option', 'Second option', 'Third option', 'Fourth option'].map(
      (label) => ({ value: label, label })
    );
    const target = document.body.appendChild(document.createElement('div'));
    target.dir = dir;
    target.style.width = '200px';
    const props = { label: 'Type', options: long, onchange: vi.fn() };
    const rendered = await render(SegmentedControl, {
      target,
      props: { ...props, value: 'Fourth option' }
    });
    const track = target.querySelector<HTMLElement>('[role="radiogroup"]')!;
    const indicator = track.querySelector('.segmented-selection')!;

    for (const value of ['Fourth option', 'First option', 'Third option']) {
      await rendered.rerender({ ...props, value });
      await expect
        .poll(() => {
          const bounds = track.getBoundingClientRect();
          const option = track.querySelector('input:checked')!.getBoundingClientRect();
          return option.left >= bounds.left && option.right <= bounds.right;
        })
        .toBe(true);
      await expect
        .poll(() =>
          Math.abs(
            indicator.getBoundingClientRect().left -
              track.querySelector('input:checked')!.getBoundingClientRect().left
          )
        )
        .toBeLessThan(1);
    }
    expect(track.scrollWidth).toBeGreaterThan(track.clientWidth);
    await rendered.unmount();
    target.remove();
  });
});
