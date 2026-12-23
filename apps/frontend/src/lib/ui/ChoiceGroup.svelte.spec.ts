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
});
