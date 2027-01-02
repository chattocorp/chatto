import { beforeAll } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';

// Standalone management components do not run the route catalog loader.
beforeAll(() => loadLocaleMessages('en-GB'));

import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';
import type { AdminAccountInfo, AdminNatsStats } from '$lib/api/adminDiagnostics';
import JetStreamUsage from './JetStreamUsage.svelte';

const account: AdminAccountInfo = {
  memory: -1,
  memoryUsed: 0,
  storage: 1000,
  storageUsed: 1200,
  streams: -1,
  streamsUsed: 2,
  consumers: -1,
  consumersUsed: 2
};

function stream(name: string, storage: string, replicas: number, bytes = 100) {
  return {
    name,
    description: '',
    subjects: [],
    storage,
    messages: 1,
    bytes,
    firstSequence: '1',
    lastSequence: '1',
    consumerCount: 0,
    replicas,
    clusterLeader: ''
  };
}

function nats(overrides: Partial<AdminNatsStats> = {}): AdminNatsStats {
  return {
    totalMessages: 2,
    totalBytes: 200,
    totalConsumerPending: 0,
    totalAckPending: 0,
    streams: [stream('EVT', 'File', 1), stream('PRESENCE', 'Memory', 1)],
    consumers: [],
    ...overrides
  };
}

function renderUsage(natsStats: AdminNatsStats) {
  return render(JetStreamUsage, {
    props: { account, accountAvailable: true, nats: natsStats, natsAvailable: true }
  });
}

describe('JetStreamUsage', () => {
  it('shows a meter only for limited resources and clamps its value to the limit', async () => {
    const { container } = await renderUsage(nats());
    const meters = container.querySelectorAll('[role="meter"]');

    expect(meters).toHaveLength(1);
    expect(meters[0].getAttribute('aria-label')).toBe('File storage');
    expect(meters[0].getAttribute('aria-valuenow')).toBe('1000');
    expect(container.textContent).not.toContain('no limit');
  });

  it('explains replica copies only when a file stream is replicated', async () => {
    const replicatedMemory = await renderUsage(
      nats({ streams: [stream('EVT', 'File', 1), stream('PRESENCE', 'Memory', 3)] })
    );
    expect(replicatedMemory.container.textContent).not.toContain('copy on each stream replica');
    await replicatedMemory.unmount();

    const replicatedFile = await renderUsage(nats({ streams: [stream('EVT', 'File', 3, 400)] }));
    expect(replicatedFile.container.textContent).toContain(
      'Includes a copy on each stream replica. The file streams hold 400 B of data.'
    );
  });

  it('omits the meters when no limits apply', async () => {
    const { container } = await render(JetStreamUsage, {
      props: {
        account: { ...account, storage: -1 },
        accountAvailable: true,
        nats: nats(),
        natsAvailable: true
      }
    });
    expect(container.textContent?.trim()).toBe('');
  });
});
