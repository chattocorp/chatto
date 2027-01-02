import '../../../app.css';
import { describe, it, expect, vi } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { createRawSnippet, flushSync } from 'svelte';
import AutocompletePopup from './AutocompletePopup.svelte';
import AutocompletePopupTestHarness from './AutocompletePopupTestHarness.svelte';

function press(component: { handleKeyDown: (e: KeyboardEvent) => boolean }, k: string) {
  const ev = new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true });
  const handled = component.handleKeyDown(ev);
  flushSync();
  return { ev, handled };
}

type Item = { id: string; label: string };

function items(...labels: string[]): Item[] {
  return labels.map((label, i) => ({ id: `id-${i}-${label}`, label }));
}

async function renderPopup(props: {
  items: Item[];
  onSelect?: (item: Item, key: string) => void;
  onClose?: () => void;
}) {
  const item = createRawSnippet<[{ item: Item; selected: boolean }]>((entry) => ({
    render: () => `<span class="entry">${entry().item.label}</span>`
  }));
  return render(AutocompletePopup<Item>, {
    props: {
      items: props.items,
      getKey: (i) => i.id,
      onSelect: props.onSelect ?? (() => {}),
      onClose: props.onClose ?? (() => {}),
      testid: 'popup',
      item
    }
  });
}

function activeLabel(container: HTMLElement): string | null {
  const active = container.querySelector('.menu-item-active .entry');
  return active?.textContent ?? null;
}

describe('AutocompletePopup', () => {
  it('Space remains available for typing after navigating suggestions', async () => {
    const onSelect = vi.fn();
    const { component } = await renderPopup({ items: items('a', 'b'), onSelect });
    press(component, 'ArrowDown');
    const { ev, handled } = press(component, ' ');
    expect(handled).toBe(false);
    expect(ev.defaultPrevented).toBe(false);
    expect(onSelect).not.toHaveBeenCalled();
  });

  it('does not accept a choice while an IME composition is active', async () => {
    const onSelect = vi.fn();
    const { component } = await renderPopup({ items: items('a'), onSelect });
    const event = new KeyboardEvent('keydown', {
      key: 'Enter',
      isComposing: true,
      cancelable: true
    });
    expect(component.handleKeyDown(event)).toBe(false);
    expect(event.defaultPrevented).toBe(false);
    expect(onSelect).not.toHaveBeenCalled();
  });
  describe('rendering', () => {
    it('renders nothing when items list is empty', async () => {
      const { container } = await renderPopup({ items: [] });
      expect(container.querySelector('[data-testid="popup"]')).toBeNull();
    });

    it('renders one button per item', async () => {
      const { container } = await renderPopup({ items: items('alice', 'bob', 'carol') });
      const buttons = container.querySelectorAll('button');
      expect(buttons.length).toBe(3);
    });

    it('marks the first item active by default', async () => {
      const { container } = await renderPopup({ items: items('alice', 'bob') });
      expect(activeLabel(container)).toBe('alice');
    });
  });

  describe('keyboard navigation', () => {
    it('keeps the keyboard highlight until the pointer actually moves', async () => {
      const { container } = await renderPopup({ items: items('a', 'b') });
      const second = container.querySelectorAll('button')[1];
      second.dispatchEvent(new MouseEvent('mouseenter'));
      flushSync();
      expect(activeLabel(container)).toBe('a');
      second.dispatchEvent(new PointerEvent('pointermove', { bubbles: true }));
      flushSync();
      expect(activeLabel(container)).toBe('b');
    });
    it('ArrowDown advances to the next item and consumes the event', async () => {
      const { container, component } = await renderPopup({ items: items('a', 'b', 'c') });
      const { ev, handled } = press(component, 'ArrowDown');
      expect(handled).toBe(true);
      expect(ev.defaultPrevented).toBe(true);
      expect(activeLabel(container)).toBe('b');
    });

    it('ArrowDown wraps from the last item to the first', async () => {
      const { container, component } = await renderPopup({ items: items('a', 'b') });
      press(component, 'ArrowDown'); // -> b
      press(component, 'ArrowDown'); // wrap -> a
      expect(activeLabel(container)).toBe('a');
    });

    it.each([false, true])('Tab confirms the highlighted match (shift=%s)', async (shiftKey) => {
      const onSelect = vi.fn();
      const { container, component } = await renderPopup({ items: items('a', 'b', 'c'), onSelect });
      press(component, 'ArrowDown');
      const event = new KeyboardEvent('keydown', { key: 'Tab', shiftKey, cancelable: true });
      expect(component.handleKeyDown(event)).toBe(true);
      flushSync();
      expect(event.defaultPrevented).toBe(true);
      expect(activeLabel(container)).toBe('b');
      expect(onSelect).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ label: 'b' }),
        'Tab'
      );
    });

    it('ArrowUp moves to the previous item', async () => {
      const { container, component } = await renderPopup({ items: items('a', 'b', 'c') });
      press(component, 'ArrowDown'); // -> b
      press(component, 'ArrowUp'); // -> a
      expect(activeLabel(container)).toBe('a');
    });

    it('ArrowUp wraps from the first item to the last', async () => {
      const { container, component } = await renderPopup({ items: items('a', 'b', 'c') });
      press(component, 'ArrowUp');
      expect(activeLabel(container)).toBe('c');
    });

    it('Escape calls onClose and consumes the event', async () => {
      const onClose = vi.fn();
      const { component } = await renderPopup({ items: items('a'), onClose });
      const { ev, handled } = press(component, 'Escape');
      expect(handled).toBe(true);
      expect(ev.defaultPrevented).toBe(true);
      expect(onClose).toHaveBeenCalledOnce();
    });

    it('returns false for unhandled keys without preventing default', async () => {
      const { component } = await renderPopup({ items: items('a') });
      const { ev, handled } = press(component, 'a');
      expect(handled).toBe(false);
      expect(ev.defaultPrevented).toBe(false);
    });

    it('returns false on any key when items list is empty', async () => {
      const onClose = vi.fn();
      const { component } = await renderPopup({ items: [], onClose });
      expect(press(component, 'ArrowDown').handled).toBe(false);
      expect(press(component, 'Escape').handled).toBe(false);
      expect(onClose).not.toHaveBeenCalled();
    });
  });

  describe('selection', () => {
    it('Enter selects the current item', async () => {
      const onSelect = vi.fn();
      const { component } = await renderPopup({ items: items('a', 'b'), onSelect });
      press(component, 'ArrowDown'); // -> b
      const { ev } = press(component, 'Enter');
      expect(onSelect).toHaveBeenCalledWith(expect.objectContaining({ label: 'b' }), 'Enter');
      expect(ev.defaultPrevented).toBe(true);
    });

    it('Tab selects a sole match and forwards the key used', async () => {
      const onSelect = vi.fn();
      const { component } = await renderPopup({ items: items('a'), onSelect });
      press(component, 'Tab');
      expect(onSelect).toHaveBeenCalledWith(expect.objectContaining({ label: 'a' }), 'Tab');
    });

    it('clicking an item fires onSelect with the literal "click" key', async () => {
      const onSelect = vi.fn();
      const { container } = await renderPopup({ items: items('a', 'b'), onSelect });
      const buttons = container.querySelectorAll('button');
      (buttons[1] as HTMLButtonElement).click();
      expect(onSelect).toHaveBeenCalledWith(expect.objectContaining({ label: 'b' }), 'click');
    });
  });

  describe('scroll into view', () => {
    // The popup's max-h-80 overflow lives in src/styles/ (not loaded in component
    // tests), so assert the behaviour directly: the selected item's element
    // gets scrollIntoView called on it whenever the selection moves.
    it('scrolls the newly selected item into view on keyboard navigation', async () => {
      const spy = vi.spyOn(HTMLElement.prototype, 'scrollIntoView');
      try {
        const { container, component } = await renderPopup({ items: items('a', 'b', 'c') });
        spy.mockClear(); // ignore the mount-time call on the initial selection

        press(component, 'ArrowDown'); // -> b

        const active = container.querySelector<HTMLElement>('.menu-item-active');
        expect(activeLabel(container)).toBe('b');
        expect(spy).toHaveBeenCalledTimes(1);
        // Scroll the complete row so attached variant controls remain visible.
        expect(spy.mock.instances[0]).toBe(active?.closest('li'));
        expect(spy).toHaveBeenCalledWith({ block: 'nearest' });
      } finally {
        spy.mockRestore();
      }
    });
  });

  describe('items reactivity', () => {
    it('resets the active index to 0 when items change', async () => {
      const { container, rerender, component } = await renderPopup({ items: items('a', 'b', 'c') });
      press(component, 'ArrowDown');
      press(component, 'ArrowDown');
      expect(activeLabel(container)).toBe('c');

      const item = createRawSnippet<[{ item: Item; selected: boolean }]>((entry) => ({
        render: () => `<span class="entry">${entry().item.label}</span>`
      }));
      await rerender({
        items: items('x', 'y'),
        getKey: (i: Item) => i.id,
        onSelect: () => {},
        onClose: () => {},
        testid: 'popup',
        item
      });
      flushSync();
      expect(activeLabel(container)).toBe('x');
    });
  });

  describe('late results', () => {
    it('keeps the chosen item when the results of the same query change', async () => {
      const onSelect = vi.fn();
      const { container, rerender } = await render(AutocompletePopupTestHarness, {
        props: { query: 'a', labels: ['alice', 'bob'], onSelect }
      });
      await page.getByTestId('editor').click();
      await userEvent.keyboard('{ArrowDown}');
      await rerender({ query: 'a', labels: ['aaron', 'alice', 'bob'], onSelect });
      expect(activeLabel(container)).toBe('bob');
      await userEvent.keyboard('{Enter}');
      expect(onSelect).toHaveBeenCalledWith('bob');
    });

    it('returns to the first match when the query changes or the chosen item disappears', async () => {
      const onSelect = vi.fn();
      const { container, rerender } = await render(AutocompletePopupTestHarness, {
        props: { query: 'a', labels: ['alice', 'bob'], onSelect }
      });
      await page.getByTestId('editor').click();
      await userEvent.keyboard('{ArrowDown}');
      await rerender({ query: 'ab', labels: ['alice', 'bob'], onSelect });
      expect(activeLabel(container)).toBe('alice');
      await userEvent.keyboard('{ArrowDown}');
      await rerender({ query: 'ab', labels: ['alice', 'carol'], onSelect });
      expect(activeLabel(container)).toBe('alice');
    });
  });

  describe('placement and focus', () => {
    it('opens in the top layer above the composer surface at its width', async () => {
      await render(AutocompletePopupTestHarness, {
        props: { labels: ['alice', 'bob'], onSelect: vi.fn() }
      });
      const menu = page.getByTestId('popup');
      await expect.element(menu).toBeVisible();

      const popover = menu.element().closest('[popover]') as HTMLElement;
      expect(popover.matches(':popover-open')).toBe(true);
      const surface = page.getByTestId('surface').element().getBoundingClientRect();
      const menuRect = menu.element().getBoundingClientRect();
      expect(menuRect.bottom).toBeLessThanOrEqual(surface.top);
      expect(menuRect.left).toBe(surface.left);
      expect(menuRect.width).toBe(surface.width);
    });

    it('scrolls a long list inside the section so the menu frame stays whole', async () => {
      await render(AutocompletePopupTestHarness, {
        props: { labels: Array.from({ length: 30 }, (_, i) => `name${i}`), onSelect: vi.fn() }
      });
      const menu = page.getByTestId('popup');
      await expect.element(menu).toBeVisible();

      const frame = menu.element() as HTMLElement;
      const section = frame.querySelector('.menu-section') as HTMLElement;
      expect(section.scrollHeight).toBeGreaterThan(section.clientHeight);
      expect(frame.scrollHeight).toBe(frame.clientHeight);
    });

    it('keeps focus in the editor while arrow keys move the active option', async () => {
      const onSelect = vi.fn();
      const { container } = await render(AutocompletePopupTestHarness, {
        props: { labels: ['alice', 'bob'], onSelect }
      });
      const editor = page.getByTestId('editor');
      await editor.click();
      await expect.element(page.getByTestId('popup')).toBeVisible();

      await userEvent.keyboard('{ArrowDown}');
      expect(document.activeElement).toBe(editor.element());
      expect(activeLabel(container)).toBe('bob');

      await userEvent.keyboard('{Enter}');
      expect(onSelect).toHaveBeenCalledWith('bob');
      expect(document.activeElement).toBe(editor.element());
    });
  });
});
