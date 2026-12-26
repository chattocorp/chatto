<!-- @component A labelled meter with a visible numeric value. -->
<script lang="ts">
  import type { GenUIMeter } from '@chatto/client';
  let { item }: { item: GenUIMeter } = $props();
</script>

<div
  class="min-w-0 grow basis-auto space-y-1 text-sm"
  role="meter"
  aria-label={item.label}
  aria-valuemin="0"
  aria-valuenow={item.value}
  aria-valuemax={item.max}
>
  <div class="flex flex-wrap justify-between gap-x-3 wrap-anywhere">
    <bdi>{item.label}</bdi>
    <bdi class="text-muted tabular-nums">{item.value}</bdi>
  </div>
  <div class="h-2 overflow-hidden rounded-full bg-message-surface">
    <div
      class="h-full rounded-full bg-(--color-button-action)"
      style:width={100 * (item.value / item.max) + '%'}
    ></div>
  </div>
</div>
