<script lang="ts">
  import { formatNumber } from '$lib/utils/formatNumber';
  import type { AdminDurableWorkerStatus } from '$lib/api/adminDiagnostics';
  import { EmptyState, Panel, Pill } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { knownJobTypeLabel } from '../jobs/jobPresentation';

  import DiagnosticCard from './DiagnosticCard.svelte';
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

<Panel title={m('admin.system.durable_workers')} icon="iconify icon-[uil--cog]">
  {#snippet actions()}
    {#if workers.length}
      <Pill tone={failures ? 'danger' : 'neutral'}
        >{failures
          ? m('admin.system.health.workers_failing_count', { count: failures })
          : formatNumber(workers.length)}</Pill
      >
    {/if}
  {/snippet}
  <div class="@container">
    <div class="grid items-start gap-4 @2xl:grid-cols-2">
      {#each ranked as worker (worker.key)}{@const label = workerLabel(worker.key)}
        <DiagnosticCard
          name={label ?? worker.key}
          metrics={[
            {
              label: m('admin.system.pending'),
              value: formatNumber(worker.pendingCount),
              warning: worker.pendingCount !== '0'
            },
            { label: m('admin.system.ack_pending'), value: formatNumber(worker.ackPendingCount) },
            { label: m('admin.system.redelivered'), value: formatNumber(worker.redeliveredCount) }
          ]}
          bar={{ value: Number(worker.pendingCount), total: peak }}
          >{#snippet badge()}<Pill tone={healthTone(worker.health)}
              >{healthLabel(worker.health)}</Pill
            >
          {/snippet}{#if label}<bdi class="font-mono text-xs">{worker.key}</bdi>{/if}
          <div>
            {m('admin.system.acked_through')} ·
            <bdi dir="ltr">{worker.ackFloorSequence} / {worker.lastDeliveredSequence}</bdi>
          </div></DiagnosticCard
        >{:else}<div class="col-span-full">
          <EmptyState title={m('admin.system.no_durable_workers')} />
        </div>{/each}
    </div>
  </div>
</Panel>
