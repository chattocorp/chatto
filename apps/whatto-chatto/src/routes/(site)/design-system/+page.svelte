<script lang="ts">
  import Controls from '$lib/design/Controls.svelte';
  import DemoFrame from '$lib/design/DemoFrame.svelte';
  import { DESIGN_GUIDE, DESIGN_SECTIONS } from '$lib/design/tour';
  import { REPO_BLOB, SITE } from '$lib/site';
  import { chapterColours } from '$lib/ui/chapter-colours';
  import Text from '$lib/ui/Text.svelte';

  const fileName = (path: string) => path.split('/').pop();
</script>

<svelte:head>
  <title>Design system · {SITE}</title>
  <meta
    name="description"
    content="A tour of the design system of the Chatto web app, with live components and the rules for their use."
  />
</svelte:head>

<main class="max-w-wide mx-auto px-4 pt-28 md:px-8 md:pt-36">
  <header class="relative pb-10">
    <p class="kicker m-0 flex items-center gap-2">
      <span class="icon-[lucide--swatch-book] size-4"></span>Design system
    </p>
    <h1 class="text-ink m-0 mt-5 text-6xl leading-[0.9] font-bold tracking-[-0.05em] md:text-8xl">
      The parts<br />of the <span class="hl">app</span>
    </h1>
    <p class="text-soft max-w-measure m-0 mt-8 text-xl leading-relaxed font-light md:text-2xl">
      The Chatto web app is built from a small set of shared parts. This page shows the best of
      them.
    </p>
    <p class="text-soft max-w-measure m-0 mt-4 text-lg leading-relaxed">
      Each example is the real component of the web app, with its real styles. The controls below
      are the appearance settings of the app. Change them, and each example follows.
    </p>
    <span
      class="sticker bg-pink absolute top-4 right-0 hidden text-white lg:inline-flex"
      style="--tilt: 6deg"
    >
      <span class="icon-[lucide--zap] size-3.5"></span>Live components
    </span>
  </header>

  <Controls />

  {#each DESIGN_SECTIONS as section, i (section.id)}
    {@const colours = chapterColours(i + 1)}
    <section id={section.id} class="border-rule mt-16 scroll-mt-40 border-t pt-14 md:mt-20">
      <div class="grid gap-x-16 gap-y-6 lg:grid-cols-[5fr_7fr]">
        <div class="relative">
          <span class="grid size-12 place-items-center rounded-2xl {colours.badge}">
            <span class="{section.icon} size-6"></span>
          </span>
          <h2
            class="text-ink m-0 mt-5 text-4xl leading-[1] font-bold tracking-[-0.03em] md:text-5xl"
          >
            {section.title}
          </h2>
          <p class="text-soft m-0 mt-5 text-lg leading-relaxed"><Text text={section.lede} /></p>
        </div>
        <ul class="text-soft m-0 list-none space-y-3 p-0 text-[16.5px] leading-relaxed lg:pt-16">
          {#each section.rules as rule (rule)}
            <li class="flex gap-3">
              <span class="icon-[lucide--arrow-right] mt-1.5 size-4 shrink-0 {colours.text}"></span>
              <span><Text text={rule} /></span>
            </li>
          {/each}
        </ul>
      </div>

      <div class="mt-10"><DemoFrame demo={section.demo} title="Live demo: {section.title}" /></div>

      <p class="m-0 mt-4 flex flex-wrap items-center gap-1.5">
        <span class="text-dim mr-1 text-[13px]">Source</span>
        {#each section.sources as source (source)}
          <a
            href="{REPO_BLOB}/{source}"
            title={source}
            class="bg-panel text-soft hover:text-accent rounded-full px-2.5 py-0.5 font-mono text-[11.5px] no-underline transition-colors"
            >{fileName(source)}</a
          >
        {/each}
      </p>
    </section>
  {/each}

  <section class="border-rule mt-20 border-t pt-14">
    <p class="kicker m-0 flex items-center gap-2.5">
      <span class="icon-[lucide--compass] size-4"></span>The complete system
    </p>
    <h2
      class="text-ink m-0 mt-4 max-w-3xl text-3xl leading-tight font-light tracking-tight md:text-4xl"
    >
      This page is a selection
    </h2>
    <div class="mt-10 grid gap-4 md:grid-cols-2">
      <a
        href="{REPO_BLOB}/{DESIGN_GUIDE}"
        class="group bg-raised rounded-3xl p-7 no-underline transition duration-300 hover:-translate-y-1 hover:-rotate-1 hover:shadow-lg"
      >
        <span class="icon-[lucide--book-open-text] text-accent size-8"></span>
        <span
          class="text-ink group-hover:text-accent mt-4 block text-[21px] font-semibold tracking-tight"
          >The design system guide</span
        >
        <span class="text-dim mt-1 block text-[15.5px] leading-relaxed">
          All rules, with the reasons: which part to use for each need, and what to avoid.
        </span>
      </a>
      <div class="bg-raised rounded-3xl p-7">
        <span class="icon-[lucide--library-big] text-pink size-8"></span>
        <span class="text-ink mt-4 block text-[21px] font-semibold tracking-tight">Storybook</span>
        <span class="text-dim mt-1 block text-[15.5px] leading-relaxed">
          The catalogue of each component in each state. Run
          <code class="code">mise storybook</code> in the repository.
        </span>
      </div>
    </div>
  </section>
</main>
