<!--
@component

Show projection failures and stalls first, followed by memory use.
-->
<script lang="ts">
  import { formatBytes, formatNumber } from '$lib/components/admin';
  import { EmptyState, Hint, Panel, Pill } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { useSystem } from '../systemContext';

  import DiagnosticCard from '../DiagnosticCard.svelte';
  const system = useSystem();

  const projections = $derived(
    [...system.info.projections].sort((a, b) => {
      if (a.failed !== b.failed) return a.failed ? -1 : 1;
      if (a.stalled !== b.stalled) return a.stalled ? -1 : 1;
      if (a.estimatedBytes !== b.estimatedBytes) return b.estimatedBytes - a.estimatedBytes;
      return a.name.localeCompare(b.name);
    })
  );
  function formatDurationSeconds(seconds: number): string {
    if (seconds < 0.001) return '<1 ms';
    if (seconds < 1) return `${Math.round(seconds * 1000)} ms`;
    if (seconds < 10) return `${seconds.toFixed(2)} s`;
    if (seconds < 60) return `${seconds.toFixed(1)} s`;

    const minutes = Math.floor(Math.round(seconds) / 60);
    const remainingSeconds = Math.round(seconds) % 60;
    return `${minutes}m ${remainingSeconds}s`;
  }
</script>

{#if system.info.projectionsAvailable}
  <Panel title={m('admin.system.projections')} icon="iconify icon-[uil--chart-line]">
    <div class="@container">
      <div class="grid items-start gap-4 @2xl:grid-cols-2">
        {#each projections as projection (projection.key)}
          <DiagnosticCard name={projection.name}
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
            {#if projection.failed}
              <div class="text-danger">
                {m('admin.system.failed_at', { sequence: projection.failedSequence })} · {projection.failure}
              </div>
            {:else if projection.lag > 0 || projection.stalled}
              {m('admin.system.lag')} · {formatNumber(projection.lag)}
              {#if projection.pendingSeconds != null}
                · {formatDurationSeconds(projection.pendingSeconds)}{/if}
            {:else}
              {m('admin.system.memory')} · {formatBytes(projection.estimatedBytes)}
            {/if}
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
