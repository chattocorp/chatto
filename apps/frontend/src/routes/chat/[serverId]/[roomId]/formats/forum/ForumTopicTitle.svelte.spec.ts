import '../../../../../../app.css';
import { describe, expect, it, vi } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { Code, ConnectError } from '@connectrpc/connect';
import ForumTopicTitle from './ForumTopicTitle.svelte';

describe('ForumTopicTitle', () => {
  it('hides the edit action when the viewer cannot change the title', async () => {
    render(ForumTopicTitle, { title: 'Release plans', canEdit: false, onSave: vi.fn() });

    await expect.element(page.getByTestId('forum-topic-title')).toHaveTextContent('Release plans');
    await expect.element(page.getByTestId('forum-topic-title-edit')).not.toBeInTheDocument();
  });

  it('saves a normalized title with Enter', async () => {
    const onSave = vi.fn().mockResolvedValue(undefined);
    render(ForumTopicTitle, { title: 'Release plans', canEdit: true, onSave });

    await page.getByTestId('forum-topic-title-edit').click();
    const input = page.getByTestId('forum-topic-title-input');
    await input.fill('  Release plans for 0.7  ');
    await userEvent.keyboard('{Enter}');

    expect(onSave).toHaveBeenCalledWith('Release plans for 0.7');
    await expect.element(page.getByTestId('forum-topic-title-form')).not.toBeInTheDocument();
  });

  it('cancels with Escape without saving', async () => {
    const onSave = vi.fn();
    render(ForumTopicTitle, { title: 'Release plans', canEdit: true, onSave });

    await page.getByTestId('forum-topic-title-edit').click();
    await page.getByTestId('forum-topic-title-input').fill('Changed');
    await userEvent.keyboard('{Escape}');

    expect(onSave).not.toHaveBeenCalled();
    await expect.element(page.getByTestId('forum-topic-title')).toHaveTextContent('Release plans');
  });

  it('shows validation and save errors inline and keeps the editor open', async () => {
    const onSave = vi.fn().mockRejectedValue(new ConnectError('internal', Code.Internal));
    render(ForumTopicTitle, { title: 'Release plans', canEdit: true, onSave });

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
    expect(onSave).toHaveBeenCalledWith('New title');
    await expect.element(page.getByText('Could not change the title.')).toBeVisible();
    await expect.element(page.getByTestId('forum-topic-title-form')).toBeVisible();
  });
});
