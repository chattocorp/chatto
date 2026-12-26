<!--
@component

Workers section of the System page: the durable workers that perform
reliable effects, and the asset cleanup worker.
-->
<script lang="ts">
  import AssetCleanupPanel from '../AssetCleanupPanel.svelte';
  import DurableWorkersPanel from '../DurableWorkersPanel.svelte';
  import { useSystem } from '../systemContext';

  import { m } from '$lib/i18n/messages';
  import { Hint } from '$lib/ui';
  const system = useSystem();
</script>

{#if system.info.natsAvailable}
  <DurableWorkersPanel workers={system.info.durableWorkers} />
{:else}
  <Hint>{m('admin.system.health.workers')} · {m('admin.system.health.unavailable')}</Hint>
{/if}
<AssetCleanupPanel status={system.info.assetCleanup} />
