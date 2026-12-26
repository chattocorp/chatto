<!--
@component

Streams section of the System page: the JetStream streams and their
consumers, with consumer backlog and acknowledgement state.
-->
<script lang="ts">
  import { formatBytes, formatNumber } from '$lib/components/admin';
  import { DataTable, Hint, Panel, Pill } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { useSystem } from '../systemContext';

  import SystemMetrics from '../SystemMetrics.svelte';
  import MetricBar from '../MetricBar.svelte';
  import SortHeading from '../SortHeading.svelte';
  import { TableSort } from '../tableSort.svelte';

  const system = useSystem();
  const streamSort = new TableSort<'name' | 'bytes' | 'messages' | 'consumerCount' | 'replicas'>(
    'bytes'
  );
  const consumerSort = new TableSort<'name' | 'pending' | 'ackPending' | 'redelivered'>('pending');
  const streams = $derived(streamSort.rows(system.info.nats.streams));
  const consumers = $derived(consumerSort.rows(system.info.nats.consumers));

  function consumerFilters(consumer: {
    filterSubject: string;
    filterSubjects: string[];
  }): string[] {
    if (consumer.filterSubjects.length > 0) return consumer.filterSubjects;
    if (consumer.filterSubject) return [consumer.filterSubject];
    return [m('admin.system.all_subjects')];
  }
</script>

{#if system.info.natsAvailable}
  <SystemMetrics
    metrics={[
      { key: 'bytes', label: m('admin.system.overview.stored_data'), icon: 'icon-[uil--database]' },
      { key: 'messages', label: m('admin.system.messages'), icon: 'icon-[uil--envelope]' },
      { key: 'pending', label: m('admin.system.pending'), icon: 'icon-[uil--clock]' }
    ]}
  />
  <Panel title={m('admin.system.streams')} icon="iconify icon-[uil--exchange]" noPadding>
    <DataTable
      label={m('admin.system.streams')}
      items={streams}
      getKey={(stream) => stream.name}
      columns={6}
      emptyMessage={m('admin.system.no_streams')}
    >
      {#snippet header()}
        <SortHeading label={m('admin.system.stream')} field="name" sort={streamSort} />
        <th class="table-header-cell">{m('admin.system.storage')}</th>
        <SortHeading label={m('admin.system.messages')} field="messages" sort={streamSort} />
        <SortHeading label={m('admin.system.bytes')} field="bytes" sort={streamSort} />
        <SortHeading label={m('admin.system.consumers')} field="consumerCount" sort={streamSort} />
        <SortHeading label={m('admin.system.replicas')} field="replicas" sort={streamSort} />
      {/snippet}
      {#snippet row(stream)}
        <td class="px-4 py-3 align-top">
          <details>
            <summary class="cursor-pointer font-medium wrap-anywhere text-action"
              ><bdi>{stream.name}</bdi></summary
            >
            {#if stream.description}<p class="mt-2 text-sm text-muted">{stream.description}</p>{/if}
            <div class="mt-2 text-xs text-muted">{m('admin.system.consumers')}</div>
            <ul class="mt-1 grid min-w-48 gap-2">
              {#each consumers.filter((consumer) => consumer.stream === stream.name) as consumer (consumer.name)}
                <li class="grid grid-cols-[minmax(0,1fr)_auto] items-start gap-2 text-sm">
                  <bdi class="wrap-anywhere">{consumer.name}</bdi><span class="text-muted"
                    >{m('admin.system.pending')} · {formatNumber(consumer.pending)}</span
                  >
                </li>
              {:else}
                <li class="text-sm text-muted">{m('admin.system.no_consumers')}</li>
              {/each}
            </ul>
          </details>
        </td>
        <td class="px-4 py-3 align-top">{stream.storage}</td>
        <td class="px-4 py-3 align-top font-mono text-sm">{formatNumber(stream.messages)}</td>
        <td class="px-4 py-3 align-top font-mono text-sm whitespace-nowrap"
          >{formatBytes(stream.bytes)}<MetricBar
            value={stream.bytes}
            total={system.info.nats.totalBytes}
          /></td
        >
        <td class="px-4 py-3 align-top font-mono text-sm">{formatNumber(stream.consumerCount)}</td>
        <td class="px-4 py-3 align-top">
          <div class="font-mono text-sm">{formatNumber(stream.replicas)}</div>
          {#if stream.clusterLeader}
            <div class="text-xs text-muted">{stream.clusterLeader}</div>
          {/if}
        </td>
      {/snippet}
    </DataTable>
  </Panel>

  <Panel title={m('admin.system.consumers')} icon="iconify icon-[uil--users-alt]" noPadding>
    <DataTable
      label={m('admin.system.consumers')}
      items={consumers}
      getKey={(consumer) => JSON.stringify([consumer.stream, consumer.name])}
      columns={7}
      emptyMessage={m('admin.system.no_consumers')}
    >
      {#snippet header()}
        <SortHeading label={m('admin.system.consumer')} field="name" sort={consumerSort} />
        <th class="table-header-cell">{m('admin.system.mode')}</th>
        <th class="table-header-cell">{m('admin.system.filters')}</th>
        <SortHeading label={m('admin.system.pending')} field="pending" sort={consumerSort} />
        <SortHeading label={m('admin.system.ack_pending')} field="ackPending" sort={consumerSort} />
        <SortHeading
          label={m('admin.system.redelivered')}
          field="redelivered"
          sort={consumerSort}
        />
        <th class="table-header-cell">{m('admin.system.acked_through')}</th>
      {/snippet}
      {#snippet row(consumer)}
        <td class="px-4 py-3">
          <div class="font-medium">{consumer.name}</div>
          <div class="font-mono text-xs text-muted">{consumer.stream}</div>
          {#if consumer.durable}
            <div class="text-xs text-muted">
              {m('admin.system.durable', { name: consumer.durable })}
            </div>
          {/if}
        </td>
        <td class="px-4 py-3">
          <div class="flex flex-wrap gap-1">
            <Pill tone={consumer.pullBased ? 'neutral' : 'muted'}>
              {consumer.pullBased ? m('admin.system.pull') : m('admin.system.push')}
            </Pill>
            {#if !consumer.pullBased}
              <Pill tone={consumer.pushBound ? 'success' : 'danger'}>
                {consumer.pushBound ? m('admin.system.bound') : m('admin.system.unbound')}
              </Pill>
            {/if}
          </div>
          <div class="mt-1 text-xs text-muted">{consumer.ackPolicy}</div>
        </td>
        <td class="px-4 py-3">
          <div class="flex min-w-32 flex-wrap gap-1">
            {#each consumerFilters(consumer) as filter (filter)}
              <span
                class="rounded border border-border px-1.5 py-0.5 font-mono text-[11px] text-muted"
              >
                {filter}
              </span>
            {/each}
          </div>
        </td>
        <td class="px-4 py-3">
          <span class={[consumer.pending > 0 ? 'font-semibold text-action' : '']}>
            {formatNumber(consumer.pending)}
          </span><MetricBar
            value={consumer.pending}
            total={system.info.nats.totalConsumerPending}
          />
        </td>
        <td class="px-4 py-3">
          <span class={[consumer.ackPending > 0 ? 'font-semibold text-action' : '']}>
            {formatNumber(consumer.ackPending)}
          </span>
        </td>
        <td class="px-4 py-3 font-mono text-sm">{formatNumber(consumer.redelivered)}</td>
        <td class="px-4 py-3 whitespace-nowrap">
          <div class="font-mono text-sm">
            {m('admin.system.ack_floor_stream', {
              sequence: consumer.ackFloorStreamSequence
            })}
          </div>
          <div class="font-mono text-xs text-muted">
            {m('admin.system.ack_floor_consumer', {
              sequence: consumer.ackFloorConsumerSequence
            })}
          </div>
        </td>
      {/snippet}
    </DataTable>
  </Panel>
{:else}
  <Hint>{m('admin.system.jetstream_unavailable')}</Hint>
{/if}
