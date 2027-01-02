import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { flushSync } from 'svelte';
import { localeStorageKey } from '$lib/i18n/locales';
import { setLocale } from '$lib/i18n/runtime';
import LanguagePage from './+page.svelte';

// Language preferences do not depend on the application's server registry.
vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Language · Chatto' }));

async function settle() {
  await Promise.resolve();
  await Promise.resolve();
  flushSync();
}

describe('App Preferences language page', () => {
  beforeEach(async () => {
    await setLocale('en-GB');
  });

  afterEach(async () => {
    await setLocale('en-GB');
    localStorage.removeItem(localeStorageKey);
  });

  it('changes and persists the app language', async () => {
    const { container, getByRole } = await render(LanguagePage);
    await settle();

    expect(container.querySelectorAll('.panel-shell')).toHaveLength(1);
    await getByRole('radio', { name: 'German (Germany)' }).click();
    await vi.waitFor(() => {
      expect(document.documentElement.lang).toBe('de-DE');
      expect(localStorage.getItem('chatto:locale')).toBe('de-DE');
    });
  });

  it('keeps the last choice when the user goes back before the catalog loads', async () => {
    const { container } = await render(LanguagePage);
    await settle();
    const rows = [...container.querySelectorAll<HTMLButtonElement>('[role="radio"]')];
    const current = rows.findIndex((row) => row.ariaChecked === 'true');
    const applied: string[] = [];
    const observer = new MutationObserver(() => applied.push(document.documentElement.lang));
    observer.observe(document.documentElement, { attributeFilter: ['lang'] });

    rows[current + 1].click();
    rows[current].click();

    await vi.waitFor(() => expect(applied.at(-1)).toBe('en-GB'));
    observer.disconnect();
    expect(localStorage.getItem(localeStorageKey)).toBe('en-GB');
    expect(rows[current].ariaChecked).toBe('true');
  });
});
