<!--
@component

Overview section of the System page: the health summary, server counts,
JetStream account usage, and the broker connection. Each health check links
to the section that shows its details.
-->
<script lang="ts">
  import { formatBytes, formatNumber } from '$lib/components/admin';
  import { resolve } from '$app/paths';
  import { getLocale } from '$lib/i18n/runtime';
  import { serverIdToSegment } from '$lib/navigation';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { systemSectionRoutes } from './systemSections';
  import { Panel, StatCard } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import BrokerPanel from './BrokerPanel.svelte';
  import JetStreamUsagePanel from './JetStreamUsagePanel.svelte';
  import SystemHealthPanel from './SystemHealthPanel.svelte';
  import { useSystem } from './systemContext';

  const system = useSystem();
  const systemInfo = $derived(system.info);

  const streams = $derived(systemInfo.nats.streams);
  /** Chatto's event log; other streams hold derived or bounded data. */
  const eventStream = $derived(streams.find((stream) => stream.name === 'EVT') ?? null);
  const averageEventBytes = $derived(
    eventStream && eventStream.messages > 0 ? eventStream.bytes / eventStream.messages : 0
  );
  const serverSegment = serverIdToSegment(useServerScope().serverId);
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

<SystemHealthPanel />

{#if systemInfo.statsAvailable || systemInfo.natsAvailable}
  <div class="grid grid-cols-2 gap-4 xl:grid-cols-4">
    {#if systemInfo.statsAvailable}
      <StatCard
        value={formatNumber(systemInfo.stats.userCount)}
        label={m('admin.system.overview.users')}
        icon="iconify icon-[uil--users-alt]"
      />
      <StatCard
        value={formatNumber(systemInfo.stats.channelRoomCount)}
        label={m('admin.system.overview.rooms')}
        icon="iconify icon-[uil--comments]"
        subtitle={m('admin.system.overview.direct_messages_count', {
          count: systemInfo.stats.dmRoomCount
        })}
      />
    {/if}
    {#if systemInfo.natsAvailable}
      <StatCard
        value={formatNumber(eventStream?.messages ?? 0)}
        label={m('admin.system.overview.events')}
        icon="iconify icon-[uil--history]"
        subtitle={m('admin.system.average_message_size', {
          size: formatBytes(averageEventBytes)
        })}
      />
      <StatCard
        value={formatBytes(systemInfo.nats.totalBytes)}
        label={m('admin.system.overview.stored_data')}
        icon="iconify icon-[uil--database]"
        subtitle={m('admin.system.overview.stored_data_subtitle_count', {
          count: streams.length
        })}
      />
    {/if}
  </div>
{/if}

{#if storage.length}
  <Panel title={m('admin.system.overview.storage_by_stream')} icon="iconify icon-[uil--database]">
    {#snippet actions()}
      <a
        class="inline-flex items-center gap-1 link"
        href={resolve(systemSectionRoutes.streams, { serverId: serverSegment })}
        >{m('admin.system.tabs.streams')}
        <span aria-hidden="true" class="iconify icon-[uil--arrow-right] rtl:-scale-x-100"></span></a
      >
    {/snippet}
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

<div class="grid items-start gap-6 lg:grid-cols-2">
  <JetStreamUsagePanel
    account={systemInfo.account}
    accountAvailable={systemInfo.accountAvailable}
    nats={systemInfo.nats}
    natsAvailable={systemInfo.natsAvailable}
  />
  <BrokerPanel connection={systemInfo.connection} />
</div>
