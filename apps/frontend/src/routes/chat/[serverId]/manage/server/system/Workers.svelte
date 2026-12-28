<!--
@component

Workers section of the System page: the durable workers that perform
reliable effects, and the asset cleanup worker.
-->
<script lang="ts">
  import AssetCleanup from './AssetCleanup.svelte';
  import DurableWorkers from './DurableWorkers.svelte';
  import type { AdminSystemInfo } from '$lib/api/adminDiagnostics';

  import { pendingWork } from './systemHealth';
  import { m } from '$lib/i18n/messages';
  import { DetailItem, DetailList, Hint } from '$lib/ui';
  import { formatNumber } from '$lib/components/admin';
  let { info }: { info: AdminSystemInfo } = $props();
  const pending = $derived(info.natsAvailable ? pendingWork(info.durableWorkers) : null);
</script>

{#if info.natsAvailable}
  <DurableWorkers workers={info.durableWorkers} />
{:else}
  <Hint>{m('admin.system.health.workers')} · {m('admin.system.health.unavailable')}</Hint>
{/if}
<DetailList layout="stacked"
  ><DetailItem label={m('admin.system.pending')}
    >{pending === null ? '—' : formatNumber(pending)}</DetailItem
  >
  <AssetCleanup status={info.assetCleanup} />
</DetailList>
