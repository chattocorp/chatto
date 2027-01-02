import '../../app.css';
import { cdp, page, userEvent } from 'vitest/browser';
import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest';
import { flushSync, tick } from 'svelte';
import { EMOJI_BY_CATEGORY } from '$lib/emoji';
import { __resetRecentEmojisForTests } from '$lib/state/recentEmojis.svelte';
import { render } from 'vitest-browser-svelte';
import EmojiPicker from './EmojiPicker.svelte';
import { emojiPreferences, EmojiPreferences } from '$lib/state/emojiPreferences.svelte';

const TEST_SERVER_ID = 'test-server';

function renderPicker(
  props: { onSelect?: (e: string) => void; onClose?: () => void; serverId?: string } = {}
) {
  return render(EmojiPicker, {
    props: {
      serverId: props.serverId ?? TEST_SERVER_ID,
      onSelect: props.onSelect ?? (() => {}),
      onClose: props.onClose ?? (() => {})
    }
  });
}

beforeEach(() => {
  uploadAllowed.value = false;
  emojiPreferences.savedTone = null;
  localStorage.clear();
  __resetRecentEmojisForTests();
});

function searchInput(container: HTMLElement): HTMLInputElement {
  const input = container.querySelector('input[type="text"]');
  if (!input) throw new Error('search input not found');
  return input as HTMLInputElement;
}

async function type(input: HTMLInputElement, value: string) {
  input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();
  // searchResults is a $derived, so values propagate within this microtask
  await tick();
}

describe('EmojiPicker', () => {
  it('jumps from search to a category and follows manual scrolling', async () => {
    const { container } = await renderPicker();
    const input = searchInput(container);
    await type(input, 'rocket');
    const last = container.querySelector<HTMLButtonElement>('button[aria-label="Flags"]')!;
    last.click();
    await expect.poll(() => last.getAttribute('aria-current')).toBe('true');
    expect(input.value).toBe('');
    const results = container.querySelector('.grid')!.parentElement!.parentElement!;
    expect(results.lastElementChild!.getBoundingClientRect().top).toBeCloseTo(
      results.getBoundingClientRect().top,
      0
    );
    results.scrollTop = 0;
    await expect
      .poll(() => container.querySelector('[aria-current]')?.getAttribute('aria-label'))
      .toBe(EMOJI_BY_CATEGORY[0].name);
  });

  it.each(['ltr', 'rtl'])(
    'browses results and previews the focused shortcode in %s',
    async (dir) => {
      const { container } = await renderPicker();
      container.dir = dir;
      const input = searchInput(container);
      input.focus();
      await userEvent.keyboard('{ArrowDown}');
      const buttons = container.querySelectorAll<HTMLButtonElement>('.grid button');
      expect(document.activeElement).toBe(buttons[0]);
      await userEvent.keyboard(dir === 'ltr' ? '{ArrowRight}' : '{ArrowLeft}');
      expect(document.activeElement).toBe(buttons[1]);
      expect(container.querySelector('bdi')?.textContent).toBe(`:${buttons[1].title}:`);
    }
  );

  it('keeps the column when moving past a short row of recent emoji', async () => {
    localStorage.setItem(`chatto:i:${TEST_SERVER_ID}:recentEmojis`, JSON.stringify(['🔥', '🚀']));
    const { container } = await renderPicker();
    searchInput(container).focus();
    await userEvent.keyboard('{ArrowDown}{ArrowRight}{ArrowDown}');
    const grids = container.querySelectorAll('.grid');
    expect(document.activeElement).toBe(grids[1].children[1]);
    await userEvent.keyboard('{ArrowUp}');
    expect(document.activeElement).toBe(grids[0].children[1]);
  });

  it('keeps the preview on the focused choice across a category boundary', async () => {
    const { container } = await renderPicker();
    const food = container.querySelector<HTMLButtonElement>('button[aria-label="Food & Drink"]')!;
    await tick();
    food.focus();
    await userEvent.keyboard('{Enter}');
    await expect.poll(() => food.getAttribute('aria-current')).toBe('true');
    await userEvent.keyboard('{ArrowUp}');
    await expect.poll(() => food.getAttribute('aria-current')).toBeNull();
    const focused = document.activeElement as HTMLButtonElement;
    expect(focused.matches('.grid button')).toBe(true);
    expect(container.querySelector('bdi')?.textContent).toBe(`:${focused.title}:`);
  });

  it('chooses the first search match with Enter', async () => {
    const onSelect = vi.fn();
    const { container } = await renderPicker({ onSelect });
    const input = searchInput(container);
    await type(input, 'rocket');
    input.focus();
    await userEvent.keyboard('{Enter}');
    expect(onSelect).toHaveBeenCalledExactlyOnceWith('🚀');
  });

  it('finds fuzzy names in the full picker search', async () => {
    const { container } = await renderPicker();
    await type(searchInput(container), 'headshakingvertically');
    expect(container.querySelector('button[title="head_shaking_vertically"]')).not.toBeNull();
  });
  it('fits all six touch targets inside a narrow sheet', async () => {
    await cdp().send('Emulation.setTouchEmulationEnabled', { enabled: true });
    const { container } = await renderPicker();
    container.style.width = '286px';
    (container.querySelector('button[title="wave"]') as HTMLButtonElement).click();
    flushSync();
    const picker = container.firstElementChild as HTMLElement;
    const bounds = picker.getBoundingClientRect();
    for (const button of container.querySelectorAll('[data-emoji-tone]')) {
      const rect = button.getBoundingClientRect();
      expect(rect.width).toBeGreaterThanOrEqual(44);
      expect(rect.left).toBeGreaterThanOrEqual(bounds.left);
      expect(rect.right).toBeLessThanOrEqual(bounds.right);
    }
    expect(picker.scrollWidth).toBeLessThanOrEqual(picker.clientWidth);
  });
  it('offers the selected emoji variants, saves the tone, and keeps exact recents', async () => {
    const onSelect = vi.fn();
    localStorage.setItem(`chatto:i:${TEST_SERVER_ID}:recentEmojis`, JSON.stringify(['👋🏻']));
    const { container } = await renderPicker({ onSelect });
    expect(container.querySelector('[data-emoji-tone]')).toBeNull();
    const recent = container.querySelector('.grid button') as HTMLButtonElement;
    expect(recent.textContent?.trim()).toBe('👋🏻');
    recent.click();
    expect(onSelect).toHaveBeenLastCalledWith('👋🏻');
    onSelect.mockClear();
    await type(searchInput(container), 'wave');
    (container.querySelector('button[title="wave"]') as HTMLButtonElement).click();
    flushSync();
    expect(onSelect).not.toHaveBeenCalled();
    expect(
      [...container.querySelectorAll('[data-emoji-tone] .text-xl')].map((el) => el.textContent)
    ).toEqual(['👋', '👋🏻', '👋🏼', '👋🏽', '👋🏾', '👋🏿']);
    (container.querySelector('[data-emoji-tone="4"]') as HTMLButtonElement).click();
    expect(onSelect).toHaveBeenCalledExactlyOnceWith('👋🏽');
    expect(new EmojiPreferences().tone).toBe(4);
  });
  it('uses the saved tone immediately for another emoji', async () => {
    emojiPreferences.savedTone = 4;
    const onSelect = vi.fn();
    const { container } = await renderPicker({ onSelect });
    await type(searchInput(container), 'thumb');
    (container.querySelector('button[title="+1::skin-tone-4"]') as HTMLButtonElement).click();
    expect(onSelect).toHaveBeenCalledExactlyOnceWith('👍🏽');
  });
  it.each(['Tab', 'Enter'])(
    'starts on yellow and supports arrows and %s confirmation',
    async (key) => {
      const onSelect = vi.fn();
      const { container } = await renderPicker({ onSelect });
      await type(searchInput(container), 'thumb');
      (container.querySelector('button[title="+1"]') as HTMLButtonElement).click();
      flushSync();
      expect(document.activeElement).toBe(container.querySelector('[data-emoji-tone="0"]'));
      await userEvent.keyboard('{ArrowDown}');
      expect(document.activeElement).toBe(container.querySelector('[data-emoji-tone="2"]'));
      await userEvent.keyboard(`{${key}}`);
      expect(onSelect).toHaveBeenCalledExactlyOnceWith('👍🏻');
    }
  );
  it.each(['Escape', 'Back'])(
    '%s restores the previous search and source button without saving a tone',
    async (method) => {
      const onClose = vi.fn();
      const onSelect = vi.fn();
      const { container } = await renderPicker({ onSelect, onClose });
      await type(searchInput(container), 'thumb');
      const source = container.querySelector('button[title="-1"]') as HTMLButtonElement;
      source.click();
      flushSync();
      await userEvent.keyboard('{ArrowDown}');
      if (method === 'Escape') await userEvent.keyboard('{Escape}');
      else await page.getByRole('button', { name: 'Back', exact: true }).click();
      expect(searchInput(container).value).toBe('thumb');
      expect(document.activeElement).toBe(source);
      expect(container.querySelector('[data-emoji-tone]')).toBeNull();
      expect(onClose).not.toHaveBeenCalled();
      expect(onSelect).not.toHaveBeenCalled();
      expect(emojiPreferences.savedTone).toBeNull();
    }
  );
  describe('default state (no search)', () => {
    it('renders the search input', async () => {
      const { container } = await renderPicker();
      expect(searchInput(container)).toBeTruthy();
    });

    it('renders all category sections', async () => {
      const { container } = await renderPicker();
      const headings = Array.from(container.querySelectorAll('div'))
        .map((d) => d.textContent?.trim())
        .filter(Boolean);
      for (const cat of EMOJI_BY_CATEGORY) {
        expect(headings).toContain(cat.name);
      }
    });

    it('does not show "No emojis found" when not searching', async () => {
      const { container } = await renderPicker();
      expect(container.textContent).not.toContain('No emojis found');
    });
  });

  describe('search', () => {
    it('shows search results matching the query', async () => {
      const { container } = await renderPicker();
      await type(searchInput(container), 'smile');

      // Hides categories while searching
      const headings = Array.from(container.querySelectorAll('div'))
        .map((d) => d.textContent?.trim())
        .filter(Boolean);
      for (const cat of EMOJI_BY_CATEGORY) {
        expect(headings).not.toContain(cat.name);
      }
      // Shows at least one emoji button (the result grid)
      const resultButtons = container.querySelectorAll('button');
      expect(resultButtons.length).toBeGreaterThan(0);
    });

    it('shows "No emojis found" for queries with no matches', async () => {
      const { container } = await renderPicker();
      await type(searchInput(container), 'zzzzzznotanemoji');
      expect(container.textContent).toContain('No emojis found');
    });

    it('treats whitespace-only queries as empty', async () => {
      const { container } = await renderPicker();
      await type(searchInput(container), '   ');
      expect(container.textContent).not.toContain('No emojis found');
      // Categories should still be visible
      const headings = Array.from(container.querySelectorAll('div'))
        .map((d) => d.textContent?.trim())
        .filter(Boolean);
      expect(headings).toContain(EMOJI_BY_CATEGORY[0].name);
    });
  });

  describe('selection', () => {
    it('clicking a category emoji calls onSelect with that emoji', async () => {
      const onSelect = vi.fn();
      const { container } = await renderPicker({ onSelect });
      const firstButton = container.querySelector('button') as HTMLButtonElement;
      const emojiText = firstButton.textContent?.trim() ?? '';
      firstButton.click();
      expect(onSelect).toHaveBeenCalledWith(emojiText);
    });

    it('clicking a search result calls onSelect with that emoji', async () => {
      const onSelect = vi.fn();
      const { container } = await renderPicker({ onSelect });
      await type(searchInput(container), 'smile');
      const firstResult = container.querySelector('.grid button') as HTMLButtonElement;
      const emojiText = firstResult.textContent?.trim() ?? '';
      firstResult.click();
      expect(onSelect).toHaveBeenCalledWith(emojiText);
    });
  });

  describe('Recently used section', () => {
    it('is not rendered when there are no recents', async () => {
      const { container } = await renderPicker();
      expect(container.textContent).not.toContain('Recently used');
    });

    it('appears after selecting an emoji and shows the selection first', async () => {
      const { container } = await renderPicker();
      const firstButton = container.querySelector('button') as HTMLButtonElement;
      const emojiText = firstButton.textContent?.trim() ?? '';
      firstButton.click();
      flushSync();
      await tick();
      expect(container.textContent).toContain('Recently used');
      // The first button in the recent grid should be the just-selected emoji
      const recentGrid = container.querySelector('.grid') as HTMLElement;
      expect(recentGrid.querySelector('button')?.textContent?.trim()).toBe(emojiText);
    });

    it('hydrates from localStorage on mount', async () => {
      localStorage.setItem(`chatto:i:${TEST_SERVER_ID}:recentEmojis`, JSON.stringify(['🚀', '🔥']));
      const { container } = await renderPicker();
      expect(container.textContent).toContain('Recently used');
      const firstGrid = container.querySelector('.grid') as HTMLElement;
      const recentButtons = Array.from(firstGrid.querySelectorAll('button'));
      expect(recentButtons[0]?.textContent?.trim()).toBe('🚀');
      expect(recentButtons[1]?.textContent?.trim()).toBe('🔥');
    });

    it('is scoped per server', async () => {
      localStorage.setItem(`chatto:i:server-a:recentEmojis`, JSON.stringify(['🚀']));
      const { container } = await renderPicker({ serverId: 'server-b' });
      expect(container.textContent).not.toContain('Recently used');
    });
  });

  describe('Escape semantics', () => {
    it('Escape with a non-empty query clears the query (does not close)', async () => {
      const onClose = vi.fn();
      const { container } = await renderPicker({ onClose });
      const input = searchInput(container);
      await type(input, 'smile');
      expect(input.value).toBe('smile');

      const wrapper = input.closest('div[onkeydown], .flex') as HTMLElement;
      // The handler is on the outer flex container; bubble from the input.
      input.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
      );
      flushSync();
      await tick();

      expect(onClose).not.toHaveBeenCalled();
      expect(input.value).toBe('');
      void wrapper; // silence unused
    });

    it('Escape with empty query calls onClose', async () => {
      const onClose = vi.fn();
      const { container } = await renderPicker({ onClose });
      const input = searchInput(container);
      input.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
      );
      expect(onClose).toHaveBeenCalledOnce();
    });
  });
});

afterEach(async () => {
  emojiPreferences.savedTone = null;
  await cdp().send('Emulation.setTouchEmulationEnabled', { enabled: false });
  await page.viewport(1280, 720);
});

it.each([false, true])('sizes emoji targets by touch capability, with touch=%s', async (touch) => {
  await cdp().send('Emulation.setTouchEmulationEnabled', { enabled: touch });
  const { container } = await render(EmojiPicker, {
    serverId: 'input-presentation-test',
    onSelect: () => {},
    onClose: () => {}
  });
  const picker = container.firstElementChild as HTMLElement;
  for (const width of [320, 390, 1024]) {
    await page.viewport(width, 800);
    const button = container.querySelector('button')!;
    expect(button.getBoundingClientRect().height).toBeGreaterThanOrEqual(touch ? 44 : 32);
    expect(button.getBoundingClientRect().width).toBeGreaterThanOrEqual(touch ? 44 : 30);
    expect(picker.scrollWidth).toBeLessThanOrEqual(picker.clientWidth);
    expect(picker.getBoundingClientRect().width).toBeLessThanOrEqual(width);
  }
});

it('mixes recent choices by ID, follows replacements and never transfers recency on name reuse', async () => {
  const { CustomEmoji } = await import('@chatto/api-types/api/v1/custom_emojis_pb');
  const { getRecentEmojis } = await import('$lib/state/recentEmojis.svelte');
  const { recentChoices } = await import('$lib/emojiChoices');
  const catalogue = (id: string, version: string) => {
    const row = new CustomEmoji({
      id,
      display: { name: 'MyKitty', imageUrl: '/assets/emoji/' + id + '/' + version }
    });
    return {
      connection: { connectBaseUrl: location.origin + '/api/connect' },
      customEmojis: { byId: new Map([[id, row]]), byName: new Map([['mykitty', row]]) }
    };
  };
  const onSelect = vi.fn();
  const serverId = TEST_SERVER_ID;
  const recent = getRecentEmojis(serverId);
  recent.record('🚀');
  uploadAllowed.value = true;
  const view = await render(EmojiPicker, {
    serverId,
    source: catalogue('a', '1'),
    onSelect,
    onClose: () => {}
  });
  const recentIndex = view.container.textContent!.indexOf('Recently used');
  expect(recentIndex).toBeGreaterThanOrEqual(0);
  expect(view.container.textContent!.indexOf('Custom emoji')).toBeGreaterThan(recentIndex);
  const button = () => view.container.querySelector<HTMLButtonElement>('button[title="MyKitty"]')!;
  expect(view.container.querySelector('button[title="Add emoji"]')).toBeTruthy();
  await tick();
  view.container.querySelector<HTMLButtonElement>('button[aria-label="Custom emoji"]')!.focus();
  await userEvent.keyboard('{Enter}');
  expect(document.activeElement).toBe(button());
  button().click();
  expect(onSelect).toHaveBeenCalledWith(':MyKitty:', 'a');
  expect(recent.recent).toEqual(['custom:a', '🚀']);
  await view.rerender({ source: catalogue('a', '2'), mode: 'reaction' });
  expect(view.container.querySelector<HTMLButtonElement>('.grid button')?.title).toBe('MyKitty');
  button().click();
  expect(onSelect).toHaveBeenLastCalledWith('MyKitty', 'a');
  recent.recordReaction('MyKitty', 'a');
  expect(
    recentChoices(recent.quickReactions, catalogue('a', '2')).at(-1)?.custom?.imageUrl
  ).toContain('/a/2');
  await view.rerender({ source: catalogue('b', '3') });
  expect(view.container.querySelector('.grid')?.textContent?.trim()).toBe('🚀');
  expect(
    recentChoices(recent.quickReactions, catalogue('b', '3')).some((entry) => entry.custom)
  ).toBe(false);
  await view.rerender({ mode: 'unicode' });
  expect(button()).toBeNull();
});

// Keep the asset version observable without contacting a server.
vi.mock('@chatto/client/util/assetUrls', async (original) => ({
  ...(await original<typeof import('@chatto/client/util/assetUrls')>()),
  emojiAssetUrls: ({ imageUrl }: { imageUrl: string }) => ({
    imageUrl: 'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==#' + imageUrl
  })
}));

const uploadAllowed = vi.hoisted(() => ({ value: false }));
vi.mock('./emojiUpload', () => ({
  hasEmojiUpload: () => uploadAllowed.value,
  useEmojiUpload: () => () => {}
}));
vi.mock('$lib/emojiChoices', async (original) => ({
  ...(await original<typeof import('$lib/emojiChoices')>()),
  usePickerSource: () => () =>
    uploadAllowed.value ? { permissions: { canCreateEmojis: true } } : undefined
}));
