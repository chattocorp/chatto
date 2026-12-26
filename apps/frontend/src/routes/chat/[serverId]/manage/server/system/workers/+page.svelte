<!--
@component

Workers section of the System page: the durable workers that perform
reliable effects, and the asset cleanup worker.
-->
<script lang="ts">
  import AssetCleanupPanel from '../AssetCleanupPanel.svelte';
  import DurableWorkersPanel from '../DurableWorkersPanel.svelte';
  import { useSystem } from '../systemContext';

  import SystemMetrics from '../SystemMetrics.svelte';
  import { m } from '$lib/i18n/messages';
  import { Hint } from '$lib/ui';
  const system = useSystem();
</script>

{#if system.info.natsAvailable}
  {#if system.info.durableWorkers.length}
    <SystemMetrics
      metrics={[
        { key: 'workerPending', label: m('admin.system.pending'), icon: 'icon-[uil--clock]' },
        { key: 'workerAck', label: m('admin.system.ack_pending'), icon: 'icon-[uil--hourglass]' },
        {
          key: 'workerRedelivered',
          label: m('admin.system.redelivered'),
          icon: 'icon-[uil--redo] rtl:-scale-x-100'
        }
      ]}
    />
  {/if}
  <DurableWorkersPanel workers={system.info.durableWorkers} />
{:else}
  <Hint>{m('admin.system.jetstream_unavailable')}</Hint>
{/if}
<AssetCleanupPanel status={system.info.assetCleanup} />
