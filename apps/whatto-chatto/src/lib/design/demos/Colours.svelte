<script lang="ts">
  // The semantic colours, and the Pill that shows a status or a scope in them.
  import Pill from '$chatto/ui/Pill.svelte';

  const COLOURS = [
    { token: 'action', fill: 'bg-action', meaning: 'Recommended action, selection, focus, link' },
    { token: 'neutral-action', fill: 'bg-neutral-action', meaning: 'Neutral emphasized control' },
    { token: 'success', fill: 'bg-success', meaning: 'Positive state' },
    { token: 'warning', fill: 'bg-warning', meaning: 'Caution' },
    { token: 'danger', fill: 'bg-danger', meaning: 'Destructive or failed state' },
    { token: 'server', fill: 'bg-server', meaning: 'Server identity' }
  ];
</script>

<ul class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
  {#each COLOURS as colour (colour.token)}
    <li class="flex items-center gap-3">
      <span class="size-10 shrink-0 rounded-lg {colour.fill}"></span>
      <span class="min-w-0">
        <span class="block font-mono text-sm text-text">{colour.token}</span>
        <span class="block text-sm text-muted">{colour.meaning}</span>
      </span>
    </li>
  {/each}
</ul>

<div class="mt-6 flex flex-wrap items-center gap-2">
  <Pill tone="action">Admin</Pill>
  <Pill tone="success">Online</Pill>
  <Pill tone="danger">Suspended</Pill>
  <Pill tone="server">chat.example.com</Pill>
  <Pill tone="neutral">Bot</Pill>
  <Pill>Archived</Pill>
</div>
