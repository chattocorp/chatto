<!-- @component Story-only screen around the real system status page. -->
<script lang="ts">
  import { AdminDiagnosticsService } from '@chatto/api-types/admin/v1/diagnostics_connect';
  import {
    AdminAssetCleanupHealth,
    AdminDurableWorkerHealth,
    AdminLiveKitConnectionState
  } from '@chatto/api-types/admin/v1/diagnostics_pb';
  import type { FakeServerRoutes } from '@chatto/client/testing/fakeServerConfig';
  import SystemPage from '../../routes/chat/[serverId]/manage/server/system/+page.svelte';
  import SystemLayout from '../../routes/chat/[serverId]/manage/server/system/+layout.svelte';
  import { ownerPermissions } from './fixtures';
  import ServerScreen from './ServerScreen.svelte';

  import Resources from '../../routes/chat/[serverId]/manage/server/system/resources/+page.svelte';
  import Diagnostics from '../../routes/chat/[serverId]/manage/server/system/diagnostics/+page.svelte';
  let { section = 'overview' }: { section?: 'overview' | 'resources' | 'diagnostics' } = $props();

  const MiB = 1024 ** 2;
  const routes: FakeServerRoutes = (router) =>
    router.service(AdminDiagnosticsService, {
      getSystemInfo: () => ({
        systemInfo: {
          connection: {
            connected: true,
            serverId: 'NATS1',
            serverName: 'nats-1',
            version: '2.12.0',
            maxPayload: BigInt(MiB),
            rtt: '1ms'
          },
          account: {
            memory: BigInt(256 * MiB),
            memoryUsed: BigInt(18 * MiB),
            storage: BigInt(10_240 * MiB),
            storageUsed: BigInt(96 * MiB),
            streams: 20,
            streamsUsed: 6,
            consumers: 100,
            consumersUsed: 14
          },
          stats: { userCount: 27, channelRoomCount: 7, dmRoomCount: 12 },
          nats: {
            totalMessages: 48_210n,
            totalBytes: BigInt(96 * MiB),
            streams: [
              {
                name: 'EVT',
                subjects: ['evt.>'],
                storage: 'file',
                messages: 41_900n,
                bytes: BigInt(72 * MiB),
                firstSequence: '1',
                lastSequence: '41900',
                consumerCount: 9,
                replicas: 1
              }
            ]
          }
        },
        projections: ['rooms', 'users', 'messages'].map((name) => ({
          key: name,
          name,
          started: true,
          lastAppliedSequence: '41900',
          matchingStreamSequence: '41900',
          streamLastSequence: '41900'
        })),
        assetCleanup: { health: AdminAssetCleanupHealth.HEALTHY },
        durableWorkers: [{ key: 'jobs', health: AdminDurableWorkerHealth.HEALTHY }],
        livekit: {
          enabled: true,
          configured: true,
          connectionState: AdminLiveKitConnectionState.OK
        }
      })
    });
</script>

<ServerScreen name="system" scope={{ routes, permissions: ownerPermissions }}>
  <SystemLayout>
    {#if section === 'resources'}<Resources />{:else if section === 'diagnostics'}<Diagnostics
      />{:else}<SystemPage />{/if}
  </SystemLayout>
</ServerScreen>
