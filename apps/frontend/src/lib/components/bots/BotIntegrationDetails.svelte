<script lang="ts">
  import type { Snippet } from 'svelte';
  import { DetailList } from '$lib/ui';

  let {
    name,
    children,
    status
  }: {
    name: string;
    /** `DetailItem` components. */
    children: Snippet;
    status?: Snippet;
  } = $props();
</script>

<!-- @component Shared name and metadata layout for bot credentials and outbound endpoints. -->
<div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
  <div class="font-medium text-text-top"><bdi>{name}</bdi></div>
  {@render status?.()}
</div>
<div class="mt-2"><DetailList layout="stacked">{@render children()}</DetailList></div>
