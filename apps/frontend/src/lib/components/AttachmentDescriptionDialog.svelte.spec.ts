import { expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import AttachmentDescriptionDialog from './AttachmentDescriptionDialog.svelte';

it('saves an edited description and rejects one that is too long', async () => {
  const onsave = vi.fn();
  await render(AttachmentDescriptionDialog, {
    initialDescription: 'A chart',
    onsave,
    onclose: vi.fn()
  });

  const input = page.getByRole('textbox');
  const save = page.getByRole('button', { name: 'Save', exact: true });
  await expect.element(input).toHaveValue('A chart');

  await input.fill('a'.repeat(1001));
  await expect.element(save).toBeDisabled();

  await input.fill('a'.repeat(1000));
  await save.click();
  expect(onsave).toHaveBeenCalledExactlyOnceWith('a'.repeat(1000));
});
