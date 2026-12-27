<script lang="ts">
  import { formatNumber } from '$lib/utils/formatNumber';
  import type { AdminAssetCleanupStatus } from '$lib/api/adminDiagnostics';
  import { DetailItem, Pill } from '$lib/ui';
  import { m } from '$lib/i18n/messages';

  let { status }: { status: AdminAssetCleanupStatus } = $props();

  const tone = $derived(
    status.health === 'healthy'
      ? 'success'
      : status.health === 'retrying' || status.health === 'initializing'
        ? 'action'
        : status.health === 'unavailable'
          ? 'muted'
          : 'danger'
  );
  const healthLabel = $derived(
    status.health === 'healthy'
      ? m('admin.system.asset_cleanup_healthy')
      : status.health === 'retrying'
        ? m('admin.system.asset_cleanup_retrying')
        : status.health === 'initializing'
          ? m('admin.system.asset_cleanup_initializing')
          : status.health === 'stalled'
            ? m('admin.system.asset_cleanup_stalled')
            : status.health === 'inactive'
              ? m('admin.system.asset_cleanup_inactive')
              : m('admin.system.asset_cleanup_unavailable')
  );
  const summary = $derived(
    status.health === 'healthy'
      ? m('admin.system.asset_cleanup_healthy_summary')
      : status.health === 'retrying'
        ? m('admin.system.asset_cleanup_retrying_summary')
        : status.health === 'initializing'
          ? m('admin.system.asset_cleanup_initializing_summary')
          : status.health === 'stalled'
            ? m('admin.system.asset_cleanup_stalled_summary')
            : status.health === 'inactive'
              ? m('admin.system.asset_cleanup_inactive_summary')
              : m('admin.system.asset_cleanup_unavailable_summary')
  );
</script>

<DetailItem label={m('admin.system.asset_cleanup')}>
  <div class="flex flex-wrap items-center gap-2">
    <Pill {tone}>{healthLabel}</Pill>
    <span class="text-sm">{summary}</span>
    {#if status.available && status.passInProgress}<Pill tone="action"
        >{m('admin.system.asset_cleanup_in_progress')}</Pill
      >{/if}
  </div>
  {#if status.available && status.pendingCount > 0}
    <div class="text-sm">
      {m('admin.system.asset_cleanup_pending')} · {formatNumber(status.pendingCount)}
    </div>
  {/if}
</DetailItem>
