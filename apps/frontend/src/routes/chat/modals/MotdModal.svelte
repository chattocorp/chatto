<script lang="ts">
  import { serverRegistry } from '$lib/client';
  import MarkdownContent from '$lib/components/MarkdownContent.svelte';
  import { m } from '$lib/i18n/messages';
  import { Dialog } from '$lib/ui';
  import { Button } from '$lib/ui/form';

  let { motd, serverId, onclose }: { motd: string; serverId?: string; onclose: () => void } =
    $props();
  let visible = $state(true);
</script>

<Dialog bind:visible title={m('common.message_of_the_day')} {onclose}>
  <MarkdownContent
    source={motd}
    emojiSource={serverId !== undefined ? (serverRegistry.tryGetStore(serverId) ?? null) : null}
  />
  {#snippet dismissAction()}
    <Button variant="secondary" defaultAction onclick={() => (visible = false)}>
      {m('ui.close')}
    </Button>
  {/snippet}
</Dialog>
