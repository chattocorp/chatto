<script lang="ts">
  // The page for an address that has no page. The web server sends it with
  // the status 404. It has no layout of the site, so it loads the styles itself.
  import '../app.css';
  import { page } from '$app/state';
  import { SITE } from '$lib/site';
  import Sparkle from '$lib/ui/Sparkle.svelte';
</script>

<svelte:head><title>{page.status} · {SITE}</title></svelte:head>

<main class="mx-auto flex min-h-screen max-w-2xl flex-col items-start justify-center px-6 py-20">
  <Sparkle class="text-accent animate-spin-slow size-12" />
  <h1 class="text-ink m-0 mt-8 text-7xl leading-[0.85] font-bold tracking-[-0.05em] md:text-9xl">
    Whatto {page.status}<span class="text-pink">?</span>
  </h1>
  <p class="text-soft m-0 mt-8 text-xl leading-relaxed font-light">
    {page.status === 404
      ? 'This address has no page.'
      : (page.error?.message ?? 'The page did not load.')}
  </p>
  <a
    href="/"
    class="bg-ink text-bg mt-8 inline-flex items-center gap-2.5 rounded-full px-7 py-3.5 text-[16px] font-semibold no-underline transition hover:scale-105 hover:-rotate-2"
  >
    <span class="icon-[lucide--arrow-left] size-4"></span>Go to the overview
  </a>
</main>
