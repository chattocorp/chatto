<script lang="ts">
  // "On this page": the sections of the page, with the section in view
  // highlighted. The server gives the list, so it is there before scripts run.
  import type { Heading } from '$lib/server/markdown';

  let { headings }: { headings: Heading[] } = $props();
  let current = $state<string | null>(null);

  $effect(() => {
    const elements = headings
      .map((heading) => document.getElementById(heading.id))
      .filter((element) => element !== null);
    const observer = new IntersectionObserver(
      (entries) => {
        const visible = entries
          .filter((entry) => entry.isIntersecting)
          .sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top);
        if (visible.length) current = visible[0].target.id;
      },
      { rootMargin: '-80px 0px -65% 0px' }
    );
    elements.forEach((element) => observer.observe(element));
    return () => observer.disconnect();
  });
</script>

{#if headings.length >= 2}
  <nav class="sticky top-24 max-h-[calc(100vh-7rem)] overflow-y-auto" aria-label="On this page">
    <p class="eyebrow mb-3 flex items-center gap-2">
      <span class="icon-[lucide--list] size-3.5"></span>On this page
    </p>
    <ul class="border-rule m-0 list-none space-y-0.5 border-l p-0 text-[13.5px]">
      {#each headings as heading (heading.id)}
        <li>
          <a
            href="#{heading.id}"
            class="-ml-px block border-l py-1 pl-3 leading-snug no-underline transition-colors {current ===
            heading.id
              ? 'border-accent text-ink'
              : 'text-dim hover:text-ink border-transparent'}">{heading.text}</a
          >
        </li>
      {/each}
    </ul>
  </nav>
{/if}
