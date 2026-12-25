<!-- Render validated v1 nodes as native controls. All producer text stays literal. -->
<script lang="ts">
  import type { GenUIComponent, GenUIDocument } from '@chatto/client';
  import { Button } from '$lib/ui/form';
  import { Divider } from '$lib/ui';

  let {
    document: content,
    disabled = false,
    pending,
    activate
  }: {
    document: GenUIDocument;
    disabled?: boolean;
    pending?: string;
    activate: (actionId: string) => void;
  } = $props();

  const gaps = { none: 'gap-0', small: 'gap-1', medium: 'gap-2', large: 'gap-4' };
</script>

{#snippet node(item: GenUIComponent)}
  {#if item.type === 'stack' || item.type === 'row'}
    <div
      class={[
        'flex max-w-full min-w-0',
        gaps[item.gap ?? 'medium'],
        item.type === 'row' ? 'flex-wrap items-center' : 'flex-col'
      ]}
    >
      {#each item.children as child, index (child.type === 'button' ? child.action.id : index)}
        {@render node(child)}
      {/each}
    </div>
  {:else if item.type === 'text'}
    <div
      dir="auto"
      class={[
        'min-w-0 wrap-anywhere whitespace-pre-wrap',
        item.variant === 'heading' && 'font-semibold',
        item.variant === 'muted' && 'text-sm text-muted',
        item.variant === 'code' && 'font-mono text-sm'
      ]}
    >
      {item.text}
    </div>
  {:else if item.type === 'button'}
    <div
      class="max-w-full min-w-0 [&_button]:h-auto [&_button]:max-w-full [&_span]:min-w-0"
      data-action-id={item.action.id}
    >
      <Button
        size="sm"
        variant={item.variant === 'primary'
          ? 'action'
          : item.variant === 'danger'
            ? 'danger'
            : 'secondary'}
        disabled={disabled || !!pending || item.disabled}
        loading={pending === item.action.id}
        onclick={() => activate(item.action.id)}
      >
        <bdi class="min-w-0 wrap-anywhere whitespace-normal">{item.label}</bdi>
      </Button>
    </div>
  {:else if item.type === 'divider'}
    <div class="w-full [&>div]:my-1"><Divider /></div>
  {:else if item.type === 'meter'}
    <div
      class="min-w-0 grow basis-auto space-y-1 text-sm"
      role="meter"
      aria-label={item.label}
      aria-valuemin="0"
      aria-valuenow={item.value}
      aria-valuemax={item.max}
      aria-valuetext={item.valueText}
    >
      <div class="flex flex-wrap justify-between gap-x-3 wrap-anywhere">
        <bdi>{item.label}</bdi>
        <bdi class="text-muted tabular-nums">{item.valueText ?? item.value}</bdi>
      </div>
      <div class="h-2 overflow-hidden rounded-full bg-border">
        <div
          class="h-full rounded-full bg-(--color-button-action)"
          style:width={100 * (item.value / item.max) + '%'}
        ></div>
      </div>
    </div>
  {/if}
{/snippet}

<div class="max-w-prose min-w-0">
  {@render node(content.root)}
</div>
