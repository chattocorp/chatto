<!-- @component Resource usage and limits. -->
<script lang="ts">
  import { formatBytes, formatNumber } from '$lib/components/admin';
  import { getLocale } from '$lib/i18n/runtime';
  import { Panel } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import JetStreamUsagePanel from './JetStreamUsagePanel.svelte';

  import { useSystem } from './systemContext';

  const system = useSystem();
  const systemInfo = $derived(system.info);

  const metrics = $derived.by(() => {
    const { nats, natsAvailable, projections, projectionsAvailable, durableWorkers } = systemInfo;
    const workers = durableWorkers.filter(
      (worker) => worker.health !== 'inactive' && worker.health !== 'unavailable'
    );
    const { stats, statsAvailable } = systemInfo;
    return [
      {
        label: m('admin.system.overview.users'),
        icon: 'icon-[uil--users-alt]',
        value: statsAvailable ? formatNumber(stats.userCount) : '—'
      },
      {
        label: m('admin.system.overview.rooms'),
        icon: 'icon-[uil--comments]',
        value: statsAvailable ? formatNumber(stats.channelRoomCount) : '—',
        note: statsAvailable
          ? m('admin.system.overview.direct_messages_count', { count: stats.dmRoomCount })
          : undefined
      },
      {
        label: m('admin.system.overview.stored_data'),
        icon: 'icon-[uil--database]',
        value: natsAvailable ? formatBytes(nats.totalBytes) : '—'
      },
      {
        label: m('admin.system.projection_memory'),
        icon: 'icon-[uil--layers]',
        value: projectionsAvailable
          ? formatBytes(projections.reduce((sum, p) => sum + p.estimatedBytes, 0))
          : '—'
      },
      {
        label: m('admin.system.health.workers') + ' · ' + m('admin.system.pending'),
        icon: 'icon-[uil--clock]',
        value:
          natsAvailable && workers.length
            ? formatNumber(
                workers.reduce((sum, worker) => sum + BigInt(worker.pendingCount || 0), 0n)
              )
            : '—'
      }
    ];
  });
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

<div class="grid gap-2 sm:grid-cols-2 sm:gap-3 xl:grid-cols-5">
  {#each metrics as card, index (index)}
    <div
      class="min-w-0 panel-shell p-4 max-sm:flex max-sm:flex-wrap max-sm:items-center max-sm:justify-between max-sm:gap-2 max-sm:px-3 max-sm:py-2"
    >
      <div class="flex items-center gap-2 text-sm wrap-anywhere text-muted">
        <span aria-hidden="true" class={['iconify shrink-0 text-lg text-action', card.icon]}
        ></span>{card.label}
      </div>
      <bdi dir="ltr" class="block text-xl font-bold wrap-anywhere tabular-nums sm:mt-2"
        >{card.value}</bdi
      >
      {#if card.note}<span class="text-xs text-muted">{card.note}</span>{/if}
    </div>
  {/each}
</div>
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
