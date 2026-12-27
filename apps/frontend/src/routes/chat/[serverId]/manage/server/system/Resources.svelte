<!-- @component Resource usage and limits. -->
<script lang="ts">
  import { formatBytes, formatNumber } from '$lib/components/admin';
  import { getLocale } from '$lib/i18n/runtime';
  import { Hint } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import JetStreamUsagePanel from './JetStreamUsagePanel.svelte';

  import { useSystem } from './systemContext';

  const system = useSystem();
  const systemInfo = $derived(system.info);

  function streamLabel(name: string) {
    switch (name) {
      case 'OBJ_SERVER_ASSETS':
        return m('admin.system.overview.server_assets');
      case 'OBJ_PROJECTION_SNAPSHOTS':
        return m('admin.system.overview.projection_snapshots');
      case 'EVT':
        return m('admin.system.events');
      default:
        return name;
    }
  }

  const streams = $derived(systemInfo.nats.streams);
  const colors = ['bg-action', 'bg-action/70', 'bg-action/45', 'bg-action/25'];
  const storage = $derived.by(() => {
    if (!systemInfo.natsAvailable) return [];
    const ranked = streams.filter((stream) => stream.bytes > 0).sort((a, b) => b.bytes - a.bytes);
    const total = ranked.reduce((sum, stream) => sum + stream.bytes, 0);
    const groups = ranked
      .slice(0, 3)
      .map(({ name, bytes }) => ({ name: streamLabel(name), bytes }));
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

{#if storage.length}
  <div aria-hidden="true" class="flex h-4 gap-px overflow-hidden rounded-full">
    {#each storage as group, i (i)}
      <span class={colors[i]} style:flex-grow={group.bytes}></span>
    {/each}
  </div>
  <ul class="grid grid-cols-[auto_minmax(0,1fr)_auto_auto] gap-x-3 gap-y-2">
    {#each storage as group, i (i)}
      <li class="col-span-full grid grid-cols-subgrid items-baseline text-sm">
        <span aria-hidden="true" class={['size-2.5 shrink-0 self-center rounded-full', colors[i]]}
        ></span>

        <bdi class="font-medium wrap-anywhere">{group.name}</bdi>

        <bdi class="text-end tabular-nums" dir="ltr">{formatBytes(group.bytes)}</bdi>
        <bdi class="text-end text-muted tabular-nums">{group.share}</bdi>
      </li>
    {/each}
  </ul>
{:else if !systemInfo.natsAvailable}<Hint>{m('admin.system.health.unavailable')}</Hint>{:else}<span
    >{m('admin.system.streams')} · {formatNumber(streams.length)}</span
  >
{/if}

<JetStreamUsagePanel
  account={systemInfo.account}
  accountAvailable={systemInfo.accountAvailable}
  nats={systemInfo.nats}
  natsAvailable={systemInfo.natsAvailable}
/>
