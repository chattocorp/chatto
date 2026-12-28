<!--
@component

Story-only application shell. It arranges the real header, frame, gutter icons,
sidebar surface, and user card, so a screen story shows components in the
context where people see them. It needs no server connection.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import ServerIcon from '$lib/ServerIcon.svelte';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import { AppHeader, Frame, UserCard } from '$lib/ui';
  import { provideUserProfiles } from '$lib/state/userProfiles.svelte';
  import { people } from './fixtures';

  let { sidebar, children }: { sidebar?: Snippet; children: Snippet } = $props();

  provideUserProfiles();
</script>

{#snippet avatar()}
  <UserAvatar user={people.alice} size="sm" showPresence />
{/snippet}

<div
  class="flex h-dvh min-h-[40rem] w-full flex-col bg-surface text-text desktop-presentation:px-3 desktop-presentation:pb-3"
>
  <AppHeader />
  <Frame>
    {#if sidebar}
      <div
        class="flex w-17 shrink-0 flex-col items-center gap-2 border-e border-border bg-background py-2 max-md:hidden"
      >
        <ServerIcon server={{ name: 'Local Development' }} href="#server" selected />
        <ServerIcon
          server={{ name: 'Open Source' }}
          href="#other"
          indicator="notification"
          notificationCount={3}
        />
      </div>
      <div
        class="server-sidebar flex w-64 shrink-0 flex-col overflow-hidden border-e border-border bg-background max-md:hidden"
      >
        {@render sidebar()}
        <div class="p-2">
          <UserCard name="Alice Winter" username="alice" variant="card" {avatar} />
        </div>
      </div>
    {/if}
    <main class="flex min-h-0 min-w-0 flex-1 flex-col">{@render children()}</main>
  </Frame>
</div>
