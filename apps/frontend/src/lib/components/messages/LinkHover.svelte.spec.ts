import '../../../app.css';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { createRawSnippet, tick } from 'svelte';
import { render } from 'vitest-browser-svelte';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import { queryClient } from '$lib/query/queryClient';
import { applyAnimationPreference } from '$lib/dom/motionPreference';
import LinkHover from './LinkHover.svelte';
import ContextMenu from '$lib/ui/ContextMenu.svelte';
import LinkTitleTestHarness from './LinkTitleTestHarness.svelte';
import MessageContent from '../MessageContent.svelte';
import {
  removeRegisteredServerQueries,
  refreshRegisteredServerQueries
} from '$lib/query/cacheRegistry';

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);
const fetchLinkPreview = vi.fn();
const href = 'https://example.test/guide';
const children = createRawSnippet(() => ({
  render: () => '<a href="https://example.test/guide">example.test/guide</a>'
}));
beforeEach(() => {
  applyAnimationPreference('enabled');
  fetchLinkPreview.mockReset().mockResolvedValue({
    url: href,
    title: 'A useful guide',
    description: 'Details',
    imageUrl: null
  });
  createTestServerScope({ api: { fetchLinkMetadata: fetchLinkPreview } });
});
afterEach(() => {
  applyAnimationPreference('automatic');
  queryClient.clear();
  vi.restoreAllMocks();
});

function hover(container: HTMLElement) {
  container.querySelector('a')!.parentElement!.dispatchEvent(new MouseEvent('mouseenter'));
}
it('keeps posted link text and message height stable while a hover preview loads', async () => {
  let resolve!: (value: unknown) => void;
  fetchLinkPreview.mockReturnValue(
    new Promise((done) => {
      resolve = done;
    })
  );
  const { container } = await render(MessageContent, {
    body: `Read ${href} for details about this guide.`
  });
  container.style.width = '240px';
  await vi.waitFor(() => expect(container.querySelector('.url-link')).not.toBeNull());
  const link = container.querySelector<HTMLAnchorElement>('.url-link')!;
  await new Promise<void>((done) => requestAnimationFrame(() => done()));
  // Font loading changes text geometry independently of the hover preview.
  await document.fonts.ready;
  expect(fetchLinkPreview).not.toHaveBeenCalled();
  const message = link.closest('p')!;
  const height = message.getBoundingClientRect().height;
  const rects = Array.from(link.getClientRects(), (rect) => rect.toJSON());
  hover(container);
  await vi.waitFor(() => expect(fetchLinkPreview).toHaveBeenCalledExactlyOnceWith(href));
  expect(link.textContent).toBe(href);
  expect(message.getBoundingClientRect().height).toBe(height);
  resolve({ url: href, title: 'A much longer fetched page title that must not move the message' });
  await vi.waitFor(() =>
    expect(container.querySelector('[data-testid="link-hover-card"]')?.textContent).toContain(
      'A much longer fetched page title'
    )
  );
  expect(link.textContent).toBe(href);
  expect(link.href).toBe(href);
  expect(message.getBoundingClientRect().height).toBe(height);
  expect(Array.from(link.getClientRects(), (rect) => rect.toJSON())).toEqual(rects);
});

it('keeps authored Markdown labels lazy until interaction', async () => {
  const { container } = await render(MessageContent, { body: `[Read the guide](${href})` });
  await vi.waitFor(() => expect(container.querySelector('a')?.textContent).toBe('Read the guide'));
  await new Promise<void>((resolve) => {
    const observer = new IntersectionObserver(() => {
      observer.disconnect();
      resolve();
    });
    observer.observe(container);
  });
  expect(fetchLinkPreview).not.toHaveBeenCalled();
  container.querySelector('a')!.focus();
  await vi.waitFor(() => expect(fetchLinkPreview).toHaveBeenCalledExactlyOnceWith(href));
  expect(container.querySelector('a')?.textContent).toBe('Read the guide');
});

it('keeps inline text stable when composer metadata changes', async () => {
  const { container, rerender } = await render(LinkTitleTestHarness, { href, loading: true });
  const link = container.querySelector<HTMLAnchorElement>('.url-link')!;
  // The browser pointer can enter the fixture during rerender and toggle its
  // native title tooltip. Compare the inline content and destination instead.
  const markup = link.innerHTML;
  await rerender({
    href,
    loading: false,
    preview: {
      url: href,
      title: 'Fetched title',
      description: null,
      imageUrl: null,
      siteName: null,
      embedType: null,
      embedId: null
    }
  });
  expect(container.querySelector('.url-link')).toBe(link);
  expect(link.innerHTML).toBe(markup);
  expect(link.href).toBe(href);
  expect(fetchLinkPreview).not.toHaveBeenCalled();
});

/** Dispatch a touch pointer without changing the browser's mouse capability. */
function touchPointer(link: Element, type: string, clientX = 20) {
  link.dispatchEvent(
    new PointerEvent(type, {
      bubbles: true,
      cancelable: true,
      pointerType: 'touch',
      pointerId: 1,
      isPrimary: true,
      clientX,
      clientY: 20
    })
  );
}

it('opens one persistent touch sheet and consumes the native menu and release click', async () => {
  const { container } = await render(LinkHover, { href, children });
  const link = container.querySelector('a')!;
  const parentTouch = vi.fn();
  const parentMenu = vi.fn();
  container.addEventListener('touchstart', parentTouch);
  container.addEventListener('contextmenu', parentMenu);
  touchPointer(link, 'pointerdown');
  link.focus();
  link.dispatchEvent(new Event('touchstart', { bubbles: true }));
  await vi.waitFor(() => expect(container.querySelector('dialog[open]')).not.toBeNull());
  // A hybrid device can report mouse movement while the touch menu is open.
  link.dispatchEvent(new PointerEvent('pointerover', { bubbles: true, pointerType: 'mouse' }));
  const nativeMenu = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
  link.dispatchEvent(nativeMenu);
  touchPointer(link, 'pointerup');
  const click = new MouseEvent('click', { bubbles: true, cancelable: true });
  link.dispatchEvent(click);
  await tick();
  expect(nativeMenu.defaultPrevented).toBe(true);
  expect(click.defaultPrevented).toBe(true);
  // The app shell still needs the touch sequence for sidebar swipes.
  expect(parentTouch).toHaveBeenCalledOnce();
  expect(parentMenu).not.toHaveBeenCalled();
  expect(container.querySelectorAll('dialog[open]')).toHaveLength(1);
  // A mouse hover card can remain in the DOM until its exit animation ends.
  await vi.waitFor(() =>
    expect(container.querySelector('[data-testid="link-hover-card"]')).toBeNull()
  );
  await vi.waitFor(() =>
    expect(container.querySelector('dialog')?.textContent).toContain('A useful guide')
  );
  await new Promise((resolve) => setTimeout(resolve, 250));
  expect(container.querySelector('dialog[open]')).not.toBeNull();
  expect(fetchLinkPreview).toHaveBeenCalledExactlyOnceWith(href);
  const copy = [...container.querySelectorAll('dialog button')].find((button) =>
    button.textContent?.includes('Copy link')
  )!;
  const write = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue();
  (copy as HTMLButtonElement).click();
  await vi.waitFor(() => expect(container.querySelector('dialog')).toBeNull());
  expect(write).toHaveBeenCalledWith(href);
});

it('shows a hover card on the first mouse entry after touch input', async () => {
  const { container } = await render(LinkHover, { href, children, local: { name: 'Room' } });
  const link = container.querySelector('a')!;
  touchPointer(link, 'pointerdown');
  touchPointer(link, 'pointerup');
  // Pointer entry precedes mouseenter; pointermove comes later.
  link.dispatchEvent(new PointerEvent('pointerover', { bubbles: true, pointerType: 'mouse' }));
  hover(container);
  await vi.waitFor(() =>
    expect(container.querySelector('[data-testid="link-hover-card"]')).not.toBeNull()
  );
});

it('suppresses release navigation after holding longer than the click fallback timer', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  try {
    const { container } = await render(LinkHover, { href, children, local: { name: 'Room' } });
    const link = container.querySelector('a')!;
    touchPointer(link, 'pointerdown');
    vi.advanceTimersByTime(2000);
    await tick();
    touchPointer(link, 'pointerup');
    const release = new MouseEvent('click', { bubbles: true, cancelable: true });
    link.dispatchEvent(release);
    expect(release.defaultPrevented).toBe(true);
    expect(container.querySelector('dialog[open]')).not.toBeNull();
    const nextClick = new MouseEvent('click', { bubbles: true, cancelable: true });
    const deliberateClick = vi.fn((event: MouseEvent) => {
      expect(event.defaultPrevented).toBe(false);
      // The fixture is a native anchor. Keep the test iframe on its origin.
      event.preventDefault();
    });
    link.addEventListener('click', deliberateClick, { once: true });
    link.dispatchEvent(nextClick);
    expect(deliberateClick).toHaveBeenCalledOnce();
  } finally {
    vi.useRealTimers();
  }
});

it('discards a release click retargeted into the sheet, then permits a new deliberate press', async () => {
  const open = vi.spyOn(window, 'open').mockReturnValue(null);
  const { container } = await render(LinkHover, { href, children, local: { name: 'Room' } });
  touchPointer(container.querySelector('a')!, 'pointerdown');
  const action = await vi.waitFor(() => {
    const button = [...container.querySelectorAll<HTMLButtonElement>('dialog button')].find(
      (button) => button.textContent?.trim() === 'Open link'
    );
    expect(button).toBeDefined();
    return button!;
  });
  action.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, detail: 1 }));
  expect(open).not.toHaveBeenCalled();
  expect(container.querySelector('dialog[open]')).not.toBeNull();
  touchPointer(action, 'pointerdown');
  touchPointer(action, 'pointerup');
  action.click();
  expect(open).toHaveBeenCalledExactlyOnceWith(href, '_blank', 'noopener,noreferrer');
});

it.each(['tap', 'scroll', 'cancel'])('does not preview during a touch %s', async (gesture) => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  try {
    const { container } = await render(LinkHover, { href, children });
    const link = container.querySelector('a')!;
    touchPointer(link, 'pointerdown');
    if (gesture === 'scroll') touchPointer(link, 'pointermove', 50);
    else touchPointer(link, gesture === 'tap' ? 'pointerup' : 'pointercancel');
    // Compatibility mouse/focus events must not open a hover card on touch.
    hover(container);
    link.focus();
    vi.advanceTimersByTime(600);
    await tick();
    expect(container.querySelector('dialog')).toBeNull();
    expect(container.querySelector('[data-testid="link-hover-card"]')).toBeNull();
    expect(fetchLinkPreview).not.toHaveBeenCalled();
  } finally {
    vi.useRealTimers();
  }
});

it.each([false, true])('leaves Shift=%s context menus to the message owner', async (shiftKey) => {
  const { container } = await render(LinkHover, { href, children });
  const parentMenu = vi.fn();
  container.addEventListener('contextmenu', parentMenu);
  const event = new MouseEvent('contextmenu', { bubbles: true, cancelable: true, shiftKey });
  container.querySelector('a')!.dispatchEvent(event);
  expect(event.defaultPrevented).toBe(false);
  expect(parentMenu).toHaveBeenCalledOnce();
});
it('keeps the focused anchor and its URL text when metadata arrives', async () => {
  const { container } = await render(LinkTitleTestHarness, { href });
  const trigger = container.querySelector<HTMLAnchorElement>('.url-link')!;
  expect(trigger.textContent).toContain('example.test');
  trigger.focus();
  await vi.waitFor(() =>
    expect(container.querySelector('[data-testid="link-hover-card"]')?.textContent).toContain(
      'A useful guide'
    )
  );
  expect(document.activeElement).toBe(trigger);
  expect(trigger.href).toBe(href);
  window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
  await vi.waitFor(() =>
    expect(container.querySelector('[data-testid="link-hover-card"]')).toBeNull()
  );
  expect(trigger.textContent).toBe(href);
  expect(fetchLinkPreview).toHaveBeenCalledTimes(1);
});

it('uses existing metadata in the hover card without changing the URL text', async () => {
  const title = 'A very long page title '.repeat(30);
  const { container } = await render(LinkTitleTestHarness, {
    href,
    preview: {
      url: href,
      title,
      description: null,
      imageUrl: null,
      siteName: null,
      embedType: null,
      embedId: null
    }
  });
  const trigger = container.querySelector<HTMLAnchorElement>('.url-link')!;
  expect(trigger.textContent).toBe(href);
  container.style.width = '320px';
  expect(trigger.getBoundingClientRect().width).toBeLessThanOrEqual(320);
  hover(container);
  await vi.waitFor(() =>
    expect(container.querySelector('[data-testid="link-hover-card"]')).not.toBeNull()
  );
  expect(fetchLinkPreview).not.toHaveBeenCalled();
});

it.each([removeRegisteredServerQueries, refreshRegisteredServerQueries])(
  'reloads metadata on the next interaction after %s',
  async (reset) => {
    const scope = createTestServerScope({ api: { fetchLinkMetadata: fetchLinkPreview } });
    const { container, getByTestId } = await render(LinkTitleTestHarness, { href });
    const trigger = container.querySelector<HTMLAnchorElement>('.url-link')!;
    const card = getByTestId('link-hover-card');

    function focusLink() {
      // Complete the focus delay before browser pointer events can cancel it.
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
      try {
        trigger.focus();
        vi.advanceTimersByTime(350);
      } finally {
        vi.useRealTimers();
      }
    }

    focusLink();
    await expect.element(card).toMatchTextContent('A useful guide');
    for (const [index, title] of ['Reauthorized title', 'Another permission change'].entries()) {
      trigger.blur();
      fetchLinkPreview.mockResolvedValue({ url: href, title });
      await reset(scope.serverId);
      await expect.element(card).not.toBeInTheDocument();
      expect(fetchLinkPreview).toHaveBeenCalledTimes(index + 1);
      focusLink();
      await expect.element(card).toMatchTextContent(title);
      expect(fetchLinkPreview).toHaveBeenCalledTimes(index + 2);
      expect(trigger.textContent).toBe(href);
    }
  }
);

it('does not reveal a title protected by a social content warning', async () => {
  fetchLinkPreview.mockResolvedValue({
    url: href,
    title: 'Concealed title',
    socialPost: { contentWarning: 'Sensitive content' }
  });
  const { container } = await render(LinkTitleTestHarness, { href });
  hover(container);
  await vi.waitFor(() => expect(fetchLinkPreview).toHaveBeenCalled());
  await tick();
  expect(container.querySelector('.url-link')?.textContent).toContain('example.test');
  expect(container.textContent).not.toContain('Concealed title');
});

it('ignores a pending response after the server session is cleared', async () => {
  const scope = createTestServerScope({ api: { fetchLinkMetadata: fetchLinkPreview } });
  let resolve!: (value: unknown) => void;
  fetchLinkPreview.mockReturnValueOnce(
    new Promise((done) => {
      resolve = done;
    })
  );
  const { container } = await render(LinkTitleTestHarness, { href });
  hover(container);
  await vi.waitFor(() => expect(fetchLinkPreview).toHaveBeenCalled());
  fetchLinkPreview.mockResolvedValue({ url: href, title: 'Fresh authorized title' });
  removeRegisteredServerQueries(scope.serverId);
  resolve({ url: href, title: 'Old session title' });
  await tick();
  hover(container);
  await vi.waitFor(() =>
    expect(container.querySelector('[data-testid="link-hover-card"]')?.textContent).toContain(
      'Fresh authorized title'
    )
  );
  expect(container.textContent).not.toContain('Old session title');
});
it.each([
  ['click', {}],
  ['click', { ctrlKey: true }],
  ['auxclick', { button: 1 }]
] as const)('leaves the whole card navigation native with %s %j', async (type, options) => {
  const open = vi.spyOn(window, 'open').mockReturnValue(null);
  const { container } = await render(LinkHover, { href, children });
  container.classList.add('prose');
  hover(container);
  const card = await vi.waitFor(() => {
    const link = container.querySelector<HTMLAnchorElement>('[data-testid="link-hover-card"]');
    expect(link?.textContent).toContain('A useful guide');
    return link!;
  });
  expect(card.tagName).toBe('A');
  expect(card.href).toBe(href);
  expect(card.rel).toBe('noopener noreferrer');
  expect(card.dataset.contentHref).toBe(href);
  expect(getComputedStyle(card).textDecorationLine).toBe('none');
  let prevented: boolean | undefined;
  document.addEventListener(
    type,
    (event) => {
      prevented = event.defaultPrevented;
      event.preventDefault();
    },
    { once: true }
  );
  card
    .querySelector('.font-semibold')!
    .dispatchEvent(new MouseEvent(type, { bubbles: true, cancelable: true, ...options }));
  expect(prevented).toBe(false);
  expect(open).not.toHaveBeenCalled();
  await vi.waitFor(() =>
    expect(container.querySelector('[data-testid="link-hover-card"]')).toBeNull()
  );
});

it('keeps keyboard focus in the card and returns it to the trigger on Escape', async () => {
  const { container } = await render(LinkHover, { href, children, local: { name: 'Development' } });
  const trigger = container.querySelector('a')!;
  trigger.focus();
  const card = await vi.waitFor(() => {
    const link = container.querySelector<HTMLAnchorElement>('[data-testid="link-hover-card"]');
    expect(link).not.toBeNull();
    return link!;
  });
  card.focus();
  container.querySelector('[popover]')!.dispatchEvent(new MouseEvent('mouseleave'));
  await new Promise((resolve) => setTimeout(resolve, 250));
  expect(document.activeElement).toBe(card);
  expect(card.isConnected).toBe(true);
  window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
  await vi.waitFor(() => expect(card.isConnected).toBe(false));
  expect(document.activeElement).toBe(trigger);
  await new Promise((resolve) => setTimeout(resolve, 400));
  expect(container.querySelector('[data-testid="link-hover-card"]')).toBeNull();
});
it('fetches metadata on hover by default and describes the link', async () => {
  const { container } = await render(LinkHover, { href, children });
  expect(fetchLinkPreview).not.toHaveBeenCalled();
  hover(container);
  await vi.waitFor(() =>
    expect(container.querySelector('[data-testid="link-hover-card"]')?.textContent).toContain(href)
  );
  const card = container.querySelector<HTMLElement>('[data-testid="link-hover-card"]')!;
  expect(container.querySelector('a')!.getAttribute('aria-describedby')).toContain(card.id);
  await vi.waitFor(() => expect(container.textContent).toContain('A useful guide'));
  expect(fetchLinkPreview).toHaveBeenCalledExactlyOnceWith(href);
});
it('uses local entity metadata without fetching', async () => {
  const { container } = await render(LinkHover, {
    href,
    children,
    local: { name: 'Development', description: 'Build together', server: 'Community' }
  });
  hover(container);
  await vi.waitFor(() => expect(container.textContent).toContain('Build together'));
  expect(fetchLinkPreview).not.toHaveBeenCalled();
});
it('keeps the card in the top layer until its zoom-fade exit completes', async () => {
  const { container } = await render(LinkHover, {
    href,
    children,
    local: { name: 'Development' }
  });
  hover(container);
  await vi.waitFor(() => expect(container.querySelector('[popover]')).not.toBeNull());
  const popover = container.querySelector<HTMLElement>('[popover]')!;
  await Promise.all(popover.getAnimations().map((animation) => animation.finished));
  window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
  await tick();
  expect(popover.matches(':popover-open')).toBe(true);
  // Svelte starts the outro on the next animation frame; tick only flushes DOM work.
  await vi.waitFor(() =>
    expect(
      popover
        .getAnimations()
        .some(
          (animation) => (animation.effect as KeyframeEffect).getKeyframes().at(-1)?.opacity === '0'
        )
    ).toBe(true)
  );
  const exit = popover
    .getAnimations()
    .find(
      (animation) => (animation.effect as KeyframeEffect).getKeyframes().at(-1)?.opacity === '0'
    );
  expect(exit).toBeDefined();
  const frames = (exit!.effect as KeyframeEffect).getKeyframes();
  expect(frames.at(-1)?.opacity).toBe('0');
  expect(frames.at(-1)?.transform).toContain('scale(0.95)');
  await vi.waitFor(() => expect(container.querySelector('[popover]')).toBeNull());
  expect(container.querySelector('a')!.hasAttribute('aria-describedby')).toBe(false);
});
it('cancels brief hovers and pending opens on Escape', async () => {
  // Advance the debounce in the same task as the synthetic pointer events.
  // Wall-clock waits let the browser's real pointer re-enter the new fixture.
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  try {
    const { container } = await render(LinkHover, { href, children });
    hover(container);
    vi.advanceTimersByTime(349);
    await tick();
    expect(container.querySelector('[data-testid="link-hover-card"]')).toBeNull();
    container.querySelector('a')!.parentElement!.dispatchEvent(new MouseEvent('mouseleave'));
    vi.advanceTimersByTime(400);
    await tick();
    expect(fetchLinkPreview).not.toHaveBeenCalled();
    expect(container.querySelector('[data-testid="link-hover-card"]')).toBeNull();
    hover(container);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    vi.advanceTimersByTime(400);
    await tick();
    expect(container.querySelector('[data-testid="link-hover-card"]')).toBeNull();
    // A sustained hover still opens: cancellation must not disable the trigger.
    hover(container);
    vi.advanceTimersByTime(350);
    await tick();
    expect(container.querySelector('[data-testid="link-hover-card"]')).not.toBeNull();
  } finally {
    vi.useRealTimers();
  }
});
it('skips transitions when animations are disabled in the app', async () => {
  applyAnimationPreference('disabled');
  const { container } = await render(LinkHover, { href, children, local: { name: 'Development' } });
  hover(container);
  await vi.waitFor(() => expect(container.querySelector('[popover]')).not.toBeNull());
  expect(container.querySelector('[popover]')!.getAnimations()).toHaveLength(0);
  window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
  await vi.waitFor(() => expect(container.querySelector('[popover]')).toBeNull());
});
it('shares cached previews across cards and keeps a URL fallback on failure', async () => {
  const first = await render(LinkHover, { href, children });
  hover(first.container);
  await vi.waitFor(() => expect(first.container.textContent).toContain('A useful guide'));
  const second = await render(LinkHover, { href, children });
  hover(second.container);
  await vi.waitFor(() => expect(second.container.textContent).toContain('A useful guide'));
  expect(fetchLinkPreview).toHaveBeenCalledTimes(1);
  fetchLinkPreview.mockRejectedValue(new Error('unavailable'));
  const failed = await render(LinkHover, { href: href + '/missing', children });
  hover(failed.container);
  await vi.waitFor(() => expect(fetchLinkPreview).toHaveBeenCalledTimes(2));
  await vi.waitFor(() => expect(failed.container.querySelector('[role="status"]')).toBeNull());
  expect(failed.container.textContent).toContain(href + '/missing');
  expect(failed.container.textContent).toContain('No preview is available');
});

it('cancels pending previews even when a pill stops the context-menu event', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  try {
    const { container } = await render(LinkHover, { href, children });
    const link = container.querySelector('a')!;
    link.addEventListener('contextmenu', (event) => event.stopPropagation());
    hover(container);
    link.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true }));
    vi.advanceTimersByTime(400);
    await tick();
    expect(container.querySelector('[data-testid="link-hover-card"]')).toBeNull();
    expect(fetchLinkPreview).not.toHaveBeenCalled();
  } finally {
    vi.useRealTimers();
  }
});

it.each(['floating', 'sheet'] as const)(
  'blocks pending and new hover/focus previews while a %s menu is open',
  async (presentation) => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    try {
      const { container } = await render(LinkHover, { href, children });
      hover(container);
      const menu = await render(ContextMenu, {
        presentation,
        position: { x: 100, y: 100 },
        onclose: vi.fn(),
        children: createRawSnippet(() => ({ render: () => '<button>Copy link</button>' }))
      });
      await tick();
      vi.advanceTimersByTime(400);
      await tick();
      expect(container.querySelector('[data-testid="link-hover-card"]')).toBeNull();
      hover(container);
      container.querySelector('a')!.dispatchEvent(new FocusEvent('focusin', { bubbles: true }));
      vi.advanceTimersByTime(400);
      await tick();
      expect(container.querySelector('[data-testid="link-hover-card"]')).toBeNull();
      expect(fetchLinkPreview).not.toHaveBeenCalled();
      expect(menu.container.querySelector('[data-menu-presentation]')).not.toBeNull();
      await menu.unmount();
    } finally {
      vi.useRealTimers();
    }
  }
);

it('permits a new hover after the context menu closes', async () => {
  const { container } = await render(LinkHover, { href, children });
  const menu = await render(ContextMenu, {
    presentation: 'floating',
    position: { x: 100, y: 100 },
    onclose: vi.fn(),
    children: createRawSnippet(() => ({ render: () => '<button>Copy link</button>' }))
  });
  await menu.unmount();
  hover(container);
  await vi.waitFor(() => expect(fetchLinkPreview).toHaveBeenCalledExactlyOnceWith(href));
  expect(container.querySelector('[data-testid="link-hover-card"]')).not.toBeNull();
});
