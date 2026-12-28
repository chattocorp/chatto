<!-- @component A measurement or task progress, with unknown duration shown as dots. -->
<script lang="ts">
  import type { GenUIMeter, GenUIProgress } from '@chatto/client';
  import { getReactiveLocale } from '$lib/i18n/state.svelte';
  import { LoadingDots } from '$lib/ui';
  let { item }: { item: GenUIMeter | GenUIProgress } = $props();
  const numbers = $derived(
    new Intl.NumberFormat(getReactiveLocale(), { maximumSignificantDigits: 15 })
  );
  const fraction = $derived(
    item.value === undefined
      ? undefined
      : numbers.format(item.value) + ' / ' + numbers.format(item.max)
  );
</script>

<div
  class="min-w-0 grow basis-auto space-y-1 text-sm"
  role={item.type === 'meter' ? 'meter' : 'progressbar'}
  aria-label={item.label}
  aria-valuemin={0}
  aria-valuemax={item.max}
  aria-valuenow={item.value}
  aria-valuetext={fraction}
>
  <div class="flex flex-wrap items-center justify-between gap-x-3 wrap-anywhere">
    <bdi>{item.label}</bdi>
    {#if fraction}<bdi dir="ltr" class="text-muted tabular-nums">{fraction}</bdi>
    {:else}<div aria-hidden="true"><LoadingDots /></div>{/if}
  </div>
  {#if item.value !== undefined}
    <div class="h-2 overflow-hidden rounded-full bg-message-surface">
      <div
        class="h-full rounded-full bg-(--color-button-action) motion-safe:transition-[width]"
        style:width={100 * (item.value / item.max) + '%'}
      ></div>
    </div>
  {/if}
</div>
