<!--
@component

Projections section of the System page: a summary of the projections on the
replica that handled the request, and the state, lag, and memory use of
each projection. Failed projections come first.
-->
<script lang="ts">
  import { formatBytes, formatNumber } from '$lib/components/admin';
  import { DataTable, Hint, Panel, Pill } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { useSystem } from '../systemContext';

  import SystemMetrics from '../SystemMetrics.svelte';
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
  <Panel title={m('admin.system.projection_summary')} icon="iconify icon-[uil--layers]">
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
  </Panel>

  <Panel title={m('admin.system.projections')} icon="iconify icon-[uil--chart-line]" noPadding>
    <DataTable
      label={m('admin.system.projections')}
      items={projections}
      getKey={(p) => p.key}
      columns={7}
      emptyMessage={m('admin.system.no_projections')}
    >
      {#snippet header()}
        <th class="table-header-cell">{m('admin.system.projection')}</th>
        <th class="table-header-cell">{m('admin.system.state')}</th>
        <th class="table-header-cell">{m('admin.system.startup')}</th>
        <th class="table-header-cell">{m('admin.system.applied')}</th>
        <th class="table-header-cell">{m('admin.system.lag')}</th>
        <th class="table-header-cell">{m('admin.system.entries')}</th>
        <th class="table-header-cell">{m('admin.system.memory')}</th>
      {/snippet}
      {#snippet row(projection)}
        <td class="px-4 py-3 align-top">
          {#if projection.metrics.length || projection.currentOperation}
            <details>
              <summary class="cursor-pointer font-medium text-action">{projection.name}</summary>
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
            </details>
          {:else}<span class="font-medium">{projection.name}</span>{/if}
        </td>
        <td class="px-4 py-3 align-top">
          <div class="flex flex-wrap gap-1">
            {#if projection.failed}<Pill tone="danger">{m('admin.system.failed')}</Pill>
            {:else if projection.stalled}<Pill tone="neutral" class="text-warning"
                >{m('admin.system.asset_cleanup_stalled')}</Pill
              >
            {:else if projection.lag > 0 && projection.started}<Pill tone="action"
                >{m('admin.system.asset_cleanup_in_progress')}</Pill
              >
            {:else if projection.started}<Pill tone="success">{m('admin.system.started')}</Pill>
            {:else}<Pill tone="muted">{m('admin.system.stopped')}</Pill>{/if}
          </div>
          {#if projection.failed}
            <div class="mt-1 max-w-[28rem] font-mono text-xs break-words text-danger">
              {projection.failure}
            </div>
          {/if}
        </td>
        <td class="px-4 py-3 align-top font-mono text-sm whitespace-nowrap">
          <span class={[projection.startupDurationSeconds == null ? 'text-muted' : '']}>
            {formatDurationSeconds(projection.startupDurationSeconds)}
          </span>
        </td>
        <td class="px-4 py-3 align-top font-mono text-sm whitespace-nowrap">
          {projection.lastAppliedSequence}
          <span class="text-muted">/ {projection.matchingStreamSequence}</span>
          <MetricBar
            value={Number(projection.lastAppliedSequence)}
            total={Number(projection.matchingStreamSequence)}
          />
          {#if projection.failed}
            <div class="text-xs text-danger">
              {m('admin.system.failed_at', { sequence: projection.failedSequence })}
            </div>
          {/if}
        </td>
        <td class="px-4 py-3 align-top">
          <span class={[projection.stalled ? 'font-semibold text-warning' : '']}>
            {formatNumber(projection.lag)}
          </span>
          {#if projection.pendingSeconds != null}<div class="text-xs text-muted">
              {formatDurationSeconds(projection.pendingSeconds)}
            </div>{/if}
        </td>
        <td class="px-4 py-3 align-top font-mono text-sm">{formatNumber(projection.entryCount)}</td>
        <td class="px-4 py-3 align-top">
          <div class="font-mono text-sm whitespace-nowrap">
            {formatBytes(projection.estimatedBytes)}
          </div>
          <MetricBar value={projection.estimatedBytes} total={totalEstimatedBytes} />
          <div class="text-xs whitespace-nowrap text-muted">
            {m('admin.system.average_entry_value', {
              size: formatBytes(projection.averageEntryBytes)
            })}
          </div>
        </td>
      {/snippet}
    </DataTable>
  </Panel>
{:else}
  <Hint>{m('admin.system.projections_unavailable')}</Hint>
{/if}
