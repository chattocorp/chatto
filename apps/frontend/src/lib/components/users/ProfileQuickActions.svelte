<!--
@component

Compact icon actions for a profile: open a conversation, mention the user in
the current composer, and search their messages. All actions have equal
weight; each button has an accessible name and a tooltip. An action shows only
when the host supplies its callback, so hosts decide availability and
permissions. Renders inside the header's action row.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { CompactActionButton } from '$lib/ui';

  type QuickAction = {
    id: 'message' | 'mention' | 'search';
    icon: string;
    label: string;
    run: () => void;
  };

  let {
    onSendMessage,
    onMention,
    onSearchMessages
  }: {
    onSendMessage?: () => void;
    onMention?: () => void;
    onSearchMessages?: () => void;
  } = $props();

  const actions = $derived(
    [
      onSendMessage && {
        id: 'message',
        icon: 'icon-[uil--comment-alt-message]',
        label: m('chat.user_menu.send_message'),
        run: onSendMessage
      },
      onMention && {
        id: 'mention',
        icon: 'icon-[uil--at]',
        label: m('chat.profile.actions.mention'),
        run: onMention
      },
      onSearchMessages && {
        id: 'search',
        icon: 'icon-[uil--search]',
        label: m('chat.profile.actions.search_messages'),
        run: onSearchMessages
      }
    ].filter((action): action is QuickAction => !!action)
  );
</script>

{#each actions as action (action.id)}
  <CompactActionButton
    label={action.label}
    data-testid={`profile-action-${action.id}`}
    onclick={action.run}
  >
    <span class={['iconify', action.icon]} aria-hidden="true"></span>
  </CompactActionButton>
{/each}
