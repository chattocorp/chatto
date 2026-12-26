<!--
@component

Projections section of the System page: a summary of the projections on the
replica that handled the request, and the state, lag, and memory use of
each projection. Failed projections come first.
-->
<script lang="ts">
  import { formatBytes, formatNumber } from '$lib/components/admin';
  import { EmptyState, Hint, Panel, Pill } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { useSystem } from '../systemContext';

  import SystemMetrics from '../SystemMetrics.svelte';
  import DiagnosticCard from '../DiagnosticCard.svelte';
  import MetricBar from '../MetricBar.svelte';
  const system = useSystem();

  const projections = $derived(
    [...system.info.projections].sort((a, b) => {
      if (a.failed !== b.failed) return a.failed ? -1 : 1;
      if (a.stalled !== b.stalled) return a.stalled ? -1 : 1;
      if (a.estimatedBytes !== b.estimatedBytes) return b.estimatedBytes - a.estimatedBytes;
      return a.name.localeCompare(b.name);
    })
  );
  const totalEstimatedBytes = $derived(
    projections.reduce((sum, projection) => sum + projection.estimatedBytes, 0)
  );
  const totalEntries = $derived(
    projections.reduce((sum, projection) => sum + projection.entryCount, 0)
  );

  const failedProjectionCount = $derived(
    projections.filter((projection) => projection.failed).length
  );
  const averageProjectionEntryBytes = $derived(
    totalEntries > 0 ? totalEstimatedBytes / totalEntries : 0
  );

  function formatDurationSeconds(seconds: number | null | undefined): string {
    if (seconds == null) return m('admin.system.pending_state');
    if (seconds < 0.001) return '<1 ms';
    if (seconds < 1) return `${Math.round(seconds * 1000)} ms`;
    if (seconds < 10) return `${seconds.toFixed(2)} s`;
    if (seconds < 60) return `${seconds.toFixed(1)} s`;

    const minutes = Math.floor(seconds / 60);
    const remainingSeconds = Math.round(seconds % 60);
    return `${minutes}m ${remainingSeconds}s`;
  }
</script>

{#if system.info.projectionsAvailable}
  <section>
    <h2 class="mb-3 font-semibold">{m('admin.system.projection_summary')}</h2>
    <SystemMetrics
      metrics={[
        { key: 'memory', label: m('admin.system.projection_memory'), icon: 'icon-[uil--database]' },
        { key: 'entries', label: m('admin.system.entries'), icon: 'icon-[uil--layers]' },
        { key: 'lagging', label: m('admin.system.projection_lag'), icon: 'icon-[uil--clock]' }
      ]}
    />
    <div class="mt-4 flex flex-wrap gap-x-6 gap-y-2 text-sm text-muted">
      <span>{m('admin.system.projections')} · {formatNumber(projections.length)}</span>
      <span
        >{m('admin.system.average_entry_size')} · {formatBytes(averageProjectionEntryBytes)}</span
      >
      <span class={failedProjectionCount ? 'text-danger' : ''}
        >{m('admin.system.projection_failures')} · {formatNumber(failedProjectionCount)}</span
      >
    </div>
  </section>

  <Panel title={m('admin.system.projections')} icon="iconify icon-[uil--chart-line]">
    <div class="@container">
      <div class="grid items-start gap-4 @2xl:grid-cols-2">
        {#each projections as projection (projection.key)}
          <DiagnosticCard
            name={projection.name}
            metrics={[
              { label: m('admin.system.memory'), value: formatBytes(projection.estimatedBytes) },
              { label: m('admin.system.entries'), value: formatNumber(projection.entryCount) },
              {
                label: m('admin.system.startup'),
                value: formatDurationSeconds(projection.startupDurationSeconds)
              }
            ]}
            bar={{ value: projection.estimatedBytes, total: totalEstimatedBytes }}
            >{#snippet badge()}{#if projection.failed}<Pill tone="danger"
                  >{m('admin.system.failed')}</Pill
                >
              {:else if projection.stalled}<Pill tone="neutral" class="text-warning"
                  >{m('admin.system.asset_cleanup_stalled')}</Pill
                >
              {:else if projection.lag > 0 && projection.started}<Pill tone="action"
                  >{m('admin.system.asset_cleanup_in_progress')}</Pill
                >
              {:else if projection.started}<Pill tone="success">{m('admin.system.started')}</Pill>
              {:else}<Pill tone="muted">{m('admin.system.stopped')}</Pill>{/if}
            {/snippet}
            {#snippet alert()}
              {#if projection.failed}<div class="mt-3 text-sm text-danger">
                  {m('admin.system.failed_at', { sequence: projection.failedSequence })} · {projection.failure}
                </div>{/if}{/snippet}
            {#snippet summary()}{m('admin.system.lag')} · {formatNumber(
                projection.lag
              )}{#if projection.pendingSeconds != null}
                · {formatDurationSeconds(projection.pendingSeconds)}{/if}{/snippet}
            <div>
              {m('admin.system.applied')} ·
              <bdi dir="ltr"
                >{projection.lastAppliedSequence} / {projection.matchingStreamSequence}</bdi
              ><MetricBar
                value={Number(projection.lastAppliedSequence)}
                total={Number(projection.matchingStreamSequence)}
              />
            </div>

            <div>
              {m('admin.system.average_entry_size')} · {formatBytes(projection.averageEntryBytes)}
            </div>
            {#if projection.currentOperation}
              <div class="mt-2 text-sm">
                {projection.currentOperation} · {formatDurationSeconds(
                  projection.currentOperationSeconds
                )}
              </div>
            {/if}
            <!-- The content view combines components that can repeat metric names. -->
            {#each projection.metrics as metric, index (index)}
              <div class="mt-1 text-xs wrap-anywhere text-muted">
                {metric.name} · {formatNumber(metric.value)} · {formatBytes(metric.bytes)}
              </div>
            {/each}
          </DiagnosticCard>
        {:else}
          <div class="col-span-full">
            <EmptyState title={m('admin.system.no_projections')} />
          </div>{/each}
      </div>
    </div>
  </Panel>
{:else}
  <Hint>{m('admin.system.projections_unavailable')}</Hint>
{/if}
