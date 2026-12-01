<script lang="ts">
  // The containers: a panel for durable content, nested rows, tiles, and the
  // placeholder for an empty collection.
  import EmptyState from '$chatto/ui/EmptyState.svelte';
  import Panel from '$chatto/ui/Panel.svelte';
  import StatCard from '$chatto/ui/StatCard.svelte';
  import Button from '$chatto/ui/form/Button.svelte';

  const ROOMS = [
    { name: 'general', members: 128 },
    { name: 'release-planning', members: 14 },
    { name: 'design', members: 9 }
  ];
</script>

<div class="grid gap-6 lg:grid-cols-2">
  <Panel title="Rooms" count={ROOMS.length}>
    {#snippet actions()}<Button size="sm" variant="secondary">Create room</Button>{/snippet}
    <div class="flex flex-col gap-2">
      {#each ROOMS as room (room.name)}
        <div class="flex items-center justify-between surface-box px-4 py-3">
          <span class="text-text">#{room.name}</span>
          <span class="text-sm text-muted">{room.members} members</span>
        </div>
      {/each}
    </div>
  </Panel>

  <Panel title="Invitations">
    <EmptyState icon="icon-[uil--envelope-add]" title="No invitations">
      Invite a member to see the invitation here.
    </EmptyState>
  </Panel>
</div>

<div class="mt-6 grid gap-4 sm:grid-cols-3">
  <StatCard icon="iconify icon-[uil--users-alt]" value={151} label="Members" />
  <StatCard
    color="success"
    icon="iconify icon-[uil--message]"
    value="12.4k"
    label="Messages"
    subtitle="This month"
  />
  <StatCard
    color="warning"
    icon="iconify icon-[uil--exclamation-triangle]"
    value={2}
    label="Failed jobs"
  />
</div>
