<!-- @component Resource usage, limits and trends. -->
<script lang="ts">
  import { formatBytes } from '$lib/components/admin';
  import { getLocale } from '$lib/i18n/runtime';
  import { Panel } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import SystemMetrics from '../SystemMetrics.svelte';
  import JetStreamUsagePanel from '../JetStreamUsagePanel.svelte';

  import { useSystem } from '../systemContext';

  const system = useSystem();
  const systemInfo = $derived(system.info);

  const streams = $derived(systemInfo.nats.streams);
  const colors = ['bg-action', 'bg-action/70', 'bg-action/45', 'bg-action/25'];
  const storage = $derived.by(() => {
    if (!systemInfo.natsAvailable) return [];
    const ranked = streams.filter((stream) => stream.bytes > 0).sort((a, b) => b.bytes - a.bytes);
    const total = ranked.reduce((sum, stream) => sum + stream.bytes, 0);
    const groups = ranked.slice(0, 3).map(({ name, bytes }) => ({ name, bytes }));
    if (ranked.length > 3) {
      groups.push({
        name: m('admin.system.overview.other_streams'),
        bytes: ranked.slice(3).reduce((sum, stream) => sum + stream.bytes, 0)
      });
    }
    const percent = new Intl.NumberFormat(getLocale(), {
      style: 'percent',
      maximumFractionDigits: 1
    });
    return groups.map((group) => ({ ...group, share: percent.format(group.bytes / total) }));
  });
</script>

<SystemMetrics
  metrics={[
    { key: 'bytes', label: m('admin.system.overview.stored_data'), icon: 'icon-[uil--database]' },
    { key: 'memory', label: m('admin.system.projection_memory'), icon: 'icon-[uil--layers]' },
    {
      key: 'workerPending',
      label: m('admin.system.health.workers') + ' · ' + m('admin.system.pending'),
      icon: 'icon-[uil--clock]'
    }
  ]}
/>
{#if storage.length}
  <Panel title={m('admin.system.overview.storage_by_stream')} icon="iconify icon-[uil--database]">
    <div aria-hidden="true" class="flex h-4 gap-px overflow-hidden rounded-full">
      {#each storage as group, i (i)}
        <span class={colors[i]} style:flex-grow={group.bytes}></span>
      {/each}
    </div>
    <ul class="mt-4 grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
      {#each storage as group, i (i)}
        <li class="flex items-start gap-2 text-sm">
          <span aria-hidden="true" class={['mt-1 size-2.5 shrink-0 rounded-full', colors[i]]}
          ></span>
          <div class="min-w-0">
            <bdi class="font-medium wrap-anywhere">{group.name}</bdi>
            <div class="tabular-nums">
              <bdi dir="ltr">{formatBytes(group.bytes)}</bdi>
              <span class="text-muted">· <bdi>{group.share}</bdi></span>
            </div>
          </div>
        </li>
      {/each}
    </ul>
  </Panel>
{/if}

<JetStreamUsagePanel
  account={systemInfo.account}
  accountAvailable={systemInfo.accountAvailable}
  nats={systemInfo.nats}
  natsAvailable={systemInfo.natsAvailable}
/>
