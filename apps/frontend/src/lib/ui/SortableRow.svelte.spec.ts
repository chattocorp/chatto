import { it, expect, vi, beforeEach } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { userEvent } from 'vitest/browser';
import { loadLocaleMessages } from '$lib/i18n/messages';
import SortableRow from './SortableRow.svelte';
beforeEach(async () => {
  await loadLocaleMessages('en-GB');
});
const items = ['One', 'Two', 'Three', 'Four'].map((name) => ({ id: name, name }));
it('drops once relative to the next visible row and restores the handle', async () => {
  const move = vi.fn();
  const { getByRole } = render(SortableRow, { items, move, label: 'Rooms' });
  const handle = getByRole('button', { name: 'Reorder One' });
  (handle.element() as HTMLElement).focus();
  await userEvent.keyboard(' {ArrowDown}{ArrowDown}{Tab}');
  expect(move).not.toHaveBeenCalled();
  await userEvent.keyboard(' ');
  expect(move).toHaveBeenCalledExactlyOnceWith(items[0], items[3]);
  await expect.element(handle).toHaveFocus();
});
it('cancels keyboard moves without saving', async () => {
  const move = vi.fn();
  const { container, getByRole } = render(SortableRow, { items, move, label: 'Rooms' });
  const handle = getByRole('button', { name: 'Reorder One' });
  (handle.element() as HTMLElement).focus();
  await userEvent.keyboard('{Enter}{ArrowDown}{Escape}');
  expect(move).not.toHaveBeenCalled();
  expect(container.querySelector('li')?.textContent).toContain('One');
  await expect.element(handle).toHaveFocus();
});
it('discards queued moves after a failure and allows a new move', async () => {
  const first = Promise.withResolvers<void>();
  const move = vi.fn().mockReturnValueOnce(first.promise).mockResolvedValue(undefined);
  const { getByRole, container } = render(SortableRow, { items, move, label: 'Rooms' });
  const handle = getByRole('button', { name: 'Reorder One' });
  (handle.element() as HTMLElement).focus();
  await userEvent.keyboard(' {ArrowDown}  {ArrowDown} ');
  expect(move).toHaveBeenCalledTimes(1);
  expect(container.querySelectorAll('li')[2].textContent).toContain('One');
  first.reject(new Error('save failed'));
  await expect.element(getByRole('list')).toHaveAttribute('aria-busy', 'false');
  expect(container.querySelector('li')?.textContent).toContain('One');
  expect(move).toHaveBeenCalledTimes(1);
  await expect.element(handle).toHaveFocus();
  await userEvent.keyboard(' {ArrowDown} ');
  expect(move).toHaveBeenCalledTimes(2);
});

it('does not save a keyboard drag when access to the editor ends', async () => {
  const move = vi.fn();
  const view = render(SortableRow, { items, move, label: 'Rooms' });
  const handle = view.getByRole('button', { name: 'Reorder One' });
  (handle.element() as HTMLElement).focus();
  await userEvent.keyboard(' {ArrowDown}');
  expect(view.container.querySelector('li')?.textContent).toContain('Two');
  view.unmount();
  expect(move).not.toHaveBeenCalled();
});
