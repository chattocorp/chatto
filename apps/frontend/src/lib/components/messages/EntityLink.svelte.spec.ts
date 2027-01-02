/** Exercise Markdown replacement, live projection boundaries, and native link actions together. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { userEvent } from 'vitest/browser';
import { tick } from 'svelte';
import { createClient } from '@chatto/client';
import { DirectoryMember } from '@chatto/api-types/api/v1/member_directory_pb';
import { RoomWithViewerState } from '@chatto/api-types/api/v1/room_directory_pb';
import { RoomKind } from '@chatto/client/api/roomDirectory';
import MessageContent from '../MessageContent.svelte';
import UrlLink from './UrlLink.svelte';
import TipTapEditor from '../composer/TipTapEditor.svelte';
import MarkdownEditor from '../composer/MarkdownEditor.svelte';
import type { ComposerEditorApi } from '../composer/editorTypes';
import type { ServerScope } from '$lib/state/servers/scope.svelte';
import { ServerInfoState } from '@chatto/client/server/state';
import { TimelineEventKind } from '@chatto/client/timeline/timelineEvents';
import { createRoomTimelineAPI } from '@chatto/client/api/roomTimeline';
import '../../../app.css';

const mocks = vi.hoisted(() => ({
  registry: undefined as ReturnType<typeof createClient>['registry'] | undefined,
  scope: undefined as ServerScope | undefined,
  goto: vi.fn()
}));
vi.mock('$lib/state/servers/scope.svelte', async (importOriginal) => {
  const actual = await importOriginal<typeof import('$lib/state/servers/scope.svelte')>();
  return {
    ...actual,
    hasServerScope: () => actual.hasServerScope() || !!mocks.scope,
    useServerScope: () => (actual.hasServerScope() ? actual.useServerScope() : mocks.scope!)
  };
});
vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    get servers() {
      return mocks.registry!.servers;
    },
    get originServer() {
      return mocks.registry!.originServer;
    },
    getServer: (id: string) => mocks.registry!.getServer(id),
    tryGetStore: (id: string) => mocks.registry!.tryGetStore(id),
    getStore: (id: string) => mocks.registry!.getStore(id),
    isOriginServer: (id: string) => mocks.registry!.isOriginServer(id)
  }
}));
vi.mock('$app/navigation', () => ({
  goto: mocks.goto,
  pushState: vi.fn(),
  afterNavigate: vi.fn()
}));

const origin = 'https://known.example.test';
const roomId = 'R123456789abcde';
const userId = 'U123456789abcde';
const avatarUrl =
  'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVQIHWP4z8DwHwAFgAI/ScLbtAAAAABJRU5ErkJggg==';
let client: ReturnType<typeof createClient>;

/** Observe application cancellation, then stop the test browser from navigating. */
function expectNativeClick(target: HTMLElement, options: MouseEventInit = {}, type = 'click') {
  let prevented: boolean | undefined;
  document.addEventListener(
    type,
    (event) => {
      prevented = event.defaultPrevented;
      event.preventDefault();
    },
    { once: true }
  );
  target.dispatchEvent(new MouseEvent(type, { bubbles: true, cancelable: true, ...options }));
  expect(prevented).toBe(false);
}

function putUser(displayName = 'Alice') {
  client.registry.getStore('known').projection.users.set(
    userId,
    new DirectoryMember({
      user: { id: userId, login: 'alice', displayName, avatarUrl }
    })
  );
}

beforeEach(() => {
  mocks.scope = undefined;
  vi.spyOn(ServerInfoState.prototype, 'init').mockResolvedValue();
  client = createClient();
  mocks.registry = client.registry;
  mocks.goto.mockClear();
  client.registry.addServer({
    id: 'known',
    url: origin,
    name: 'Known server',
    iconUrl: null,
    token: null,
    userId: null,
    userLogin: null,
    userDisplayName: null,
    userAvatarUrl: null,
    reauthRequiredAt: null,
    addedAt: 1
  });
  const store = client.registry.getStore('known');
  store.realtimeSync.phase = 'ready';
  store.projection.rooms.set(
    roomId,
    new RoomWithViewerState({
      room: { id: roomId, name: 'General', kind: RoomKind.CHANNEL }
    })
  );
  putUser();
});
afterEach(() => {
  client.close();
  vi.restoreAllMocks();
});

it('keeps native navigation for ordinary web links', async () => {
  const href = 'https://spiegel.de/politik/article';
  const open = vi.spyOn(window, 'open').mockReturnValue(null);
  const { container, rerender } = await render(UrlLink, { href });
  const anchor = container.querySelector('a')!;
  expect(anchor.target).toBe('_blank');
  expect(anchor.textContent).toBe(href);
  expect(container.querySelectorAll('a')).toHaveLength(1);
  expectNativeClick(anchor);
  expect(open).not.toHaveBeenCalled();
  await rerender({ href: `${origin}/chat/-/${roomId}` });
  expect(anchor.hasAttribute('target')).toBe(false);
});

it.each(['ltr', 'rtl'])('wraps long URLs within a narrow %s message', async (dir) => {
  const href = 'https://example.test/' + 'long-path/'.repeat(30) + '?q=value#section';
  const { container } = await render(UrlLink, { href });
  container.style.width = '240px';
  container.classList.add('prose');
  container.dir = dir;
  const anchor = container.querySelector('a')!;
  expect(anchor.textContent).toBe(href);
  expect(container.scrollWidth).toBeLessThanOrEqual(container.clientWidth);
  expect(getComputedStyle(anchor).display).toBe('inline');
  expect(getComputedStyle(anchor).textDecorationLine).toContain('underline');
});

describe('entity links in messages', () => {
  it.each(['message', 'composer'])(
    'preserves one space on each side of a room pill in the %s',
    async (surface) => {
      const body = `**in** ${origin}/chat/-/${roomId} **and**`;
      let api: ComposerEditorApi | undefined;
      const { container } =
        surface === 'message'
          ? await render(MessageContent, { body })
          : await render(TipTapEditor, { onReady: (ready) => (api = ready) });
      if (surface === 'composer') {
        await vi.waitFor(() => expect(api).toBeDefined());
        api!.setContent(body);
      }
      const pill = await vi.waitFor(() => {
        const link = container.querySelector<HTMLElement>('.entity-link');
        expect(link).not.toBeNull();
        return link!;
      });
      const [before, after] = container.querySelectorAll('strong');
      const bounds = pill.getBoundingClientRect();
      const leading = bounds.left - before.getBoundingClientRect().right;
      const trailing = after.getBoundingClientRect().left - bounds.right;
      expect(leading).toBeGreaterThan(0);
      expect(trailing).toBeCloseTo(leading, 1);
    }
  );

  it('renders server, room, user, and message pills before a colon', async () => {
    const urls = [
      `${origin}/`,
      `${origin}/chat/-/${roomId}`,
      `${origin}/chat/-/user/${userId}`,
      `${origin}/chat/-/${roomId}/m/Eabc123DEF456gh`
    ];
    const { container } = await render(MessageContent, {
      body: urls.map((url) => `${url}: next`).join('\n')
    });
    await vi.waitFor(() => expect(container.querySelectorAll('.entity-link')).toHaveLength(4));
    expect(container.textContent?.match(/: next/g)).toHaveLength(4);
    for (const pill of container.querySelectorAll('.entity-link')) {
      expect(pill.querySelector('.inline-pill-main')?.textContent).not.toContain(':');
      expect(pill.getAttribute('href')).not.toContain('%3A');
      expect(pill.getAttribute('href')).not.toMatch(/:$/);
    }
  });

  it('points a known DM pill directly at the participant user page', async () => {
    const store = client.registry.getStore('known');
    vi.spyOn(store, 'accountId', 'get').mockReturnValue('viewer');
    store.projection.rooms.set(
      roomId,
      new RoomWithViewerState({
        room: { id: roomId, name: 'Alice', kind: RoomKind.DM },
        memberUserIds: ['viewer', userId]
      })
    );
    const { container } = await render(MessageContent, { body: `${origin}/chat/-/${roomId}` });
    const pill = await vi.waitFor(() => {
      const link = container.querySelector<HTMLAnchorElement>('.entity-link');
      expect(link).not.toBeNull();
      return link!;
    });
    const path = `/chat/known.example.test/user/${userId}`;
    expect(pill.getAttribute('href')).toBe(path);
    pill.click();
    expect(mocks.goto).toHaveBeenCalledExactlyOnceWith(path);
  });

  it('uses the same prose style for automatic URLs and authored links', async () => {
    const href = 'https://example.test/guide';
    const { container } = await render(MessageContent, {
      body: `${href} [Read the guide](${href})`
    });
    await vi.waitFor(() => expect(container.querySelectorAll('a')).toHaveLength(2));
    const links = Array.from(container.querySelectorAll('a'));
    // Compare settled states, independent of the previous test's pointer position.
    for (const link of links) link.style.transition = 'none';
    await userEvent.unhover(links[0]);
    const styles = links.map((link) => getComputedStyle(link));
    for (const property of [
      'color',
      'text-decoration-line',
      'text-decoration-color',
      'overflow-wrap'
    ]) {
      expect(styles[0].getPropertyValue(property)).toBe(styles[1].getPropertyValue(property));
    }
    if (matchMedia('(hover: hover)').matches) {
      await userEvent.hover(links[0]);
      const hoverColor = getComputedStyle(links[0]).color;
      await userEvent.unhover(links[0]);
      await userEvent.hover(links[1]);
      expect(getComputedStyle(links[1]).color).toBe(hoverColor);
    }
  });

  it.each(['known', 'another-server'])(
    'shows server metadata only across servers from %s',
    async (serverId) => {
      const store = client.registry.getStore('known');
      mocks.scope = { serverId, store, connection: store.connection, isCurrent: () => true };
      const { container } = await render(MessageContent, {
        body: `${origin}/chat/-/${roomId} ${origin}/chat/-/user/${userId}`
      });
      await vi.waitFor(() => expect(container.querySelectorAll('.entity-link')).toHaveLength(2));
      expect(container.querySelectorAll('.inline-pill-meta')).toHaveLength(
        serverId === 'known' ? 0 : 2
      );
    }
  );

  it('opens a known server root in-app from the pill, its hover card, and an authored link', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    const { container } = await render(MessageContent, {
      body: `${origin} [our server](${origin})`
    });
    await vi.waitFor(() => expect(container.querySelector('.entity-link')).not.toBeNull());
    const pill = container.querySelector<HTMLAnchorElement>('.entity-link')!;
    pill.click();
    expect(mocks.goto).toHaveBeenCalledWith('/chat/known.example.test');
    pill.parentElement!.dispatchEvent(new MouseEvent('mouseenter'));
    const card = await vi.waitFor(() => {
      const node = container.querySelector<HTMLAnchorElement>('[data-testid="link-hover-card"]');
      expect(node).not.toBeNull();
      return node!;
    });
    expect(card.hasAttribute('target')).toBe(false);
    card.click();
    const authored = Array.from(container.querySelectorAll('a')).find(
      (link) => link.textContent === 'our server'
    )!;
    authored.click();
    expect(mocks.goto).toHaveBeenCalledTimes(3);
    expect(open).not.toHaveBeenCalled();
  });

  it('opens a known destination from its hover card using local navigation', async () => {
    const { container } = await render(MessageContent, { body: `${origin}/chat/-/${roomId}` });
    const pill = await vi.waitFor(() => {
      const link = container.querySelector<HTMLAnchorElement>('.entity-link');
      expect(link).not.toBeNull();
      return link!;
    });
    await userEvent.hover(pill);
    const card = await vi.waitFor(() => {
      const link = container.querySelector<HTMLAnchorElement>('[data-testid="link-hover-card"]');
      expect(link).not.toBeNull();
      return link!;
    });
    expect(card.getAttribute('href')).toBe(`/chat/known.example.test/${roomId}`);
    card.click();
    expect(mocks.goto).toHaveBeenCalledExactlyOnceWith(`/chat/known.example.test/${roomId}`);
  });
  it('describes message destinations from local data, including thread replies, without loading a timeline', async () => {
    const store = client.registry.getStore('known');
    const messageId = 'E123456789abcde';
    const threadId = 'Eabcdefghijklm0';
    const href = `${origin}/chat/-/${roomId}/${threadId}/m/${messageId}`;
    const createTimeline = vi.spyOn(store.rooms, 'messages');
    const { container } = await render(MessageContent, {
      body: `${href} [the original post](${href})`
    });
    await vi.waitFor(() => expect(container.querySelector('[data-message-link]')).not.toBeNull());
    expect(container.querySelector('[data-message-link]')?.textContent).toContain('General');
    expect(container.querySelector('[data-message-link]')?.getAttribute('data-content-href')).toBe(
      href
    );
    expect(createTimeline).not.toHaveBeenCalled();
    expect(container.querySelectorAll('[data-message-link]')).toHaveLength(1);
    expect(container.textContent).toContain('the original post');
    container.querySelector<HTMLAnchorElement>('[data-message-link]')!.click();
    expect(mocks.goto).toHaveBeenCalledWith(
      `/chat/known.example.test/${roomId}/${threadId}/m/${messageId}`
    );
  });

  it('uses a cached author and follows edits and message access loss', async () => {
    const store = client.registry.getStore('known');
    const messageId = 'E123456789abcde';
    vi.spyOn(store.connection.getAPI(createRoomTimelineAPI), 'getRoomEvents').mockResolvedValue({
      events: [],
      hasOlder: false,
      hasNewer: false,
      startCursor: null,
      endCursor: null
    });
    const timeline = store.rooms.messages(roomId);
    await vi.waitFor(() => expect(timeline.isInitialLoading).toBe(false));
    timeline.events = [
      {
        id: messageId,
        createdAt: '2026-10-30T12:00:00Z',
        actor: store.projection.users.view(userId),
        event: {
          kind: TimelineEventKind.MessagePosted,
          roomId,
          body: 'An existing message',
          attachments: [],
          replyCount: 0,
          threadParticipants: [],
          reactions: []
        }
      }
    ];
    const { container } = await render(MessageContent, {
      body: `${origin}/chat/-/${roomId}/m/${messageId}`
    });
    await vi.waitFor(() =>
      expect(container.querySelector('[data-message-link]')?.textContent).toContain('Alice')
    );
    expect(container.querySelector('[data-message-link] .entity-link-image')).not.toBeNull();
    expect(container.querySelector('[data-message-link] .iconify')).toBeNull();
    putUser('Alicia');
    await vi.waitFor(() =>
      expect(container.querySelector('[data-message-link]')?.textContent).toContain('Alicia')
    );
    timeline.clearForAccessRevocation();
    await vi.waitFor(() =>
      expect(container.querySelector('[data-message-link]')?.textContent).not.toContain('Alicia')
    );
    expect(container.querySelector('[data-message-link] .entity-link-image')).toBeNull();
    expect(container.querySelector('[data-message-link] .iconify')).not.toBeNull();
    expect(container.querySelector('[data-message-link]')?.textContent).toContain('General');
  });

  it('uses the entity identifier when local profile data is unavailable', async () => {
    const { container } = await render(MessageContent, {
      body: `${origin}/chat/-/user/missing`
    });
    await vi.waitFor(() => expect(container.querySelector('.url-link')).not.toBeNull());
    const link = container.querySelector('a')!;
    await userEvent.hover(link);
    await vi.waitFor(() =>
      expect(container.querySelector('[data-testid="link-hover-card"]')).not.toBeNull()
    );
    const heading = container.querySelector('[data-testid="link-hover-card"] .font-semibold');
    expect(heading?.textContent).toBe('missing');
    await userEvent.unhover(link);
  });

  it('replaces bare and angle-bracket URLs with known names and images', async () => {
    const { container } = await render(MessageContent, {
      body: `${origin}\n\n<${origin}/chat/-/${roomId}> and ${origin}/chat/-/user/${userId}`
    });
    await vi.waitFor(() => expect(container.querySelectorAll('.entity-link')).toHaveLength(3));
    expect(container.querySelector('[data-entity-kind="server"]')?.textContent).toContain(
      'Known server'
    );
    expect(container.querySelector('[data-entity-kind="room"] bdi')?.textContent?.trim()).toBe(
      'General'
    );
    const user = container.querySelector('[data-entity-kind="user"]')!;
    expect(user.textContent).toContain('Alice');
    expect(user.querySelector('img')?.getAttribute('src')).toBe(avatarUrl);
    expect(user.getAttribute('href')).toBe(`/chat/known.example.test/user/${userId}`);
  });

  it('preserves explicit labels, including formatted labels and labels equal to their URL', async () => {
    const { container } = await render(MessageContent, {
      body: `Please join [the **wonderful** development channel](${origin}/chat/-/${roomId}). [${origin}](${origin})`
    });
    await vi.waitFor(() => expect(container.querySelectorAll('a')).toHaveLength(2));
    expect(container.textContent).toContain('Please join the wonderful development channel.');
    expect(container.querySelector('strong')?.textContent).toBe('wonderful');
    expect(container.querySelectorAll('.entity-link')).toHaveLength(0);
  });

  it('previews authored links without replacing their text, formatting, or title', async () => {
    const { container } = await render(MessageContent, {
      body: `Please join [the **wonderful** channel](${origin}/chat/-/${roomId} "Our development room").`
    });
    await vi.waitFor(() => expect(container.querySelector('a strong')).not.toBeNull());
    const link = container.querySelector('a')!;
    expect(link.title).toBe('Our development room');
    expect(container.querySelector('.entity-link, .url-link')).toBeNull();
    await userEvent.hover(link);
    await vi.waitFor(() =>
      expect(container.querySelector('[data-testid="link-hover-card"]')?.textContent).toContain(
        'General'
      )
    );
    expect(link.textContent).toBe('the wonderful channel');
    expect(link.querySelector('strong')?.textContent).toBe('wonderful');
    expect(link.getAttribute('aria-describedby')).toBeTruthy();
    await userEvent.unhover(link);
    await vi.waitFor(() =>
      expect(container.querySelector('[data-testid="link-hover-card"]')).toBeNull()
    );
    expect(link.title).toBe('Our development room');
    expect(link.hasAttribute('aria-describedby')).toBe(false);
  });

  it('uses plain links for unknown destinations and non-entity routes, preserving full URLs', async () => {
    const links = [
      'https://unknown.example.test/chat/-/user/' + userId,
      'https://unknown.example.test/chat/known.example.test/user/' + userId,
      origin + '/chat/-/user/missing',
      origin + '/chat/-/R00000000000000',
      origin + `/chat/-/${roomId}/E123456789abcde`,
      origin + '/chat/-/manage/server',
      origin + '/?token=example',
      origin + '/#section'
    ];
    const { container } = await render(MessageContent, {
      body: links.join(' ') + ` \`${origin}\``
    });
    await vi.waitFor(() =>
      expect(container.querySelectorAll('.url-link')).toHaveLength(links.length)
    );
    expect(container.querySelectorAll('.entity-link')).toHaveLength(0);
    expect(
      Array.from(container.querySelectorAll('.url-link'), (link) =>
        link.getAttribute('data-content-href')
      )
    ).toEqual(links);
    expect(
      Array.from(container.querySelectorAll('.url-link'), (link) => link.getAttribute('title'))
    ).toEqual(links);
    expect(container.querySelector('code')?.textContent).toBe(origin);
  });

  it('updates names and restores the URL after deletion, then resolves new data', async () => {
    const { container } = await render(MessageContent, {
      body: `${origin}/chat/-/user/${userId}`
    });
    await vi.waitFor(() =>
      expect(container.querySelector('.entity-link')?.textContent).toContain('Alice')
    );
    putUser('<img onerror=alert(1)>');
    await vi.waitFor(() =>
      expect(container.querySelector('.entity-link')?.textContent).toContain(
        '<img onerror=alert(1)>'
      )
    );
    expect(container.querySelector('[onerror]')).toBeNull();
    client.registry.getStore('known').projection.users.delete(userId);
    await vi.waitFor(() =>
      expect(container.querySelector('.url-link')?.getAttribute('title')).toBe(
        `${origin}/chat/-/user/${userId}`
      )
    );
    expect(container.querySelector('.entity-link')).toBeNull();
    putUser('Restored');
    await vi.waitFor(() =>
      expect(container.querySelector('.entity-link')?.textContent).toContain('Restored')
    );
  });

  it('bounds long web links, preserves the full destination, and leaves authored labels and email alone', async () => {
    const href = `https://docs.example.test:8443/${'long-path/'.repeat(30)}?q=value#section`;
    const opened = vi.spyOn(window, 'open').mockReturnValue(null);
    const { container } = await render(MessageContent, {
      body: `${href} [read the docs](${href}) <reader@example.test>`
    });
    await vi.waitFor(() => expect(container.querySelector('.url-link')).not.toBeNull());
    const chip = container.querySelector<HTMLAnchorElement>('.url-link')!;
    expect(chip.textContent).toBe(href);
    expect(chip.href).toBe(href);
    expect(chip.title).toBe(href);
    expect(chip.getBoundingClientRect().width).toBeLessThanOrEqual(container.clientWidth);
    expectNativeClick(chip);
    expect(opened).not.toHaveBeenCalled();
    expect(container.querySelectorAll('.url-link')).toHaveLength(1);
    expect(container.textContent).toContain('read the docs');
    expect(container.querySelector('a[href="mailto:reader@example.test"]')).not.toBeNull();
  });

  it('keeps the full hostname, port, and path visible', async () => {
    const href = 'http://chatto.ws55110.localhost:55110/chat/-/user/UT9SQd0NQaXj3pc';
    const { container } = await render(MessageContent, { body: href });
    await vi.waitFor(() => expect(container.querySelector('.url-link')).not.toBeNull());
    const link = container.querySelector<HTMLAnchorElement>('.url-link')!;
    expect(link.textContent).toBe(href);
    expect(link.href).toBe(href);
    expect(link.title).toBe(href);
  });

  it('upgrades an unknown URL after server registration without rendering the message again', async () => {
    const href = 'https://new.example.test';
    const { container } = await render(MessageContent, { body: href });
    await vi.waitFor(() => expect(container.querySelector('.url-link')).not.toBeNull());
    client.registry.addServer({
      ...client.registry.getServer('known')!,
      id: 'new',
      url: href,
      name: 'New server'
    });
    await vi.waitFor(() =>
      expect(container.querySelector('.entity-link')?.textContent).toContain('New server')
    );
    expect(container.querySelector('.url-link')).toBeNull();
  });

  it('navigates once, supports modifier clicks, and replaces links when a message is edited', async () => {
    const opened = vi.spyOn(window, 'open').mockReturnValue(null);
    const rendered = await render(MessageContent, { body: origin });
    await vi.waitFor(() => expect(rendered.container.querySelector('.entity-link')).not.toBeNull());
    const link = rendered.container.querySelector<HTMLAnchorElement>('.entity-link')!;
    link.click();
    expect(mocks.goto).toHaveBeenCalledExactlyOnceWith('/chat/known.example.test');
    for (const options of [
      { ctrlKey: true },
      { metaKey: true },
      { shiftKey: true },
      { altKey: true }
    ]) {
      expectNativeClick(link, options);
    }
    expectNativeClick(link, { button: 1 }, 'auxclick');
    expect(opened).not.toHaveBeenCalled();
    expect(mocks.goto).toHaveBeenCalledTimes(1);
    await rendered.rerender({ body: `${origin}/chat/-/${roomId}` });
    await vi.waitFor(() =>
      expect(rendered.container.querySelector('.entity-link bdi')?.textContent?.trim()).toBe(
        'General'
      )
    );
    expect(rendered.container.querySelectorAll('a')).toHaveLength(1);
    await rendered.rerender({ body: 'No links' });
    await vi.waitFor(() => expect(rendered.container.querySelectorAll('a')).toHaveLength(0));
  });

  it('keeps Shift-right-click native and opens ordinary entity actions that clear on access loss', async () => {
    const rendered = await render(MessageContent, { body: `${origin}/chat/-/${roomId}` });
    const parentMenu = vi.fn();
    rendered.container.addEventListener('contextmenu', parentMenu);
    await vi.waitFor(() => expect(rendered.container.querySelector('.entity-link')).not.toBeNull());
    const link = rendered.container.querySelector('.entity-link')!;
    const contextmenu = new MouseEvent('contextmenu', {
      bubbles: true,
      cancelable: true,
      shiftKey: true
    });
    link.dispatchEvent(contextmenu);
    expect(contextmenu.defaultPrevented).toBe(false);
    expect(document.querySelector('[data-testid="copy-room-id"]')).toBeNull();
    const ordinary = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
    link.dispatchEvent(ordinary);
    expect(ordinary.defaultPrevented).toBe(true);
    await vi.waitFor(() =>
      expect(document.querySelector('[data-testid="copy-room-id"]')).not.toBeNull()
    );
    expect(parentMenu).not.toHaveBeenCalled();
    client.registry.getStore('known').projection.rooms.delete(roomId);
    await vi.waitFor(() =>
      expect(document.querySelector('[data-testid="copy-room-id"]')).toBeNull()
    );
  });

  it.each([
    ['room', `${origin}/chat/-/${roomId}`, 'Copy room ID'],
    ['server', origin, 'Server information'],
    ['user', `${origin}/chat/-/user/${userId}`, 'Copy user ID']
  ])('keeps the %s actions below a touch preview in one sheet', async (_kind, href, action) => {
    const { container } = await render(MessageContent, { body: href });
    await vi.waitFor(() => expect(container.querySelector('.entity-link')).not.toBeNull());
    const link = container.querySelector('.entity-link')!;
    link.dispatchEvent(
      new PointerEvent('pointerdown', {
        bubbles: true,
        pointerType: 'touch',
        pointerId: 1,
        isPrimary: true
      })
    );
    await vi.waitFor(() =>
      expect(container.querySelector('[data-testid="link-touch-preview"]')).not.toBeNull()
    );
    expect(container.querySelectorAll('dialog[open]')).toHaveLength(1);
    expect(container.querySelector('dialog')?.textContent).toContain(action);
    expect(container.querySelector('dialog')?.textContent).toContain('Open link');
    expect(container.querySelector('[data-testid="link-hover-card"]')).toBeNull();
    link.dispatchEvent(
      new PointerEvent('pointerup', { bubbles: true, pointerType: 'touch', pointerId: 1 })
    );
    const release = new MouseEvent('click', { bubbles: true, cancelable: true });
    link.dispatchEvent(release);
    expect(release.defaultPrevented).toBe(true);
    expect(container.querySelectorAll('dialog[open]')).toHaveLength(1);
  });

  it.each([
    ['server', origin, 'Server information'],
    ['user', `${origin}/chat/-/user/${userId}`, 'Copy user ID']
  ])('opens the %s menu in the linked server scope', async (_kind, href, action) => {
    const { container } = await render(MessageContent, { body: href });
    await vi.waitFor(() => expect(container.querySelector('.entity-link')).not.toBeNull());
    container
      .querySelector('.entity-link')!
      .dispatchEvent(
        new KeyboardEvent('keydown', { key: 'ContextMenu', bubbles: true, cancelable: true })
      );
    await vi.waitFor(() => expect(container.textContent).toContain(action));
    const link = container.querySelector<HTMLElement>('.entity-link')!;
    link.style.transform = 'translateX(32px)';
    await vi.waitFor(() => {
      const menu = container.querySelector<HTMLElement>('[popover]')!;
      expect(parseFloat(menu.style.left)).toBeCloseTo(link.getBoundingClientRect().left, 0);
    });
  });

  it('returns focus to the server pill on Escape from its menu', async () => {
    const screen = await render(MessageContent, { body: origin });
    await vi.waitFor(() => expect(screen.container.querySelector('.entity-link')).not.toBeNull());
    const link = screen.container.querySelector<HTMLAnchorElement>('.entity-link')!;
    link.focus();
    await userEvent.keyboard('{ContextMenu}');
    const copy = screen.getByTestId('copy-server-link');
    await expect.element(copy).toBeVisible();
    (copy.element() as HTMLElement).focus();
    await userEvent.keyboard('{Escape}');
    await expect.element(copy).not.toBeInTheDocument();
    await expect.element(link).toHaveFocus();
  });

  it('keeps server menu links out of prose styling and copies the public server URL', async () => {
    const write = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue();
    const { container } = await render(MessageContent, { body: origin });
    await vi.waitFor(() => expect(container.querySelector('.entity-link')).not.toBeNull());
    container.querySelector('.markdown-html')!.classList.add('prose');
    container
      .querySelector('.entity-link')!
      .dispatchEvent(
        new KeyboardEvent('keydown', { key: 'ContextMenu', bubbles: true, cancelable: true })
      );
    await vi.waitFor(() => expect(container.querySelector('a.menu-entry')).not.toBeNull());
    expect(getComputedStyle(container.querySelector('a.menu-entry')!).textDecorationLine).toBe(
      'none'
    );
    const copy = container.querySelector<HTMLButtonElement>('[data-testid="copy-server-link"]')!;
    expect(copy.textContent).toContain('Copy server link');
    copy.click();
    await vi.waitFor(() => expect(write).toHaveBeenCalledWith(`${origin}/`));
  });

  it.each([true, false])('respects the linked server DM permission (%s)', async (allowed) => {
    const store = client.registry.getStore('known');
    vi.spyOn(store, 'permissions', 'get').mockReturnValue({
      ...store.permissions,
      canStartDMs: allowed
    });
    const { container } = await render(MessageContent, {
      body: `${origin}/chat/-/user/${userId}`
    });
    await vi.waitFor(() => expect(container.querySelector('.entity-link')).not.toBeNull());
    container
      .querySelector('.entity-link')!
      .dispatchEvent(
        new KeyboardEvent('keydown', { key: 'ContextMenu', bubbles: true, cancelable: true })
      );
    await vi.waitFor(() => expect(container.textContent).toContain('Copy user ID'));
    expect(container.textContent?.includes('Open conversation')).toBe(allowed);
  });

  it('falls back to a neutral chip when its server is removed', async () => {
    const { container } = await render(MessageContent, {
      body: `${origin}/chat/-/user/${userId}`
    });
    await vi.waitFor(() => expect(container.querySelector('.entity-link')).not.toBeNull());
    client.registry.removeServer('known');
    await vi.waitFor(() =>
      expect(container.querySelector('.url-link')?.getAttribute('title')).toBe(
        `${origin}/chat/-/user/${userId}`
      )
    );
    expect(container.querySelector('.entity-link')).toBeNull();
  });
});

it.each([TipTapEditor, MarkdownEditor])(
  'previews bare URLs, preserves labels, and edits the URL behind a pill with %s',
  async (Editor) => {
    let api: ComposerEditorApi | undefined;
    let markdown = '';
    const { container } = await render(Editor, {
      onUpdate: (value) => {
        markdown = value;
      },
      onReady: (ready) => {
        api = ready;
      }
    });
    await vi.waitFor(() => expect(api).toBeDefined());
    const source = `${origin} and [the wonderful channel](${origin}/chat/-/${roomId})`;
    api!.setContent(source);
    await vi.waitFor(() =>
      expect(container.querySelector('.entity-link')?.textContent).toContain('Known server')
    );
    expect(container.querySelectorAll('.entity-link')).toHaveLength(1);
    api!.focus('end');
    api!.insertText('!');
    expect(markdown).toBe(source + '!');
    const preview = container.querySelector<HTMLElement>('.composer-pill-preview')!;
    expect(preview.isConnected).toBe(true);
    preview.querySelector<HTMLAnchorElement>('a')!.click();
    await vi.waitFor(() => expect(container.querySelector('.composer-pill-preview')).toBeNull());
    expect(mocks.goto).not.toHaveBeenCalled();
    api!.insertText('edited');
    expect(api!.getText()).toContain('edited');
    api!.setContent(`[${origin}](${origin})`);
    await vi.waitFor(() => expect(container.querySelector('.entity-link')).toBeNull());
    api!.focus('end');
    api!.insertText('!');
    expect(markdown).toBe(`[${origin}](${origin})!`);
  }
);

describe('Markdown composer link previews', () => {
  it('deletes a Markdown pill forwards without removing following text', async () => {
    let api: ComposerEditorApi | undefined;
    const { container } = await render(MarkdownEditor, { onReady: (ready) => (api = ready) });
    await vi.waitFor(() => expect(api).toBeDefined());
    api!.setContent(`${origin} after`);
    api!.focus('start');
    await vi.waitFor(() => expect(container.querySelector('.entity-link')).not.toBeNull());
    await userEvent.keyboard('{Delete}');
    expect(api!.getText()).toBe(' after');
  });

  it.each([false, true])(
    'respects Markdown read-only state for native pill deletion (%s)',
    async (readOnly) => {
      let api: ComposerEditorApi | undefined;
      const { container } = await render(MarkdownEditor, {
        readOnly,
        onReady: (ready) => (api = ready)
      });
      await vi.waitFor(() => expect(api).toBeDefined());
      api!.setContent(origin);
      api!.focus('end');
      container.querySelector('.cm-content')!.dispatchEvent(
        new InputEvent('beforeinput', {
          inputType: 'deleteContentBackward',
          bubbles: true,
          cancelable: true
        })
      );
      expect(api!.getText()).toBe(readOnly ? origin : '');
    }
  );

  it.each([
    origin,
    `${origin}/chat/-/${roomId}`,
    `${origin}/chat/-/user/${userId}`,
    `${origin}/chat/-/${roomId}/m/E123456789abcde`,
    `<${origin}>`
  ])(
    'deletes the complete Markdown pill with Backspace and restores it with Undo: %s',
    async (source) => {
      let api: ComposerEditorApi | undefined;
      const { container } = await render(MarkdownEditor, { onReady: (ready) => (api = ready) });
      await vi.waitFor(() => expect(api).toBeDefined());
      api!.setContent(`Before ${source}`);
      api!.focus('end');
      await vi.waitFor(() =>
        expect(container.querySelector('.entity-link, [data-message-link]')).not.toBeNull()
      );
      await userEvent.keyboard('{Backspace}');
      expect(api!.getText()).toBe('Before ');
      expect(container.querySelector('.composer-pill-preview')).toBeNull();
      await userEvent.keyboard(
        navigator.platform.startsWith('Mac') ? '{Meta>}z{/Meta}' : '{Control>}z{/Control}'
      );
      expect(api!.getText()).toBe(`Before ${source}`);
      await userEvent.keyboard('{Backspace}after');
      expect(api!.getText()).toBe('Before after');
    }
  );

  it('disposes a reused pill when its URL is removed', async () => {
    let api: ComposerEditorApi | undefined;
    const { container } = await render(MarkdownEditor, { onReady: (ready) => (api = ready) });
    await vi.waitFor(() => expect(api).toBeDefined());
    api!.setContent(`${origin}/chat/-/user/${userId}`);
    await vi.waitFor(() =>
      expect(container.querySelector('.entity-link')?.textContent).toContain('Alice')
    );
    const pill = container.querySelector('.entity-link')!;
    api!.setContent(`Before ${origin}/chat/-/user/${userId}`);
    expect(container.querySelector('.entity-link')).toBe(pill);
    api!.setContent('');
    await tick();
    putUser('Changed after removal');
    await tick();
    expect(pill.textContent).toContain('Alice');
    expect(pill.textContent).not.toContain('Changed after removal');
  });

  it.each([
    [origin, '.entity-link', 'Known server'],
    [`${origin}/chat/-/${roomId}`, '.entity-link', 'General'],
    [`${origin}/chat/-/user/${userId}`, '.entity-link', 'Alice'],
    [`${origin}/chat/-/${roomId}/m/E123456789abcde`, '[data-message-link]', 'General'],
    [`<${origin}>`, '.entity-link', 'Known server']
  ])('previews pasted %s and keeps its source editable', async (source, selector, label) => {
    let api: ComposerEditorApi | undefined;
    let markdown = '';
    const { container } = await render(MarkdownEditor, {
      onReady: (ready) => (api = ready),
      onUpdate: (value) => (markdown = value)
    });
    await vi.waitFor(() => expect(api).toBeDefined());
    api!.focus('end');
    const editor = container.querySelector<HTMLElement>('.cm-content')!;
    const clipboardData = new DataTransfer();
    clipboardData.setData('text/plain', source);
    editor.dispatchEvent(
      new ClipboardEvent('paste', { bubbles: true, cancelable: true, clipboardData })
    );
    await vi.waitFor(() => expect(container.querySelector(selector)?.textContent).toContain(label));
    expect(markdown).toBe(source);
    expect(api!.getText()).toBe(source);
    await userEvent.keyboard(' after');
    await vi.waitFor(() => expect(markdown).toBe(`${source} after`));
    // Arrow keys jump over the pill; a click reveals its source.
    api!.focus('start');
    await userEvent.keyboard('{ArrowRight}Y');
    expect(api!.getText()).toBe(`${source}Y after`);
    await userEvent.keyboard('{Backspace}');
    container.querySelector<HTMLElement>('.composer-pill-preview')!.click();
    await vi.waitFor(() => expect(container.querySelector('.composer-pill-preview')).toBeNull());
    await userEvent.keyboard('X');
    expect(api!.getText()).toBe(`${source.slice(0, 1)}X${source.slice(1)} after`);
    await userEvent.keyboard('{Backspace}{ArrowLeft}');
    await vi.waitFor(() => expect(container.querySelector(selector)?.textContent).toContain(label));
    await userEvent.keyboard('Before ');
    expect(api!.getText()).toBe(`Before ${source} after`);
  });

  it('copies the URL source and supports undo after deleting a selected pill', async () => {
    let api: ComposerEditorApi | undefined;
    const { container } = await render(MarkdownEditor, { onReady: (ready) => (api = ready) });
    await vi.waitFor(() => expect(api).toBeDefined());
    api!.setContent(origin);
    api!.focus('end');
    await userEvent.keyboard('{Shift>}{Home}{/Shift}');
    // A selection that covers the whole pill keeps the preview.
    expect(container.querySelector('.composer-pill-preview')).not.toBeNull();
    const clipboardData = new DataTransfer();
    container.querySelector('.cm-content')!.dispatchEvent(
      new ClipboardEvent('copy', {
        bubbles: true,
        cancelable: true,
        clipboardData
      })
    );
    expect(clipboardData.getData('text/plain')).toBe(origin);
    await userEvent.keyboard('{Backspace}');
    expect(api!.getText()).toBe('');
    await userEvent.keyboard(
      navigator.platform.startsWith('Mac') ? '{Meta>}z{/Meta}' : '{Control>}z{/Control}'
    );
    await vi.waitFor(() => expect(api!.getText()).toBe(origin));
  });

  it.each([
    '`' + origin + '`',
    '```\n' + origin + '\n```',
    '    ' + origin,
    `[${origin}](${origin})`,
    `[label](${origin})`,
    `![image](${origin})`,
    'https://unknown.example.test',
    `${origin}/chat/-/R00000000000000`
  ])('keeps %s as source without a pill', async (source) => {
    let api: ComposerEditorApi | undefined;
    const { container } = await render(MarkdownEditor, { onReady: (ready) => (api = ready) });
    await vi.waitFor(() => expect(api).toBeDefined());
    api!.setContent(source);
    expect(container.querySelector('.composer-pill-preview')).toBeNull();
    expect(api!.getText()).toBe(source);
  });
});

it('keeps composer link styling out of hover cards', async () => {
  let api: ComposerEditorApi | undefined;
  const { container } = await render(TipTapEditor, {
    onReady: (ready) => {
      api = ready;
    }
  });
  await vi.waitFor(() => expect(api).toBeDefined());
  api!.setContent(`${origin} [label](https://example.test)`);
  const pill = await vi.waitFor(() => {
    const link = container.querySelector<HTMLAnchorElement>('.entity-link');
    expect(link).not.toBeNull();
    return link!;
  });
  pill.parentElement!.dispatchEvent(new MouseEvent('mouseenter'));
  const card = await vi.waitFor(() => {
    const link = container.querySelector<HTMLAnchorElement>('[data-testid="link-hover-card"]');
    expect(link).not.toBeNull();
    return link!;
  });
  expect(getComputedStyle(card).textDecorationLine).toBe('none');
  expect(getComputedStyle(card).color).toBe(
    getComputedStyle(card.querySelector('.text-text')!).color
  );
  const authored = container.querySelector<HTMLAnchorElement>('a[href="https://example.test"]')!;
  expect(getComputedStyle(authored).textDecorationLine).toBe('underline');
});

it('keeps typing after a known URL outside its link', async () => {
  let api: ComposerEditorApi | undefined;
  let markdown = '';
  const { container } = await render(TipTapEditor, {
    onReady: (ready) => {
      api = ready;
    },
    onUpdate: (value) => {
      markdown = value;
    }
  });
  await vi.waitFor(() => expect(api).toBeDefined());
  api!.setContent(origin);
  api!.focus('end');
  await vi.waitFor(() =>
    expect(document.activeElement).toBe(container.querySelector('.ProseMirror'))
  );
  await userEvent.keyboard(' after');
  await vi.waitFor(() => expect(markdown).toBe(`${origin} after`));
  expect(api!.getText()).toBe(`${origin} after`);
});

it.each([
  [`${origin}/chat/-/${roomId}`, '.entity-link', 'General'],
  [`${origin}/chat/-/${roomId}/m/E123456789abcde`, '[data-message-link]', 'General']
])(
  'previews pasted %s immediately and keeps the following text editable',
  async (href, selector, label) => {
    let api: ComposerEditorApi | undefined;
    let markdown = '';
    const { container } = await render(TipTapEditor, {
      onReady: (ready) => {
        api = ready;
      },
      onUpdate: (value) => {
        markdown = value;
      }
    });
    await vi.waitFor(() => expect(api).toBeDefined());
    api!.focus('end');
    const editor = container.querySelector<HTMLElement>('.ProseMirror')!;
    await vi.waitFor(() => expect(document.activeElement).toBe(editor));
    const clipboardData = new DataTransfer();
    clipboardData.setData('text/plain', href);
    editor.dispatchEvent(
      new ClipboardEvent('paste', { bubbles: true, cancelable: true, clipboardData })
    );
    await vi.waitFor(() =>
      expect(container.querySelector(`.composer-pill-preview ${selector}`)?.textContent).toContain(
        label
      )
    );
    expect(getComputedStyle(container.querySelector('.composer-pill-source')!).display).toBe(
      'none'
    );
    expect(markdown).toBe(href);
    await userEvent.keyboard(' after');
    await vi.waitFor(() => expect(markdown).toBe(`${href} after`));
  }
);

it.each([
  [`${origin}/chat/-/${roomId}`, ''],
  [`${origin}/chat/-/${roomId}`, ' nice']
])(
  'keeps the caret before a pill after moving out of %s with suffix "%s"',
  async (href, suffix) => {
    let api: ComposerEditorApi | undefined;
    let markdown = '';
    const { container } = await render(TipTapEditor, {
      onReady: (ready) => {
        api = ready;
      },
      onUpdate: (value) => {
        markdown = value;
      }
    });
    await vi.waitFor(() => expect(api).toBeDefined());
    api!.setContent(`${href}${suffix}`);
    api!.focus('start');
    const editor = container.querySelector<HTMLElement>('.ProseMirror')!;
    await vi.waitFor(() => expect(document.activeElement).toBe(editor));
    // The caret jumps over the pill and back; the preview stays.
    await userEvent.keyboard('{ArrowRight}{ArrowLeft}');
    expect(container.querySelector('.composer-pill-preview')).not.toBeNull();
    await userEvent.keyboard('before ');
    expect(api!.getText()).toBe(`before ${href}${suffix}`);
    expect(markdown).toBe(`before ${href}${suffix}`);
  }
);

it.each([
  ['end', '{ArrowLeft}', false],
  ['start', '{ArrowRight}', false],
  ['end', '{Shift>}{ArrowLeft}{/Shift}', true],
  ['start', '{Shift>}{ArrowRight}{/Shift}', true]
] as const)(
  'jumps over a pasted pill on keyboard movement from %s (%s)',
  async (position, key, selecting) => {
    let api: ComposerEditorApi | undefined;
    const href = `${origin}/chat/-/${roomId}`;
    const { container } = await render(TipTapEditor, {
      onReady: (ready) => {
        api = ready;
      }
    });
    await vi.waitFor(() => expect(api).toBeDefined());
    api!.focus('end');
    const editor = container.querySelector<HTMLElement>('.ProseMirror')!;
    await vi.waitFor(() => expect(document.activeElement).toBe(editor));
    const clipboardData = new DataTransfer();
    clipboardData.setData('text/plain', href);
    editor.dispatchEvent(
      new ClipboardEvent('paste', { bubbles: true, cancelable: true, clipboardData })
    );
    api!.focus(position);
    await vi.waitFor(() => expect(container.querySelector('.composer-pill-source')).not.toBeNull());

    await userEvent.keyboard(key);
    expect(container.querySelector('.composer-pill-preview')).not.toBeNull();
    // A caret moves to the other side; a selection covers the whole pill.
    await userEvent.keyboard('X');
    const expected = selecting ? 'X' : position === 'end' ? `X${href}` : `${href}X`;
    expect(api!.getText()).toBe(expected);
  }
);

it.each([
  [origin, ''],
  [`${origin}/chat/-/${roomId}`, 'Before '],
  [`${origin}/chat/-/${roomId}/m/E123456789abcde`, 'Before ']
])('deletes a visual composer pill with Backspace: %s', async (href, prefix) => {
  let api: ComposerEditorApi | undefined;
  const { container } = await render(TipTapEditor, { onReady: (ready) => (api = ready) });
  await vi.waitFor(() => expect(api).toBeDefined());
  api!.setContent(`${prefix}${href}`);
  api!.focus('end');
  await vi.waitFor(() =>
    expect(document.activeElement).toBe(container.querySelector('.ProseMirror'))
  );
  await vi.waitFor(() => expect(container.querySelector('.composer-pill-preview')).not.toBeNull());
  await userEvent.keyboard('{Backspace}');
  await vi.waitFor(() => expect(api!.getText()).toBe(prefix));
  expect(container.querySelector('.composer-pill-preview')).toBeNull();
  await userEvent.keyboard('after');
  expect(api!.getText()).toBe(`${prefix}after`);
});

it.each(['keyboard', 'beforeinput'] as const)(
  'deletes a visual composer pill forwards and supports undo through %s',
  async (input) => {
    let api: ComposerEditorApi | undefined;
    const { container } = await render(TipTapEditor, { onReady: (ready) => (api = ready) });
    await vi.waitFor(() => expect(api).toBeDefined());
    api!.setContent(origin);
    api!.focus('start');
    await vi.waitFor(() =>
      expect(document.activeElement).toBe(container.querySelector('.ProseMirror'))
    );
    if (input === 'keyboard') await userEvent.keyboard('{Delete}');
    else {
      const event = new InputEvent('beforeinput', {
        inputType: 'deleteContentForward',
        bubbles: true,
        cancelable: true
      });
      container.querySelector('.ProseMirror')!.dispatchEvent(event);
      expect(event.defaultPrevented).toBe(true);
    }
    expect(api!.getText()).toBe('');
    await userEvent.keyboard(
      navigator.platform.startsWith('Mac') ? '{Meta>}z{/Meta}' : '{Control>}z{/Control}'
    );
    expect(api!.getText()).toBe(origin);
  }
);

it.each([false, true])(
  'respects visual composer read-only state for pill deletion (%s)',
  async (readOnly) => {
    let api: ComposerEditorApi | undefined;
    const { container } = await render(TipTapEditor, {
      readOnly,
      onReady: (ready) => (api = ready)
    });
    await vi.waitFor(() => expect(api).toBeDefined());
    api!.setContent(origin);
    api!.focus('end');
    container.querySelector('.ProseMirror')!.dispatchEvent(
      new InputEvent('beforeinput', {
        inputType: 'deleteContentBackward',
        bubbles: true,
        cancelable: true
      })
    );
    expect(api!.getText()).toBe(readOnly ? origin : '');
  }
);

it('keeps normal character deletion when the visual composer reveals URL source', async () => {
  let api: ComposerEditorApi | undefined;
  const { container } = await render(TipTapEditor, { onReady: (ready) => (api = ready) });
  await vi.waitFor(() => expect(api).toBeDefined());
  api!.setContent(origin);
  api!.focus('end');
  await vi.waitFor(() =>
    expect(document.activeElement).toBe(container.querySelector('.ProseMirror'))
  );
  container.querySelector<HTMLElement>('.composer-pill-preview')!.click();
  await vi.waitFor(() => expect(container.querySelector('.composer-pill-preview')).toBeNull());
  // The click puts the caret after the first character of the URL.
  await userEvent.keyboard('{Backspace}');
  expect(api!.getText()).toBe(origin.slice(1));
});

it.each([
  'https://example.test/path',
  `${origin}/chat/-/R00000000000000`,
  `${origin}/chat/-/user/U00000000000000`,
  'https://unknown.example.test/chat/-/R123456789abcde',
  'https://unknown.example.test/chat/-/user/U123456789abcde'
])('keeps %s as editable URL text without composer preview widgets', async (href) => {
  let api: ComposerEditorApi | undefined;
  const { container } = await render(TipTapEditor, {
    onReady: (ready) => {
      api = ready;
    }
  });
  await vi.waitFor(() => expect(api).toBeDefined());
  api!.setContent(href);
  const editor = container.querySelector<HTMLElement>('.ProseMirror')!;
  await vi.waitFor(() => expect(editor.querySelector('a')?.textContent).toBe(href));
  expect(editor.querySelector('.composer-pill-preview')).toBeNull();
  expect(editor.querySelector('.composer-pill-source')).toBeNull();
  expect(editor.querySelector('.entity-link')).toBeNull();
  api!.focus('end');
  await vi.waitFor(() => expect(document.activeElement).toBe(editor));
  await userEvent.keyboard(' after');
  expect(api!.getText()).toBe(`${href} after`);
});
