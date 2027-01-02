import '../../../app.css';
import { describe, expect, it, vi } from 'vitest';
import { userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import RangeField from './RangeField.svelte';

describe('RangeField', () => {
  it('associates its label and forwards input changes', async () => {
    const oninput = vi.fn();
    const { container } = await render(RangeField, {
      props: {
        id: 'volume',
        label: 'Notification volume',
        min: 0,
        max: 100,
        value: 40,
        displayValue: '40%',
        ariaValueText: '40 percent, moderate volume',
        describedBy: 'volume-help',
        oninput
      }
    });

    const field = container.querySelector('input') as HTMLInputElement;
    const label = container.querySelector('label') as HTMLLabelElement;

    expect(label.htmlFor).toBe('volume');
    expect(field.value).toBe('40');
    expect(field.getAttribute('aria-valuetext')).toBe('40 percent, moderate volume');
    expect(field.getAttribute('aria-describedby')).toBe('volume-help');

    field.value = '65';
    field.dispatchEvent(new Event('input', { bubbles: true }));
    expect(oninput).toHaveBeenCalledOnce();
  });

  it('fills its container and extends the pointer target beyond the track', async () => {
    const { container } = await render(RangeField, {
      props: {
        id: 'ui-contrast',
        label: 'Contrast',
        min: 20,
        max: 40,
        value: 30,
        displayValue: '30'
      }
    });

    const input = container.querySelector('input') as HTMLInputElement;
    const field = input.closest('label') as HTMLLabelElement;
    const track = container.querySelector('.range-track') as HTMLElement;
    expect(track.style.getPropertyValue('--range-progress')).toBe('0.5');
    const target = input.getBoundingClientRect();
    const grip = track.querySelector('.range-grip')!.getBoundingClientRect();
    expect(target.height).toBe(44);
    expect(target.bottom).toBe(field.getBoundingClientRect().bottom);
    expect(target.bottom - grip.bottom).toBeCloseTo(8);
    expect(field.getBoundingClientRect().width).toBeCloseTo(
      field.parentElement!.getBoundingClientRect().width
    );
  });

  it.each([
    { direction: 'ltr', value: 0 },
    { direction: 'ltr', value: 30 },
    { direction: 'ltr', value: 100 },
    { direction: 'rtl', value: 0 },
    { direction: 'rtl', value: 30 },
    { direction: 'rtl', value: 100 }
  ])(
    'aligns the visible and native thumbs at $value in $direction',
    async ({ direction, value }) => {
      const { container } = await render(RangeField, {
        props: {
          id: 'level',
          label: 'Level',
          min: 0,
          max: 100,
          step: 10,
          value,
          displayValue: `${value}%`,
          ticks: [0, 10, 20, 30, 40, 50, 60, 70, 80, 90, 100]
        }
      });

      const input = container.querySelector('input') as HTMLInputElement;
      container.dir = direction;
      const grip = container.querySelector('.range-grip') as HTMLElement;
      const inputBox = input.getBoundingClientRect();
      const gripBox = grip.getBoundingClientRect();
      // The native thumb centre travels between half a grip width from each end.
      const progress = direction === 'rtl' ? 1 - value / 100 : value / 100;
      const thumbCentre =
        inputBox.left + gripBox.width / 2 + (inputBox.width - gripBox.width) * progress;
      expect(gripBox.left + gripBox.width / 2).toBeCloseTo(thumbCentre, 0);
      expect(container.querySelectorAll('.range-tick')).toHaveLength(11);
      expect(container.querySelectorAll('.range-tick-filled')).toHaveLength(value / 10 + 1);
    }
  );

  // Hover styling applies only where a pointer can hover; headless CI may report none.
  it.runIf(matchMedia('(any-hover: hover)').matches)(
    'highlights the grip while the pointer is over the track',
    async () => {
      const { container } = await render(RangeField, {
        props: { id: 'hover', label: 'Volume', min: 0, max: 100, value: 40, displayValue: '40%' }
      });
      const track = container.querySelector('.range-track') as HTMLElement;
      const grip = container.querySelector('.range-grip') as HTMLElement;
      const active = () => getComputedStyle(track).getPropertyValue('--range-active').trim();

      expect(active()).toBe('');
      await userEvent.hover(track);
      expect(active()).toBe('1');
      expect(getComputedStyle(grip).boxShadow).toMatch(/0px 0px 0px 3px/);
      await userEvent.unhover(track);
      expect(active()).toBe('');
    }
  );
});
