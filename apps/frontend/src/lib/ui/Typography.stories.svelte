<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  const { Story } = defineMeta({
    title: 'Foundations/Typography',
    tags: ['autodocs']
  });
</script>

<Story name="Type scale" asChild>
  <div class="flex max-w-prose flex-col gap-2">
    <p class="text-xs text-muted">text-xs — labels, timestamps</p>
    <p class="text-sm text-muted">text-sm — secondary copy, hints</p>
    <p class="text-base">text-base — body (default)</p>
    <p class="text-lg">text-lg</p>
    <p class="text-xl">text-xl</p>
    <p class="text-2xl">text-2xl</p>
    <p class="text-3xl font-bold">text-3xl bold</p>
    <a class="mt-2 w-fit text-sm link" href="https://tailwindcss.com/docs/font-size">
      Tailwind font-size reference
    </a>
  </div>
</Story>

<Story name="Titles" asChild>
  <div class="flex max-w-3xl flex-col gap-6">
    <section class="flex flex-col gap-2">
      <div class="text-xs text-muted">title-hero — welcome pages</div>
      <h2 class="title-hero">Find your way around Chatto.</h2>
    </section>
    <section class="flex flex-col gap-2">
      <div class="text-xs text-muted">title-page — the thing that a page or panel shows</div>
      <h2 class="title-page">Moderator</h2>
    </section>
    <section class="flex flex-col gap-2">
      <div class="text-xs text-muted">title-section — dialogs, forms and card groups</div>
      <h2 class="title-section">App preferences</h2>
    </section>
  </div>
</Story>

<Story name="Polish rules" asChild>
  <div class="flex max-w-prose flex-col gap-5">
    <section class="flex flex-col gap-2">
      <div class="text-xs text-muted uppercase">balanced headings</div>
      <h2 class="max-w-sm title-page">
        Server administration controls that stay readable on narrow panes
      </h2>
    </section>

    <section class="flex flex-col gap-2">
      <div class="text-xs text-muted uppercase">pretty body copy</div>
      <p class="max-w-md text-muted">
        Short interface descriptions should avoid lonely trailing words while keeping natural line
        lengths in cards, dialogs, settings panels, and empty states.
      </p>
    </section>

    <section class="flex flex-col gap-2">
      <div class="text-xs text-muted uppercase">tabular numbers</div>
      <div class="font-mono text-lg tabular-nums">713 · 48,221 · 3</div>
    </section>
  </div>
</Story>

<Story name="Families" asChild>
  <div class="flex flex-col gap-3">
    <div>
      <div class="text-xs text-muted uppercase">font-sans (default)</div>
      <p class="font-sans text-lg">
        IBM Plex Sans Variable — The quick brown fox jumps over the lazy dog. 0123456789
      </p>
    </div>
    <div>
      <div class="text-xs text-muted uppercase">font-mono</div>
      <p class="font-mono text-lg">
        IBM Plex Mono — The quick brown fox jumps over the lazy dog. 0123456789
      </p>
    </div>
  </div>
</Story>

<Story name="Weights & styles" asChild>
  <div class="flex flex-col gap-1">
    <p class="font-light">font-light — Light weight body</p>
    <p>font-normal — Normal body</p>
    <p class="font-medium">font-medium — Medium weight</p>
    <p class="font-semibold">font-semibold — Semibold (used for headings)</p>
    <p class="font-bold">font-bold</p>
    <p class="italic">italic — emphasized text</p>
  </div>
</Story>
