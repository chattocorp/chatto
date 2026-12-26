<!-- @component The overall status and the size of the community. -->
<script lang="ts">
  import { formatBytes, formatNumber } from '$lib/components/admin';
  import { StatCard } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import SystemHealthPanel from './SystemHealthPanel.svelte';
  import { useSystem } from './systemContext';
  const system = useSystem();
  const systemInfo = $derived(system.info);
</script>

<SystemHealthPanel />

{#if systemInfo.statsAvailable || systemInfo.natsAvailable}
  <div class="grid grid-cols-2 gap-4 sm:grid-cols-3">
    {#if systemInfo.statsAvailable}
      <StatCard
        value={formatNumber(systemInfo.stats.userCount)}
        label={m('admin.system.overview.users')}
        icon="iconify icon-[uil--users-alt]"
      />
      <StatCard
        value={formatNumber(systemInfo.stats.channelRoomCount)}
        label={m('admin.system.overview.rooms')}
        icon="iconify icon-[uil--comments]"
        subtitle={m('admin.system.overview.direct_messages_count', {
          count: systemInfo.stats.dmRoomCount
        })}
      />
    {/if}
    {#if systemInfo.natsAvailable}
      <div class="col-span-2 grid sm:col-span-1">
        <StatCard
          value={formatBytes(systemInfo.nats.totalBytes)}
          label={m('admin.system.overview.stored_data')}
          icon="iconify icon-[uil--database]"
        />
      </div>
    {/if}
  </div>
{/if}
