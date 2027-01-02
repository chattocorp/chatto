import { beforeAll } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';

// Standalone management components do not run the route catalog loader.
beforeAll(() => loadLocaleMessages('en-GB'));

import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';
import type { AdminAssetCleanupStatus } from '$lib/api/adminDiagnostics';
import AssetCleanup from './AssetCleanup.svelte';

function status(overrides: Partial<AdminAssetCleanupStatus> = {}): AdminAssetCleanupStatus {
  return {
    available: true,
    health: 'healthy',
    pendingCount: 0,
    oldestPendingAt: null,
    passInProgress: false,
    lastPassAt: new Date('2026-07-10T11:00:00Z'),
    lastSuccessfulPassAt: new Date('2026-07-10T11:00:00Z'),
    updatedAt: new Date('2026-07-10T11:00:05Z'),
    lastPassFailed: false,
    lastInspectedSequence: '44',
    latestDeletionSequence: '44',
    ...overrides
  };
}

describe('AssetCleanup', () => {
  it('shows healthy cleanup without pending retries', async () => {
    const { container } = await render(AssetCleanup, { props: { status: status() } });

    expect(container.textContent).toContain('Asset cleanup');
    expect(container.textContent).toContain('Healthy');
    expect(container.textContent).toContain('All known physical deletion work is complete.');
  });

  it('shows the retry backlog', async () => {
    const { container } = await render(AssetCleanup, {
      props: {
        status: status({
          health: 'retrying',
          pendingCount: 2,
          oldestPendingAt: new Date('2026-07-10T10:00:00Z'),
          lastPassFailed: true,
          lastInspectedSequence: '41'
        })
      }
    });

    expect(container.textContent).toContain('Retrying');
    expect(container.textContent).toContain('One or more deletions will be retried automatically.');
    expect(container.textContent).toContain('2');
  });

  it('shows unavailable state for an older server without diagnostics', async () => {
    const { container } = await render(AssetCleanup, {
      props: { status: status({ available: false, health: 'unavailable', lastPassAt: null }) }
    });

    expect(container.textContent).toContain('Unavailable');
    expect(container.textContent).toContain(
      'Cleanup health is not reported by this server version.'
    );
    expect(container.textContent).not.toContain('Never');
    expect(container.textContent).not.toContain('None');
  });

  it('shows a stalled worker as an operational failure without inventing pass data', async () => {
    const { container } = await render(AssetCleanup, {
      props: { status: status({ health: 'stalled', lastPassFailed: true }) }
    });

    expect(container.textContent).toContain('Stalled');
    expect(container.textContent).not.toContain('Last pass');
    expect(container.textContent).not.toContain('Never');
  });
});
