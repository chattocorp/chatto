import { beforeAll } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';

// Standalone management components do not run the route catalog loader.
beforeAll(() => loadLocaleMessages('en-GB'));

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { flushSync } from 'svelte';
import { page } from 'vitest/browser';
import MembersPage from './+page.svelte';
import '../../../../../../app.css';

type Member = {
  id: string;
  login: string;
  displayName: string;
  avatarUrl: string | null;
  roles: string[];
  createdAt: string;
  verifiedEmails?: string[];
  primaryVerifiedEmail?: string | null;
  isBot?: boolean;
};

const mocks = vi.hoisted(() => ({
  listMembers: vi.fn(),
  goto: vi.fn(),
  canManageBots: true
}));

let originalIntersectionObserver: typeof IntersectionObserver;
let observers: MockIntersectionObserver[] = [];

class MockIntersectionObserver implements IntersectionObserver {
  readonly root: Element | Document | null;
  readonly rootMargin: string;
  readonly scrollMargin: string;
  readonly thresholds: ReadonlyArray<number> = [];
  private elements: Element[] = [];

  constructor(
    private readonly callback: IntersectionObserverCallback,
    options?: IntersectionObserverInit
  ) {
    this.root = options?.root ?? null;
    this.rootMargin = options?.rootMargin ?? '0px';
    this.scrollMargin = options?.scrollMargin ?? '0px';
    observers.push(this);
  }

  observe = (target: Element) => {
    this.elements.push(target);
  };

  unobserve = (target: Element) => {
    this.elements = this.elements.filter((element) => element !== target);
  };

  disconnect = () => {
    this.elements = [];
  };

  takeRecords = () => [];

  trigger(isIntersecting: boolean) {
    const target = this.elements[0] ?? document.createElement('tr');
    this.callback(
      [
        {
          boundingClientRect: target.getBoundingClientRect(),
          intersectionRatio: isIntersecting ? 1 : 0,
          intersectionRect: target.getBoundingClientRect(),
          isIntersecting,
          rootBounds: null,
          target,
          time: performance.now()
        }
      ],
      this
    );
  }
}

// Page titles are tested separately from this page's partial route/server fixtures.
vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Chatto' }));

vi.mock('$app/navigation', () => ({
  goto: mocks.goto,
  pushState: vi.fn(),
  replaceState: vi.fn(),
  preloadData: vi.fn(),
  invalidate: vi.fn(),
  invalidateAll: vi.fn()
}));

vi.mock('$lib/state/servers/scope.svelte', () => ({
  hasServerScope: () => true,
  useServerScope: () => ({
    serverId: 'origin',
    store: {
      currentUser: { user: { settings: null } },
      accountId: 'viewer',
      permissions: {
        canAdminViewUsers: true,
        canManageBots: mocks.canManageBots,
        canAdminManageAccounts: false
      }
    },
    connection: {
      queryScope: 'members-test',
      getAPI: (factory: (config: never) => unknown) => factory({} as never)
    },
    isCurrent: () => true
  })
}));

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveBotOwnerUserId: (_userId: string, fallback: string | null) => fallback,
  getLiveBio: () => null,
  getLiveTimezone: () => null,
  getLiveAvatarUrl: (_userId: string, avatarUrl: string | null) => avatarUrl,
  getLiveCustomStatus: () => null
}));

vi.mock('$lib/api/adminUsers', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/adminUsers')>('$lib/api/adminUsers');
  return {
    ...actual,
    createAdminUserManagementAPI: () => ({
      listMembers: mocks.listMembers
    })
  };
});

function member(index: number, prefix = 'member'): Member {
  return {
    id: `${prefix}-${index}`,
    login: `${prefix}${index}`,
    displayName: `${prefix} ${index}`,
    avatarUrl: null,
    roles: ['everyone'],
    createdAt: '2026-01-01T12:00:00Z'
  };
}

function result(users: Member[], totalCount = users.length, hasMore = false) {
  return {
    roles: [{ name: 'admin', displayName: 'Admin' }],
    users,
    consumedCount: users.length,
    totalCount,
    hasMore
  };
}

function queueResults(...results: ReturnType<typeof result>[]) {
  mocks.listMembers.mockImplementation(() => {
    return Promise.resolve(results.shift());
  });
}

async function settle() {
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
  await vi.advanceTimersByTimeAsync(1);
  await Promise.resolve();
  await vi.advanceTimersByTimeAsync(1);
  await Promise.resolve();
  flushSync();
}

describe('server admin members pagination', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    originalIntersectionObserver = globalThis.IntersectionObserver;
    observers = [];
    globalThis.IntersectionObserver =
      MockIntersectionObserver as unknown as typeof IntersectionObserver;
    mocks.listMembers.mockReset();
    mocks.goto.mockReset();
    mocks.canManageBots = true;
  });

  afterEach(() => {
    globalThis.IntersectionObserver = originalIntersectionObserver;
    vi.useRealTimers();
  });

  it('loads the first offset page on mount and the next page when the table end intersects', async () => {
    queueResults(
      result(
        Array.from({ length: 20 }, (_, i) => member(i)),
        21,
        true
      ),
      result([member(20)], 21, false)
    );

    const { container } = await render(MembersPage);
    await settle();

    expect(mocks.listMembers).toHaveBeenNthCalledWith(
      1,
      {
        search: null,
        limit: 20,
        offset: 0
      },
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    );
    expect(container.querySelectorAll('tbody tr:has(a)')).toHaveLength(20);

    expect(observers).toHaveLength(1);
    observers[0].trigger(true);
    await settle();

    expect(mocks.listMembers).toHaveBeenNthCalledWith(
      2,
      {
        search: null,
        limit: 20,
        offset: 20
      },
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    );
    expect(container.textContent).toContain('@member20');
    expect(container.querySelectorAll('tbody tr:has(a)')).toHaveLength(21);
  });

  it('advances past a page whose IDs all disappeared before hydration', async () => {
    queueResults({ ...result([], 21, true), consumedCount: 20 }, result([member(20)], 21));
    const { container } = await render(MembersPage);
    await settle();
    expect(observers).toHaveLength(1);
    observers[0].trigger(true);
    await settle();
    expect(mocks.listMembers).toHaveBeenLastCalledWith(
      { search: null, limit: 20, offset: 20 },
      expect.anything()
    );
    expect(container.textContent).toContain('@member20');
  });

  it('keeps role labels when the final ID page is empty', async () => {
    queueResults(result([{ ...member(0), roles: ['admin'] }], 21, true), {
      ...result([], 1),
      roles: []
    });
    const { container } = await render(MembersPage);
    await settle();
    expect(container.textContent).toContain('Admin');
    observers[0].trigger(true);
    await settle();
    expect(mocks.listMembers).toHaveBeenCalledTimes(2);
    expect(container.textContent).toContain('Admin');
  });

  it('searches from offset zero and hides load-more when the filtered page is complete', async () => {
    mocks.listMembers.mockImplementation((input: { search: string | null }) =>
      Promise.resolve(
        input.search
          ? result([member(0, 'target')], 1, false)
          : result([member(0, 'unrelated')], 42, true)
      )
    );

    const { container } = await render(MembersPage);
    await settle();

    const input = container.querySelector('input') as HTMLInputElement;
    input.value = ' target ';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await vi.advanceTimersByTimeAsync(300);
    await settle();

    expect(mocks.listMembers).toHaveBeenLastCalledWith(
      {
        search: 'target',
        limit: 20,
        offset: 0
      },
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    );
    expect(container.textContent).toContain('@target0');
    expect(container.textContent).not.toContain('@unrelated0');
  });

  it('renders the members body as a scroll region', async () => {
    queueResults(result([], 0, false));

    const { container } = await render(MembersPage);
    await settle();

    expect(container.querySelector('.min-h-0.flex-1.overflow-y-auto')).toBeTruthy();
  });

  it('fits the search hint and keeps dates on one line on phones', async () => {
    queueResults(result([member(0)]));
    await page.viewport(390, 800);
    try {
      const { container } = await render(MembersPage);
      await settle();
      const input = container.querySelector('input')!;
      expect(input.closest('[data-panel]')).toBeNull();
      const style = getComputedStyle(input);
      const text = new OffscreenCanvas(1, 1).getContext('2d')!;
      text.font = style.font;
      expect(text.measureText(input.placeholder).width).toBeLessThanOrEqual(
        input.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight)
      );
      const dateText = document.createRange();
      dateText.selectNodeContents(container.querySelectorAll('tbody tr:has(a) td')[3]);
      expect(dateText.getClientRects()).toHaveLength(1);
    } finally {
      await page.viewport(1280, 720);
    }
  });

  it('marks bots and links each account to its own editor', async () => {
    queueResults(result([member(0), { ...member(0, 'helper_bot'), isBot: true }]));

    const { container } = await render(MembersPage);
    await settle();

    const humanLink = container.querySelector<HTMLAnchorElement>(
      'a[href="/chat/-/manage/server/members/member-0"]'
    );
    const botLink = container.querySelector<HTMLAnchorElement>(
      'a[href="/chat/-/manage/server/bots/helper_bot-0"]'
    );
    await expect.element(humanLink).toMatchTextContent('member 0');
    await expect.element(botLink).toMatchTextContent('helper_bot 0');
    await expect
      .element(botLink?.querySelector<HTMLElement>('[data-testid="bot-badge"]') ?? null)
      .toBeVisible();
    expect(humanLink?.querySelector('[data-testid="bot-badge"]')).toBeNull();
    expect(container.querySelectorAll('tbody tr:has(a)')).toHaveLength(2);
  });

  it('shows only the explicitly selected primary email', async () => {
    queueResults(
      result([
        {
          ...member(0),
          verifiedEmails: ['first@example.test', 'primary@example.test'],
          primaryVerifiedEmail: 'primary@example.test'
        }
      ])
    );

    const { container } = await render(MembersPage);
    await settle();

    expect(container.textContent).toContain('primary@example.test');
    expect(container.textContent).not.toContain('first@example.test');
  });

  it('does not link bots when the viewer only has member read access', async () => {
    mocks.canManageBots = false;
    queueResults(result([member(0), { ...member(0, 'helper_bot'), isBot: true }]));
    const { container } = await render(MembersPage);
    await settle();
    expect(
      container.querySelector('a[href="/chat/-/manage/server/members/member-0"]')
    ).not.toBeNull();
    expect(container.querySelector('a[href="/chat/-/manage/server/bots/helper_bot-0"]')).toBeNull();
    expect(container.textContent).toContain('helper_bot 0');
  });
});
