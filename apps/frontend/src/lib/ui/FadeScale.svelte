<!--
@component

Fade and gently zoom content when a containing conditional block opens or closes.
Uses shared compact motion timing and skips animation for reduced motion.
Set introOnly to remove the content immediately when dismissed.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { ClassValue } from 'svelte/elements';
  import { scale } from 'svelte/transition';
  import { cubicInOut } from 'svelte/easing';
  import { COMPACT_MOTION_DURATION_MS, expoOutTransition } from './motion';

  let {
    children,
    class: className,
    id,
    testId,
    introOnly = false
  }: {
    children: Snippet;
    class?: ClassValue;
    id?: string;
    testId?: string;
    /** Animate entry only. Dismissal releases the layout space immediately. */
    introOnly?: boolean;
  } = $props();
  const wrapperClass = $derived([
    'min-w-0',
    !introOnly && 'origin-bottom-left rtl:origin-bottom-right',
    className
  ]);
  const intro = () => ({ ...expoOutTransition(COMPACT_MOTION_DURATION_MS), start: 0.96 });
</script>

{#if introOnly}
  <div {id} class={wrapperClass} data-testid={testId} in:scale|global={intro()}>
    {@render children()}
  </div>
{:else}
  <div
    {id}
    class={wrapperClass}
    data-testid={testId}
    in:scale|global={intro()}
    out:scale|global={{
      ...expoOutTransition(COMPACT_MOTION_DURATION_MS),
      easing: cubicInOut,
      start: 0.96
    }}
  >
    {@render children()}
  </div>
{/if}
