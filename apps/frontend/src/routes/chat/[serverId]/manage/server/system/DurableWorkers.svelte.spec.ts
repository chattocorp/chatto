import { beforeAll } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';

// Standalone management components do not run the route catalog loader.
beforeAll(() => loadLocaleMessages('en-GB'));

import { render } from 'vitest-browser-svelte';
import { describe, expect, it } from 'vitest';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import DurableWorkers from './DurableWorkers.svelte';

describe('DurableWorkers', () => {
  it('shows broker-derived worker health and updates large counts with the app locale', async () => {
    const { container } = await render(DurableWorkers, {
      props: {
        workers: [
          {
            key: 'user_key_shredding',
            health: 'working',
            pendingCount: '9007199254740993',
            ackPendingCount: '1',
            waitingCount: '1',
            redeliveredCount: '3',
            lastDeliveredSequence: '44',
            ackFloorSequence: '41'
          }
        ]
      }
    });

    expect(container.textContent).toContain('In progress');
    expect(container.textContent).toContain('user_key_shredding');
    const pending = container.querySelector<HTMLElement>('bdi[dir=ltr]')!;
    await expect.element(pending).toMatchTextContent('9,007,199,254,740,993');
    try {
      setReactiveLocale('de-DE');
      await expect.element(pending).toMatchTextContent('9.007.199.254.740.993');
    } finally {
      setReactiveLocale('en-GB');
    }
  });

  it('ranks adjacent queue sizes above the safe integer range exactly', async () => {
    const { container } = await render(DurableWorkers, {
      props: {
        workers: ['9007199254740992', '9007199254740993'].map((pendingCount, i) => ({
          key: i ? 'larger' : 'smaller',
          health: 'working' as const,
          pendingCount,
          ackPendingCount: '0',
          waitingCount: '0',
          redeliveredCount: '0',
          lastDeliveredSequence: '0',
          ackFloorSequence: '0'
        }))
      }
    });
    expect(container.querySelector('article')?.textContent).toContain('larger');
  });

  it('names the job pools without repeating broker keys', async () => {
    const { container } = await render(DurableWorkers, {
      props: {
        workers: ['webhook_jobs', 'media_jobs', 'notification_alert_jobs', 'future_type_jobs'].map(
          (key) => ({
            key,
            health: 'working' as const,
            pendingCount: '1',
            ackPendingCount: '0',
            waitingCount: '1',
            redeliveredCount: '0',
            lastDeliveredSequence: '0',
            ackFloorSequence: '0'
          })
        )
      }
    });
    expect(container.textContent).toContain('Webhook delivery');
    expect(container.textContent).not.toContain('webhook_jobs');
    expect(container.textContent).toContain('Media processing');
    expect(container.textContent).not.toContain('media_jobs');
    expect(container.textContent).toContain('Notification alert');
    expect(container.textContent).not.toContain('notification_alert_jobs');
    // A job type that this client does not know shows only its key.
    expect(container.textContent).toContain('future_type_jobs');
  });

  it.each([true, false])(
    'excludes disabled workers from the idle count (enabled pools: %s)',
    async (enabled) => {
      const worker = {
        health: 'healthy' as const,
        pendingCount: '0',
        ackPendingCount: '0',
        waitingCount: '1',
        redeliveredCount: '0',
        lastDeliveredSequence: '0',
        ackFloorSequence: '0'
      };
      const { container } = await render(DurableWorkers, {
        props: {
          workers: [
            { ...worker, key: 'media_jobs', health: 'inactive' },
            ...(enabled
              ? ['effect_handoff', 'cleanup_jobs'].map((key) => ({ ...worker, key }))
              : [])
          ]
        }
      });
      expect(container.textContent?.trim()).toBe(enabled ? '' : 'Inactive');
      expect(container.textContent).not.toContain('Media processing');
      expect(container.querySelector('article')).toBeNull();
    }
  );

  it('explains when an older server reports no worker diagnostics', async () => {
    const { container } = await render(DurableWorkers, { props: { workers: [] } });
    expect(container.textContent).toContain('No background workers are reported.');
  });

  it('labels ambiguous handler liveness as unconfirmed', async () => {
    const { container } = await render(DurableWorkers, {
      props: {
        workers: [
          {
            key: 'asset_cleanup',
            health: 'unconfirmed',
            pendingCount: '0',
            ackPendingCount: '1',
            waitingCount: '0',
            redeliveredCount: '1',
            lastDeliveredSequence: '44',
            ackFloorSequence: '43'
          }
        ]
      }
    });

    expect(container.textContent).toContain('Unconfirmed');
  });
});
