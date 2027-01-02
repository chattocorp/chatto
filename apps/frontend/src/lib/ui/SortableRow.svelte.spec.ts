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
  const { getByRole } = await render(SortableRow, { items, move, label: 'Rooms' });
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
  const { container, getByRole } = await render(SortableRow, { items, move, label: 'Rooms' });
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
  const { getByRole, container } = await render(SortableRow, { items, move, label: 'Rooms' });
  const handle = getByRole('button', { name: 'Reorder One' });
  (handle.element() as HTMLElement).focus();
  await userEvent.keyboard(' {ArrowDown} ');
  await expect.element(handle).toHaveFocus();
  await userEvent.keyboard(' {ArrowDown} ');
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
  const view = await render(SortableRow, { items, move, label: 'Rooms' });
  const handle = view.getByRole('button', { name: 'Reorder One' });
  (handle.element() as HTMLElement).focus();
  await userEvent.keyboard(' {ArrowDown}');
  expect(view.container.querySelector('li')?.textContent).toContain('Two');
  await view.unmount();
  expect(move).not.toHaveBeenCalled();
});
it.each([true, false])(
  'finishes committed drops after navigation only with continuing access (%s)',
  async (allowed) => {
    const first = Promise.withResolvers<void>();
    const move = vi.fn().mockReturnValueOnce(first.promise).mockResolvedValue(undefined);
    let current = true;
    const view = await render(SortableRow, { items, move, label: 'Rooms', canSave: () => current });
    for (let index = 1; index <= 3; index++) {
      await view.getByRole('button', { name: 'Actions for One' }).click();
      await view.getByRole('menuitem', { name: 'Move down' }).click();
      expect(view.container.querySelectorAll('li')[index].textContent).toContain('One');
    }
    expect(move).toHaveBeenCalledTimes(1);
    await view.unmount();
    current = allowed;
    first.resolve();
    await vi.waitFor(() => expect(move).toHaveBeenCalledTimes(allowed ? 3 : 1));
  }
);
it('cancels a keyboard pickup when pressing another row', async () => {
  const move = vi.fn();
  const view = await render(SortableRow, { items, move, label: 'Rooms' });
  (view.getByRole('button', { name: 'Reorder One' }).element() as HTMLElement).focus();
  await userEvent.keyboard(' {ArrowDown}');
  await view.getByText('Three', { exact: true }).click();
  await userEvent.keyboard('{ArrowDown}');
  expect(view.container.querySelector('li')?.textContent).toContain('One');
  expect(move).not.toHaveBeenCalled();
  await expect.element(view.getByRole('status')).toMatchTextContent('Move cancelled.');
});

it('exposes a single named menu trigger and marks it expanded while open', async () => {
  const view = await render(SortableRow, { items, move: vi.fn(), label: 'Groups' });
  const trigger = view.getByRole('button', { name: 'Actions for One', exact: true });
  await expect.element(trigger).toHaveAttribute('aria-haspopup', 'menu');
  await expect.element(trigger).toHaveAttribute('title', 'Actions for One');
  await expect.element(trigger).toHaveAttribute('aria-expanded', 'false');
  await trigger.click();
  await expect.element(trigger).toHaveAttribute('aria-expanded', 'true');
  await userEvent.keyboard('{Escape}');
  await expect.element(trigger).toHaveAttribute('aria-expanded', 'false');
  await expect.element(trigger).toHaveFocus();
});
