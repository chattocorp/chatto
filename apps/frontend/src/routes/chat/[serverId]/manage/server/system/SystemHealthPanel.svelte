<!--
@component

Summarizes System page diagnostics as one overall status and a short list of
health checks. See `systemHealth.ts` for the rules behind each status. A
check whose details are in a different System section links to that section.
-->
<script lang="ts">
  import { statusIcon, healthLabels } from './healthPresentation';
  import { useSystem } from './systemContext';
  import { resolve } from '$app/paths';
  import { serverIdToSegment } from '$lib/navigation';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { Panel } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import {
    overallHealth,
    systemHealthChecks,
    type HealthCheck,
    type HealthCheckId,
    type HealthStatus
  } from './systemHealth';
  import { healthCheckSection, systemSectionRoutes } from './systemSections';

  const serverScope = useServerScope();
  const serverSegment = serverIdToSegment(serverScope.serverId);
  const system = useSystem();
  const checks = $derived(systemHealthChecks(system.info));
  const issues = $derived(checks.filter((check) => check.status !== 'ok'));
  const healthy = $derived(checks.filter((check) => check.status === 'ok'));
  const overall = $derived(overallHealth(checks));

  const detailTone: Record<HealthStatus, string> = {
    ok: 'text-muted',
    warning: 'text-warning',
    critical: 'text-danger',
    unknown: 'text-muted'
  };

  const statusLabel = $derived(healthLabels());
  const overallTitle = $derived(
    overall === 'critical'
      ? m('admin.system.health.overall_critical')
      : overall === 'warning'
        ? m('admin.system.health.overall_warning')
        : m('admin.system.health.overall_ok')
  );

  const overallSummary = $derived(
    overall !== 'ok'
      ? m('admin.system.health.overall_problem_summary')
      : checks.some((check) => check.status === 'unknown')
        ? m('admin.system.health.overall_partial_summary')
        : m('admin.system.health.overall_ok_summary')
  );

  const checkLabel = $derived<Record<HealthCheckId, string>>({
    broker: m('admin.system.health.broker'),
    projections: m('admin.system.health.projections'),
    workers: m('admin.system.health.workers'),
    backlog: m('admin.system.health.backlog'),
    storage: m('admin.system.health.storage'),
    voice_calls: m('admin.system.health.voice_calls')
  });

  function checkDetail({ detail }: HealthCheck): string {
    switch (detail.kind) {
      case 'unavailable':
        return m('admin.system.health.unavailable');
      case 'broker_connected':
        return m('admin.system.health.broker_connected', { version: detail.version || '-' });
      case 'broker_disconnected':
        return m('admin.system.health.broker_disconnected');
      case 'projections_failed':
        return m('admin.system.health.projections_failed_count', { count: detail.count });
      case 'projections_stalled':
        return m('admin.system.health.projections_stalled_count', { count: detail.count });
      case 'projections_catching_up':
        return m('admin.system.health.projections_catching_up_count', { count: detail.count });
      case 'projections_running':
        return m('admin.system.health.projections_running_count', { count: detail.count });
      case 'cleanup_stalled':
        return m('admin.system.asset_cleanup_stalled_summary');
      case 'cleanup_inactive':
        return m('admin.system.asset_cleanup_inactive_summary');
      case 'workers_failing':
        return m('admin.system.health.workers_failing_count', { count: detail.count });
      case 'workers_unconfirmed':
        return m('admin.system.health.workers_unconfirmed_count', { count: detail.count });
      case 'workers_running':
        return m('admin.system.health.workers_running_count', { count: detail.count });
      case 'backlog_waiting':
        return m('admin.system.health.backlog_waiting_count', { count: detail.count });
      case 'backlog_clear':
        return m('admin.system.health.backlog_clear');
      case 'storage_used':
        return m('admin.system.health.storage_used', { percent: detail.percent });
      case 'storage_unlimited':
        return m('admin.system.health.storage_unlimited');
      case 'livekit_connected':
        return m('admin.system.health.livekit_connected');
      case 'livekit_unreachable':
        return m('admin.system.health.livekit_unreachable');
      case 'livekit_unauthorized':
        return m('admin.system.health.livekit_unauthorized');
      case 'livekit_error':
        return m('admin.system.health.livekit_error');
      case 'livekit_insecure_url':
        return m('admin.system.health.livekit_insecure_url');
      case 'livekit_webhooks_rejected':
        return m('admin.system.health.livekit_webhooks_rejected');
    }
  }
</script>

<Panel title={m('admin.system.health.title')} icon="iconify icon-[uil--heart-rate]">
  <div
    class={[
      'flex flex-wrap items-center gap-3 rounded-xl p-4',
      overall === 'critical'
        ? 'bg-danger/10'
        : overall === 'warning'
          ? 'bg-warning/10'
          : 'bg-success/10'
    ]}
  >
    <span
      aria-hidden="true"
      class={['iconify shrink-0 text-3xl', statusIcon[overall]]}
      data-testid="system-health-overall-icon"
    ></span>
    <div class="min-w-0 flex-1">
      <div class="text-xl font-semibold" data-testid="system-health-overall">{overallTitle}</div>
      <div class="text-sm text-muted">{overallSummary}</div>
    </div>
  </div>
  {#if issues.length}
    {@render checkList(issues)}
  {/if}
  {#if healthy.length}
    <details class="mt-3">
      <summary class="cursor-pointer text-sm font-medium"
        >{m('admin.system.details')} · {statusLabel.ok} ({healthy.length})</summary
      >
      {@render checkList(healthy)}
    </details>
  {/if}
</Panel>

{#snippet checkList(items: HealthCheck[])}
  <ul class="mt-3 flex flex-wrap gap-2">
    {#each items as check (check.id)}
      <li
        class="relative flex grow basis-full items-start gap-2.5 surface-box p-3 sm:basis-[45%] xl:basis-[30%]"
        data-health={check.status}
      >
        <span
          role="img"
          aria-label={statusLabel[check.status]}
          class={['iconify mt-0.5 shrink-0 text-xl', statusIcon[check.status]]}
        ></span>
        <div class="min-w-0 flex-1">
          <a
            class="flex items-center justify-between gap-1 font-medium link after:absolute after:inset-0"
            href={resolve(systemSectionRoutes[healthCheckSection[check.id]], {
              serverId: serverSegment
            })}
          >
            {check.detail.kind === 'cleanup_stalled' || check.detail.kind === 'cleanup_inactive'
              ? m('admin.system.asset_cleanup')
              : checkLabel[check.id]}
            <span
              aria-hidden="true"
              class="iconify icon-[uil--angle-right] shrink-0 rtl:-scale-x-100"
            ></span>
          </a>
          <div class={['text-sm', detailTone[check.status]]}>{checkDetail(check)}</div>
        </div>
      </li>
    {/each}
  </ul>
{/snippet}
