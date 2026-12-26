<!-- @component The latest readings and one point per successful refresh, oldest first. -->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { formatBytes, formatNumber } from '$lib/components/admin';
  import { useSystem } from './systemContext';
  import type { SystemReading } from './systemReadings';

  let {
    metrics
  }: { metrics: { key: Exclude<keyof SystemReading, 'livekit'>; label: string; icon: string }[] } =
    $props();
  const system = useSystem();
  const cards = $derived(
    metrics.map(({ key, label, icon }) => {
      const values = system.readings.map((row) => row[key]);
      // Do not connect samples across a missing reading.
      const series = values.slice(values.lastIndexOf(null) + 1).map(Number);
      const max = Math.max(...series, 1);
      const points = series
        .map((value, i) =>
          [(100 * i) / Math.max(1, series.length - 1), 29 - (26 * value) / max].join(',')
        )
        .join(' ');
      const format = (value: number | bigint | null) =>
        value === null
          ? '—'
          : key === 'bytes' || key === 'memory'
            ? formatBytes(Number(value))
            : formatNumber(value);
      return {
        key,
        label,
        icon,
        points,
        history: values.map(format).join(' → '),
        trend: series.length > 1,
        value: format(values.at(-1) ?? null)
      };
    })
  );
</script>

<div class="grid gap-2 sm:grid-cols-3 sm:gap-3">
  {#each cards as card (card.key)}
    <div
      class="min-w-0 panel-shell p-4 max-sm:flex max-sm:flex-wrap max-sm:items-center max-sm:justify-between max-sm:gap-2 max-sm:px-3 max-sm:py-2"
    >
      <div class="flex items-center gap-2 text-sm text-muted">
        <span aria-hidden="true" class={['iconify shrink-0 text-lg text-action', card.icon]}
        ></span>{card.label}
      </div>
      <div class="flex flex-wrap items-center justify-between gap-2 sm:mt-2">
        <bdi dir="ltr" class="text-xl font-bold wrap-anywhere tabular-nums">{card.value}</bdi>
        {#if card.trend}
          <svg
            class="h-8 w-20 text-action max-sm:w-14"
            viewBox="0 0 100 32"
            role="img"
            aria-label={m('admin.system.recent_readings') + ' · ' + card.history}
          >
            <title>{card.history}</title>
            <polyline fill="none" stroke="currentColor" stroke-width="2.5" points={card.points} />
          </svg>
        {/if}
      </div>
    </div>
  {/each}
</div>
