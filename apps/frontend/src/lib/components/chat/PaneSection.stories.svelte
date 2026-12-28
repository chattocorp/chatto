<script module lang="ts">
  import { Button } from '$lib/ui/form';
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import PaneSection from './PaneSection.svelte';

  // The generic section exports expand(), which does not match the CSF
  // component type. Each asChild story renders the component directly.
  const { Story } = defineMeta({
    title: 'UI/Layout/PaneSection',
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: {
          component:
            'A pane section for navigation, room content, and profile details. Give it a label to add a collapsible heading.'
        }
      }
    }
  });

  const rooms = [
    { id: 'announcements', label: 'announcements', universal: true, highlighted: false },
    { id: 'random-chat', label: 'random-chat', universal: false, highlighted: true },
    { id: 'development', label: 'chatto-development', universal: false, highlighted: false }
  ];
</script>

<script lang="ts">
  let warning = $state(false);
  let discoveryExpanded = $state(false);
</script>

{#snippet room(room: (typeof rooms)[number])}
  <button type="button" class={['sidebar-item text-start', room.highlighted && 'bg-surface']}>
    {#if room.universal}
      <span
        class="iconify sidebar-icon icon-[uil--globe] text-muted"
        role="img"
        aria-label="Universal room"
      ></span>
    {:else}
      <span class="sidebar-icon text-muted">#</span>
    {/if}
    <span class="min-w-0 flex-1 truncate">{room.label}</span>
  </button>
{/snippet}

<Story name="Adjacent sections" asChild>
  <div class="w-72 bg-background">
    <PaneSection
      label="Chatto"
      items={rooms}
      item={room}
      persistKey="storybook:room-group-section:first"
      keepVisibleWhenCollapsed={(entry) => entry.highlighted}
    />
    <PaneSection
      label="Chatto Cloud"
      items={rooms.slice(0, 2)}
      item={room}
      persistKey="storybook:room-group-section:second"
      keepVisibleWhenCollapsed={(entry) => entry.highlighted}
      separated
    />
  </div>
</Story>

<Story name="Collapsed with active room" asChild>
  <div class="w-72 bg-background">
    <PaneSection
      label="Chatto"
      items={rooms}
      item={room}
      persistKey="storybook:room-group-section:collapsed"
      defaultCollapsed
      keepVisibleWhenCollapsed={(entry) => entry.highlighted}
    />
  </div>
</Story>

<Story name="Empty manageable group" asChild>
  <div class="w-72 bg-background">
    <PaneSection
      label="Private projects"
      items={[]}
      item={room}
      persistKey="storybook:room-group-section:empty"
    />
  </div>
</Story>

<Story name="Room discovery footer" asChild>
  <div class="w-72 bg-background">
    <PaneSection
      label="Projects"
      items={discoveryExpanded ? rooms : rooms.slice(0, 1)}
      item={room}
      persistKey="storybook:room-group-section:discovery"
    >
      {#snippet footer()}
        <button
          type="button"
          class="mini-icon-action w-full items-center gap-2 px-1 py-1 text-start text-xs"
          aria-expanded={discoveryExpanded}
          title={discoveryExpanded ? 'Hide unjoined rooms' : 'Show 2 unjoined rooms'}
          onclick={() => {
            discoveryExpanded = !discoveryExpanded;
          }}
        >
          <span class="sidebar-icon" aria-hidden="true">{discoveryExpanded ? '−' : '+'}</span>
          <span>{discoveryExpanded ? 'Show less' : '2 more'}</span>
        </button>
      {/snippet}
    </PaneSection>
  </div>
</Story>

<Story name="Collapsible content" asChild>
  <div class="w-72 bg-background">
    <PaneSection
      label="What it can do"
      items={[{ id: 'permissions' }]}
      persistKey="storybook:room-group-section:content"
      separated
    >
      {#snippet item()}
        <div class="space-y-3 px-2 py-2">
          <p class="font-medium">Rooms it has joined</p>
          <ul class="list-disc space-y-1 ps-5">
            <li>Read all messages</li>
            <li>Reply in threads</li>
          </ul>
        </div>
      {/snippet}
    </PaneSection>
  </div>
</Story>

<Story name="Untitled activity" asChild>
  <div class="w-72">
    <PaneSection items={[]} backgroundClass="bg-action/8">
      {#snippet content()}
        <div class="flex items-center justify-between gap-2 px-2 text-sm">
          <span>Mina and Tom</span>
          <Button size="sm">Join call</Button>
        </div>
      {/snippet}
    </PaneSection>
  </div>
</Story>

<Story name="Profile content" asChild>
  <div class="w-64 bg-background">
    <PaneSection label="Bio" items={[]} persistKey="storybook:profile-bio" separated>
      {#snippet content()}
        <p class="px-1 py-2">I build chat software and help with development.</p>
      {/snippet}
    </PaneSection>
  </div>
</Story>

<Story name="Open on a new warning" asChild>
  <div class="w-72">
    <Button size="sm" onclick={() => (warning = !warning)}
      >{warning ? 'Clear warning' : 'Show warning'}</Button
    >
    <PaneSection label="Storage" items={[]} autoExpand={warning}>
      {#snippet content()}
        <p class="px-2">{warning ? '80%' : '40%'} used</p>
      {/snippet}
    </PaneSection>
  </div>
</Story>
