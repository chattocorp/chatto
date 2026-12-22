<!-- @component Story-only room screen with a short conversation, a composer, and members. -->
<script lang="ts">
  import DaySeparator from '$lib/components/DaySeparator.svelte';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import PaneSection from '$lib/components/chat/PaneSection.svelte';
  import ComposerToolbar from '$lib/components/composer/ComposerToolbar.svelte';
  import MessageView from '$lib/components/messages/MessageView.svelte';
  import { IconButton, PaneHeader, ScrollFader, UserCard } from '$lib/ui';
  import ScreenFrame from './ScreenFrame.svelte';
  import ScreenRoomNav from './ScreenRoomNav.svelte';
  import { people } from './fixtures';

  const messages = [
    {
      id: '1',
      actor: people.bob,
      time: '09:12',
      body: 'Morning everyone! The release branch is cut. Please hold back risky merges until **Thursday**.'
    },
    {
      id: '2',
      actor: people.amara,
      time: '09:15',
      body: 'Can somebody look at the flaky upload test? It fails about one in twenty runs.'
    },
    {
      id: '3',
      actor: people.amara,
      time: '09:16',
      compact: true,
      body: 'I have the logs, if that helps.'
    },
    {
      id: '4',
      actor: people.haruka,
      time: '09:31',
      body: 'Found it. The fixture raced the `processing` event:\n\n```ts\nawait upload.finished;\nexpect(preview).toBeVisible();\n```\n\nThe fix is up for review.'
    },
    {
      id: '5',
      actor: people.alice,
      time: '09:40',
      body: '> The fix is up for review.\n\nNice, that was quick! Next steps:\n\n- update the changelog\n- run the upgrade test\n- tag the release'
    }
  ];
  const members = [
    { id: 'online', label: 'Online (4)', users: Object.values(people).slice(0, 4) },
    { id: 'offline', label: 'Offline (2)', users: Object.values(people).slice(4) }
  ];
</script>

<ScreenFrame>
  {#snippet sidebar()}<ScreenRoomNav current="general" />{/snippet}
  <div class="flex min-h-0 flex-1">
    <div class="flex min-w-0 flex-1 flex-col">
      <PaneHeader title="# general" subtitle="General discussion">
        {#snippet actions()}
          <IconButton
            size="header"
            icon="icon-[uil--users-alt]"
            label="Hide members"
            tone="active"
          />
          <IconButton size="header" icon="icon-[uil--search]" label="Search this room" />
          <IconButton size="header" icon="icon-[uil--paperclip]" label="Files" />
          <IconButton size="header" icon="icon-[uil--bell]" label="Notifications" />
        {/snippet}
      </PaneHeader>
      <ScrollFader top bottom>
        <DaySeparator label="Today" />
        <div class="pb-4">
          {#each messages as message (message.id)}
            <MessageView
              eventId={message.id}
              actor={message.actor}
              displayName={message.actor.displayName}
              body={message.body}
              compact={message.compact}
            >
              {#snippet headerMeta()}
                <span class="text-xs text-muted">{message.time}</span>
              {/snippet}
            </MessageView>
          {/each}
        </div>
      </ScrollFader>
      <div class="p-2">
        <div class="@container/composer flex chat-input-surface items-center gap-2 p-2 ps-4">
          <span class="flex-1 text-muted">Type a message…</span>
          <ComposerToolbar
            serverId="storybook"
            editorApi={null}
            inputDisabled={false}
            canAttach
            isEditing={false}
            canSubmit
            onsubmit={() => {}}
          />
        </div>
      </div>
    </div>
    <aside class="flex w-64 shrink-0 flex-col border-s border-border max-lg:hidden">
      <PaneHeader title="Members (6)" />
      {#each members as group, index (group.id)}
        <PaneSection label={group.label} items={group.users} separated={index > 0}>
          {#snippet item(user)}
            <UserCard name={user.displayName} username={user.login} variant="row">
              {#snippet avatar()}<UserAvatar {user} size="sm" showPresence />{/snippet}
            </UserCard>
          {/snippet}
        </PaneSection>
      {/each}
    </aside>
  </div>
</ScreenFrame>
