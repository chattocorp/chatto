<!--
@component

Labelled actions for the Profile View: open a conversation, mention the user
in the current composer, and search their messages. All actions have equal
weight. An action shows only when the host supplies its callback, so hosts
decide availability and permissions. Renders inside the header's action row.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import ProfileActionButton from './ProfileActionButton.svelte';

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
        label: m('chat.profile.actions.message'),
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
        label: m('chat.profile.actions.search'),
        run: onSearchMessages
      }
    ].filter((action): action is QuickAction => !!action)
  );
</script>

{#each actions as action (action.id)}
  <ProfileActionButton
    icon={action.icon}
    label={action.label}
    data-testid={`profile-action-${action.id}`}
    onclick={action.run}
  />
{/each}
