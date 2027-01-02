import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { flushSync } from 'svelte';
import { userPreferences } from '$lib/state/userPreferences.svelte';
import { userEvent } from 'vitest/browser';
import '../../../../app.css';
import { EmojiPreferences, emojiPreferences } from '$lib/state/emojiPreferences.svelte';
import ComposerPage from './+page.svelte';

// Composer preferences do not depend on the application's server registry.
vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Composer · Chatto' }));

async function settle() {
  await Promise.resolve();
  await Promise.resolve();
  flushSync();
}

describe('App Preferences composer page', () => {
  beforeEach(() => {
    localStorage.clear();
    userPreferences.composerEditor = 'visual';
    userPreferences.composerSendMode = 'modifier-enter';
  });

  it('persists the composer choices immediately for this app', async () => {
    const { container, getByRole } = await render(ComposerPage);
    await settle();

    expect(container.querySelectorAll('.panel-shell')).toHaveLength(3);
    const editorChoices = Array.from(
      container.querySelectorAll<HTMLButtonElement>('[aria-label="Message editor"] [role="radio"]')
    );
    expect(editorChoices.map((choice) => choice.textContent?.trim())).toEqual([
      expect.stringContaining('Markdown'),
      expect.stringContaining('Visual')
    ]);

    await getByRole('radio', { name: /^Markdown/ }).click();
    await getByRole('radio', { name: /^Return/ }).click();
    await settle();

    expect(userPreferences.composerEditor).toBe('markdown');
    expect(userPreferences.composerSendMode).toBe('enter');
    expect(JSON.parse(localStorage.getItem('chatto:preferences') ?? '{}')).toMatchObject({
      composerEditor: 'markdown',
      composerSendMode: 'enter'
    });
  });
  afterEach(() => {
    emojiPreferences.savedTone = null;
  });

  it('lets the user choose yellow before first use and change it with the keyboard', async () => {
    const screen = await render(ComposerPage);
    const group = screen.getByRole('group', { name: 'Emoji skin tone' });
    const yellow = group.getByRole('radio', { name: 'Default yellow' });
    await expect.element(yellow).not.toBeChecked();
    await group.getByText('Default yellow').click();
    await expect.element(yellow).toBeChecked();
    expect(new EmojiPreferences().savedTone).toBe(0);
    await userEvent.keyboard('{ArrowRight}');
    await expect.element(group.getByRole('radio', { name: 'Light', exact: true })).toBeChecked();
    expect(new EmojiPreferences().savedTone).toBe(2);
  });
});
