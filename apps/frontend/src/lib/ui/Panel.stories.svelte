<script module lang="ts">
  import AccountName from '$lib/components/users/AccountName.svelte';
  import { resolve } from '$app/paths';
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import Panel from './Panel.svelte';
  import PaneContent from './PaneContent.svelte';
  import { Button } from '$lib/ui/form';

  const componentDescription = `
  Bordered surface for grouped application content. Use \`Panel\` when a
  section needs a title band, optional summary copy, and optional header
  actions. It owns the canonical \`panel-shell panel-shell-raised\` container
  and the shared \`panel-header\` treatment. A slim surface frame wraps its rounded
  background work plane so forms, tables, and dense lists share one geometry.
  A faint frame highlight and inner shadow give the content a recessed appearance.
  Inside \`PaneContent\`, panels automatically become flat sections below 768px.
  Standalone panels keep their frames at every width.
  `.trim();

  const { Story } = defineMeta({
    title: 'UI/Panel',
    component: Panel,
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: {
          component: componentDescription
        }
      }
    }
  });
</script>

<Story name="Inline timestamp" asChild>
  <div class="max-w-3xl">
    <Panel title="Room notice" subtitle="Published 26 October 2026 at 14:05">
      Welcome to the room.
    </Panel>
  </div>
</Story>

<Story name="Inline timestamp in a narrow panel" asChild>
  <div class="w-72">
    <Panel title="Room notice" subtitle="Published 26 October 2026 at 14:05">
      Welcome to the room.
    </Panel>
  </div>
</Story>

<Story name="Compact actions in a narrow panel" asChild>
  <div class="max-w-sm">
    <Panel title="Lobby" count={8} compactActions>
      {#snippet actions()}<Button size="compact" variant="ghost">Join all</Button>{/snippet}
      Browse rooms in the lobby.
    </Panel>
  </div>
</Story>

<Story name="Account title" asChild>
  <Panel title="Assistant (BOT)">
    {#snippet titleContent()}<AccountName name="Assistant" identity={{ isBot: true }} />{/snippet}
    <p>Account details</p>
  </Panel>
</Story>

<Story name="Page section on narrow screens" asChild>
  <PaneContent>
    <Panel title="Recent activity" noPadding>
      {#snippet actions()}<Button size="sm" variant="secondary">Dismiss read</Button>{/snippet}
      <div class="px-4 py-3">
        <p>Alex replied in a thread you follow in #release-planning.</p>
        <p class="text-sm text-muted">Today · 12 minutes ago</p>
      </div>
    </Panel>
  </PaneContent>
</Story>

<Story name="Title hidden on narrow screens" asChild>
  <PaneContent>
    <Panel title="Search query" titleHiddenOnNarrow>
      <p>The title remains available to screen readers below 768px.</p>
    </Panel>
  </PaneContent>
</Story>

<Story
  name="With header actions"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'Use header actions for small panel-scoped commands; keep primary page actions in the surrounding page header.'
      }
    }
  }}
>
  <div class="max-w-2xl">
    <Panel
      title="Spaces"
      subtitle="All spaces hosted on this instance"
      icon="iconify icon-[uil--building]"
      count={5}
    >
      {#snippet actions()}
        <Button size="sm" variant="secondary">
          <span class="iconify icon-[uil--filter]"></span>
          Filter
        </Button>
      {/snippet}

      <p class="text-sm text-muted">
        Panel content can be form sections, summary rows, or a table. Use <code>noPadding</code>
        when a child component owns its work-plane treatment.
      </p>
    </Panel>
  </div>
</Story>

<Story name="Fill available height" asChild>
  <div class="flex h-80 max-w-2xl flex-col">
    <Panel title="Permission matrix" noPadding fillHeight>
      <div class="flex min-h-0 flex-1 items-center justify-center text-muted">
        Dense content can fill the available page height.
      </div>
    </Panel>
  </div>
</Story>

<Story
  name="Rich subtitle"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'Pass a named `subtitle` snippet when the panel subtitle needs an inline link or other simple inline markup.'
      }
    }
  }}
>
  <div class="max-w-2xl">
    <Panel title="Room permissions">
      {#snippet subtitle()}
        Configure server defaults here.
        <a
          href={resolve('/chat/[serverId]/manage/rooms', { serverId: 'example-server' })}
          class="link">Manage room overrides</a
        >.
      {/snippet}

      <p class="text-sm text-muted">
        These defaults apply before room-specific permission overrides.
      </p>
    </Panel>
  </div>
</Story>

<Story
  name="No padding"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'Use `noPadding` when a table or another dense child owns the panel work plane. Tables use flush ruled rows.'
      }
    }
  }}
>
  <div class="max-w-2xl">
    <Panel title="Recent activity" noPadding>
      <div class="divide-y divide-border text-sm">
        <div class="flex items-center justify-between px-4 py-3">
          <span>User registered</span>
          <span class="text-muted">2 minutes ago</span>
        </div>
        <div class="flex items-center justify-between px-4 py-3">
          <span>Room archived</span>
          <span class="text-muted">12 minutes ago</span>
        </div>
      </div>
    </Panel>
  </div>
</Story>

<Story
  name="Inset selectable list"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'Use the shared `selectable-list` inset for individually rounded, navigable, or directly actionable rows. This differs intentionally from a flush ruled table.'
      }
    }
  }}
>
  <div class="max-w-2xl">
    <Panel title="Rooms" noPadding>
      <ul class="selectable-list">
        <li>
          <button
            type="button"
            class="flex w-full items-center gap-3 selectable-list-item px-3 py-2 text-start"
          >
            <span class="text-muted" aria-hidden="true">#</span>
            <span class="min-w-0 flex-1">
              <span class="block font-medium">announcements</span>
              <span class="block truncate text-sm text-muted">Updates for everyone.</span>
            </span>
          </button>
        </li>
        <li>
          <button
            type="button"
            class="flex w-full items-center gap-3 selectable-list-item px-3 py-2 text-start"
          >
            <span class="text-muted" aria-hidden="true">#</span>
            <span class="min-w-0 flex-1">
              <span class="block font-medium">general</span>
              <span class="block truncate text-sm text-muted">General discussion.</span>
            </span>
          </button>
        </li>
      </ul>
    </Panel>
  </div>
</Story>

<Story name="Leading control" asChild>
  <div class="max-w-2xl">
    <Panel title="Lobby" count={8} compactActions>
      {#snippet leading()}
        <span
          role="button"
          tabindex="0"
          aria-label="Drag to reorder group"
          class="iconify icon-[uil--draggabledots] shrink-0 cursor-grab text-lg text-muted hover:text-text"
        ></span>
      {/snippet}
      <p>The control stays outside the heading, so the heading name is only the title.</p>
    </Panel>
  </div>
</Story>
