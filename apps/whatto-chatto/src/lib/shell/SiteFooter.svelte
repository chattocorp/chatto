<script lang="ts">
  import { REPO, SITE } from '$lib/site';
</script>

<footer class="border-rule mt-24 overflow-hidden border-t">
  <div
    class="max-w-wide text-dim mx-auto flex flex-wrap items-center gap-x-8 gap-y-2 px-4 py-8 text-[14px] md:px-8"
  >
    <p class="m-0">
      {SITE} is built from the
      <a href={REPO} class="text-soft hover:text-accent">Chatto repository</a>. The records and the
      glossary are the files in <code class="code">docs/</code>.
    </p>
    <p class="m-0 md:ml-auto">
      <a href="https://docs.chatto.run" class="text-soft hover:text-accent"
        >Documentation for operators</a
      >
    </p>
  </div>
  <!-- The name of the site, too large for the page. Decoration. -->
  <p
    class="text-panel m-0 -mb-[0.2em] text-center text-[19vw] leading-[0.8] font-bold tracking-[-0.06em] whitespace-nowrap select-none"
    aria-hidden="true"
  >
    Whatto Chatto?
  </p>
</footer>
