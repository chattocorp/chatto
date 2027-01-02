import '../../../../../app.css';
import { beforeEach, afterEach, describe, expect, it, onTestFinished, vi } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import type { ReactionSummaryView } from '@chatto/client/timeline/reactions';
import { flushSync } from 'svelte';
import { render } from 'vitest-browser-svelte';
import { q } from '$lib/test-utils';
import MessageMetaBar from './MessageMetaBar.svelte';
import { buildMessageActionModel } from './messageActionModel';

const mocks = vi.hoisted(() => ({
  actions: {
    addReaction: vi.fn(),
    removeReaction: vi.fn(),
    toggleReaction: vi.fn(),
    startEdit: vi.fn(),
    openDeleteConfirmation: vi.fn(),
    copyMessageText: vi.fn(),
    copyMessageLink: vi.fn()
  }
}));

afterEach(() => setReactiveLocale('en-GB'));

vi.mock('$lib/navigation', () => ({
  segmentToServerId: (segment: string) => (segment === '-' ? 'server-1' : 'remote-server'),
  serverIdToSegment: (serverId: string) =>
    serverId === 'remote-server' ? 'chat.example.test' : '-'
}));

vi.mock('$app/paths', async (importOriginal) => ({
  ...(await importOriginal<typeof import('$app/paths')>()),
  resolve: (path: string, params?: Record<string, string>) =>
    path
      .replace('[serverId]', params?.serverId ?? '')
      .replace('[roomId]', params?.roomId ?? '')
      .replace('[threadId]', params?.threadId ?? '')
      .replace('[messageId]', params?.messageId ?? '')
}));

vi.mock('$lib/state/servers/scope.svelte', () => ({
  hasServerScope: () => true,
  useServerScope: () => ({
    serverId: 'server-1',
    store: {
      customEmojis: {
        get status() {
          return catalogueStatus;
        },
        resolve: () => undefined
      }
    },
    connection: {
      client: {
        mutation: vi.fn().mockResolvedValue({ error: null })
      }
    },
    isCurrent: () => true
  })
}));

const baseProps = {
  roomId: 'room-1',
  serverId: 'server-1',
  threadRootEventId: 'thread-1',
  reactions: [],
  action: buildAction(),
  onOpenThread: vi.fn()
};

function buildAction({
  canReact = false,
  reactions = [],
  messageStore,
  canPin = false,
  isPinned = false,
  togglePin = vi.fn().mockResolvedValue(undefined)
}: {
  canReact?: boolean;
  reactions?: { emoji: string; hasReacted: boolean }[];
  messageStore?: never;
  canPin?: boolean;
  isPinned?: boolean;
  togglePin?: () => Promise<void>;
} = {}) {
  return buildMessageActionModel({
    actions: mocks.actions,
    params: {
      serverId: 'server-1',
      roomId: 'room-1',
      messageEventId: 'thread-1',
      eventId: 'thread-1',
      messageBody: '',
      threadRootEventId: 'thread-1',
      messageStore
    },
    reactions,
    canReact,
    canEdit: false,
    canDelete: false,
    canPin,
    isPinned,
    togglePin,
    replyInRoomLabel: 'Reply',
    replyThreadLabel: 'Reply in thread'
  });
}

function reaction(overrides: Partial<ReactionSummaryView> = {}): ReactionSummaryView {
  return {
    emoji: 'thumbsup',
    count: 2,
    hasReacted: false,
    users: [
      { id: 'user-1', displayName: 'Alice' },
      { id: 'user-2', displayName: 'Bob' }
    ],
    ...overrides
  };
}

let catalogueStatus = 'complete';
describe('MessageMetaBar', () => {
  it.each(['loading', 'failed', 'complete'])(
    'checks an unknown reaction only after a complete catalogue (%s)',
    async (status) => {
      catalogueStatus = status;
      onTestFinished(() => {
        catalogueStatus = 'complete';
      });
      const item = reaction({ emoji: 'SomeCat' });
      const { container } = await render(MessageMetaBar, {
        props: {
          ...baseProps,
          reactions: [item],
          action: buildAction({ canReact: true, reactions: [item] })
        }
      });
      const button = q(container, 'button[aria-label=":SomeCat: 2"]') as HTMLButtonElement;
      expect(button.disabled).toBe(status === 'complete');
    }
  );

  it('keeps long reaction names inside the message column', async () => {
    const name = 'x'.repeat(128);
    const { container } = await render(MessageMetaBar, {
      props: { ...baseProps, reactions: [reaction({ emoji: name })] }
    });
    container.style.width = '240px';
    const button = container.querySelector<HTMLButtonElement>(`button[aria-label=":${name}: 2"]`)!;
    expect(button.getBoundingClientRect().width).toBeLessThanOrEqual(240);
    expect(button.textContent).toContain(`:${name}:`);
  });

  it('shows unknown reaction names and toggles their exact identity', async () => {
    const unknown = reaction({ emoji: 'Party_Parrot', hasReacted: true });
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        reactions: [unknown],
        action: buildAction({ canReact: true, reactions: [unknown] })
      }
    });
    const button = q(container, 'button[aria-label=":Party_Parrot: 2"]') as HTMLButtonElement;
    expect(button.textContent).toContain(':Party_Parrot:');
    button.click();
    await vi.waitFor(() => {
      expect(mocks.actions.toggleReaction).toHaveBeenCalledWith(
        expect.anything(),
        'Party_Parrot',
        true
      );
    });
  });

  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('links the Echo badge to the room message route on its server', async () => {
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        serverId: 'remote-server',
        channelEchoEventId: 'echo-1',
        edited: true
      }
    });

    const link = q(container, 'a[href="/chat/chat.example.test/room-1/m/echo-1"]')!;
    await expect.element(link).toBeInTheDocument();
    expect(link.textContent?.trim()).toBe('Echo');
    expect(link.previousElementSibling?.textContent).toContain('Edited');

    const parentTouch = vi.fn();
    container.addEventListener('touchstart', parentTouch);
    link.dispatchEvent(new Event('touchstart', { bubbles: true }));
    expect(parentTouch).not.toHaveBeenCalled();
  });

  it('renders the reply count badge as a native thread link', async () => {
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        replyCount: 2
      }
    });

    const link = q(container, 'a[href="/chat/-/room-1/thread-1"]') as HTMLAnchorElement;

    await expect.element(link).toBeInTheDocument();
    expect(link.textContent?.replace(/\s+/g, ' ').trim()).toContain('2 replies');
    expect(link.classList).toContain('whitespace-nowrap');
  });

  it('renders an explicitly created empty thread', async () => {
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        threadExists: true,
        replyCount: 0
      }
    });

    const link = q(container, 'a[href="/chat/-/room-1/thread-1"]') as HTMLAnchorElement;

    await expect.element(link).toBeInTheDocument();
    expect(link.textContent?.trim()).toContain('Thread');
  });

  it('uses a neutral dot for unread activity and lets notification orange win', async () => {
    const badge = await render(MessageMetaBar, {
      props: { ...baseProps, replyCount: 1, hasThreadUnread: true }
    });
    const badgeDot = q(badge.container, '[data-testid="thread-unread-dot"]')!;
    expect(badgeDot.classList).toContain('bg-text');
    expect(q(badge.container, '[data-testid="thread-notification-dot"]')).toBeNull();
    await badge.unmount();

    const notification = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        replyCount: 1,
        hasThreadUnread: true,
        hasThreadNotification: true
      }
    });
    const notificationDot = q(notification.container, '[data-testid="thread-notification-dot"]')!;
    expect(notificationDot.classList).toContain('bg-attention');
    expect(q(notification.container, '[data-testid="thread-unread-dot"]')).toBeNull();
  });

  it('renders the echo thread badge as a native thread link', async () => {
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        isEchoEvent: true
      }
    });

    const link = q(container, 'a[href="/chat/-/room-1/thread-1"]') as HTMLAnchorElement;

    await expect.element(link).toBeInTheDocument();
    expect(link.textContent).toContain('Thread');
    expect(link.classList).toContain('whitespace-nowrap');
    const icon = link.querySelector('.iconify');
    expect(icon?.classList).toContain('icon-[uil--corner-up-right]');
    expect(icon?.classList).toContain('rtl:-scale-x-100');
  });

  it('opens the thread through the existing callback for plain primary clicks', async () => {
    const onOpenThread = vi.fn();
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        onOpenThread,
        replyCount: 1
      }
    });

    const link = q(container, 'a[href="/chat/-/room-1/thread-1"]') as HTMLAnchorElement;
    const event = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 });

    const allowed = link.dispatchEvent(event);

    expect(allowed).toBe(false);
    expect(event.defaultPrevented).toBe(true);
    expect(onOpenThread).toHaveBeenCalledOnce();
  });

  it('leaves modified clicks to native link behavior', async () => {
    const onOpenThread = vi.fn();
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        onOpenThread,
        replyCount: 1
      }
    });

    const link = q(container, 'a[href="/chat/-/room-1/thread-1"]') as HTMLAnchorElement;
    let preventedByComponent: boolean | undefined;
    link.addEventListener('click', (event) => {
      preventedByComponent = event.defaultPrevented;
      event.preventDefault();
    });
    const event = new MouseEvent('click', {
      bubbles: true,
      cancelable: true,
      button: 0,
      metaKey: true
    });

    link.dispatchEvent(event);

    expect(preventedByComponent).toBe(false);
    expect(onOpenThread).not.toHaveBeenCalled();
  });

  it('does not bubble press-start gestures to the message row', async () => {
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        replyCount: 1
      }
    });
    const touchStart = vi.fn();
    const mouseDown = vi.fn();
    container.addEventListener('touchstart', touchStart);
    container.addEventListener('mousedown', mouseDown);

    const link = q(container, 'a[href="/chat/-/room-1/thread-1"]') as HTMLAnchorElement;
    const touchEvent = new Event('touchstart', { bubbles: true, cancelable: true });
    const mouseEvent = new MouseEvent('mousedown', { bubbles: true, cancelable: true, button: 0 });

    expect(link.dispatchEvent(touchEvent)).toBe(true);
    expect(touchEvent.defaultPrevented).toBe(false);
    expect(touchStart).not.toHaveBeenCalled();

    expect(link.dispatchEvent(mouseEvent)).toBe(true);
    expect(mouseEvent.defaultPrevented).toBe(false);
    expect(mouseDown).not.toHaveBeenCalled();
  });

  it('keeps follow toggles as buttons', async () => {
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        replyCount: 1,
        isFollowingThread: true,
        onToggleThreadFollow: vi.fn()
      }
    });

    const followButton = q(container, 'button[title="Unfollow thread"]');

    expect(followButton).not.toBeNull();
    expect(followButton?.closest('a')).toBeNull();
  });

  it('disables the follow toggle while a request is pending', async () => {
    const onToggleThreadFollow = vi.fn();
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        replyCount: 1,
        isFollowingThread: true,
        isThreadFollowPending: true,
        onToggleThreadFollow
      }
    });

    const followButton = q(container, 'button[title="Unfollow thread"]') as HTMLButtonElement;
    followButton.click();

    expect(followButton.disabled).toBe(true);
    expect(onToggleThreadFollow).not.toHaveBeenCalled();
  });

  it('shows a pinned indicator and confirms before removing the pin', async () => {
    const togglePin = vi.fn().mockResolvedValue(undefined);
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        action: buildAction({ canPin: true, isPinned: true, togglePin })
      }
    });

    const pinButton = q(container, 'button[aria-label="Unpin message"]') as HTMLButtonElement;
    expect(pinButton).not.toBeNull();
    expect(pinButton.querySelector('span.iconify')).not.toBeNull();

    pinButton.click();
    await vi.waitFor(() => expect(q(document.body, 'dialog[open]')).not.toBeNull());
    const dialog = q(document.body, 'dialog[open]')!;
    expect(dialog.textContent).toContain('Are you sure you want to remove this pin?');
    expect(togglePin).not.toHaveBeenCalled();

    const confirmButton = q(dialog, 'button[type="submit"]') as HTMLButtonElement;
    confirmButton.click();
    await vi.waitFor(() => expect(togglePin).toHaveBeenCalledOnce());
  });

  it('does not render a pin indicator for unpinned messages', async () => {
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        action: buildAction({ canPin: true, isPinned: false })
      }
    });

    expect(q(container, 'button[aria-label="Unpin message"]')).toBeNull();
  });

  it('keeps the pinned indicator visible when the viewer cannot remove the pin', async () => {
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        action: buildAction({ isPinned: true })
      }
    });

    expect(q(container, '[role="img"][aria-label="Pinned message"]')).not.toBeNull();
    expect(q(container, 'button[aria-label="Unpin message"]')).toBeNull();
  });

  it.each(['light', 'dark'])('shows readable reaction tooltips in %s mode', async (theme) => {
    const root = document.documentElement;
    const previousTheme = root.dataset.theme;
    root.dataset.theme = theme;
    onTestFinished(() => {
      if (previousTheme === undefined) delete root.dataset.theme;
      else root.dataset.theme = previousTheme;
    });
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        reactions: [reaction({ emoji: 'thumbsup::skin-tone-4' })]
      }
    });

    const wrapper = q(container, 'button[aria-label="👍🏽 2"]')!.parentElement as HTMLElement;

    wrapper.dispatchEvent(new MouseEvent('mouseenter'));
    flushSync();

    const tooltip = q(container, '[role="tooltip"]')!;
    const reactionName = q(tooltip, 'strong')!;

    expect(tooltip.matches(':popover-open')).toBe(true);
    expect(getComputedStyle(reactionName).color).toBe(
      getComputedStyle(q(tooltip, '[data-testid="reaction-tooltip-users"]')!).color
    );
    expect(reactionName.textContent?.trim()).toBe('Thumbs up');
    expect(q(tooltip, '.text-4xl')?.textContent?.trim()).toBe('👍🏽');
    expect(tooltip.textContent?.replace(/\s+/g, ' ').trim()).toContain(
      'Thumbs up by Alice and Bob'
    );
    expect(tooltip.classList.contains('menu')).toBe(true);
    expect(q(tooltip, '.menu-section')).not.toBeNull();
    expect(reactionName.classList.contains('font-semibold')).toBe(true);
    expect(tooltip.innerHTML).not.toContain('whitespace-nowrap');
  });

  it('caps long reacting user lists and summarizes the remaining users', async () => {
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        reactions: [
          reaction({
            count: 72,
            users: [
              { id: 'user-1', displayName: 'Azerbaijan' },
              { id: 'user-2', displayName: 'German_Noob_With_An_Absurdly_Long_Name' },
              { id: 'user-3', displayName: '2tap2b' },
              { id: 'user-4', displayName: 'muchtin' },
              { id: 'user-5', displayName: 'patry' }
            ]
          })
        ]
      }
    });

    const wrapper = q(container, 'button[aria-label="👍 72"]')!.parentElement as HTMLElement;

    wrapper.dispatchEvent(new MouseEvent('mouseenter'));
    flushSync();

    const tooltip = q(container, '[role="tooltip"]')!;
    const content = q(tooltip, '.menu-section')!;
    const reactingUsers = q(tooltip, '[data-testid="reaction-tooltip-users"]')!;

    expect(content.classList.contains('min-w-0')).toBe(true);
    expect(tooltip.classList.contains('menu')).toBe(true);
    expect(tooltip.classList.contains('w-64')).toBe(true);
    expect(reactingUsers.textContent).toContain('and +67');
    expect(reactingUsers.textContent?.replace(/\s+/g, ' ').trim()).toBe(
      'Azerbaijan, German_Noob_With_An_Absurdly_Long_Name, 2tap2b, muchtin, patry and +67'
    );
  });

  it.each([
    ['de-DE', 'Thumbs up von Alice und Bob'],
    ['ja-JP', 'Alice、BobからのThumbs up']
  ] as const)('uses sentence order and list punctuation for %s', async (locale, expected) => {
    await loadLocaleMessages(locale);
    setReactiveLocale(locale);
    const { container } = await render(MessageMetaBar, {
      props: { ...baseProps, reactions: [reaction()] }
    });
    q(container, 'button[aria-label="👍 2"]')!.parentElement!.dispatchEvent(
      new MouseEvent('mouseenter')
    );
    flushSync();
    expect(q(container, '[role="tooltip"] p')?.textContent?.trim()).toBe(expected);
  });

  it('keeps commas with names when the sentence wraps', async () => {
    const users = ['Alice', 'Bob', 'Charles', 'Diana', 'Elliot'].map((displayName, index) => ({
      id: String(index),
      displayName
    }));
    const { container } = await render(MessageMetaBar, {
      props: { ...baseProps, reactions: [reaction({ count: 17, users })] }
    });
    q(container, 'button[aria-label="👍 17"]')!.parentElement!.dispatchEvent(
      new MouseEvent('mouseenter')
    );
    flushSync();
    const tooltip = q(container, '[role="tooltip"]')!;
    const names = q(tooltip, '[data-testid="reaction-tooltip-users"]')!;
    for (const width of [190, 220, 256]) {
      tooltip.style.width = `${width}px`;
      for (const text of names.childNodes) {
        if (text.nodeType !== Node.TEXT_NODE || !text.textContent?.startsWith(',')) continue;
        const range = document.createRange();
        range.setStart(text, 0);
        range.setEnd(text, 1);
        const comma = range.getBoundingClientRect();
        let previous = text.previousSibling;
        while (previous && !(previous instanceof HTMLElement)) previous = previous.previousSibling;
        expect(previous).toBeInstanceOf(HTMLElement);
        const name = (previous as HTMLElement).getBoundingClientRect();
        expect(comma.top).toBeLessThan(name.bottom);
        expect(comma.bottom).toBeGreaterThan(name.top);
      }
    }
  });

  it('renders account names as text and retains bot identity', async () => {
    const name = '<img src=x onerror=alert(1)> {emoji}';
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        reactions: [reaction({ count: 1, users: [{ id: 'bot', displayName: name, isBot: true }] })]
      }
    });
    q(container, 'button[aria-label="👍 1"]')!.parentElement!.dispatchEvent(
      new MouseEvent('mouseenter')
    );
    flushSync();
    const tooltip = q(container, '[role="tooltip"]')!;
    expect(q(tooltip, '[data-testid="reaction-tooltip-users"] bdi')?.textContent).toBe(name);
    expect(q(tooltip, '[data-testid="bot-badge"]')?.textContent).toBe('BOT');
    expect(tooltip.textContent).not.toContain('(BOT)');
    expect(tooltip.querySelector('img')).toBeNull();
    expect(tooltip.querySelectorAll('strong')).toHaveLength(1);
  });

  it('keeps the reaction tooltip available when the reaction button is disabled', async () => {
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        reactions: [
          reaction({ emoji: 'heart', count: 1, users: [{ id: 'user-1', displayName: 'Alice' }] })
        ],
        action: buildAction()
      }
    });

    const button = q(container, 'button[aria-label="❤️ 1"]')! as HTMLButtonElement;
    const wrapper = button.parentElement as HTMLElement;

    expect(button.disabled).toBe(true);

    wrapper.dispatchEvent(new MouseEvent('mouseenter'));
    flushSync();

    const tooltip = q(container, '[role="tooltip"]')!;
    expect(q(tooltip, 'strong')?.textContent?.trim()).toBe('Heart');
    expect(q(tooltip, '[data-testid="reaction-tooltip-users"]')?.textContent?.trim()).toBe('Alice');
  });

  it('routes reaction pill clicks through shared reaction actions', async () => {
    const messageStore = { beginOptimisticReaction: vi.fn() };
    const { container } = await render(MessageMetaBar, {
      props: {
        ...baseProps,
        reactions: [reaction({ hasReacted: true })],
        action: buildAction({
          canReact: true,
          reactions: [reaction({ hasReacted: true })],
          messageStore: messageStore as never
        })
      }
    });

    (q(container, 'button[aria-label="👍 2"]') as HTMLButtonElement).click();

    await vi.waitFor(() => {
      expect(mocks.actions.toggleReaction).toHaveBeenCalledWith(
        expect.objectContaining({
          roomId: 'room-1',
          messageEventId: 'thread-1',
          messageStore
        }),
        'thumbsup',
        true
      );
    });
  });
});
