<script lang="ts">
  import OnThisPage from '$lib/shell/OnThisPage.svelte';
  import PageHeader from '$lib/shell/PageHeader.svelte';
  import { SITE } from '$lib/site';

  let { data } = $props();

  const headings = $derived(data.glossary.map(({ id, title }) => ({ id, text: title })));
</script>

<svelte:head>
  <title>Glossary · {SITE}</title>
  <meta
    name="description"
    content="The words that Chatto uses for its screens, its concepts, and its server."
  />
</svelte:head>

<div
  class="max-w-wide mx-auto grid gap-x-16 px-4 pt-28 md:px-8 md:pt-32 xl:grid-cols-[minmax(0,1fr)_220px]"
>
  <main class="max-w-[80ch] min-w-0">
    <PageHeader kicker="Glossary" icon="icon-[lucide--book-a]" title="The words of Chatto">
      <p class="m-0">
        One name for each thing, in the code, in the app, and in conversation. This page shows
        <code class="code">docs/GLOSSARY.md</code> of the repository.
      </p>
    </PageHeader>

    {#each data.glossary as section (section.id)}
      <section class="mb-16">
        <h2 id={section.id} class="kicker m-0 flex items-center gap-2.5">
          {section.title}
          <span class="text-faint font-mono tracking-normal">{section.entries.length}</span>
        </h2>
        {#if section.introHtml}
          <div class="prose text-dim mt-3 text-[15.5px]">
            <!-- Rendered from the glossary at build time, raw HTML disabled -->
            {@html section.introHtml}
          </div>
        {/if}
        <dl class="m-0 mt-6">
          {#each section.entries as entry (entry.id)}
            <div
              id={entry.id}
              class="border-rule target:bg-accent/8 -mx-4 scroll-mt-24 rounded-lg border-t px-4 py-4"
            >
              <dt class="text-ink text-[17px] font-medium">
                <a href="#{entry.id}" class="hover:text-accent no-underline">
                  <!-- Rendered from the glossary at build time, raw HTML disabled -->
                  {@html entry.termHtml}
                </a>
              </dt>
              <dd class="prose m-0 mt-1.5 text-[15.5px] leading-relaxed">
                <!-- Rendered from the glossary at build time, raw HTML disabled -->
                {@html entry.html}
              </dd>
            </div>
          {/each}
        </dl>
      </section>
    {/each}
  </main>

  <aside class="hidden xl:block"><OnThisPage {headings} /></aside>
</div>
