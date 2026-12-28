<script module lang="ts">
  import AccountName from '$lib/components/users/AccountName.svelte';
  import { resolve } from '$app/paths';
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import Panel from './Panel.svelte';
  import PaneContent from './PaneContent.svelte';
  import { Button, Checkbox, RangeField, TextInput } from '$lib/ui/form';

  const componentDescription = `
  Bordered surface for grouped application content. Use \`Panel\` when a
  section needs a title band, optional summary copy, and optional header
  actions. It owns the canonical \`panel-shell\` container
  and the shared \`panel-header\` treatment. A slim surface frame wraps its rounded
  background work plane so forms, tables, and dense lists share one geometry.
  A filled frame surrounds the content.
  Inside \`PaneContent\`, panels automatically become flat sections below 768px.
  Standalone panels keep their frames at every width.
  `.trim();

  const { Story } = defineMeta({
    title: 'UI/Layout/Panel',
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

<Story name="Layouts" asChild>
  <div class="grid items-start gap-4 md:grid-cols-3">
    <Panel topEdge="text" title="Form (default)">
      <TextInput id="panel-room-name" label="Room name" value="Lobby" />
    </Panel>
    <Panel title="Options" layout="options">
      <Checkbox id="panel-mentions" label="Mentions" checked />
      <Checkbox id="panel-replies" label="Replies" />
    </Panel>
    <Panel title="Flush" layout="flush">
      <ul class="divide-y divide-border">
        <li class="px-4 py-3">Room created</li>
        <li class="px-4 py-3">Member joined</li>
      </ul>
    </Panel>
  </div>
</Story>

<Story name="Form edges" asChild>
  <div class="grid items-start gap-4 md:grid-cols-3">
    <Panel title="Actions">
      <Button variant="secondary">Upload image</Button>
    </Panel>
    <Panel title="Summary" topEdge="text" bottomEdge="text">Only members can see this room.</Panel>
    <Panel title="Sound" topEdge="text" bottomEdge="range">
      <RangeField
        id="panel-volume"
        label="Volume"
        min={0}
        max={100}
        value={50}
        displayValue="50%"
      />
    </Panel>
  </div>
</Story>

<Story name="Subtitles in stacked panels" asChild>
  <div class="flex max-w-3xl flex-col gap-6">
    <Panel
      topEdge="text"
      bottomEdge="text"
      title="Name & Description"
      icon="iconify icon-[uil--edit]"
      subtitle="Members see these in the room list and at the top of the room."
    >
      Room name and description.
    </Panel>
    <Panel
      topEdge="text"
      bottomEdge="text"
      title="Visibility"
      icon="iconify icon-[uil--eye]"
      subtitle="Choose who is a member of this room."
    >
      Room visibility.
    </Panel>
  </div>
</Story>

<Story name="Compact actions in a narrow panel" asChild>
  <div class="max-w-sm">
    <Panel topEdge="text" bottomEdge="text" title="Lobby" count={8} compactActions>
      {#snippet actions()}<Button size="compact" variant="ghost">Join all</Button>{/snippet}
      Browse rooms in the lobby.
    </Panel>
  </div>
</Story>

<Story name="Account title" asChild>
  <Panel topEdge="text" bottomEdge="text" title="Assistant (BOT)">
    {#snippet titleContent()}<AccountName name="Assistant" identity={{ isBot: true }} />{/snippet}
    <p>Account details</p>
  </Panel>
</Story>

<Story name="Page section on narrow screens" asChild>
  <PaneContent>
    <Panel title="Recent activity" layout="flush">
      {#snippet actions()}<Button size="sm" variant="secondary">Dismiss read</Button>{/snippet}
      <div class="px-4 py-3">
        <p>Alex replied in a thread you follow in #release-planning.</p>
        <p class="text-sm text-muted">Today · 12 minutes ago</p>
      </div>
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
      topEdge="text"
      bottomEdge="text"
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
        Panel content can be form sections, summary rows, or a table. Use <code>layout="flush"</code
        >
        when a child component owns its work-plane treatment.
      </p>
    </Panel>
  </div>
</Story>

<Story name="Fill available height" asChild>
  <div class="flex h-80 max-w-2xl flex-col">
    <Panel title="Permission matrix" layout="flush" fillHeight>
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
    <Panel topEdge="text" bottomEdge="text" title="Room permissions">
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
  name="Flush table rows"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'Use `layout="flush"` when a table or another dense child owns the panel work plane. Tables use flush ruled rows.'
      }
    }
  }}
>
  <div class="max-w-2xl">
    <Panel title="Recent activity" layout="flush">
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
    <Panel title="Rooms" layout="flush">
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
