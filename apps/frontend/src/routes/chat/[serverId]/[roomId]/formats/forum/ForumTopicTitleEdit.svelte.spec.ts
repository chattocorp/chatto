import '../../../../../../app.css';
import { describe, expect, it, vi } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { Code, ConnectError } from '@connectrpc/connect';
import ForumTopicTitleEdit from './ForumTopicTitleEdit.svelte';

describe('ForumTopicTitleEdit', () => {
  it('saves a normalized title with Enter', async () => {
    const onSave = vi.fn().mockResolvedValue(undefined);
    render(ForumTopicTitleEdit, { title: 'Release plans', onSave });

    await page.getByTestId('forum-topic-title-edit').click();
    const input = page.getByTestId('forum-topic-title-input');
    await expect.element(input).toHaveValue('Release plans');
    await input.fill('  Release plans for 0.7  ');
    await userEvent.keyboard('{Enter}');

    await vi.waitFor(() => expect(onSave).toHaveBeenCalledWith('Release plans for 0.7'));
    await expect.element(input).not.toBeInTheDocument();
  });

  it('cancels with Escape without saving', async () => {
    const onSave = vi.fn();
    render(ForumTopicTitleEdit, { title: 'Release plans', onSave });

    await page.getByTestId('forum-topic-title-edit').click();
    await page.getByTestId('forum-topic-title-input').fill('Changed');
    await userEvent.keyboard('{Escape}');

    await expect.element(page.getByTestId('forum-topic-title-input')).not.toBeInTheDocument();
    expect(onSave).not.toHaveBeenCalled();
  });

  it('shows validation and save errors and keeps the dialog open', async () => {
    const onSave = vi.fn().mockRejectedValue(new ConnectError('internal', Code.Internal));
    render(ForumTopicTitleEdit, { title: 'Release plans', onSave });

    await page.getByTestId('forum-topic-title-edit').click();
    const input = page.getByTestId('forum-topic-title-input');
    await input.fill('   ');
    await userEvent.keyboard('{Enter}');
    await expect.element(page.getByText('Enter a title.')).toBeVisible();
    expect(onSave).not.toHaveBeenCalled();

    await input.fill('x'.repeat(201));
    await userEvent.keyboard('{Enter}');
    await expect.element(page.getByText('A title can have at most 200 characters.')).toBeVisible();

    await input.fill('New title');
    await userEvent.keyboard('{Enter}');
    await vi.waitFor(() => expect(onSave).toHaveBeenCalledWith('New title'));
    await expect.element(page.getByText('Could not change the title.')).toBeVisible();
    await expect.element(input).toBeVisible();
  });
});
