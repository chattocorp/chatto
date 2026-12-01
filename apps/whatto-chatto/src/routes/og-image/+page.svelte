<script lang="ts">
  // The source of the link preview image, `static/og.png`. This page is a
  // drawing of 1200 by 630 pixels. `pnpm og:render` takes a picture of it. See
  // the "Link preview image" section of AGENTS.md.
  import '../../app.css';
  import Sparkle from '$lib/ui/Sparkle.svelte';

  const FACTS = [
    ['48155', 'evt.room.R8rLgz.', 'message_posted'],
    ['48156', 'evt.room.Rm4Tza.', 'member_joined'],
    ['48157', 'evt.room.R8rLgz.', 'reaction_added'],
    ['48158', 'evt.user.U3kQw1.', 'profile_updated'],
    ['48159', 'evt.room.R8rLgz.', 'message_posted']
  ];
  const BAND = [
    'One binary',
    'One log of facts',
    'No SQL database',
    'State is computed'
  ];
</script>

<svelte:head>
  <title>Link preview image</title>
  <meta name="robots" content="noindex" />
</svelte:head>

<!-- The colours are fixed, so the picture does not depend on the colour scheme of the system. -->
<div
  id="og"
  class="relative h-[630px] w-[1200px] overflow-hidden"
  style="--bg:#fafafa; --ink:#171717; --soft:#404040; --accent:#0284c7; --pink:#f0257e; --terminal:#111111; background: radial-gradient(52rem 30rem at 92% -18%, rgb(2 132 199 / 0.16), transparent 70%), #fafafa;"
>
  <p class="kicker absolute top-[58px] left-[72px] m-0 text-[17px]">Chatto, from the inside</p>

  <h1
    class="text-ink absolute top-[92px] left-[66px] m-0 text-[178px] leading-[0.82] font-bold tracking-[-0.055em]"
  >
    Whatto<br />Chatto<span class="text-pink inline-block origin-bottom rotate-[10deg]">?</span>
  </h1>
  <Sparkle class="text-accent absolute top-[62px] left-[618px] size-[86px] rotate-[14deg]" />

  <p class="text-ink absolute top-[418px] left-[72px] m-0 text-[40px] leading-none font-light">
    How Chatto works, and <em class="hl font-medium">why</em>.
  </p>

  <div class="absolute top-[150px] left-[742px] w-[420px] rotate-[4deg]">
    <span
      class="sticker bg-pink absolute -top-5 -left-9 z-10 text-[17px] text-white"
      style="--tilt: -9deg"
    >
      <span class="icon-[lucide--ban] size-4"></span>No SQL inside
    </span>
    <div class="bg-terminal text-on-terminal rounded-2xl px-6 pt-5 pb-6 shadow-2xl">
      <p class="m-0 flex items-center gap-2 font-mono text-[14px] opacity-60">
        <span class="bg-pink size-2.5 rounded-full"></span>EVT · append only
      </p>
      <ol class="m-0 mt-3 list-none p-0 font-mono text-[15.5px] leading-[2.05]">
        {#each FACTS as [sequence, subject, event], i (sequence)}
          <li class="flex gap-3 whitespace-nowrap">
            <span class="opacity-40">{sequence}</span>
            <span
              ><span class="opacity-60">{subject}</span><span
                class={i === FACTS.length - 1 ? 'text-lime' : ''}>{event}</span
              ></span
            >
          </li>
        {/each}
      </ol>
    </div>
  </div>

  <div
    class="bg-lime text-on-lime absolute top-[512px] -left-10 flex w-[1280px] -rotate-[2.2deg] items-center justify-center py-[18px]"
  >
    <!-- Every item fits in the picture: no text is cut off at the edges. -->
    {#each BAND as item, i (item)}
      {#if i > 0}<Sparkle class="text-pink size-6 shrink-0" />{/if}
      <span class="px-5 text-[30px] font-semibold tracking-tight whitespace-nowrap">{item}</span>
    {/each}
  </div>

  <p class="text-ink absolute right-[40px] bottom-[20px] m-0 font-mono text-[19px] font-medium">
    whatto.chatto.run
  </p>
</div>
