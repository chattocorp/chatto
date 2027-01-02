import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { emojiPreferences } from '$lib/state/emojiPreferences.svelte';
import { render } from 'vitest-browser-svelte';
import { flushSync } from 'svelte';
import EmojiAutocomplete from './EmojiAutocomplete.svelte';
import { page } from 'vitest/browser';
import { searchEmojis } from '$lib/emoji';

beforeEach(() => {
  emojiPreferences.savedTone = null;
});
afterEach(() => {
  emojiPreferences.savedTone = null;
});

function renderAutocomplete(props: {
  query: string;
  onSelect?: (emoji: string, name: string) => void;
  onClose?: () => void;
}) {
  return render(EmojiAutocomplete, {
    props: {
      query: props.query,
      results: searchEmojis(props.query, Infinity),
      onSelect: props.onSelect ?? (() => {}),
      onClose: props.onClose ?? (() => {})
    }
  });
}

function shortcodes(container: HTMLElement): string[] {
  // The snippet renders ":name:" in a text-sm span
  return Array.from(container.querySelectorAll('span'))
    .map((s) => s.textContent ?? '')
    .filter((t) => /^:[^:]+:$/.test(t.trim()))
    .map((t) => t.trim().slice(1, -1));
}

describe('EmojiAutocomplete', () => {
  it('accepts a fuzzy shortcode without separators', async () => {
    const onSelect = vi.fn();
    const { component } = await renderAutocomplete({ query: 'headshakingvertically', onSelect });
    component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Enter', cancelable: true }));
    expect(onSelect).toHaveBeenCalledWith('🙂‍↕️', 'head_shaking_vertically', 'Enter');
  });
  it('opens variants for the chosen result and selects a tone with the keyboard', async () => {
    const onSelect = vi.fn();
    const { container, component } = await renderAutocomplete({ query: 'Thum', onSelect });
    const variants = () =>
      [...container.querySelectorAll('button .text-xl')].map((glyph) => glyph.textContent?.trim());
    component.handleKeyDown(new KeyboardEvent('keydown', { key: 'ArrowDown', cancelable: true }));
    flushSync();
    component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Enter', cancelable: true }));
    flushSync();
    expect(onSelect).not.toHaveBeenCalled();
    expect(variants()).toEqual(['👎', '👎🏻', '👎🏼', '👎🏽', '👎🏾', '👎🏿']);
    for (let i = 0; i < 3; i++) {
      component.handleKeyDown(new KeyboardEvent('keydown', { key: 'ArrowDown' }));
    }
    component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Enter', cancelable: true }));
    expect(onSelect).toHaveBeenCalledOnce();
    expect(onSelect).toHaveBeenCalledWith('👎🏽', '-1::skin-tone-4', 'Enter');
    expect(emojiPreferences.tone).toBe(4);
  });

  it('does not offer skin tones for smileys', async () => {
    const onSelect = vi.fn();
    const { component } = await renderAutocomplete({ query: 'smile', onSelect });
    component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Enter' }));
    expect(onSelect).toHaveBeenCalledExactlyOnceWith('😄', 'smile', 'Enter');
  });
  it('inserts a variant without moving focus or the editor cursor before the callback', async () => {
    const editor = document.createElement('input');
    document.body.append(editor);
    try {
      const onSelect = vi.fn();
      const { container, component } = await renderAutocomplete({ query: 'wave', onSelect });
      editor.value = ':wave';
      editor.focus();
      editor.setSelectionRange(5, 5);
      component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Enter' }));
      flushSync();
      await page.elementLocator(container.querySelectorAll('button')[5]).click();
      expect(document.activeElement).toBe(editor);
      expect(editor.selectionStart).toBe(5);
      expect(onSelect).toHaveBeenCalledOnce();
      expect(onSelect).toHaveBeenCalledWith('👋🏿', 'wave::skin-tone-6', 'click');
    } finally {
      editor.remove();
    }
  });

  it('shows a short base label while selecting the preferred tone', async () => {
    const onSelect = vi.fn();
    const { container, component } = await renderAutocomplete({ query: 'wave', onSelect });
    emojiPreferences.savedTone = 5;
    flushSync();
    expect(container.textContent).toContain(':wave:');
    expect(container.textContent).not.toContain('skin-tone-');
    component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Enter', cancelable: true }));
    flushSync();
    expect(onSelect).toHaveBeenCalledExactlyOnceWith('👋🏾', 'wave::skin-tone-5', 'Enter');
  });
  it('asks once on Tab and remembers yellow for the next selection', async () => {
    const onSelect = vi.fn();
    const first = await renderAutocomplete({ query: 'wave', onSelect });
    const tab = () => new KeyboardEvent('keydown', { key: 'Tab', cancelable: true });
    first.component.handleKeyDown(tab());
    flushSync();
    expect(onSelect).not.toHaveBeenCalled();
    first.component.handleKeyDown(tab());
    expect(emojiPreferences.savedTone).toBe(0);
    await first.unmount();
    const next = await renderAutocomplete({ query: 'wave', onSelect });
    next.component.handleKeyDown(tab());
    expect(onSelect).toHaveBeenCalledTimes(2);
  });
  it('Escape returns to the selected emoji without inserting or changing the saved tone', async () => {
    const onSelect = vi.fn();
    const onClose = vi.fn();
    const { container, component } = await renderAutocomplete({ query: 'Thum', onSelect, onClose });
    component.handleKeyDown(new KeyboardEvent('keydown', { key: 'ArrowDown' }));
    component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Enter' }));
    flushSync();
    component.handleKeyDown(new KeyboardEvent('keydown', { key: 'ArrowDown' }));
    component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Escape' }));
    flushSync();
    expect(container.querySelector('.menu-item-active')?.textContent).toContain(':thumbsdown:');
    expect(onSelect).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
    expect(emojiPreferences.savedTone).toBeNull();
  });
  it('shows familiar names for thumb aliases', async () => {
    const { container } = await renderAutocomplete({ query: 'Thum' });
    expect(container.textContent).toContain(':thumbsup:');
    expect(container.textContent).toContain(':thumbsdown:');
    expect(container.textContent).not.toContain(':+1:');
  });
  it('returns to search when the draft query changes during tone selection', async () => {
    const onSelect = vi.fn();
    const { container, component, rerender } = await renderAutocomplete({
      query: 'wave',
      onSelect
    });
    component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Enter' }));
    flushSync();
    await rerender({
      query: 'fire',
      results: searchEmojis('fire', 10),
      onSelect,
      onClose: () => {}
    });
    expect(shortcodes(container)[0]).toBe('fire');
    component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Enter' }));
    expect(onSelect).toHaveBeenCalledWith('🔥', 'fire', 'Enter');
  });
  it('renders the supplied matches in order without searching again', async () => {
    const { container } = await render(EmojiAutocomplete, {
      query: 'fire',
      results: [
        { name: 'heart', emoji: '❤️', tags: [] },
        { name: 'fire', emoji: '🔥', tags: [] }
      ],
      onSelect: () => {},
      onClose: () => {}
    });
    expect(shortcodes(container)).toEqual(['heart', 'fire']);
  });

  describe('keyboard forwarding', () => {
    it('Enter selects the highlighted item and forwards (emoji, name) to onSelect', async () => {
      const onSelect = vi.fn();
      const { component } = await renderAutocomplete({ query: 'fire', onSelect });
      component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Enter', cancelable: true }));
      // First arg is the emoji char, second is the shortcode name
      expect(onSelect).toHaveBeenCalledOnce();
      const [emoji, name] = onSelect.mock.calls[0];
      expect(typeof emoji).toBe('string');
      expect(name).toBe('fire');
    });

    it('Tab inserts the highlighted fuzzy match', async () => {
      const onSelect = vi.fn();
      const { container, component } = await renderAutocomplete({ query: 'fire', onSelect });
      const next = shortcodes(container)[1];
      component.handleKeyDown(new KeyboardEvent('keydown', { key: 'ArrowDown' }));
      component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Tab', cancelable: true }));
      expect(onSelect).toHaveBeenCalledExactlyOnceWith(expect.any(String), next, 'Tab');
    });

    it('Tab inserts a sole fuzzy match using the saved tone', async () => {
      const onSelect = vi.fn();
      emojiPreferences.savedTone = 5;
      const { component } = await render(EmojiAutocomplete, {
        query: 'wave',
        results: [{ name: 'wave', emoji: '👋', tags: [] }],
        onSelect,
        onClose: () => {}
      });
      component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Tab', cancelable: true }));
      expect(onSelect).toHaveBeenCalledExactlyOnceWith('👋🏾', 'wave::skin-tone-5', 'Tab');
    });

    it('Escape calls onClose', async () => {
      const onClose = vi.fn();
      const { component } = await renderAutocomplete({ query: 'fire', onClose });
      component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Escape', cancelable: true }));
      expect(onClose).toHaveBeenCalledOnce();
    });

    it('returns false when there are no items to navigate', async () => {
      const { component } = await renderAutocomplete({ query: 'zzzznothing' });
      const ev = new KeyboardEvent('keydown', { key: 'ArrowDown', cancelable: true });
      expect(component.handleKeyDown(ev)).toBe(false);
    });

    it('ArrowDown moves the highlight to the next item', async () => {
      const { container, component } = await renderAutocomplete({ query: 'sm' });
      const before = container.querySelector('.menu-item-active');
      component.handleKeyDown(new KeyboardEvent('keydown', { key: 'ArrowDown', cancelable: true }));
      flushSync();
      const after = container.querySelector('.menu-item-active');
      expect(after).not.toBeNull();
      expect(after).not.toBe(before);
    });
  });

  describe('selection via click', () => {
    it('clicking a result fires onSelect with that emoji + name', async () => {
      const onSelect = vi.fn();
      const { container } = await renderAutocomplete({ query: 'fire', onSelect });
      const buttons = container.querySelectorAll('button');
      (buttons[0] as HTMLButtonElement).click();
      expect(onSelect).toHaveBeenCalledOnce();
      const [, name] = onSelect.mock.calls[0];
      expect(name).toBe('fire');
    });
  });
});

it('plays only the highlighted animation, respects reduced motion and inserts the registered name', async () => {
  const { userPreferences } = await import('$lib/state/userPreferences.svelte');
  const motion = vi.spyOn(userPreferences, 'reducedMotion', 'get').mockReturnValue(false);
  const url = 'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==';
  const custom = { id: 'id', imageUrl: url + '#animated', stillUrl: url + '#still' };
  const results = searchEmojis('partycat', 2, [
    { name: 'PartyCat', emoji: ':PartyCat:', tags: [], custom },
    { name: 'PartyCatTwo', emoji: ':PartyCatTwo:', tags: [], custom: { ...custom, id: 'two' } }
  ]);
  const onSelect = vi.fn();
  const view = await render(EmojiAutocomplete, {
    query: 'partycat',
    results,
    onSelect,
    onClose: vi.fn()
  });
  try {
    const images = () =>
      Array.from(view.container.querySelectorAll('img'), (img) => img.src.split('#')[1]);
    await expect.poll(images).toEqual(['animated', 'still']);
    view.component.handleKeyDown(new KeyboardEvent('keydown', { key: 'ArrowDown' }));
    await expect.poll(images).toEqual(['still', 'animated']);
    await view.rerender({ results: [...results] });
    expect(images()).toEqual(['still', 'animated']);
    await view.rerender({ results: [...results].reverse() });
    expect(images()).toEqual(['animated', 'still']);
    await view.rerender({ results });
    motion.mockReturnValue(true);
    view.component.handleKeyDown(new KeyboardEvent('keydown', { key: 'ArrowUp' }));
    await expect.poll(images).toEqual(['still', 'still']);
    view.component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Enter' }));
    expect(onSelect).toHaveBeenCalledWith(':PartyCat:', 'PartyCat', 'Enter');
  } finally {
    motion.mockRestore();
  }
});
