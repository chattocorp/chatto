<!--
@component
Notice above the chat timeline of a Forum room. The timeline holds the
messages from before the room became a Forum room. Message links and search
results open it. The back action of the room header returns to the topic list.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
</script>

<div class="bg-surface px-4 py-2 text-sm text-muted" role="note" data-testid="forum-chat-notice">
  {m('room.forum.chat_notice')}
</div>
