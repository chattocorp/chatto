import { describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import ChoiceGroup from './ChoiceGroup.svelte';

const options = [
  { value: 'light', label: 'Light', description: 'Always light.' },
  { value: 'dark', label: 'Dark' }
];

function renderGroup(props: { value?: string; disabled?: boolean } = {}) {
  const onchange = vi.fn();
  const { container } = render(ChoiceGroup, {
    props: { label: 'Theme', options, value: undefined, onchange, ...props }
  });
  return {
    onchange,
    group: container.querySelector('[role="radiogroup"]')!,
    rows: [...container.querySelectorAll<HTMLButtonElement>('[role="radio"]')]
  };
}

function press(row: HTMLButtonElement, init: KeyboardEventInit): KeyboardEvent {
  const event = new KeyboardEvent('keydown', { bubbles: true, cancelable: true, ...init });
  row.focus();
  row.dispatchEvent(event);
  return event;
}

describe('ChoiceGroup', () => {
  it('names the group and marks only the selected option', () => {
    const { group, rows } = renderGroup({ value: 'dark' });
    expect(group.getAttribute('aria-label')).toBe('Theme');
    expect(rows.map((row) => row.getAttribute('aria-checked'))).toEqual(['false', 'true']);
    expect(rows[0].textContent).toContain('Always light.');
  });

  it('selects no option when the value is not in the list', () => {
    const { rows } = renderGroup({ value: 'system' });
    expect(rows.map((row) => row.getAttribute('aria-checked'))).toEqual(['false', 'false']);
  });

  it('reports the value of a clicked option', () => {
    const { rows, onchange } = renderGroup({ value: 'light' });
    rows[1].click();
    expect(onchange).toHaveBeenCalledExactlyOnceWith('dark', expect.any(MouseEvent));
  });

  it('blocks every option while it is disabled', () => {
    const { rows, onchange } = renderGroup({ disabled: true });
    rows.forEach((row) => row.click());
    expect(onchange).not.toHaveBeenCalled();
  });

  it.each([
    ['the selected option', 'dark', [-1, 0]],
    ['the first option without a selection', undefined, [0, -1]]
  ])('makes %s the only Tab stop', (_name, value, expected) => {
    expect(renderGroup({ value }).rows.map((row) => row.tabIndex)).toEqual(expected);
  });

  it.each([
    ['ArrowDown', 'light', 'dark'],
    ['ArrowRight', 'dark', 'light'],
    ['ArrowUp', 'dark', 'light'],
    ['ArrowLeft', 'light', 'dark']
  ])('selects and focuses the neighbouring option with %s from %s', (key, value, expected) => {
    const { rows, onchange } = renderGroup({ value });
    const event = press(rows[value === 'light' ? 0 : 1], { key });
    expect(event.defaultPrevented).toBe(true);
    expect(onchange).toHaveBeenCalledExactlyOnceWith(expected, expect.any(MouseEvent));
    expect(document.activeElement).toBe(rows[expected === 'light' ? 0 : 1]);
  });

  it('leaves other keys and key combinations to the browser', () => {
    const { rows, onchange } = renderGroup({ value: 'light' });
    expect(press(rows[0], { key: 'ArrowLeft', altKey: true }).defaultPrevented).toBe(false);
    expect(press(rows[0], { key: 'Tab' }).defaultPrevented).toBe(false);
    expect(onchange).not.toHaveBeenCalled();
  });
});
