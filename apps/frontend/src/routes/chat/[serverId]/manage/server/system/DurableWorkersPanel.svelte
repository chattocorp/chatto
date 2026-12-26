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
  const active = $derived(workers.filter((worker) => worker.health !== 'inactive'));
  const ranked = $derived(
    active
      .filter(
        (worker) =>
          worker.health !== 'healthy' ||
          worker.pendingCount !== '0' ||
          worker.redeliveredCount !== '0'
      )
      .sort(
        (a, b) =>
          priority[a.health] - priority[b.health] || Number(b.pendingCount) - Number(a.pendingCount)
      )
  );
  const failures = $derived(
    active.filter((w) => w.health === 'stalled' || w.health === 'unavailable').length
  );

  // The worker pool of each job type has the key "{type}_jobs". Name it with
  // the label of its job type.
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
    {#if failures}
      <Pill tone="danger"
        >{m('admin.system.health.workers_failing_count', { count: failures })}</Pill
      >
    {/if}
  {/snippet}
  <div class="@container">
    <div class="grid items-start gap-4 @2xl:grid-cols-2">
      {#each ranked as worker (worker.key)}{@const label = workerLabel(worker.key)}
        <DiagnosticCard name={label ?? worker.key}
          >{#snippet badge()}<Pill tone={healthTone(worker.health)}
              >{healthLabel(worker.health)}</Pill
            >
          {/snippet}
          {#if worker.health !== 'unavailable' && (worker.pendingCount !== '0' || worker.redeliveredCount !== '0')}
            {m('admin.system.pending')} · <bdi dir="ltr">{formatNumber(worker.pendingCount)}</bdi>
            {#if worker.redeliveredCount !== '0'}
              · {m('admin.system.redelivered')} · {formatNumber(worker.redeliveredCount)}
            {/if}
          {/if}
        </DiagnosticCard>
      {:else}
        <div class="col-span-full">
          {#if active.length}
            <span class="text-sm"
              >{m('admin.system.health.workers_running_count', { count: active.length })}</span
            >
          {:else if workers.length}
            <span class="text-sm text-muted">{m('admin.system.asset_cleanup_inactive')}</span>
          {:else}
            <EmptyState title={m('admin.system.no_durable_workers')} />
          {/if}
        </div>
      {/each}
    </div>
  </div>
</Panel>
