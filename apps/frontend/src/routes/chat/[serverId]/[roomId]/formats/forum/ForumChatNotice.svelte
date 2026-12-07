<!--
@component
Notice above the chat timeline of a Forum room. The timeline holds the
messages from before the room became a Forum room. Message links and search
results open it; "Back to topics" returns to the topic list.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import Button from '$lib/ui/form/Button.svelte';

  let { onShowTopics }: { onShowTopics: () => void } = $props();
</script>

<div
  class="flex flex-wrap items-center justify-between gap-2 bg-surface px-4 py-2 text-sm text-muted"
  role="note"
  data-testid="forum-chat-notice"
>
  <span>{m('room.forum.chat_notice')}</span>
  <Button size="sm" variant="secondary" onclick={onShowTopics}>
    <span class="iconify icon-[uil--arrow-left] rtl:-scale-x-100" aria-hidden="true"></span>
    {m('room.forum.back_to_topics')}
  </Button>
</div>
