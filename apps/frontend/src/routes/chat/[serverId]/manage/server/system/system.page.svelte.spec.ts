import { Code, ConnectError } from '@connectrpc/connect';
import { beforeAll } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';

// Standalone management components do not run the route catalog loader.
beforeAll(() => loadLocaleMessages('en-GB'));

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { flushSync } from 'svelte';
import { queryClient } from '$lib/query/client';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';
import { removeRegisteredAdminQueries } from '$lib/query/cacheRegistry';
import SystemTestHarness from './SystemTestHarness.svelte';
import type { SystemSection } from './systemSections';

const mocks = vi.hoisted(() => ({
  getAdminSystemInfo: vi.fn()
}));

let routeId = '/chat/[serverId]/manage/server/system';

vi.mock('$app/state', () => ({
  page: {
    get params() {
      return { serverId: 'origin' };
    },
    get route() {
      return { id: routeId };
    }
  }
}));

// Page titles are tested separately from this page's partial route/server fixtures.
vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Chatto' }));

vi.mock(
  '$lib/state/server/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

let server: TestServerScope;

vi.mock('$lib/api/adminDiagnostics', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/adminDiagnostics')>(
    '$lib/api/adminDiagnostics'
  );
  return {
    ...actual,
    getAdminSystemInfo: mocks.getAdminSystemInfo
  };
});

const systemInfo = {
  connection: {
    connected: true,
    serverId: 'nats-1',
    serverName: 'test-server',
    version: '2.11.0',
    maxPayload: 1024,
    rtt: '1ms'
  },
  account: {
    memory: 1000,
    memoryUsed: 100,
    storage: 2000,
    storageUsed: 200,
    streams: 10,
    streamsUsed: 2,
    consumers: 20,
    consumersUsed: 3
  },
  accountAvailable: true,
  nats: {
    totalMessages: 10,
    totalBytes: 1000,
    totalConsumerPending: 0,
    totalAckPending: 0,
    streams: [],
    consumers: []
  },
  natsAvailable: true,
  stats: {
    userCount: 4,
    channelRoomCount: 2,
    dmRoomCount: 1
  },
  statsAvailable: true,
  projections: [],
  projectionsAvailable: true,
  assetCleanup: {
    available: false,
    health: 'unavailable',
    pendingCount: 0,
    oldestPendingAt: null,
    passInProgress: false,
    lastPassAt: null,
    lastSuccessfulPassAt: null,
    updatedAt: null,
    lastPassFailed: false,
    lastInspectedSequence: '0',
    latestDeletionSequence: '0'
  },
  durableWorkers: [],
  livekit: {
    connectionState: 'not_configured',
    connectionError: '',
    enabled: false,
    configured: false,
    url: '',
    apiKey: '',
    separateWebhookKey: false,
    webhookUrl: '',
    insecureUrl: false,
    lastWebhookAt: null as Date | null,
    lastRejectedWebhookAt: null as Date | null
  }
};

async function settle() {
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
  flushSync();
}

const routeIds: Record<SystemSection, string> = {
  overview: '/chat/[serverId]/manage/server/system',
  resources: '/chat/[serverId]/manage/server/system/resources',
  diagnostics: '/chat/[serverId]/manage/server/system/diagnostics',
  projections: '/chat/[serverId]/manage/server/system/projections',
  workers: '/chat/[serverId]/manage/server/system/workers',
  livekit: '/chat/[serverId]/manage/server/system/livekit'
};

function renderSection(section: SystemSection = 'overview') {
  routeId = routeIds[section];
  return render(SystemTestHarness, { props: { section } });
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

describe('server admin system diagnostics', () => {
  beforeEach(() => {
    queryClient.clear();
    server = createTestServerScope({ serverId: 'origin' });
    mocks.getAdminSystemInfo.mockReset();
    mocks.getAdminSystemInfo.mockResolvedValue(systemInfo);
  });

  afterEach(() => queryClient.clear());

  it('passes query cancellation through and reuses a fresh cached snapshot', async () => {
    const first = renderSection('diagnostics');
    await settle();

    expect(mocks.getAdminSystemInfo).toHaveBeenCalledWith(
      server.scope.connection.apiConfig,
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    );
    expect(first.container.textContent).toContain('test-server');

    first.unmount();
    const second = renderSection('diagnostics');
    await settle();

    expect(second.container.textContent).toContain('test-server');
    expect(mocks.getAdminSystemInfo).toHaveBeenCalledOnce();
  });

  it('clears and refetches a still-authorized mounted snapshot after an admin cache purge', async () => {
    const refreshed = deferred<typeof systemInfo>();
    mocks.getAdminSystemInfo
      .mockResolvedValueOnce(systemInfo)
      .mockReturnValueOnce(refreshed.promise);
    const { container } = renderSection('diagnostics');
    await settle();
    expect(container.textContent).toContain('test-server');

    removeRegisteredAdminQueries('origin');
    await vi.waitFor(() => expect(mocks.getAdminSystemInfo).toHaveBeenCalledTimes(2));
    expect(container.textContent).not.toContain('test-server');

    refreshed.resolve({
      ...systemInfo,
      connection: { ...systemInfo.connection, serverName: 'refreshed-server' }
    });
    await vi.waitFor(() => expect(container.textContent).toContain('refreshed-server'));
  });

  it('summarizes health, usage, and server counts at the top', async () => {
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      account: { ...systemInfo.account, storageUsed: 1600 }
    });
    const { container } = renderSection();
    await settle();

    expect(container.textContent).toContain('Needs attention');
    expect(container.textContent).toContain('80% of the nearest limit used');
    expect(container.textContent).toMatch(/Users\s*4/);
    expect(container.textContent).toContain('1 direct message');
    expect(container.querySelector('[role="meter"]')).toBeNull();
    expect(container.querySelector('[data-health="warning"]')?.closest('details')).toBeNull();
  });

  it('ranks nonempty streams by size and combines the remainder', async () => {
    const streams = [50, 200, 0, 100, 50, 600].map((bytes, i) => ({
      name: 'stream-' + i,
      bytes,
      messages: 1
    }));
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      nats: { ...systemInfo.nats, streams }
    });
    const { container } = renderSection('resources');
    await settle();
    expect(container.querySelector('[role="meter"][aria-label="File storage"]')).not.toBeNull();
    await settle();
    expect(container.textContent).toContain('Updated ');
    expect(container.textContent).toMatch(
      /Storage by stream.*stream-5.*60%.*stream-1.*20%.*stream-3.*10%.*Other streams.*100 B.*10%/s
    );
    expect(container.textContent).not.toContain('stream-2');
  });

  it('marks critical checks with an accessible status', async () => {
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      connection: { ...systemInfo.connection, connected: false }
    });
    const { container } = renderSection();
    await settle();

    expect(container.textContent).toContain('Problems found');
    expect(container.textContent).toContain('Not connected to the NATS broker');
    expect(
      container.querySelector('[data-health="critical"] [role="img"]')?.getAttribute('aria-label')
    ).toBe('Problem');
  });

  it('reads a new snapshot when the refresh action is used', async () => {
    const screen = renderSection();
    await settle();
    expect(mocks.getAdminSystemInfo).toHaveBeenCalledOnce();

    await screen.getByRole('button', { name: 'Refresh' }).click();
    await vi.waitFor(() => expect(mocks.getAdminSystemInfo).toHaveBeenCalledTimes(2));
  });

  it('omits stream and consumer records from Diagnostics', async () => {
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      nats: {
        ...systemInfo.nats,
        streams: [{ name: 'EVT', bytes: 800 }],
        consumers: [{ name: 'internal-consumer', stream: 'EVT' }]
      }
    });
    const screen = renderSection('diagnostics');
    await settle();
    expect(screen.container.textContent).not.toMatch(/Streams|EVT|internal-consumer/);
  });

  it('preserves expanded sections during an outage but clears them on access loss', async () => {
    const screen = renderSection('diagnostics');
    await settle();
    const toggle = screen.getByRole('button', { name: 'Broker connection' });
    await toggle.click();
    const refresh = screen.getByRole('button', { name: 'Refresh' });
    mocks.getAdminSystemInfo.mockRejectedValue(new ConnectError('Offline', Code.Unavailable));
    await refresh.click();
    await expect.element(screen.getByText('Network error. Please try again.')).toBeVisible();
    await expect.element(toggle).toHaveAttribute('aria-expanded', 'true');
    await expect.element(screen.getByText('test-server')).toBeVisible();
    expect(screen.container.textContent).toContain('Updated ');
    mocks.getAdminSystemInfo.mockRejectedValue(new ConnectError('Denied', Code.PermissionDenied));
    await refresh.click();
    await expect.element(toggle).not.toBeInTheDocument();
    expect(screen.container.textContent).not.toContain('Updated ');
  });

  it('polls only when enabled and stops when the owner switches it off', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
    try {
      const screen = renderSection();
      await settle();
      const picker = screen.container.querySelector('select')!;
      const choose = (value: string) => {
        picker.value = value;
        picker.dispatchEvent(new Event('change', { bubbles: true }));
        flushSync();
      };
      await vi.advanceTimersByTimeAsync(60_000);
      expect(mocks.getAdminSystemInfo).toHaveBeenCalledOnce();
      choose('15');
      await vi.advanceTimersByTimeAsync(15_000);
      expect(mocks.getAdminSystemInfo).toHaveBeenCalledTimes(2);
      choose('0');
      await vi.advanceTimersByTimeAsync(60_000);
      expect(mocks.getAdminSystemInfo).toHaveBeenCalledTimes(2);
      screen.unmount();
    } finally {
      vi.useRealTimers();
    }
  });

  it('shows trends after refresh and resets them when admin data is purged', async () => {
    const screen = renderSection('resources');
    await settle();
    const history = () => screen.container.querySelectorAll('svg[aria-label^="Recent readings"]');
    expect(history()).toHaveLength(0);
    await expect.element(screen.getByRole('combobox', { name: 'Auto-refresh' })).toHaveValue('0');
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      nats: { ...systemInfo.nats, totalBytes: 42 }
    });
    await screen.getByRole('button', { name: 'Refresh' }).click();
    await vi.waitFor(() => expect(history()).toHaveLength(2));
    expect(history()[0].getAttribute('aria-label')).toContain('→ 42 B');
    removeRegisteredAdminQueries('origin');
    await vi.waitFor(() => expect(mocks.getAdminSystemInfo).toHaveBeenCalledTimes(3));
    await vi.waitFor(() => expect(screen.container.textContent).toContain('42'));
    expect(history()).toHaveLength(0);
  });

  it('shows a failed projection reason without expanding details', async () => {
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      projections: [
        {
          key: 'rooms',
          name: 'Rooms',
          failed: true,
          failedSequence: '42',
          failure: 'Replay failed',
          metrics: [],
          lag: 1,
          estimatedBytes: 12,
          entryCount: 2,
          averageEntryBytes: 6
        }
      ]
    });
    const screen = renderSection('projections');
    await settle();
    expect(screen.container.querySelector('details')).toBeNull();
    await expect.element(screen.getByText(/failed at 42.*Replay failed/)).toBeVisible();
  });

  it('shows stalled projections before large ones and distinguishes ordinary catch-up', async () => {
    const base = {
      started: true,
      metrics: [],
      lag: 3,
      entryCount: 4,
      averageEntryBytes: 1,
      lastAppliedSequence: '1',
      matchingStreamSequence: '4'
    };
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      projections: [
        { ...base, key: 'big', name: 'Big', estimatedBytes: 200, stalled: false },
        {
          ...base,
          key: 'slow',
          name: 'Slow',
          metrics: [
            { name: 'applied_event_ids', value: 1, bytes: 10 },
            { name: 'applied_event_ids', value: 2, bytes: 20 }
          ],
          estimatedBytes: 10,
          stalled: true,
          pendingSeconds: 90
        }
      ]
    });
    const { container } = renderSection('projections');
    await settle();
    const rows = container.querySelectorAll('article');
    expect(rows[0].textContent).toMatch(/Slow.*Stalled.*1m 30s/s);
    expect(rows[1].textContent).toContain('In progress');
    expect(rows[0].textContent).not.toContain('applied_event_ids');
  });

  it('prioritises stalled workers and keeps large queue totals exact', async () => {
    const base = {
      ackPendingCount: '0',
      redeliveredCount: '0',
      ackFloorSequence: '1',
      lastDeliveredSequence: '1'
    };
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      durableWorkers: [
        { ...base, key: 'busy', health: 'working', pendingCount: '9007199254740992' },
        { ...base, key: 'stuck', health: 'stalled', pendingCount: '1' }
      ]
    });
    const { container } = renderSection('workers');
    await settle();
    expect(container.querySelector('article')?.textContent).toContain('stuck');

    expect(container.textContent).toContain('1 worker stalled or missing');
    const resources = renderSection('resources');
    await settle();
    expect(resources.container.textContent).toContain('9,007,199,254,740,993');
  });

  it('keeps unrelated diagnostics visible when JetStream telemetry is unavailable', async () => {
    mocks.getAdminSystemInfo.mockResolvedValue({ ...systemInfo, natsAvailable: false });
    const overview = renderSection();
    await settle();

    expect(overview.container.textContent).toContain('Users');
    expect(overview.container.textContent).toContain(
      'No problems found. Some checks have no data.'
    );
    expect(overview.container.textContent).not.toContain('Stored data');
    expect(overview.container.textContent).not.toContain('Storage by stream');
    overview.unmount();

    const workers = renderSection('workers');
    await settle();
    expect(workers.container.textContent).toContain('Not reported');
    expect(workers.container.textContent).not.toContain('Stream and consumer');
    workers.unmount();

    const projections = renderSection('projections');
    await settle();
    expect(projections.container.textContent).toContain('No projections are registered.');
  });

  it('shows one tab per section and marks the current one', async () => {
    const screen = renderSection('workers');
    await settle();

    const nav = screen.getByRole('navigation', { name: 'System sections' });
    for (const name of ['Overview', 'Resources', 'Diagnostics']) {
      await expect.element(nav.getByRole('link', { name, exact: true })).toBeVisible();
    }
    await expect
      .element(nav.getByRole('link', { name: 'Resources', exact: true }))
      .toHaveAttribute('href', '/chat/-/manage/server/system/resources');
    await expect
      .element(nav.getByRole('link', { name: 'Diagnostics', exact: true }))
      .toHaveAttribute('aria-current', 'page');
    expect(screen.container.textContent).toContain('Background workers');
  });

  it('hides unreported LiveKit and folds the healthy broker until requested', async () => {
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      livekit: { ...systemInfo.livekit, connectionState: 'unavailable' }
    });
    const screen = renderSection('diagnostics');
    await settle();
    expect(screen.container.textContent).not.toContain('LiveKit');
    const broker = screen.getByText('test-server');
    const toggle = screen.getByRole('button', { name: 'Broker connection' });
    await expect.element(toggle).toHaveAttribute('aria-expanded', 'false');
    await toggle.click();
    const workers = screen.getByRole('button', { name: 'Workers' });
    await workers.click();
    await expect.element(workers).toHaveAttribute('aria-expanded', 'true');
    await expect.element(toggle).toHaveAttribute('aria-expanded', 'true');
    await expect.element(broker).toBeVisible();
  });

  it('keeps an open section expanded when telemetry becomes unavailable', async () => {
    mocks.getAdminSystemInfo.mockResolvedValueOnce({
      ...systemInfo,
      durableWorkers: [{ key: 'jobs', health: 'healthy', pendingCount: '0', redeliveredCount: '0' }]
    });
    const screen = renderSection('diagnostics');
    await settle();
    const workers = screen.getByRole('button', { name: 'Workers' });
    await workers.click();
    await expect.element(workers).toHaveAttribute('aria-expanded', 'true');
    mocks.getAdminSystemInfo.mockResolvedValue({ ...systemInfo, natsAvailable: false });
    await screen.getByRole('button', { name: 'Refresh' }).click();
    await vi.waitFor(() =>
      expect(screen.container.textContent).toContain('Background workers · Not reported')
    );
    await expect.element(workers).toHaveAttribute('aria-expanded', 'true');
  });

  it('opens the broker on Diagnostics when a refresh reports a failure', async () => {
    const screen = renderSection('diagnostics');
    await settle();
    const toggle = screen.getByRole('button', { name: 'Broker connection' });
    await expect.element(toggle).toHaveAttribute('aria-expanded', 'false');
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      connection: { ...systemInfo.connection, connected: false }
    });
    await screen.getByRole('button', { name: 'Refresh' }).click();
    await expect.element(toggle).toHaveAttribute('aria-expanded', 'true');
    await expect.element(screen.getByText('test-server')).toBeVisible();
  });

  it('marks the tab of a failing section and links the check to it', async () => {
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      projections: [
        {
          key: 'rooms',
          name: 'rooms',
          subjects: [],
          streamLastSequence: '9',
          metrics: [],
          started: true,
          failed: true,
          failure: 'boom',
          failedSequence: '7',
          lastAppliedSequence: '6',
          matchingStreamSequence: '9',
          lag: 3,
          entryCount: 1,
          estimatedBytes: 10,
          averageEntryBytes: 10,
          startupDurationSeconds: 0.5
        }
      ]
    });
    const screen = renderSection();
    await settle();

    const nav = screen.getByRole('navigation', { name: 'System sections' });
    await expect.element(nav.getByRole('link', { name: 'Diagnostics Problem' })).toBeVisible();
    expect(screen.container.querySelectorAll('[data-tab-status]')).toHaveLength(1);

    const health = screen.container.querySelector('[data-health]');
    expect(health?.getAttribute('data-health')).toBe('critical');
    expect(health?.querySelector('a')?.getAttribute('href')).toBe(
      '/chat/-/manage/server/system/projections'
    );
  });

  it('keeps healthy infrastructure collapsed and missing checks visible', async () => {
    const screen = renderSection();
    await settle();
    expect(
      screen.container.querySelector('[data-health="unknown"]')?.closest('details')
    ).toBeNull();
    expect(screen.container.querySelector('details:not([open]) [data-health="ok"]')).not.toBeNull();
    await screen.getByText(/Details · OK/).click();
    await expect
      .element(screen.getByRole('link', { name: 'Broker connection' }))
      .toHaveAttribute('href', '/chat/-/manage/server/system/diagnostics');
    await expect
      .element(screen.getByRole('link', { name: 'Account limits' }))
      .toHaveAttribute('href', '/chat/-/manage/server/system/resources');
    await expect
      .element(
        screen
          .getByRole('navigation', { name: 'System sections' })
          .getByRole('link', { name: 'Overview', exact: true })
      )
      .toHaveAttribute('aria-current', 'page');
  });

  it('shows a warning dot on the tab of a section with a warning', async () => {
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      account: { ...systemInfo.account, storageUsed: 1600 }
    });
    const screen = renderSection('resources');
    await settle();

    const nav = screen.getByRole('navigation', { name: 'System sections' });
    await expect.element(nav.getByRole('link', { name: 'Resources Warning' })).toBeVisible();
    expect(screen.container.querySelectorAll('[data-tab-status="warning"]')).toHaveLength(1);
  });

  it('marks Diagnostics and shows a hint on a direct visit without LiveKit status', async () => {
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      livekit: { ...systemInfo.livekit, connectionState: 'unavailable' }
    });
    const screen = renderSection('livekit');
    await settle();

    expect(screen.container.textContent).toContain('LiveKit details are not available.');
    expect(screen.container.querySelector('[data-testid="livekit-panel"]')).toBeNull();
    await expect
      .element(
        screen
          .getByRole('navigation', { name: 'System sections' })
          .getByRole('link', { name: 'Diagnostics', exact: true })
      )
      .toHaveAttribute('aria-current', 'page');
  });

  it('shows that LiveKit is not configured without setup details', async () => {
    const overview = renderSection();
    await settle();

    expect(overview.container.querySelectorAll('[data-health]')).toHaveLength(4);
    expect(overview.container.textContent).toContain('Everything is running normally');
    overview.unmount();

    const { container } = renderSection('livekit');
    await settle();
    const panel = container.querySelector('[data-testid="livekit-panel"]');
    expect(panel?.textContent).toContain('Not configured');
    expect(panel?.textContent).not.toContain('Webhook URL');
  });

  it('reports a LiveKit setup problem in the health summary and the LiveKit panel', async () => {
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      livekit: {
        ...systemInfo.livekit,
        connectionState: 'unauthorized',
        connectionError: 'twirp error unauthenticated: invalid token',
        enabled: true,
        configured: true,
        url: 'wss://livekit.example',
        apiKey: 'APIkey123',
        webhookUrl: 'https://chat.example/webhooks/livekit'
      }
    });
    const overview = renderSection();
    await settle();

    expect(overview.container.textContent).toContain('Problems found');
    expect(overview.container.textContent).toContain('LiveKit rejected the API key');
    overview.unmount();

    const { container } = renderSection('livekit');
    await settle();
    const panel = container.querySelector('[data-testid="livekit-panel"]');
    expect(panel?.textContent).toContain('Credentials rejected');
    expect(panel?.textContent).toContain('twirp error unauthenticated: invalid token');
    expect(panel?.textContent).toContain('https://chat.example/webhooks/livekit');
    expect(panel?.querySelector('details')?.open).toBe(true);
    expect(panel?.textContent).toContain('APIkey123');
    expect(panel?.textContent).toContain('has not received a webhook from LiveKit');
  });

  it('marks an unreachable LiveKit URL as a problem even when it also lacks encryption', async () => {
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      livekit: {
        ...systemInfo.livekit,
        configured: true,
        connectionState: 'unreachable',
        insecureUrl: true
      }
    });
    const { container } = renderSection('livekit');
    await settle();
    expect(
      container.querySelector('li [aria-label="Problem"]')?.parentElement?.textContent
    ).toContain('LiveKit URL');
  });

  it('warns about a rejected LiveKit webhook signature', async () => {
    mocks.getAdminSystemInfo.mockResolvedValue({
      ...systemInfo,
      livekit: {
        ...systemInfo.livekit,
        connectionState: 'ok',
        enabled: true,
        configured: true,
        url: 'wss://livekit.example',
        lastWebhookAt: new Date('2026-07-10T11:00:00Z'),
        lastRejectedWebhookAt: new Date('2026-07-10T12:00:00Z')
      }
    });
    const overview = renderSection();
    await settle();

    expect(overview.container.textContent).toContain('Needs attention');
    expect(overview.container.textContent).toContain('LiveKit webhooks rejected');
    overview.unmount();

    const { container } = renderSection('livekit');
    await settle();
    expect(container.textContent).toContain('signature that is not valid');
    expect(
      container.querySelector('li [aria-label="Warning"]')?.parentElement?.textContent
    ).toContain('Webhook signing key');
  });
});
