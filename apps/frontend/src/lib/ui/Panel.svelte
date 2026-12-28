<!--
@component

The standard durable content frame. It provides a title band and an inset work
plane for forms, summaries, record tables, and dense matrices. Inside
PaneContent, it becomes a flat section below 768px. Standalone panels keep
their frames.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';

  let {
    title,
    titleContent,
    subtitle,
    icon,
    count,
    children,
    actions,
    compactActions = false,
    layout = 'form',
    topEdge = 'solid',
    bottomEdge = 'solid',
    fillHeight = false
  }: {
    title?: string;
    /** Optional rich title content, with title kept as a plain-text fallback. */
    titleContent?: Snippet;
    /** Muted text below the title. */
    subtitle?: string | Snippet;
    icon?: string;
    count?: number;
    children: Snippet;
    actions?: Snippet;
    /** Use the natural title width and keep actions end-aligned, even if they wrap. */
    compactActions?: boolean;
    /** Use options for option rows alone or flush when the child supplies its own spacing. */
    layout?: 'form' | 'options' | 'flush';
    /** First visible content in a form panel. Labels and prose include line spacing. */
    topEdge?: 'solid' | 'text';
    /** Last visible content in a form panel. A range includes space below its grip. */
    bottomEdge?: 'solid' | 'text' | 'range';
    /** Let a dense child, such as a matrix, fill a flex page's remaining height. */
    fillHeight?: boolean;
  } = $props();
</script>

<div
  data-panel
  class={['overflow-hidden panel-shell', fillHeight ? 'flex min-h-0 flex-1 flex-col' : 'shrink-0']}
>
  {#if title}
    <div
      class={[
        'flex flex-wrap items-center justify-between gap-x-4 gap-y-3 panel-header px-6 py-3',
        compactActions && 'max-md:gap-x-1'
      ]}
    >
      <div
        class={['flex min-w-0 flex-col gap-1', compactActions ? 'flex-auto' : 'flex-[1_1_18rem]']}
      >
        <h2 class="flex items-center gap-2 text-base font-semibold text-text-top">
          {#if icon}
            <span aria-hidden="true" class={icon}></span>
          {/if}
          {#if titleContent}{@render titleContent()}{:else}{title}{/if}
          {#if count !== undefined}
            <span class="text-muted">({count})</span>
          {/if}
        </h2>
        {#if subtitle}
          <p class="max-w-full min-w-0 text-sm text-muted">
            {#if typeof subtitle === 'string'}
              {subtitle}
            {:else}
              {@render subtitle()}
            {/if}
          </p>
        {/if}
      </div>
      {#if actions}
        <div
          class={[
            'flex max-w-full flex-wrap items-center gap-2 max-md:has-[input]:w-full',
            compactActions && 'ms-auto'
          ]}
        >
          {@render actions()}
        </div>
      {/if}
    </div>
  {/if}
  <div
    data-panel-frame
    class={[
      title || layout === 'flush' ? 'px-1 pb-1' : 'p-1',
      fillHeight && 'flex min-h-0 flex-1 flex-col'
    ]}
  >
    <div
      class={[
        'panel-inset',
        layout === 'form' && [
          'px-5',
          topEdge === 'text' ? 'pt-4' : 'pt-5',
          bottomEdge === 'text' ? 'pb-4' : bottomEdge === 'range' ? 'pb-2' : 'pb-5'
        ],
        layout === 'options' && 'panel-inset-options',
        layout === 'flush' && 'panel-inset-flush',
        fillHeight && 'flex min-h-0 flex-1 flex-col'
      ]}
    >
      {@render children()}
    </div>
  </div>
</div>
