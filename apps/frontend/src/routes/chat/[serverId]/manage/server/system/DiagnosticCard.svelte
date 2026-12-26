<!-- @component A named diagnostic with its status and relevant measurements. -->
<script lang="ts">
  import type { Snippet } from 'svelte';
  let { name, badge, children }: { name: string; badge: Snippet; children: Snippet } = $props();
  const id = $props.id();
</script>

<article aria-labelledby={id} class="min-w-0 surface-box p-4 wrap-anywhere">
  <div class="flex flex-wrap items-start justify-between gap-2">
    <h3 {id} class="min-w-0 flex-1 basis-36 leading-snug font-semibold"><bdi>{name}</bdi></h3>
    {@render badge()}
  </div>
  <div class="text-sm tabular-nums not-empty:mt-2">{@render children()}</div>
</article>
