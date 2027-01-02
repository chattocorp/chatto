import '../../../app.css';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { serverUi } from '$lib/state/servers/serverUi';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { page } from 'vitest/browser';
import { flushSync } from 'svelte';
import { Code, ConnectError } from '@connectrpc/connect';
import { queryClient } from '$lib/query/client';
import { settingsQueryKeys } from '$lib/query/settings';
import {
  refreshRegisteredServerQueries,
  removeRegisteredServerQueries
} from '$lib/query/cacheRegistry';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import {
  NotificationDeliveryMode,
  notificationPolicyScopeKey,
  type NotificationPolicyScope,
  type ScopedNotificationPolicy
} from '@chatto/client/api/notifications';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

const mocks = { batch: vi.fn(), update: vi.fn() };
let server: TestServerScope;

import NotificationPolicySettings from './NotificationPolicySettings.svelte';

function policy(
  scope: NotificationPolicyScope,
  directMentions = NotificationDeliveryMode.PUSH_NOTIFICATION
): ScopedNotificationPolicy {
  return {
    scope,
    overrides: {
      directMessages: null,
      roomMessages: null,
      directMentions: null,
      replies: null,
      roleMentions: null,
      hereMentions: null,
      allMentions: null,
      followedThreads: null,
      followedRooms: null,
      roomInvitations: null,
      directCalls: null,
      roomCalls: null,
      reactions: null
    },
    effective: {
      directMessages: NotificationDeliveryMode.PUSH_NOTIFICATION,
      roomMessages: NotificationDeliveryMode.UNREAD_BADGE,
      directMentions,
      replies: NotificationDeliveryMode.PUSH_NOTIFICATION,
      roleMentions: NotificationDeliveryMode.PUSH_NOTIFICATION,
      hereMentions: NotificationDeliveryMode.PUSH_NOTIFICATION,
      allMentions: NotificationDeliveryMode.PUSH_NOTIFICATION,
      followedThreads: NotificationDeliveryMode.IN_APP_NOTIFICATION,
      followedRooms: NotificationDeliveryMode.OFF,
      directCalls: NotificationDeliveryMode.PUSH_NOTIFICATION,
      roomCalls: NotificationDeliveryMode.OFF,
      roomInvitations: NotificationDeliveryMode.PUSH_NOTIFICATION,
      reactions: NotificationDeliveryMode.IN_APP_NOTIFICATION
    }
  };
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

describe('NotificationPolicySettings', () => {
  let queryScope = 0;
  const scopes: NotificationPolicyScope[] = [
    { kind: 'server' },
    { kind: 'roomGroup', id: 'group-1' },
    { kind: 'room', id: 'room-1' },
    { kind: 'room', id: 'dm-1' }
  ];

  function seedPolicies(): void {
    queryClient.setQueryData(
      settingsQueryKeys.notificationPolicies(server.scope, scopes.map(notificationPolicyScopeKey)),
      Object.fromEntries(scopes.map((scope) => [notificationPolicyScopeKey(scope), policy(scope)]))
    );
  }

  beforeEach(async () => {
    vi.clearAllMocks();
    queryClient.clear();
    await loadLocaleMessages('en-GB');
    setReactiveLocale('en-GB');
    server = createTestServerScope({
      queryScope: `test-${++queryScope}`,
      serverId: 'test-server',
      api: {
        batchGetNotificationPolicies: mocks.batch,
        updateScopedNotificationPolicy: mocks.update
      },
      serverInfo: { name: 'Test Server' },
      store: {
        navigation: {
          roomGroups: [{ id: 'group-1', name: 'Channels', roomIds: ['room-1', 'room-2'] }],
          rooms: [
            { id: 'room-1', name: 'general', viewerIsMember: true, type: 1 },
            { id: 'room-2', name: 'private', viewerIsMember: false, type: 1 },
            { id: 'dm-1', name: 'Taylor', viewerIsMember: true, type: 2 }
          ]
        }
      }
    });
    mocks.batch.mockImplementation(async (requested: NotificationPolicyScope[]) =>
      requested.map((scope) => policy(scope))
    );
    mocks.update.mockImplementation(async (scope: NotificationPolicyScope) => policy(scope));
    seedPolicies();
  });

  it('renders all causes and orders member-visible scopes by inheritance context', async () => {
    const { container } = await render(NotificationPolicySettings);

    await vi.waitFor(() => expect(mocks.batch).toHaveBeenCalled());
    expect(
      [...container.querySelectorAll('th[data-notification-scope]')].map((cell) =>
        cell.getAttribute('data-notification-scope')
      )
    ).toEqual(['server', 'roomGroup:group-1', 'room:room-1', 'room:dm-1']);
    expect(container.querySelector('th[data-notification-scope="room:room-2"]')).toBeNull();
    expect(container.querySelector('[data-notification-field="followedRooms"]')).toBeNull();
    expect(container.querySelectorAll('[data-matrix-row]')).toHaveLength(12 * 4);
    expect(container.textContent).toContain('Room invitations');
    expect(container.textContent).not.toContain('Followed rooms');
    expect(container.textContent).not.toContain('Reset to defaults');
  });

  it.each([390, 1280])('explains every activity from its row heading at %ipx', async (width) => {
    await page.viewport(width, 900);
    const { container } = await render(NotificationPolicySettings);
    const helpButtons = container.querySelectorAll(
      'tbody th button[aria-label^="More information: "]'
    );

    expect(helpButtons).toHaveLength(12);
    expect(helpButtons[0]?.getAttribute('aria-label')).toBe('More information: Direct messages');
    (helpButtons[0] as HTMLButtonElement).dispatchEvent(new MouseEvent('mouseenter'));
    flushSync();
    expect(container.querySelector('[role="tooltip"]')?.textContent?.trim()).toBe(
      'Messages in DMs and group conversations, except thread replies.'
    );
    expect(container.querySelectorAll('td[data-notification-field] [title]')).toHaveLength(0);
    await page.viewport(1280, 900);
  });

  it('shows the existing matrix on servers without call policies', async () => {
    mocks.batch.mockImplementation(async (requested: NotificationPolicyScope[]) =>
      requested.map((scope) => ({ ...policy(scope), supportsCallPolicy: false }))
    );
    const { container } = await render(NotificationPolicySettings);
    await vi.waitFor(() =>
      expect(container.querySelector('[data-notification-field="directCalls"]')).toBeNull()
    );
    expect(container.querySelector('[data-notification-field="roomCalls"]')).toBeNull();
    expect(
      container.querySelector('[data-notification-field="directMessages"] button')
    ).not.toBeNull();
  });

  it('marks direct messages as not applicable to room groups and channel rooms', async () => {
    const { container } = await render(NotificationPolicySettings);
    const groupCell = container.querySelector(
      'td[data-notification-scope="roomGroup:group-1"][data-notification-field="directMessages"]'
    )!;
    const channelCell = container.querySelector(
      'td[data-notification-scope="room:room-1"][data-notification-field="directMessages"]'
    )!;
    const serverCell = container.querySelector(
      'td[data-notification-scope="server"][data-notification-field="directMessages"]'
    )!;
    const dmCell = container.querySelector(
      'td[data-notification-scope="room:dm-1"][data-notification-field="directMessages"]'
    )!;

    for (const [cell, scope] of [
      [groupCell, 'Channels'],
      [channelCell, 'general']
    ] as const) {
      expect(cell.querySelector('button')).toBeNull();
      const placeholder = cell.querySelector('[role="img"]')!;
      expect(placeholder.textContent?.trim()).toBe('—');
      expect(placeholder.getAttribute('aria-label')).toBe(
        `Direct messages, ${scope}. Not applicable.`
      );
    }
    expect(serverCell.querySelector('button')).not.toBeNull();
    expect(dmCell.querySelector('button')).not.toBeNull();
  });

  it('marks room messages as not applicable to direct-message rooms', async () => {
    const { container } = await render(NotificationPolicySettings);
    const serverCell = container.querySelector(
      'td[data-notification-scope="server"][data-notification-field="roomMessages"]'
    )!;
    const groupCell = container.querySelector(
      'td[data-notification-scope="roomGroup:group-1"][data-notification-field="roomMessages"]'
    )!;
    const channelCell = container.querySelector(
      'td[data-notification-scope="room:room-1"][data-notification-field="roomMessages"]'
    )!;
    const dmCell = container.querySelector(
      'td[data-notification-scope="room:dm-1"][data-notification-field="roomMessages"]'
    )!;

    expect(serverCell.querySelector('button')).not.toBeNull();
    expect(groupCell.querySelector('button')).not.toBeNull();
    expect(channelCell.querySelector('button')).not.toBeNull();
    expect(dmCell.querySelector('button')).toBeNull();
    expect(dmCell.querySelector('[role="img"]')?.getAttribute('aria-label')).toBe(
      'Room messages, Taylor. Not applicable.'
    );
  });

  it('truncates the call room name inside the vertical heading', async () => {
    const room = serverUi(server.scope.store).navigation.rooms[0];
    room.name = 'Community workshop voice room';
    room.format = RoomFormat.CALL;
    const { container } = await render(NotificationPolicySettings);
    const name = container.querySelector<HTMLElement>(
      'th[data-notification-scope="room:room-1"] bdi'
    )!;

    expect(name.textContent).toBe(room.name);
    expect(name.scrollHeight).toBeGreaterThan(name.clientHeight);
    expect(getComputedStyle(name).textOverflow).toBe('ellipsis');
  });

  it('highlights the active column heading together with its cells', async () => {
    const { container } = await render(NotificationPolicySettings);
    const cell = container.querySelector(
      'td[data-notification-scope="room:room-1"][data-notification-field="directMentions"]'
    ) as HTMLTableCellElement;
    const heading = container.querySelector(
      'th[data-notification-scope="room:room-1"] span[title]'
    ) as HTMLElement;

    container.dir = 'rtl';
    expect(getComputedStyle(heading).direction).toBe('ltr');
    expect(heading.className).toContain('text-muted');
    cell.dispatchEvent(new MouseEvent('mouseenter'));
    flushSync();

    expect(heading.className).toContain('text-action');
    expect(heading.className).not.toContain('text-muted');
  });

  it('retains a matched room group and cycles a server default to Off', async () => {
    const { container } = await render(NotificationPolicySettings);
    const input = container.querySelector(
      '[data-testid="notification-scope-filter"] input, input[data-testid="notification-scope-filter"]'
    ) as HTMLInputElement;
    expect(input).not.toBeNull();
    input.value = 'general';
    input.dispatchEvent(new Event('input', { bubbles: true }));

    await vi.waitFor(() => {
      expect(
        [...container.querySelectorAll('th[data-notification-scope]')].map((cell) =>
          cell.getAttribute('data-notification-scope')
        )
      ).toEqual(['server', 'roomGroup:group-1', 'room:room-1']);
    });

    const button = container.querySelector(
      'td[data-notification-scope="server"][data-notification-field="directMessages"] button'
    ) as HTMLButtonElement;
    button.click();
    expect(mocks.update).toHaveBeenCalledWith(
      { kind: 'server' },
      { directMessages: NotificationDeliveryMode.OFF }
    );
    expect(button.ariaLabel).toContain('Default: Push notification');
    expect(button.ariaLabel).toContain('Activate to set Off');
    expect(button.querySelector('[class~="icon-[uil--link]"]')).toBeNull();
  });

  it('explains the four delivery modes in the legend', async () => {
    const { container } = await render(NotificationPolicySettings);

    const legend = container.querySelector('[aria-label="Notification delivery modes"]');
    expect(legend?.textContent).toContain('Off');
    expect(legend?.textContent).toContain('Unread dot');
    expect(legend?.textContent).toContain('In-app notification');
    expect(legend?.textContent).toContain('Push notification');
    expect(legend?.querySelector('[class~="icon-[ph--bell-slash-fill]"]')).not.toBeNull();
    expect(legend?.querySelector('[class~="icon-[ph--bell-fill]"]')).not.toBeNull();
    expect(
      legend?.querySelector('[class~="rounded-full"][class~="h-2"][class~="w-2"][class~="bg-text"]')
    ).not.toBeNull();
    expect(legend?.querySelectorAll('[class~="text-warning"]')).toHaveLength(2);
    expect(legend?.querySelector('[class~="icon-[ph--phone-fill]"]')).not.toBeNull();
    expect(
      legend?.querySelector('button[aria-label="More information: Unread dot"]')
    ).not.toBeNull();
    expect(legend?.querySelector('[title*="neutral unread dot"]')).toBeNull();
    expect(legend?.textContent).not.toContain('Inherit');
    expect(legend?.querySelector('[class~="icon-[uil--link]"]')).toBeNull();
  });

  it('uses stable keys for every loaded scope', async () => {
    await render(NotificationPolicySettings);
    await vi.waitFor(() => expect(mocks.batch).toHaveBeenCalled());
    const loaded = mocks.batch.mock.calls.at(-1)?.[0] as NotificationPolicyScope[];
    expect(loaded.map(notificationPolicyScopeKey)).toEqual([
      'server',
      'roomGroup:group-1',
      'room:room-1',
      'room:dm-1'
    ]);
  });

  it('keeps the new filter result when the previous read finishes later', async () => {
    queryClient.clear();
    const first = deferred<ScopedNotificationPolicy[]>();
    const second = deferred<ScopedNotificationPolicy[]>();
    mocks.batch.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    const { container } = await render(NotificationPolicySettings);
    await vi.waitFor(() => expect(mocks.batch).toHaveBeenCalledTimes(1));

    const input = container.querySelector(
      '[data-testid="notification-scope-filter"] input, input[data-testid="notification-scope-filter"]'
    ) as HTMLInputElement;
    input.value = 'general';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await vi.waitFor(() => expect(mocks.batch).toHaveBeenCalledTimes(2));
    second.resolve(scopes.slice(0, 3).map((scope) => policy(scope, NotificationDeliveryMode.OFF)));
    await vi.waitFor(() =>
      expect(
        container
          .querySelector(
            'td[data-notification-scope="room:room-1"][data-notification-field="directMentions"] button'
          )
          ?.getAttribute('aria-label')
      ).toContain('Effective: Off')
    );

    first.resolve(scopes.map((scope) => policy(scope)));
    await first.promise;
    expect(
      container
        .querySelector(
          'td[data-notification-scope="room:room-1"][data-notification-field="directMentions"] button'
        )
        ?.getAttribute('aria-label')
    ).toContain('Effective: Off');
    await vi.waitFor(() =>
      expect(
        queryClient.getQueryCache().find({
          queryKey: settingsQueryKeys.notificationPolicies(
            server.scope,
            scopes.map(notificationPolicyScopeKey)
          ),
          exact: true
        })
      ).toBeUndefined()
    );
  });

  it('refreshes inherited policy values after a server update', async () => {
    mocks.batch
      .mockImplementationOnce(async (requested: NotificationPolicyScope[]) =>
        requested.map((scope) => policy(scope))
      )
      .mockImplementation(async (requested: NotificationPolicyScope[]) =>
        requested.map((scope) => policy(scope, NotificationDeliveryMode.OFF))
      );
    mocks.update.mockResolvedValue(policy({ kind: 'server' }, NotificationDeliveryMode.OFF));
    const { container } = await render(NotificationPolicySettings);
    await vi.waitFor(() => expect(mocks.batch).toHaveBeenCalledTimes(1));
    const button = container.querySelector(
      'td[data-notification-scope="server"][data-notification-field="directMentions"] button'
    ) as HTMLButtonElement;
    button.click();

    await vi.waitFor(() => expect(mocks.batch).toHaveBeenCalledTimes(2));
    await vi.waitFor(() =>
      expect(
        queryClient.getQueryData<Record<string, ScopedNotificationPolicy>>(
          settingsQueryKeys.notificationPolicies(
            server.scope,
            scopes.map(notificationPolicyScopeKey)
          )
        )?.['room:room-1']?.effective.directMentions
      ).toBe(NotificationDeliveryMode.OFF)
    );
  });

  it('renders per-cell loading placeholders while the visible scopes load', async () => {
    queryClient.clear();
    mocks.batch.mockReturnValue(new Promise(() => undefined));

    const { container } = await render(NotificationPolicySettings);

    expect(container.querySelectorAll('[class~="icon-[uil--spinner]"]')).toHaveLength(12 * 4 - 7);
    expect(container.querySelectorAll('td[data-notification-field] button')).toHaveLength(0);
    const placeholders = container.querySelectorAll(
      'td[data-notification-field] > span[role="status"]'
    );
    expect(placeholders).toHaveLength(12 * 4 - 7);
    expect([...placeholders].every((item) => item.textContent?.trim() === 'Loading...')).toBe(true);
  });

  it('keeps independent cells available while one update is pending', async () => {
    const first = deferred<ScopedNotificationPolicy>();
    mocks.update.mockReturnValueOnce(first.promise);
    const { container } = await render(NotificationPolicySettings);
    const pending = container.querySelector(
      'td[data-notification-scope="server"][data-notification-field="directMessages"] button'
    ) as HTMLButtonElement;
    const available = container.querySelector(
      'td[data-notification-scope="server"][data-notification-field="directMentions"] button'
    ) as HTMLButtonElement;

    pending.click();
    flushSync();
    expect(pending.disabled).toBe(false);
    expect(pending.getAttribute('aria-disabled')).toBe('true');
    expect(pending.querySelector('[class~="icon-[uil--spinner]"]')).not.toBeNull();
    pending.click();
    expect(mocks.update).toHaveBeenCalledTimes(1);

    expect(available.getAttribute('aria-disabled')).toBeNull();
    available.click();
    expect(mocks.update).toHaveBeenCalledWith(
      { kind: 'server' },
      { directMentions: NotificationDeliveryMode.OFF }
    );
    first.resolve(policy({ kind: 'server' }));
  });

  it('shows localized load and save errors without hiding the matrix', async () => {
    queryClient.clear();
    mocks.batch.mockRejectedValue(
      new ConnectError('Policy service unavailable', Code.PermissionDenied)
    );
    const loadFailure = await render(NotificationPolicySettings);

    await vi.waitFor(() =>
      expect(loadFailure.container.textContent).toContain('You do not have permission to do that.')
    );
    expect(loadFailure.container.querySelectorAll('[data-matrix-row]')).toHaveLength(12 * 4);
    await loadFailure.unmount();

    queryClient.clear();
    seedPolicies();
    mocks.batch.mockImplementation(async (requested: NotificationPolicyScope[]) =>
      requested.map((scope) => policy(scope))
    );
    mocks.update.mockRejectedValue(new Error('Update was rejected'));
    const saveFailure = await render(NotificationPolicySettings);
    const button = saveFailure.container.querySelector(
      'td[data-notification-scope="server"][data-notification-field="directMessages"] button'
    ) as HTMLButtonElement;
    button.click();

    await vi.waitFor(() =>
      expect(saveFailure.container.textContent).toContain(
        'Failed to save notification policy: Update was rejected'
      )
    );
    expect(
      saveFailure.container.querySelectorAll('td[data-notification-field] button')
    ).toHaveLength(12 * 4 - 7);
  });

  it('does not restore a saved policy after the server cache is removed', async () => {
    const save = deferred<ScopedNotificationPolicy>();
    mocks.update.mockReturnValue(save.promise);
    const { container } = await render(NotificationPolicySettings);
    const button = container.querySelector(
      'td[data-notification-scope="server"][data-notification-field="directMessages"] button'
    ) as HTMLButtonElement;
    button.click();
    expect(mocks.update).toHaveBeenCalledTimes(1);

    removeRegisteredServerQueries('test-server');
    save.resolve(policy({ kind: 'server' }));
    await save.promise;
    expect(
      queryClient.getQueriesData({
        queryKey: settingsQueryKeys.notificationPoliciesRoot(server.scope)
      })
    ).toEqual([]);
  });

  it('keeps a new save pending when an old save finishes after a privacy refresh', async () => {
    const oldSave = deferred<ScopedNotificationPolicy>();
    const newSave = deferred<ScopedNotificationPolicy>();
    mocks.update.mockReturnValueOnce(oldSave.promise).mockReturnValueOnce(newSave.promise);
    const { container } = await render(NotificationPolicySettings);
    const button = () =>
      container.querySelector(
        'td[data-notification-scope="server"][data-notification-field="directMessages"] button'
      ) as HTMLButtonElement;

    button().click();
    await refreshRegisteredServerQueries('test-server');
    await vi.waitFor(() => expect(button()).not.toBeNull());
    button().click();
    expect(mocks.update).toHaveBeenCalledTimes(2);

    oldSave.resolve(policy({ kind: 'server' }));
    await oldSave.promise;
    expect(button().getAttribute('aria-disabled')).toBe('true');
    newSave.resolve(policy({ kind: 'server' }));
  });
});
