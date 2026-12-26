<!-- @component A System record with three comparable values and expandable diagnostics. -->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { m } from '$lib/i18n/messages';
  import MetricBar from './MetricBar.svelte';
  let {
    name,
    badge,
    metrics,
    bar,
    alert,
    summary,
    children
  }: {
    name: string;
    badge: Snippet;
    metrics: { label: string; value: string; warning?: boolean }[];
    bar?: { value: number; total: number };
    alert?: Snippet;
    summary?: Snippet;
    children: Snippet;
  } = $props();
  const id = $props.id();
</script>

<article aria-labelledby={id} class="min-w-0 surface-box p-4 wrap-anywhere">
  <div class="flex flex-wrap items-start justify-between gap-2">
    <h3 {id} class="min-w-0 flex-1 basis-36 leading-snug font-semibold"><bdi>{name}</bdi></h3>
    {@render badge()}
  </div>
  <dl class="mt-4 grid grid-cols-3 gap-3">
    {#each metrics as metric, index (index)}
      <div class="flex flex-col justify-between gap-1">
        <dt class="text-xs text-muted">{metric.label}</dt>
        <dd class={['font-semibold tabular-nums', metric.warning && 'text-warning']}>
          <bdi dir="ltr">{metric.value}</bdi>
        </dd>
      </div>
    {/each}
  </dl>
  {#if bar}<MetricBar {...bar} />{/if}
  {@render alert?.()}
  <details class="mt-3 flow-root text-sm">
    <summary class="cursor-pointer text-action">
      <span class="font-medium">{m('admin.system.details')}</span>
      <span class="sr-only"> {name}</span>
      {#if summary}<span class="float-end max-w-[65%] text-end text-muted tabular-nums"
          >{@render summary()}</span
        >{/if}
    </summary>
    <div class="clear-both mt-3 grid gap-2 border-t border-border pt-3">{@render children()}</div>
  </details>
</article>
