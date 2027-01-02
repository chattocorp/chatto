import '../../../app.css';
import { afterEach, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { TOUCH_ONLY_QUERY } from '$lib/utils/inputMediaQueries';
import ShortcutTextInput from './ShortcutTextInput.svelte';

afterEach(() => vi.restoreAllMocks());

it('focuses and selects its value when its Command/Control shortcut is pressed', async () => {
  const { container } = await render(ShortcutTextInput, {
    props: {
      id: 'permission-filter',
      label: 'Filter permissions',
      shortcutKey: '/',
      value: 'room'
    }
  });
  const input = container.querySelector<HTMLInputElement>('#permission-filter')!;
  const shortcut = new KeyboardEvent('keydown', {
    key: '/',
    metaKey: true,
    bubbles: true,
    cancelable: true
  });

  window.dispatchEvent(shortcut);

  expect(input.placeholder).toMatch(/(⌘\/|Ctrl-\/)/);
  expect(shortcut.defaultPrevented).toBe(true);
  expect(document.activeElement).toBe(input);
  expect(input.selectionStart).toBe(0);
  expect(input.selectionEnd).toBe(4);
});

it('leaves disabled inputs alone', async () => {
  const { container } = await render(ShortcutTextInput, {
    props: {
      id: 'disabled-filter',
      label: 'Filter permissions',
      shortcutKey: '/',
      value: 'room',
      disabled: true
    }
  });
  const input = container.querySelector<HTMLInputElement>('#disabled-filter')!;
  const shortcut = new KeyboardEvent('keydown', {
    key: '/',
    ctrlKey: true,
    bubbles: true,
    cancelable: true
  });

  window.dispatchEvent(shortcut);

  expect(shortcut.defaultPrevented).toBe(false);
  expect(document.activeElement).not.toBe(input);
});

it('hides the shortcut hint on touch-only devices', async () => {
  const matchMedia = window.matchMedia.bind(window);
  vi.spyOn(window, 'matchMedia').mockImplementation((query) =>
    // `all` always matches, so the touch query reads as true.
    matchMedia(query.includes(TOUCH_ONLY_QUERY) ? 'all' : query)
  );
  const { container } = await render(ShortcutTextInput, {
    props: {
      id: 'touch-filter',
      label: 'Filter permissions',
      placeholder: 'Filter permissions...',
      shortcutKey: '/'
    }
  });

  expect(container.querySelector<HTMLInputElement>('#touch-filter')!.placeholder).toBe(
    'Filter permissions...'
  );
});
