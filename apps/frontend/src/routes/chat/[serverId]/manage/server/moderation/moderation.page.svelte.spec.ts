import { beforeAll } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';

// Standalone management components do not run the route catalog loader.
beforeAll(() => loadLocaleMessages('en-GB'));

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { flushSync } from 'svelte';
import { queryClient } from '$lib/query/client';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import { removeRegisteredAdminUserQueries } from '$lib/query/cacheRegistry';
import type { DirectoryMember } from '@chatto/client/api/memberDirectory';
import type { RoomSuspensionSummary } from '@chatto/client/api/rooms';
import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
import ModerationPage from './+page.svelte';

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveCustomStatus: () => null,
  getLiveDisplayName: (_id: string, fallback: string) => fallback,
  getLiveLogin: (_id: string, fallback: string) => fallback
}));

const mocks = vi.hoisted(() => ({
  listSuspensions: vi.fn(),
  liftSuspension: vi.fn()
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

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

vi.mock('$lib/components/UserAvatar.svelte', async () => ({
  default: (await import('./ModerationUserAvatarMock.svelte')).default
}));

function directoryMember(id: string, displayName: string): DirectoryMember {
  return {
    id,
    login: id,
    displayName,
    deleted: false,
    avatarUrl: null,
    customStatus: null,
    presenceStatus: 0,
    roles: [],
    createdAt: null
  };
}

function ban(
  id: string,
  user: DirectoryMember | null = null,
  moderator: DirectoryMember | null = null
): RoomSuspensionSummary {
  return {
    id,
    roomId: 'room-1',
    room: {
      id: 'room-1',
      name: 'general',
      description: '',
      archived: false,
      groupId: '',
      universal: false,
      slowModeSeconds: 0,
      threadingMode: RoomThreadingMode.ENABLED
    },
    userId: `user-${id}`,
    user,
    moderatorId: 'moderator-1',
    moderator,
    reason: 'policy',
    createdAt: '2026-07-01T12:00:00Z',
    expiresAt: null
  };
}

function result(suspensions: ReturnType<typeof ban>[], hasMore = false) {
  return { suspensions, totalCount: suspensions.length, hasMore };
}

async function settle() {
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
  flushSync();
}

describe('server admin moderation bans', () => {
  beforeEach(() => {
    queryClient.clear();
    createTestServerScope({
      serverId: 'origin',
      api: { listSuspensions: mocks.listSuspensions, liftSuspension: mocks.liftSuspension }
    });
    originalIntersectionObserver = globalThis.IntersectionObserver;
    observers = [];
    globalThis.IntersectionObserver =
      MockIntersectionObserver as unknown as typeof IntersectionObserver;
    mocks.listSuspensions.mockReset();
    mocks.liftSuspension.mockReset();
    mocks.liftSuspension.mockResolvedValue(true);
  });

  afterEach(() => {
    queryClient.clear();
    globalThis.IntersectionObserver = originalIntersectionObserver;
  });

  it.each([0, 7, undefined])(
    'shows the retention notice only for zero days (received %s)',
    async (days) => {
      createTestServerScope({
        serverId: 'origin',
        viewer: { canReviewReports: true, deletionGraceDays: days },
        api: { list: async () => ({ total: 0, entries: [] }) }
      });
      const { container } = await render(ModerationPage);
      await vi.waitFor(() => expect(container.textContent).toContain('No open reports'));
      expect(container.textContent?.includes('No retention period is set.')).toBe(days === 0);
    }
  );

  it('returns to the last available page when another reviewer closes a case', async () => {
    const entries = Array.from({ length: 21 }, (_, id) => ({
      id: String(id),
      unreadable: true,
      dismissible: true
    }));
    const list = vi.fn(async (offset: number) => ({
      total: entries.length,
      more: offset + 20 < entries.length,
      entries: entries.slice(offset, offset + 20)
    }));
    createTestServerScope({
      serverId: 'origin',
      viewer: { canReviewReports: true },
      api: { list }
    });
    const { container } = await render(ModerationPage);
    const button = (label: string) =>
      Array.from(container.querySelectorAll('button')).find((b) => b.textContent?.trim() === label);
    await vi.waitFor(() => expect(button('21–21')).toBeDefined());
    button('21–21')!.click();
    await vi.waitFor(() => expect(button('Back')).toBeDefined());
    entries.pop();
    container.querySelector<HTMLButtonElement>('button[aria-label="Refresh"]')!.click();
    await vi.waitFor(() => {
      expect(container.textContent).toContain('Reports (20)');
      expect(button('Dismiss')).toBeDefined();
      expect(button('Back')).toBeUndefined();
    });
    expect(list.mock.calls.map(([offset]) => offset)).toEqual([0, 20, 20, 0]);
  });

  it('groups reports, hides DM context and closes the entry after confirmation', async () => {
    const resolve = vi.fn().mockResolvedValue(undefined);
    const list = vi
      .fn()
      .mockResolvedValueOnce({
        total: 1,
        entries: [
          {
            id: 'one',
            author: { id: 'U1', displayName: 'Alex' },
            eventId: 'E1',
            dm: true,
            revision: 'r2',
            evidence: [
              {
                id: 'first',
                body: '**Reported text**',
                unavailable: false,
                files: [],
                reports: [
                  { reporter: { id: '1', displayName: 'Sam' }, category: 1 },
                  { reporter: { id: '2', displayName: 'Taylor' }, category: 4 }
                ]
              },
              {
                id: 'second',
                body: 'Edited version',
                unavailable: true,
                edited: '2026-03-20T12:00:00Z',
                files: [],
                reports: [
                  { reporter: { id: '2', displayName: 'Taylor' }, category: 4, note: 'Second note' }
                ]
              }
            ],
            actions: { dismiss: 1, deleteMessage: 2, removeFromRoom: 0, deactivateAccount: 999 }
          }
        ]
      })
      .mockResolvedValue({ total: 0, entries: [] });
    createTestServerScope({
      serverId: 'origin',
      viewer: { canReviewReports: true },
      api: { list, resolve, listSuspensions: async () => result([]) }
    });
    const { container } = await render(ModerationPage);
    await vi.waitFor(() =>
      expect(container.querySelector('[role=article] p strong')?.textContent).toBe('Reported text')
    );
    expect(container.textContent).not.toContain('Take action');
    expect(container.textContent).toContain('Sam');
    expect(container.textContent).not.toContain('Edited version');
    expect(container.textContent).toContain('This version is no longer available.');
    expect(container.textContent).toContain('Second note');
    expect(container.textContent).toContain('Taylor');
    expect(container.textContent).not.toContain('Go to message');
    const dismiss = () =>
      Array.from(document.querySelectorAll('button'))
        .filter((b) => b.textContent?.trim() === 'Dismiss')
        .at(-1)
        ?.click();
    dismiss();
    await settle();
    expect(resolve).not.toHaveBeenCalled();
    dismiss();
    await vi.waitFor(() => expect(resolve).toHaveBeenCalledWith('one', 'r2', 'dismiss', ''));
    await vi.waitFor(() => expect(container.textContent).toContain('No open reports'));
  });

  it('loads bans in cancellable offset pages as the table end intersects', async () => {
    mocks.listSuspensions
      .mockResolvedValueOnce(
        result(
          Array.from({ length: 20 }, (_, index) => ban(String(index))),
          true
        )
      )
      .mockResolvedValueOnce(result([ban('20')]));

    const { container } = await render(ModerationPage);
    await settle();

    expect(mocks.listSuspensions).toHaveBeenNthCalledWith(
      1,
      { limit: 20, offset: 0 },
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    );
    expect(container.textContent).toContain('user-0');
    expect(observers).toHaveLength(1);

    observers[0].trigger(true);
    await settle();

    expect(mocks.listSuspensions).toHaveBeenNthCalledWith(
      2,
      { limit: 20, offset: 20 },
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    );
    expect(container.textContent).toContain('user-20');
  });

  it.each(['Weekend plans', ''])(
    'omits the channel prefix for a conversation named "%s"',
    async (name) => {
      const suspension = ban('1');
      suspension.room = { ...suspension.room!, name, isConversation: true };
      mocks.listSuspensions.mockResolvedValueOnce(result([suspension]));
      const { container } = await render(ModerationPage);
      await settle();
      const label = name || 'Group conversation';
      expect(container.textContent).toContain(label);
      expect(container.textContent).not.toContain('#' + label);
      container.querySelectorAll('button').forEach((button) => {
        if (button.textContent?.trim() === 'Lift suspension') button.click();
      });
      await settle();
      const dialog = document.querySelector('dialog');
      expect(dialog?.textContent).toContain(label);
      expect(dialog?.textContent).not.toContain('#' + label);
    }
  );

  it('refreshes the suspensions from the page header', async () => {
    mocks.listSuspensions.mockResolvedValueOnce(result([ban('1')])).mockResolvedValue(result([]));
    const { container } = await render(ModerationPage);
    await vi.waitFor(() => expect(container.textContent).toContain('policy'));
    container.querySelector<HTMLButtonElement>('button[aria-label="Refresh"]')!.click();
    await vi.waitFor(() => expect(container.textContent).toContain('No active room suspensions'));
    expect(mocks.listSuspensions).toHaveBeenCalledTimes(2);
  });

  it('invalidates and refreshes the scoped bans query after an unban', async () => {
    mocks.listSuspensions.mockResolvedValueOnce(result([ban('1')])).mockResolvedValue(result([]));

    const { container } = await render(ModerationPage);
    await settle();

    const rowUnban = [...container.querySelectorAll('button')].find(
      (button) => button.textContent?.trim() === 'Lift suspension'
    ) as HTMLButtonElement;
    rowUnban.click();
    await settle();

    const reason = document.querySelector('#lift-room-suspension-reason') as HTMLTextAreaElement;
    reason.value = 'Appeal approved';
    reason.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();

    const submit = document.querySelector('dialog button[type="submit"]') as HTMLButtonElement;
    submit.click();
    await vi.waitFor(() => expect(mocks.liftSuspension).toHaveBeenCalledOnce());
    await vi.waitFor(() => expect(mocks.listSuspensions).toHaveBeenCalledTimes(2));

    expect(mocks.liftSuspension).toHaveBeenCalledWith({
      roomId: 'room-1',
      userId: 'user-1',
      reason: 'Appeal approved'
    });
  });

  it('redacts a removed user from mounted ban and moderator summaries without refetching', async () => {
    const removed = directoryMember('removed', 'Removed Person');
    const retained = directoryMember('retained', 'Retained Person');
    mocks.listSuspensions.mockResolvedValue(
      result([ban('subject', removed, retained), ban('moderator', retained, removed)])
    );

    const { container } = await render(ModerationPage);
    await settle();
    expect(container.textContent).toContain('Removed Person');

    removeRegisteredAdminUserQueries('origin', 'removed');
    await settle();

    expect(container.textContent).not.toContain('Removed Person');
    expect(container.textContent).toContain('Retained Person');
    expect(mocks.listSuspensions).toHaveBeenCalledOnce();
  });
});
