<script lang="ts">
  // A link to a deep-dive chapter: its number, its icon, its title, and its summary.
  import type { DeepDiveSummary } from '$lib/server/deep-dives';
  import { chapterColours } from './chapter-colours';

  let { chapter }: { chapter: DeepDiveSummary } = $props();
  const colours = $derived(chapterColours(chapter.number));
</script>

<a
  href="/deep-dives/{chapter.slug}"
  class="group bg-raised relative flex h-full flex-col overflow-hidden rounded-3xl p-6 no-underline shadow-lg transition duration-300 hover:-translate-y-1 hover:-rotate-1"
>
  <span
    class="pointer-events-none absolute -top-6 -right-1 text-[130px] leading-none font-bold tracking-tighter select-none {colours.numeral}"
    aria-hidden="true">{chapter.number}</span
  >
  <span class="relative grid size-12 place-items-center rounded-2xl {colours.badge}">
    <span class="{chapter.icon} size-6"></span>
  </span>
  <span
    class="text-ink group-hover:text-accent relative mt-6 block text-[21px] font-semibold tracking-tight"
    >{chapter.title}</span
  >
  <span class="text-soft relative mt-2 block text-[15.5px] leading-relaxed">{chapter.summary}</span>
  <span class="text-dim relative mt-auto flex items-center gap-1.5 pt-5 font-mono text-[12px]">
    {chapter.minutes} min
    <span class="icon-[lucide--arrow-right] size-3.5 transition group-hover:translate-x-1"></span>
  </span>
</a>
