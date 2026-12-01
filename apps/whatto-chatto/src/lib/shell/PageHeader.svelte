<script lang="ts">
  // The head of a page: a label with an icon, the title, and an introduction.
  import type { Snippet } from 'svelte';

  let {
    kicker,
    icon,
    title,
    children
  }: { kicker: string; icon: string; title: string; children?: Snippet } = $props();
</script>

<header class="border-rule mb-10 border-b pb-8">
  <p class="kicker mb-4 flex items-center gap-2"><span class="{icon} size-4"></span>{kicker}</p>
  <h1 class="text-ink m-0 text-4xl leading-[1.1] font-light tracking-tight md:text-5xl">{title}</h1>
  {#if children}
    <div class="max-w-measure text-soft mt-5 space-y-3 text-lg leading-relaxed font-light">
      {@render children()}
    </div>
  {/if}
</header>
