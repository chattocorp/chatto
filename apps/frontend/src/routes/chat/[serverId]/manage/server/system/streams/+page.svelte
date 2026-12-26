<!--
@component

Streams section of the System page: the JetStream streams and their
consumers, with consumer backlog and acknowledgement state.
-->
<script lang="ts">
  import { formatBytes, formatNumber } from '$lib/components/admin';
  import { EmptyState, Hint, Panel, Pill } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { useSystem } from '../systemContext';

  import SystemMetrics from '../SystemMetrics.svelte';
  import DiagnosticCard from '../DiagnosticCard.svelte';
  import CardOrder from '../CardOrder.svelte';
  import { CardSort } from '../cardSort.svelte';

  const system = useSystem();
  const streamSort = new CardSort<'name' | 'bytes' | 'messages' | 'consumerCount' | 'replicas'>(
    'bytes'
  );
  const consumerSort = new CardSort<'name' | 'pending' | 'ackPending' | 'redelivered'>('pending');
  const streams = $derived(streamSort.items(system.info.nats.streams));
  const consumers = $derived(consumerSort.items(system.info.nats.consumers));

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
  <Panel title={m('admin.system.streams')} icon="iconify icon-[uil--exchange]">
    <div class="@container">
      {#if streams.length}<CardOrder
          label={m('admin.system.streams')}
          sort={streamSort}
          options={[
            { value: 'name', label: m('admin.system.stream') },
            { value: 'messages', label: m('admin.system.messages') },
            { value: 'bytes', label: m('admin.system.bytes') },
            { value: 'consumerCount', label: m('admin.system.consumers') },
            { value: 'replicas', label: m('admin.system.replicas') }
          ]}
        />{/if}
      <div class="grid items-start gap-4 @2xl:grid-cols-2">
        {#each streams as stream (stream.name)}
          <DiagnosticCard
            name={stream.name}
            metrics={[
              { label: m('admin.system.bytes'), value: formatBytes(stream.bytes) },
              { label: m('admin.system.messages'), value: formatNumber(stream.messages) },
              { label: m('admin.system.consumers'), value: formatNumber(stream.consumerCount) }
            ]}
            bar={{ value: stream.bytes, total: system.info.nats.totalBytes }}
            >{#snippet badge()}<Pill tone="neutral">{stream.storage}</Pill>{/snippet}
            {#snippet summary()}{m('admin.system.replicas')} · {formatNumber(
                stream.replicas
              )}{/snippet}{#if stream.clusterLeader}<bdi>{stream.clusterLeader}</bdi
              >{/if}{#if stream.description}<p class="mt-2 text-sm text-muted">
                {stream.description}
              </p>{/if}
            <div class="mt-2 text-xs text-muted">{m('admin.system.consumers')}</div>
            <ul class="mt-1 grid min-w-0 gap-2">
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
          </DiagnosticCard>
        {:else}
          <div class="col-span-full">
            <EmptyState title={m('admin.system.no_streams')} />
          </div>{/each}
      </div>
    </div>
  </Panel>

  <Panel title={m('admin.system.consumers')} icon="iconify icon-[uil--users-alt]">
    <div class="@container">
      {#if consumers.length}<CardOrder
          label={m('admin.system.consumers')}
          sort={consumerSort}
          options={[
            { value: 'name', label: m('admin.system.consumer') },
            { value: 'pending', label: m('admin.system.pending') },
            { value: 'ackPending', label: m('admin.system.ack_pending') },
            { value: 'redelivered', label: m('admin.system.redelivered') }
          ]}
        />{/if}
      <div class="grid items-start gap-4 @2xl:grid-cols-2">
        {#each consumers as consumer (JSON.stringify([consumer.stream, consumer.name]))}
          <DiagnosticCard
            name={consumer.name}
            metrics={[
              { label: m('admin.system.pending'), value: formatNumber(consumer.pending) },
              { label: m('admin.system.ack_pending'), value: formatNumber(consumer.ackPending) },
              { label: m('admin.system.redelivered'), value: formatNumber(consumer.redelivered) }
            ]}
            bar={{ value: consumer.pending, total: system.info.nats.totalConsumerPending }}
            >{#snippet badge()}<div class="flex flex-wrap gap-1">
                <Pill tone={consumer.pullBased ? 'neutral' : 'muted'}>
                  {consumer.pullBased ? m('admin.system.pull') : m('admin.system.push')}
                </Pill>
                {#if !consumer.pullBased}
                  <Pill tone={consumer.pushBound ? 'success' : 'danger'}>
                    {consumer.pushBound ? m('admin.system.bound') : m('admin.system.unbound')}
                  </Pill>
                {/if}
              </div>
            {/snippet}
            {#snippet summary()}<bdi>{consumer.stream}</bdi>{/snippet}{#if consumer.durable}<div>
                {m('admin.system.durable', { name: consumer.durable })}
              </div>{/if}
            <div>{m('admin.system.mode')} · {consumer.ackPolicy}</div>
            <div>
              {m('admin.system.filters')} · <bdi>{consumerFilters(consumer).join(', ')}</bdi>
            </div>
            <div>
              {m('admin.system.acked_through')} · {m('admin.system.ack_floor_stream', {
                sequence: consumer.ackFloorStreamSequence
              })} · {m('admin.system.ack_floor_consumer', {
                sequence: consumer.ackFloorConsumerSequence
              })}
            </div></DiagnosticCard
          >{:else}<div class="col-span-full">
            <EmptyState title={m('admin.system.no_consumers')} />
          </div>{/each}
      </div>
    </div>
  </Panel>
{:else}
  <Hint>{m('admin.system.jetstream_unavailable')}</Hint>
{/if}
