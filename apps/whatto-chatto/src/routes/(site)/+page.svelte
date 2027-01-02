<script lang="ts">
  import Meta from '$lib/shell/Meta.svelte';
  import { REPO_BLOB, SITE, TAGLINE } from '$lib/site';
  import {
    API_MORE,
    API_REFS,
    IDEAS,
    JOURNEY,
    REPLICA_MORE,
    REPLICA_REFS,
    SCALING_MORE,
    SCALING_REFS,
    STORES
  } from '$lib/tour';
  import ChapterCard from '$lib/ui/ChapterCard.svelte';
  import FactLog from '$lib/ui/FactLog.svelte';
  import Marquee from '$lib/ui/Marquee.svelte';
  import RecordRefs from '$lib/ui/RecordRefs.svelte';
  import Sparkle from '$lib/ui/Sparkle.svelte';
  import Text from '$lib/ui/Text.svelte';

  let { data } = $props();

  const section = 'max-w-wide mx-auto px-4 py-20 md:px-8 md:py-28';

  // Each idea card has its own colour and its own tilt. A card goes straight
  // when the pointer is on it.
  const CARDS = [
    { tilt: '-rotate-[1.6deg]', badge: 'bg-accent text-bg', numeral: 'text-accent/15' },
    { tilt: 'rotate-[1.2deg]', badge: 'bg-pink text-white', numeral: 'text-pink/15' },
    { tilt: '-rotate-[0.8deg]', badge: 'bg-lime text-on-lime', numeral: 'text-ink/10' },
    { tilt: 'rotate-[1.8deg]', badge: 'bg-ink text-bg', numeral: 'text-ink/10' }
  ];
  const heading =
    'text-ink m-0 mt-4 max-w-3xl text-3xl leading-tight font-light tracking-tight md:text-4xl';
  const lede = 'text-soft m-0 mt-5 max-w-measure text-lg leading-relaxed font-light';
</script>

<!-- A link from a part of the overview to the chapter that explains it. -->
{#snippet more(slug: string)}
  <a
    href="/deep-dives/{slug}"
    class="group text-ink hover:text-pink relative mt-4 inline-flex items-center gap-1.5 text-[14.5px] font-semibold no-underline"
  >
    {data.chapters[slug].title}
    <span class="icon-[lucide--arrow-right] size-4 transition group-hover:translate-x-1"></span>
  </a>
{/snippet}

<Meta
  full
  title="{SITE}: {TAGLINE}"
  description="How the Chatto server works, in plain words, with the decision records behind each part."
/>

<header class="max-w-wide relative mx-auto px-4 pt-32 pb-20 md:px-8 md:pt-40 md:pb-28">
  <div class="grid items-end gap-x-12 gap-y-14 lg:grid-cols-[minmax(0,1fr)_380px]">
    <div class="relative">
      <p class="kicker m-0">Chatto, from the inside</p>
      <h1
        class="text-ink relative m-0 mt-4 text-[clamp(4.25rem,15.5vw,13.5rem)] leading-[0.82] font-bold tracking-[-0.055em]"
      >
        Whatto<br />
        <span class="whitespace-nowrap">
          Chatto<span class="text-pink inline-block origin-bottom rotate-[10deg]">?</span>
        </span>
        <Sparkle
          class="text-accent animate-spin-slow absolute -top-[0.12em] left-[3.05em] size-[0.42em]"
        />
      </h1>
      <p class="text-ink m-0 mt-10 text-2xl leading-snug font-light md:text-[34px]">
        How Chatto works, and <em class="hl font-medium">why</em>.
      </p>
      <p class="text-soft max-w-measure m-0 mt-5 text-lg leading-relaxed font-light md:text-xl">
        Read the short version first. Then follow one message through the server. Each statement
        links to the record that decided it.
      </p>
      <div class="mt-9 flex flex-wrap items-center gap-3">
        <a
          href="#short"
          class="bg-ink text-bg group inline-flex items-center gap-2.5 rounded-full px-7 py-3.5 text-[16px] font-semibold no-underline transition hover:-rotate-2 hover:scale-105"
        >
          <span class="icon-[lucide--arrow-down] size-4 transition group-hover:translate-y-0.5"
          ></span>The short version
        </a>
        <a
          href="/records"
          class="bg-panel text-ink inline-flex items-center gap-2.5 rounded-full px-7 py-3.5 text-[16px] font-semibold no-underline transition hover:rotate-2 hover:scale-105"
        >
          <span class="icon-[lucide--library] size-4"></span>Browse the records
        </a>
        <span class="sticker bg-lime text-on-lime ml-2 hidden md:inline-flex" style="--tilt: -5deg">
          {data.counts.adr} decisions, written down
        </span>
      </div>
    </div>
    <div class="relative hidden lg:block">
      <span
        class="sticker bg-pink animate-wobble absolute -top-5 -left-8 z-10 text-white"
        style="--tilt: -8deg"
      >
        <span class="icon-[lucide--ban] size-3.5"></span>No SQL inside
      </span>
      <FactLog />
    </div>
  </div>
</header>

<Marquee
  items={[
    'One binary',
    'One log of facts',
    'No SQL database',
    'State is computed',
    'Facts, not rows',
    'Read your own writes',
    `${data.counts.adr} decisions`,
    `${data.counts.fdr} features`
  ]}
/>

<section id="short" class={section}>
  <p class="kicker m-0 flex items-center gap-2.5">
    <span class="icon-[lucide--telescope] size-4"></span>The short version
  </p>
  <h2 class={heading}>Four ideas explain <span class="hl">most</span> of Chatto</h2>
  <ul class="m-0 mt-12 grid list-none gap-4 p-0 sm:grid-cols-2 xl:grid-cols-4">
    {#each IDEAS as idea, i (idea.title)}
      {@const card = CARDS[i % CARDS.length]}
      <li
        class="bg-raised relative flex flex-col overflow-hidden rounded-3xl p-6 shadow-lg transition duration-300 hover:z-10 hover:scale-[1.03] hover:rotate-0 {card.tilt}"
      >
        <span
          class="pointer-events-none absolute -top-7 -right-2 text-[150px] leading-none font-bold tracking-tighter select-none {card.numeral}"
          aria-hidden="true">{i + 1}</span
        >
        <span class="relative grid size-12 place-items-center rounded-2xl {card.badge}">
          <span class="{idea.icon} size-6"></span>
        </span>
        <h3 class="text-ink relative m-0 mt-6 text-[22px] font-semibold tracking-tight">
          {idea.title}
        </h3>
        <p class="text-soft m-0 mt-2 mb-5 text-[15.5px] leading-relaxed">
          <Text text={idea.text} />
        </p>
        <RecordRefs ids={idea.refs} records={data.refs} class="mt-auto" />
        {@render more(idea.more)}
      </li>
    {/each}
  </ul>
</section>

<section id="journey" class="{section} border-rule border-t">
  <div class="grid gap-12 lg:grid-cols-[4fr_7fr] lg:gap-20">
    <div class="lg:sticky lg:top-28 lg:self-start">
      <p class="kicker m-0 flex items-center gap-2.5">
        <span class="icon-[lucide--route] size-4"></span>Follow one message
      </p>
      <h2 class={heading}>From the Enter key to another screen</h2>
      <p class={lede}>
        A message goes through six steps. Almost every other change in Chatto, such as a reaction or
        a new room, goes through the same steps.
      </p>
    </div>

    <ol class="relative m-0 list-none p-0">
      <!-- The message, on its way down the line. -->
      <li class="pointer-events-none absolute inset-y-6 left-6 z-10" aria-hidden="true">
        <span
          class="bg-pink animate-travel absolute -left-[7px] size-3.5 rounded-full shadow-[0_0_0_6px_color-mix(in_srgb,var(--pink)_25%,transparent)]"
        ></span>
      </li>
      {#each JOURNEY as step, i (step.title)}
        <li class="relative flex gap-5 pb-12 last:pb-0 md:gap-7">
          <!-- The line that joins a step to the next step. -->
          {#if i < JOURNEY.length - 1}
            <span class="bg-rule absolute top-12 bottom-0 left-6 w-px"></span>
          {/if}
          <span
            class="bg-panel text-ink relative grid size-12 shrink-0 place-items-center rounded-full transition duration-300 hover:scale-110 hover:-rotate-12"
          >
            <span class="{step.icon} size-5"></span>
          </span>
          <div class="min-w-0 pt-1">
            <p class="text-pink m-0 font-mono text-xs font-medium">
              Step {i + 1} of {JOURNEY.length}
            </p>
            <h3 class="text-ink m-0 mt-1 text-[23px] font-semibold tracking-tight">{step.title}</h3>
            <p class="text-soft max-w-measure m-0 mt-2 mb-4 leading-relaxed">
              <Text text={step.text} />
            </p>
            <RecordRefs ids={step.refs} records={data.refs} />
            {@render more(step.more)}
          </div>
        </li>
      {/each}
    </ol>
  </div>
</section>

<section id="data" class="{section} border-rule border-t">
  <p class="kicker m-0 flex items-center gap-2.5">
    <span class="icon-[lucide--database] size-4"></span>Where data goes
  </p>
  <h2 class={heading}>NATS JetStream <span class="hl">is</span> the database</h2>
  <p class={lede}>
    Chatto has no SQL database. All data is in streams and key-value buckets of NATS JetStream. Each
    one has one purpose.
  </p>
  <ul class="m-0 mt-12 grid list-none gap-3 p-0 sm:grid-cols-2 lg:grid-cols-3">
    {#each STORES as store (store.name)}
      <li
        class="bg-raised flex items-start gap-4 rounded-2xl p-5 transition duration-300 hover:-translate-y-1 hover:-rotate-1 hover:shadow-lg"
      >
        <div class="min-w-0 flex-1">
          <p class="text-ink m-0 font-mono text-[13.5px] font-medium">{store.name}</p>
          <p class="text-soft m-0 mt-1.5 text-[15px] leading-relaxed"><Text text={store.text} /></p>
        </div>
        <RecordRefs ids={store.refs} records={data.refs} class="shrink-0" />
      </li>
    {/each}
  </ul>
</section>

<section id="replicas" class="{section} border-rule border-t">
  <div class="grid gap-10 lg:grid-cols-[4fr_7fr] lg:gap-20">
    <div>
      <p class="kicker m-0 flex items-center gap-2.5">
        <span class="icon-[lucide--copy] size-4"></span>More than one server
      </p>
      <h2 class={heading}>Each process builds its own state</h2>
    </div>
    <div>
      <p class="text-soft max-w-measure m-0 text-lg leading-relaxed font-light">
        You can run more than one Chatto process on the same NATS cluster. Each process reads the
        same log and builds its own projections. No process is the leader.
      </p>
      <p class="text-soft max-w-measure m-0 mt-4 mb-5 leading-relaxed">
        A rule that must hold across all processes uses the atomic operations of JetStream. It does
        not use a lock in the memory of one process.
      </p>
      <RecordRefs ids={REPLICA_REFS} records={data.refs} />
      {@render more(REPLICA_MORE)}
    </div>
  </div>
</section>

<section id="scaling" class="{section} border-rule border-t">
  <div class="grid gap-10 lg:grid-cols-[4fr_7fr] lg:gap-20">
    <div>
      <p class="kicker m-0 flex items-center gap-2.5">
        <span class="icon-[lucide--trending-up] size-4"></span>How Chatto scales
      </p>
      <h2 class={heading}>A larger community needs a larger process</h2>
    </div>
    <div>
      <p class="text-soft max-w-measure m-0 text-lg leading-relaxed font-light">
        One server serves one community, and each process keeps all of its projections in memory.
        The memory grows with the history: about 600 bytes for each message.
      </p>
      <p class="text-soft max-w-measure m-0 mt-4 mb-5 leading-relaxed">
        Each process receives a live event once. The server checks who can see it and sends a copy
        to each permitted connection. Search and media conversion can run in separate processes.
      </p>
      <RecordRefs ids={SCALING_REFS} records={data.refs} />
      {@render more(SCALING_MORE)}
    </div>
  </div>
</section>

<section id="api" class="{section} border-rule border-t">
  <div class="grid gap-10 lg:grid-cols-[4fr_7fr] lg:gap-20">
    <div>
      <p class="kicker m-0 flex items-center gap-2.5">
        <span class="icon-[lucide--file-code-2] size-4"></span>The public API
      </p>
      <h2 class={heading}>One schema for the app, for bots, and for you</h2>
    </div>
    <div>
      <p class="text-soft max-w-measure m-0 text-lg leading-relaxed font-light">
        Protocol Buffers files define every request and every live event. The server code, the
        TypeScript types, and the API reference come from these files, so they cannot disagree.
      </p>
      <p class="text-soft max-w-measure m-0 mt-4 mb-5 leading-relaxed">
        Fields have numbers, so a new server can add a field and an old client continues to work.
        The server never sends a stored fact. It maps each fact to a public message.
      </p>
      <RecordRefs ids={API_REFS} records={data.refs} />
      {@render more(API_MORE)}
    </div>
  </div>
</section>

<section id="deep-dives" class="{section} border-rule border-t">
  <p class="kicker m-0 flex items-center gap-2.5">
    <span class="icon-[lucide--microscope] size-4"></span>Deep dives
  </p>
  <h2 class={heading}>Now go into <span class="hl">detail</span></h2>
  <p class={lede}>Each chapter explains one part of Chatto, with the decisions behind it.</p>
  <ol class="m-0 mt-12 grid list-none gap-5 p-0 sm:grid-cols-2 lg:grid-cols-3">
    {#each data.deepDives as chapter (chapter.slug)}
      <li><ChapterCard {chapter} /></li>
    {/each}
  </ol>
</section>

<section class="{section} border-rule border-t">
  <p class="kicker m-0 flex items-center gap-2.5">
    <span class="icon-[lucide--compass] size-4"></span>Go deeper
  </p>
  <h2 class={heading}>The reasons are written down</h2>
  <div class="mt-12 grid gap-4 md:grid-cols-3">
    <a
      href="/records"
      class="group bg-raised rounded-3xl p-7 no-underline transition duration-300 hover:-translate-y-1 hover:-rotate-1 hover:shadow-lg"
    >
      <span class="text-accent text-7xl font-bold tracking-tighter">{data.counts.adr}</span>
      <span class="text-ink group-hover:text-accent mt-3 block text-[19px] font-medium"
        >Architecture decisions</span
      >
      <span class="text-dim mt-1 block text-[15px] leading-relaxed">
        Each record gives one decision, its context, and its consequences.
      </span>
    </a>
    <a
      href="/records"
      class="group bg-raised rounded-3xl p-7 no-underline transition duration-300 hover:-translate-y-1 hover:-rotate-1 hover:shadow-lg"
    >
      <span class="text-pink text-7xl font-bold tracking-tighter">{data.counts.fdr}</span>
      <span class="text-ink group-hover:text-accent mt-3 block text-[19px] font-medium"
        >Feature records</span
      >
      <span class="text-dim mt-1 block text-[15px] leading-relaxed">
        Each record gives the behavior of one feature and the reasons for its design.
      </span>
    </a>
    <a
      href="/glossary"
      class="group bg-raised rounded-3xl p-7 no-underline transition duration-300 hover:-translate-y-1 hover:-rotate-1 hover:shadow-lg"
    >
      <span class="text-ink text-7xl font-bold tracking-tighter">{data.counts.terms}</span>
      <span class="text-ink group-hover:text-accent mt-3 block text-[19px] font-medium"
        >Glossary terms</span
      >
      <span class="text-dim mt-1 block text-[15px] leading-relaxed">
        The words that Chatto uses for its screens, its concepts, and its server.
      </span>
    </a>
  </div>
  <p class="text-dim m-0 mt-10 text-[15px]">
    This page follows the
    <a href="{REPO_BLOB}/docs/architecture/INDEX.md" class="text-soft hover:text-accent"
      >system map</a
    >
    of the repository, which also lists each runtime component and its source file.
  </p>
</section>
