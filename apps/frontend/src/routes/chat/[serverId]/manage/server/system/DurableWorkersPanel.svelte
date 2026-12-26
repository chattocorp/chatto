<script lang="ts">
  import { formatNumber } from '$lib/utils/formatNumber';
  import type { AdminDurableWorkerStatus } from '$lib/api/adminDiagnostics';
  import { DataTable, Panel, Pill } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { knownJobTypeLabel } from '../jobs/jobPresentation';

  import MetricBar from './MetricBar.svelte';
  let { workers }: { workers: AdminDurableWorkerStatus[] } = $props();

  const priority: Record<AdminDurableWorkerStatus['health'], number> = {
    stalled: 0,
    unavailable: 1,
    unconfirmed: 2,
    working: 3,
    healthy: 4,
    inactive: 5
  };
  const ranked = $derived(
    [...workers].sort(
      (a, b) =>
        priority[a.health] - priority[b.health] || Number(b.pendingCount) - Number(a.pendingCount)
    )
  );
  const peak = $derived(workers.reduce((max, w) => Math.max(max, Number(w.pendingCount)), 0));
  const failures = $derived(
    workers.filter((w) => w.health === 'stalled' || w.health === 'unavailable').length
  );

  // The worker pool of each job type has the key "{type}_jobs". Name it with
  // the label of its job type, and keep the key visible for support.
  function workerLabel(key: string): string | null {
    return key.endsWith('_jobs') ? knownJobTypeLabel(key.slice(0, -'_jobs'.length)) : null;
  }

  function healthLabel(health: AdminDurableWorkerStatus['health']): string {
    switch (health) {
      case 'healthy':
        return m('admin.system.asset_cleanup_healthy');
      case 'working':
        return m('admin.system.asset_cleanup_in_progress');
      case 'unconfirmed':
        return m('admin.system.worker_unconfirmed');
      case 'stalled':
        return m('admin.system.asset_cleanup_stalled');
      case 'inactive':
        return m('admin.system.asset_cleanup_inactive');
      default:
        return m('admin.system.asset_cleanup_unavailable');
    }
  }

  function healthTone(
    health: AdminDurableWorkerStatus['health']
  ): 'success' | 'action' | 'danger' | 'muted' {
    switch (health) {
      case 'healthy':
        return 'success';
      case 'working':
        return 'action';
      case 'unconfirmed':
        return 'muted';
      case 'stalled':
      case 'unavailable':
        return 'danger';
      default:
        return 'muted';
    }
  }
</script>

<Panel title={m('admin.system.durable_workers')} icon="iconify icon-[uil--cog]" noPadding>
  {#snippet actions()}
    {#if workers.length}
      <Pill tone={failures ? 'danger' : 'neutral'}
        >{failures
          ? m('admin.system.health.workers_failing_count', { count: failures })
          : formatNumber(workers.length)}</Pill
      >
    {/if}
  {/snippet}
  <DataTable
    label={m('admin.system.durable_workers')}
    items={ranked}
    getKey={(worker) => worker.key}
    columns={6}
    emptyMessage={m('admin.system.no_durable_workers')}
  >
    {#snippet header()}
      <th class="table-header-cell">{m('admin.system.consumer')}</th>
      <th class="table-header-cell">{m('admin.system.state')}</th>
      <th class="table-header-cell">{m('admin.system.pending')}</th>
      <th class="table-header-cell">{m('admin.system.ack_pending')}</th>
      <th class="table-header-cell">{m('admin.system.redelivered')}</th>
      <th class="table-header-cell">{m('admin.system.acked_through')}</th>
    {/snippet}
    {#snippet row(worker)}
      {@const label = workerLabel(worker.key)}
      <td class="px-4 py-3">
        {#if label}<div class="font-medium">{label}</div>{/if}
        <div class="font-mono text-sm">{worker.key}</div>
      </td>
      <td class="px-4 py-3">
        <Pill tone={healthTone(worker.health)}>{healthLabel(worker.health)}</Pill>
      </td>
      <td class="px-4 py-3 font-mono text-sm">
        <span class={[worker.pendingCount !== '0' ? 'font-semibold text-warning' : '']}>
          {formatNumber(worker.pendingCount)}
        </span><MetricBar value={Number(worker.pendingCount)} total={peak} />
      </td>
      <td class="px-4 py-3 font-mono text-sm">
        {formatNumber(worker.ackPendingCount)}
      </td>
      <td class="px-4 py-3 font-mono text-sm">
        {formatNumber(worker.redeliveredCount)}
      </td>
      <td class="px-4 py-3 whitespace-nowrap">
        <div class="font-mono text-sm">{worker.ackFloorSequence}</div>
        <div class="font-mono text-xs text-muted">/ {worker.lastDeliveredSequence}</div>
      </td>
    {/snippet}
  </DataTable>
</Panel>
