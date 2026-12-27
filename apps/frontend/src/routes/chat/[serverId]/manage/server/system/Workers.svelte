<!--
@component

Workers section of the System page: the durable workers that perform
reliable effects, and the asset cleanup worker.
-->
<script lang="ts">
  import AssetCleanupPanel from './AssetCleanupPanel.svelte';
  import DurableWorkersPanel from './DurableWorkersPanel.svelte';
  import { useSystem } from './systemContext';

  import { m } from '$lib/i18n/messages';
  import { DetailItem, DetailList, Hint } from '$lib/ui';
  import { formatNumber } from '$lib/components/admin';
  const system = useSystem();
  const active = $derived(
    system.info.durableWorkers.filter(
      (worker) => worker.health !== 'inactive' && worker.health !== 'unavailable'
    )
  );
</script>

{#if system.info.natsAvailable}
  <DurableWorkersPanel workers={system.info.durableWorkers} />
{:else}
  <Hint>{m('admin.system.health.workers')} · {m('admin.system.health.unavailable')}</Hint>
{/if}
<DetailList layout="stacked"
  ><DetailItem label={m('admin.system.pending')}
    >{system.info.natsAvailable && active.length
      ? formatNumber(active.reduce((sum, worker) => sum + BigInt(worker.pendingCount || 0), 0n))
      : '—'}</DetailItem
  >
  <AssetCleanupPanel status={system.info.assetCleanup} />
</DetailList>
