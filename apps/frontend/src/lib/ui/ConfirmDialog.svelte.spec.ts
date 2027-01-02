import '../../app.css';
import { describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { testSnippet } from '$lib/test-utils';
import ConfirmDialog from './ConfirmDialog.svelte';

describe('ConfirmDialog', () => {
  it('wraps a long unbroken group name inside the confirmation', async () => {
    const name = 'W'.repeat(80);
    const view = await render(ConfirmDialog, {
      props: {
        visible: true,
        title: 'Delete group',
        actionLabel: 'Delete group',
        children: testSnippet('<p>' + name + '</p>'),
        onconfirm: vi.fn(),
        onclose: vi.fn()
      }
    });
    const message = view.getByText(name);
    await expect.element(message).toBeVisible();
    const text = message.element();
    expect(text.scrollWidth).toBeLessThanOrEqual(text.clientWidth);
    expect(text.clientHeight).toBeGreaterThan(parseFloat(getComputedStyle(text).lineHeight));
  });
  it('uses the caller-provided loading label and locks both actions', async () => {
    const { getByRole } = await render(ConfirmDialog, {
      props: {
        visible: true,
        title: 'Delete role',
        actionLabel: 'Delete role',
        actionLoadingLabel: 'Deleting Role…',
        loading: true,
        children: testSnippet('<p>This action cannot be undone.</p>'),
        onconfirm: vi.fn(),
        onclose: vi.fn()
      }
    });

    const cancel = getByRole('button', { name: 'Cancel' });
    const confirm = getByRole('button', { name: 'Deleting Role…' });
    await expect.element(cancel).toBeDisabled();
    await expect.element(confirm).toBeDisabled();
  });
});
