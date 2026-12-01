<script lang="ts">
  // A tilted band of text that moves from right to left without end. It is
  // decoration: a screen reader does not read it.
  import Sparkle from './Sparkle.svelte';

  let { items }: { items: string[] } = $props();
</script>

<div
  class="relative z-10 -mx-4 -rotate-[1.5deg] overflow-hidden bg-lime text-on-lime py-4"
  aria-hidden="true"
>
  <!-- The text is there two times. When the first copy has left, the second
       copy is where the first copy started. -->
  <div class="animate-marquee flex w-max">
    {#each [0, 1] as copy (copy)}
      <ul class="m-0 flex shrink-0 list-none items-center p-0">
        {#each items as item (item)}
          <li
            class="flex items-center text-[22px] font-semibold tracking-tight whitespace-nowrap md:text-[28px]"
          >
            <span class="px-6">{item}</span>
            <Sparkle class="text-pink size-5 md:size-6" />
          </li>
        {/each}
      </ul>
    {/each}
  </div>
</div>
