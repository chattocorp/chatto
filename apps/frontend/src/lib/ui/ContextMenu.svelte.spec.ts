import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { tick } from 'svelte';
import { q, testSnippet } from '$lib/test-utils';
import { dismissFloatingMenus } from './menuContext.svelte';
import ContextMenu from './ContextMenu.svelte';
import ContextMenuRouteTeardownHarness from './ContextMenuRouteTeardownHarness.svelte';

const inputCapabilities = vi.hoisted(() => ({
  prefersTouchActions: vi.fn(() => false),
  supportsHoverActions: vi.fn(() => true)
}));

vi.mock('$lib/utils/inputCapabilities', () => inputCapabilities);

let originalShowPopover: typeof HTMLElement.prototype.showPopover;
let originalHidePopover: typeof HTMLElement.prototype.hidePopover;
let originalShowModal: typeof HTMLDialogElement.prototype.showModal;
let originalClose: typeof HTMLDialogElement.prototype.close;

function renderMenu(props: Record<string, unknown> = {}) {
  return render(ContextMenu, {
    props: {
      position: { x: 24, y: 32 },
      onclose: vi.fn(),
      children: testSnippet('<span>Menu body</span>'),
      ...props
    }
  });
}

beforeAll(() => {
  originalShowPopover = HTMLElement.prototype.showPopover;
  originalHidePopover = HTMLElement.prototype.hidePopover;
  originalShowModal = HTMLDialogElement.prototype.showModal;
  originalClose = HTMLDialogElement.prototype.close;

  HTMLElement.prototype.showPopover = function showPopover() {
    this.setAttribute('popover-open', '');
  };
  HTMLElement.prototype.hidePopover = function hidePopover() {
    this.removeAttribute('popover-open');
  };
  HTMLDialogElement.prototype.showModal = function showModal() {
    this.setAttribute('open', '');
  };
  HTMLDialogElement.prototype.close = function close() {
    this.removeAttribute('open');
    this.dispatchEvent(new Event('close'));
  };
});

afterAll(() => {
  HTMLElement.prototype.showPopover = originalShowPopover;
  HTMLElement.prototype.hidePopover = originalHidePopover;
  HTMLDialogElement.prototype.showModal = originalShowModal;
  HTMLDialogElement.prototype.close = originalClose;
});

beforeEach(() => {
  vi.clearAllMocks();
  inputCapabilities.prefersTouchActions.mockReturnValue(false);
  inputCapabilities.supportsHoverActions.mockReturnValue(true);
});

describe('ContextMenu', () => {
  it('consumes Escape before a focused background input handles it', async () => {
    const input = document.createElement('input');
    const onInputKeydown = vi.fn();
    input.addEventListener('keydown', onInputKeydown);
    document.body.append(input);
    try {
      input.focus();
      const onclose = vi.fn();
      await renderMenu({ onclose, role: 'dialog' });
      await tick();
      const event = new KeyboardEvent('keydown', {
        key: 'Escape',
        bubbles: true,
        cancelable: true
      });
      input.dispatchEvent(event);
      expect(onclose).toHaveBeenCalledOnce();
      expect(onInputKeydown).not.toHaveBeenCalled();
      expect(event.defaultPrevented).toBe(true);
    } finally {
      input.remove();
    }
  });

  it('does not keep an old route visible while its replacement mounts', async () => {
    const { container } = await render(ContextMenuRouteTeardownHarness);

    q(container, 'button')?.click();
    await tick();

    expect(q(container, '[data-testid="profile-route"]')).not.toBeNull();
    expect(q(container, '[data-testid="room-route"]')).toBeNull();
  });

  it('can opt in to dismissal on any outside scroll', async () => {
    const onclose = vi.fn();
    await renderMenu({ onclose, scrollDismissal: 'all' });

    await new Promise((resolve) => requestAnimationFrame(resolve));
    document.body.dispatchEvent(new Event('scroll'));

    expect(onclose).toHaveBeenCalledOnce();
  });

  it('stays open during programmatic outside scroll by default', async () => {
    const onclose = vi.fn();
    await renderMenu({ onclose });

    await new Promise((resolve) => requestAnimationFrame(resolve));
    document.body.dispatchEvent(new Event('scroll'));

    expect(onclose).not.toHaveBeenCalled();
  });

  it('dismisses a floating menu when its view changes', async () => {
    const onclose = vi.fn();
    await renderMenu({ onclose });
    dismissFloatingMenus();
    expect(onclose).toHaveBeenCalledOnce();
  });

  it('dismisses a floating menu when a dialog opens over it', async () => {
    const onclose = vi.fn();
    await renderMenu({ onclose });
    const dialog = document.body.appendChild(document.createElement('dialog'));
    try {
      dialog.dispatchEvent(new ToggleEvent('beforetoggle', { newState: 'open' }));
      expect(onclose).toHaveBeenCalledOnce();
    } finally {
      dialog.remove();
    }
  });

  it('follows a moving trigger and dismisses when it disappears', async () => {
    const onclose = vi.fn();
    const anchor = document.body.appendChild(document.createElement('button'));
    anchor.style.cssText = 'position:fixed;left:40px;top:40px;width:30px;height:30px';
    try {
      const { container } = await renderMenu({ onclose, anchor, position: undefined });
      const menu = container.querySelector<HTMLElement>('[popover]')!;
      expect(menu.style.left).toBe('40px');
      anchor.style.left = '75px';
      await vi.waitFor(() => expect(menu.style.left).toBe('75px'));
      expect(onclose).not.toHaveBeenCalled();
    } finally {
      anchor.remove();
    }
    await vi.waitFor(() => expect(onclose).toHaveBeenCalled());
  });

  it('keeps keyboard navigation inside the menu and dismisses on outside scroll keys', async () => {
    const onclose = vi.fn();
    const { container } = await renderMenu({ onclose });
    await new Promise((resolve) => requestAnimationFrame(resolve));
    const key = () => new KeyboardEvent('keydown', { bubbles: true, key: 'ArrowDown' });
    q(container, '[role="menu"]')!.dispatchEvent(key());
    expect(onclose).not.toHaveBeenCalled();
    document.body.dispatchEvent(key());
    expect(onclose).toHaveBeenCalledOnce();
  });

  it('dismisses user-scroll mode on outside wheel input', async () => {
    const onclose = vi.fn();
    await renderMenu({ onclose });

    await new Promise((resolve) => requestAnimationFrame(resolve));
    document.body.dispatchEvent(new WheelEvent('wheel', { bubbles: true }));

    expect(onclose).toHaveBeenCalledOnce();
  });

  it('dismisses user-scroll mode when an outside touch scroll starts', async () => {
    const onclose = vi.fn();
    await renderMenu({ onclose });

    await new Promise((resolve) => requestAnimationFrame(resolve));
    document.body.dispatchEvent(
      new PointerEvent('pointerdown', { bubbles: true, pointerType: 'touch' })
    );

    expect(onclose).toHaveBeenCalledOnce();
  });

  it('keeps user-scroll mode open for wheel input inside the menu', async () => {
    const onclose = vi.fn();
    const { container } = await renderMenu({ onclose });

    await new Promise((resolve) => requestAnimationFrame(resolve));
    const menu = q(container, '[role="menu"]');
    if (!menu) throw new Error('menu not rendered');
    menu.dispatchEvent(new WheelEvent('wheel', { bubbles: true }));

    expect(onclose).not.toHaveBeenCalled();
  });

  it('uses floating presentation on hybrid devices by default', async () => {
    inputCapabilities.prefersTouchActions.mockReturnValue(true);
    inputCapabilities.supportsHoverActions.mockReturnValue(true);

    const { container } = await renderMenu();

    await expect.element(q(container, '[role="menu"]')).toBeInTheDocument();
    expect(q(container, 'dialog')).toBeNull();
    expect(container.textContent).toContain('Menu body');
  });

  it('can force sheet presentation for touch-initiated nested menus', async () => {
    inputCapabilities.prefersTouchActions.mockReturnValue(true);
    inputCapabilities.supportsHoverActions.mockReturnValue(true);

    const { container } = await renderMenu({
      presentation: 'sheet',
      ariaLabel: 'Room actions'
    });

    await expect.element(q(container, 'dialog.bottom-sheet')).toBeInTheDocument();
    await expect
      .element(q(container, 'dialog.bottom-sheet'))
      .toHaveAttribute('aria-label', 'Room actions');
    await expect
      .element(q(container, '[role="menu"]'))
      .toHaveAttribute('aria-label', 'Room actions');
    await expect.element(q(container, '[role="menu"]')).toHaveClass('flex', 'flex-col', 'gap-1');
    expect(container.textContent).toContain('Menu body');
  });
});
