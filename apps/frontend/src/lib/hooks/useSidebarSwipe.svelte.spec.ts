import '../../app.css';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { sidebarSwipe, threadDismissSwipe } from './useSidebarSwipe.svelte';
import { sidebarNav } from '$lib/state/globals.svelte';

function resetSidebar() {
  sidebarNav.setMobile(false);
  if (!sidebarNav.isOpen) sidebarNav.toggle();
  sidebarNav.setMobile(true);
}

function makeGestureHost() {
  const host = document.createElement('main');
  const child = document.createElement('button');

  host.setPointerCapture = vi.fn();
  host.releasePointerCapture = vi.fn();
  host.append(child);
  document.body.append(host);

  return { host, child };
}

function pointer(type: string, x: number, pointerType: string) {
  return new PointerEvent(type, {
    bubbles: true,
    cancelable: true,
    composed: true,
    pointerId: 1,
    pointerType,
    clientX: x,
    clientY: 24
  });
}

function touch(type: string, x: number, y = 24) {
  const event = new Event(type, {
    bubbles: true,
    cancelable: true,
    composed: true
  }) as TouchEvent;
  const item = { identifier: 1, clientX: x, clientY: y };
  const currentTouches = type === 'touchend' || type === 'touchcancel' ? [] : [item];
  const touchList = (items: typeof currentTouches) =>
    Object.assign(items, { item: (i: number) => items[i] ?? null });
  Object.defineProperty(event, 'touches', {
    value: touchList(currentTouches)
  });
  Object.defineProperty(event, 'changedTouches', {
    value: touchList([item])
  });
  return event;
}

describe('sidebarSwipe', () => {
  beforeEach(() => {
    document.documentElement.dir = 'ltr';
    resetSidebar();
  });

  afterEach(() => {
    Object.defineProperty(document, 'fullscreenElement', {
      configurable: true,
      value: null
    });
    document.body.replaceChildren();
  });

  it('leaves taps on child controls to normal browser event flow', () => {
    const { host, child } = makeGestureHost();
    const onClick = vi.fn();
    child.addEventListener('click', onClick);
    const action = sidebarSwipe(host);

    child.dispatchEvent(touch('touchstart', 4));
    window.dispatchEvent(touch('touchend', 4));
    child.click();

    expect(onClick).toHaveBeenCalledOnce();
    expect(sidebarNav.isOpen).toBe(false);

    action.destroy();
  });

  it.each(['mouse', 'pen'])('ignores %s drags with an open or closed drawer', (pointerType) => {
    const { host, child } = makeGestureHost();
    const action = sidebarSwipe(host);

    for (const open of [false, true]) {
      sidebarNav.isOpen = open;
      const start = open ? 320 : 0;
      const end = open ? 0 : 320;
      child.dispatchEvent(pointer('pointerdown', start, pointerType));
      window.dispatchEvent(pointer('pointermove', end, pointerType));

      expect(sidebarNav.dragOffset).toBeNull();
      expect(host.setPointerCapture).not.toHaveBeenCalled();

      window.dispatchEvent(pointer('pointerup', end, pointerType));
      expect(sidebarNav.isOpen).toBe(open);
      expect(sidebarNav.dragOffset).toBeNull();
    }

    action.destroy();
  });

  it('ignores touch drags in the wide layout', () => {
    sidebarNav.setMobile(false);
    const { host, child } = makeGestureHost();
    const action = sidebarSwipe(host);

    child.dispatchEvent(touch('touchstart', 320));
    const move = touch('touchmove', 0);
    window.dispatchEvent(move);
    expect(sidebarNav.dragOffset).toBeNull();
    expect(move.defaultPrevented).toBe(false);
    window.dispatchEvent(touch('touchend', 0));
    expect(sidebarNav.isOpen).toBe(true);

    action.destroy();
  });

  it.each([true, false])('restores open=%s when cancelled past halfway', (open) => {
    const { host, child } = makeGestureHost();
    const action = sidebarSwipe(host);
    sidebarNav.setPanelWidth(360);
    sidebarNav.isOpen = open;
    const start = open ? 320 : 40;
    const end = open ? 40 : 320;
    child.dispatchEvent(touch('touchstart', start));
    window.dispatchEvent(touch('touchmove', end));
    expect(sidebarNav.dragOffset).toBe(end - start);
    window.dispatchEvent(touch('touchcancel', end));
    expect(sidebarNav.isOpen).toBe(open);
    expect(sidebarNav.dragOffset).toBeNull();
    sidebarNav.setPanelWidth(null);
    action.destroy();
  });

  it.each([false, true])(
    'holds a pending dismissal and respects a newer drag=%s',
    async (again) => {
      const { host, child } = makeGestureHost();
      host.setAttribute('data-mobile-swipe-host', '');
      child.style.width = '375px';
      const navigation = Promise.withResolvers<void>();
      const detach = threadDismissSwipe(child, () => navigation.promise);
      const action = sidebarSwipe(host);
      const begin = (x: number) => {
        child.dispatchEvent(touch('touchstart', 70));
        window.dispatchEvent(touch('touchmove', x));
      };
      begin(300);
      window.dispatchEvent(touch('touchend', 300));
      await Promise.resolve();
      expect(child.style.translate).toBe('100%');
      expect(child.hasAttribute('data-dragging')).toBe(false);
      if (again) begin(150);
      navigation.reject(new Error('Navigation cancelled'));
      await Promise.resolve();
      expect(child.style.translate).toBe(again ? '80px' : '');
      if (again) window.dispatchEvent(touch('touchcancel', 150));
      detach?.();
      action.destroy();
    }
  );

  it('animates an abandoned thread drag back from the release position', () => {
    const { host, child } = makeGestureHost();
    host.setAttribute('data-mobile-swipe-host', '');
    child.className = 'mobile-thread-overlay';
    child.style.width = '375px';
    const close = vi.fn();
    const detach = threadDismissSwipe(child, close);
    const action = sidebarSwipe(host);
    child.dispatchEvent(touch('touchstart', 100));
    window.dispatchEvent(touch('touchmove', 220));
    expect(getComputedStyle(child).translate).toBe('120px');
    expect(child.getAnimations()).toHaveLength(0);
    const end = touch('touchend', 220);
    Object.defineProperty(end, 'timeStamp', { value: end.timeStamp + 600 });
    window.dispatchEvent(end);
    expect(close).not.toHaveBeenCalled();
    const transition = child
      .getAnimations()
      .find(
        (animation) =>
          animation instanceof CSSTransition && animation.transitionProperty === 'translate'
      );
    expect(transition).toBeDefined();
    transition!.finish();
    expect(child.getBoundingClientRect().x).toBe(host.getBoundingClientRect().x);
    detach?.();
    action.destroy();
  });

  it('opens the mobile sidebar from a rightward drag on app content', () => {
    const { host, child } = makeGestureHost();
    const action = sidebarSwipe(host);

    child.dispatchEvent(touch('touchstart', 100));
    window.dispatchEvent(touch('touchmove', 310));
    window.dispatchEvent(touch('touchend', 310));

    expect(sidebarNav.isOpen).toBe(true);

    action.destroy();
  });

  it.each(['ltr', 'rtl'])(
    'keeps the thread open after cancelled, short, and vertical drags in %s',
    (direction) => {
      document.documentElement.dir = direction;
      const { host, child } = makeGestureHost();
      Object.defineProperty(child, 'clientWidth', { value: 375 });
      host.setAttribute('data-mobile-swipe-host', '');
      const close = vi.fn();
      const detach = threadDismissSwipe(child, close);
      const sidebar = sidebarSwipe(host);
      const sign = direction === 'rtl' ? -1 : 1;
      const start = 200;
      const move = (delta: number, y = 24) =>
        window.dispatchEvent(touch('touchmove', start + delta * sign, y));
      const begin = () => child.dispatchEvent(touch('touchstart', start));
      begin();
      move(120);
      expect(child.style.translate).toBe(`${120 * sign}px`);
      window.dispatchEvent(touch('touchcancel', start + 120 * sign));
      expect(child.style.translate).toBe('');
      begin();
      move(15);
      window.dispatchEvent(touch('touchend', start + 15 * sign));
      begin();
      move(40, 190);
      window.dispatchEvent(touch('touchend', start + 40 * sign, 190));
      expect(close).not.toHaveBeenCalled();
      begin();
      move(200);
      window.dispatchEvent(touch('touchend', start + 200 * sign));
      expect(close).toHaveBeenCalledOnce();
      expect(sidebarNav.isOpen).toBe(false);
      expect(sidebarNav.dragOffset).toBeNull();
      detach?.();
      sidebar.destroy();
    }
  );

  it.each(['ltr', 'rtl'])('leaves viewport-edge swipes to the browser in %s', (direction) => {
    document.documentElement.dir = direction;
    const { host, child } = makeGestureHost();
    const action = sidebarSwipe(host);

    for (const open of [false, true]) {
      for (const startX of [0, 24, window.innerWidth - 24, window.innerWidth - 1]) {
        sidebarNav.isOpen = open;
        const endX = startX < window.innerWidth / 2 ? startX + 210 : startX - 210;
        const start = touch('touchstart', startX);
        child.dispatchEvent(start);
        const move = touch('touchmove', endX);
        window.dispatchEvent(move);

        expect(sidebarNav.dragOffset).toBeNull();
        expect(start.defaultPrevented).toBe(false);
        expect(move.defaultPrevented).toBe(false);

        window.dispatchEvent(touch('touchend', endX));
        expect(sidebarNav.isOpen).toBe(open);
      }
    }

    action.destroy();
  });

  it.each(['ltr', 'rtl'])('opens from just inside the edge exclusion in %s', (direction) => {
    document.documentElement.dir = direction;
    const { host, child } = makeGestureHost();
    const action = sidebarSwipe(host);
    const startX = direction === 'ltr' ? 25 : window.innerWidth - 25;
    const endX = startX + (direction === 'ltr' ? 210 : -210);

    child.dispatchEvent(touch('touchstart', startX));
    const move = touch('touchmove', endX);
    window.dispatchEvent(move);
    expect(move.defaultPrevented).toBe(true);
    window.dispatchEvent(touch('touchend', endX));
    expect(sidebarNav.isOpen).toBe(true);

    action.destroy();
  });

  it('ignores drags that start inside horizontally scrollable content', () => {
    const { host } = makeGestureHost();
    const scroller = document.createElement('div');
    const child = document.createElement('button');
    scroller.style.overflowX = 'auto';
    Object.defineProperty(scroller, 'clientWidth', { value: 100 });
    Object.defineProperty(scroller, 'scrollWidth', { value: 300 });
    scroller.append(child);
    host.append(scroller);
    const action = sidebarSwipe(host);

    child.dispatchEvent(touch('touchstart', 100));
    window.dispatchEvent(touch('touchmove', 310));
    window.dispatchEvent(touch('touchend', 310));

    expect(sidebarNav.isOpen).toBe(false);
    expect(sidebarNav.dragOffset).toBeNull();

    action.destroy();
  });

  it('ignores rightward touch drags that start on native form controls', () => {
    const { host } = makeGestureHost();
    const range = document.createElement('input');
    range.type = 'range';
    host.append(range);
    const action = sidebarSwipe(host);

    range.dispatchEvent(touch('touchstart', 100));
    window.dispatchEvent(touch('touchmove', 310));
    window.dispatchEvent(touch('touchend', 310));

    expect(sidebarNav.isOpen).toBe(false);
    expect(sidebarNav.dragOffset).toBeNull();

    action.destroy();
  });

  it('ignores leftward touch drags inside shadow-DOM media controls', () => {
    const { host } = makeGestureHost();
    const mediaPlayer = document.createElement('media-player');
    const control = document.createElement('button');
    mediaPlayer.attachShadow({ mode: 'open' }).append(control);
    host.append(mediaPlayer);
    sidebarNav.isOpen = true;
    const action = sidebarSwipe(host);

    control.dispatchEvent(touch('touchstart', 320));
    const move = touch('touchmove', 0);
    window.dispatchEvent(move);
    window.dispatchEvent(touch('touchend', 0));

    expect(move.defaultPrevented).toBe(false);
    expect(sidebarNav.isOpen).toBe(true);
    expect(sidebarNav.dragOffset).toBeNull();

    action.destroy();
  });

  it('ignores gestures that start inside dialogs and popovers', () => {
    const { host } = makeGestureHost();
    const dialog = document.createElement('dialog');
    const dialogControl = document.createElement('button');
    dialog.append(dialogControl);
    const popover = document.createElement('div');
    const popoverControl = document.createElement('button');
    popover.setAttribute('popover', 'auto');
    popover.append(popoverControl);
    host.append(dialog, popover);
    const action = sidebarSwipe(host);

    dialogControl.dispatchEvent(touch('touchstart', 100));
    window.dispatchEvent(touch('touchmove', 310));
    window.dispatchEvent(touch('touchend', 310));
    popoverControl.dispatchEvent(touch('touchstart', 100));
    window.dispatchEvent(touch('touchmove', 310));
    window.dispatchEvent(touch('touchend', 310));

    expect(sidebarNav.isOpen).toBe(false);
    expect(sidebarNav.dragOffset).toBeNull();

    action.destroy();
  });

  it('ignores gestures inside modal dialog fallbacks that are not in the top layer', () => {
    const { host } = makeGestureHost();
    const modal = document.createElement('div');
    const control = document.createElement('button');
    modal.setAttribute('role', 'dialog');
    modal.setAttribute('aria-modal', 'true');
    modal.append(control);
    host.append(modal);
    const action = sidebarSwipe(host);

    control.dispatchEvent(touch('touchstart', 100));
    window.dispatchEvent(touch('touchmove', 310));
    window.dispatchEvent(touch('touchend', 310));

    expect(sidebarNav.isOpen).toBe(false);
    expect(sidebarNav.dragOffset).toBeNull();

    action.destroy();
  });

  it('ignores gestures that start inside the fullscreen top layer', () => {
    const { host } = makeGestureHost();
    const fullscreenSurface = document.createElement('div');
    const control = document.createElement('button');
    fullscreenSurface.append(control);
    host.append(fullscreenSurface);
    Object.defineProperty(document, 'fullscreenElement', {
      configurable: true,
      value: fullscreenSurface
    });
    const action = sidebarSwipe(host);

    control.dispatchEvent(touch('touchstart', 100));
    window.dispatchEvent(touch('touchmove', 310));
    window.dispatchEvent(touch('touchend', 310));

    expect(sidebarNav.isOpen).toBe(false);
    expect(sidebarNav.dragOffset).toBeNull();

    action.destroy();
  });

  it('closes the mobile sidebar on a leftward touch drag', () => {
    const { host, child } = makeGestureHost();
    sidebarNav.isOpen = true;
    const action = sidebarSwipe(host);

    child.dispatchEvent(touch('touchstart', 320));
    const move = touch('touchmove', 0);
    window.dispatchEvent(move);
    window.dispatchEvent(touch('touchend', 0));

    expect(move.defaultPrevented).toBe(true);
    expect(sidebarNav.isOpen).toBe(false);

    action.destroy();
  });

  it('opens and closes the mobile sidebar with mirrored RTL drags', () => {
    document.documentElement.dir = 'rtl';
    const { host, child } = makeGestureHost();
    const action = sidebarSwipe(host);

    child.dispatchEvent(touch('touchstart', 310));
    window.dispatchEvent(touch('touchmove', 100));
    window.dispatchEvent(touch('touchend', 100));
    expect(sidebarNav.isOpen).toBe(true);

    child.dispatchEvent(touch('touchstart', 100));
    window.dispatchEvent(touch('touchmove', 310));
    window.dispatchEvent(touch('touchend', 310));
    expect(sidebarNav.isOpen).toBe(false);

    action.destroy();
  });
});
