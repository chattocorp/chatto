<script lang="ts">
  import { userPreferences } from '$lib/state/userPreferences.svelte';
  import { emojiImages, type EmojiSource } from '$lib/markdownCustomEmojis';
  import { m } from '$lib/i18n/messages';
  import type { Attachment } from 'svelte/attachments';
  import MarkdownHtml from './MarkdownHtml.svelte';

  let {
    motd,
    emojiSource,
    onclick,
    enhanceLink
  }: {
    motd: string;
    emojiSource?: EmojiSource;
    onclick: () => void;
    /** Optional owner-supplied link enhancement, such as Chatto link pills. */
    enhanceLink?: Attachment<HTMLAnchorElement>;
  } = $props();
  /** The header shows the first line only; the dialog shows the complete message. */
  const firstLine = $derived(motd.split(/\r?\n/).find((line) => line.trim()) ?? '');
  const html = $derived.by(() => {
    const body = firstLine;
    return import('$lib/markdown').then(({ renderInlineMarkdown }) =>
      renderInlineMarkdown(body, { customEmojis: true })
    );
  });
</script>

<!-- @component Single-line MOTD preview: the first line of the message. The owner opens the full message. -->
<div class="flex min-w-0 flex-1 justify-center">
  <div
    data-testid="motd-content"
    data-press-surface
    class="app-header-text-action max-w-full text-sm"
    dir="auto"
  >
    <!-- Keep the modal trigger and Markdown links as separate controls. -->
    <button
      data-press-feedback="surface"
      type="button"
      class="absolute inset-0 cursor-pointer rounded-lg focus-visible:outline-2 focus-visible:outline-action"
      aria-label={m('common.message_of_the_day')}
      aria-haspopup="dialog"
      {onclick}
    ></button>
    <div
      data-testid="motd-preview"
      class="prose prose-compact pointer-events-none max-w-none min-w-0 truncate [&_a]:pointer-events-auto [&_a]:relative"
    >
      {#await html}
        {firstLine}
      {:then html}
        <MarkdownHtml
          {html}
          emojiImage={emojiImages(emojiSource, userPreferences.reducedMotion)}
          {enhanceLink}
        />
      {:catch}
        {firstLine}
      {/await}
    </div>
  </div>
</div>
