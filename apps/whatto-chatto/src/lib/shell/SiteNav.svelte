<script lang="ts">
  // The top bar: the name of the site, the main pages, and the search button.
  import { page } from '$app/state';
  import { REPO, SITE } from '$lib/site';
  import Sparkle from '$lib/ui/Sparkle.svelte';
  import { openPalette } from './CommandPalette.svelte';

  const LINKS = [
    { href: '/', label: 'Overview', icon: 'icon-[lucide--map]' },
    { href: '/deep-dives', label: 'Deep dives', icon: 'icon-[lucide--microscope]' },
    { href: '/design-system', label: 'Design', icon: 'icon-[lucide--swatch-book]' },
    { href: '/records', label: 'Records', icon: 'icon-[lucide--library]' },
    { href: '/glossary', label: 'Glossary', icon: 'icon-[lucide--book-a]' }
  ];

  let scrolled = $state(false);
  let mac = $state(false);
  $effect(() => {
    mac = /Mac|iPhone|iPad/.test(navigator.platform);
  });

  const active = (href: string) =>
    href === '/' ? page.url.pathname === '/' : page.url.pathname.startsWith(href);
</script>

<svelte:window onscroll={() => (scrolled = window.scrollY > 8)} />

<header
  class="fixed inset-x-0 top-0 z-40 border-b transition-colors duration-300 {scrolled
    ? 'border-rule bg-bg/80 backdrop-blur-xl'
    : 'border-transparent'}"
>
  <nav
    class="max-w-wide mx-auto flex h-16 items-center gap-2 px-4 md:gap-6 md:px-8"
    aria-label="Site"
  >
    <a
      href="/"
      class="group text-ink flex items-center gap-2.5 no-underline"
      aria-label="{SITE}, overview"
    >
      <Sparkle
        class="group-hover:text-pink size-6 transition duration-700 group-hover:rotate-[225deg]"
      />
      <span class="hidden text-[16px] font-semibold tracking-tight sm:block"
        >{SITE}<span class="text-pink">?</span></span
      >
    </a>

    <ul class="m-0 ml-auto flex list-none items-center gap-0.5 p-0">
      {#each LINKS as link (link.href)}
        <li>
          <a
            href={link.href}
            aria-current={active(link.href) ? 'page' : undefined}
            class="flex items-center gap-2 rounded-md px-2.5 py-2 text-[14px] no-underline transition-colors md:px-3 {active(
              link.href
            )
              ? 'bg-panel text-ink'
              : 'text-dim hover:bg-panel hover:text-ink'}"
          >
            <span class="{link.icon} size-[18px] sm:size-4 {active(link.href) ? 'text-accent' : ''}"
            ></span>
            <!-- A narrow screen shows only the icon. The label stays for a screen reader. -->
            <span class="sr-only md:not-sr-only">{link.label}</span>
          </a>
        </li>
      {/each}
    </ul>

    <button
      class="bg-panel text-dim hover:text-ink flex items-center gap-2 rounded-md px-2.5 py-2 text-[13px] transition-colors"
      onclick={openPalette}
      aria-label="Search the site"
    >
      <span class="icon-[lucide--search] size-4"></span>
      <kbd class="text-faint hidden text-[11px] md:block">{mac ? '⌘' : 'Ctrl '}K</kbd>
    </button>

    <a
      href={REPO}
      class="text-dim hover:text-ink hidden size-9 place-items-center rounded-md md:grid"
      aria-label="Chatto on GitHub"
    >
      <span class="icon-[lucide--github] size-[18px]"></span>
    </a>
  </nav>
</header>
