<!-- @component Show problems immediately. Keep routine infrastructure details folded. -->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { useSystem } from '../systemContext';
  import { systemHealthChecks, type HealthCheckId } from '../systemHealth';
  import { healthLabels, statusIcon } from '../healthPresentation';
  import BrokerPanel from '../BrokerPanel.svelte';
  import Streams from '../streams/+page.svelte';
  import Projections from '../projections/+page.svelte';
  import Workers from '../workers/+page.svelte';
  import LiveKit from '../livekit/+page.svelte';
  const system = useSystem();
  const checks = $derived(systemHealthChecks(system.info));
  const labels = $derived(healthLabels());
  const sections = $derived([
    { id: 'broker', title: m('admin.system.health.broker') },
    { id: 'backlog', title: m('admin.system.tabs.streams') },
    { id: 'projections', title: m('admin.system.tabs.projections') },
    { id: 'workers', title: m('admin.system.tabs.workers') },
    { id: 'voice_calls', title: m('admin.system.tabs.livekit') }
  ] satisfies { id: HealthCheckId; title: string }[]);
</script>

{#each sections as section (section.id)}
  {@const status = checks.find((check) => check.id === section.id)?.status}
  {#if section.id !== 'voice_calls' || system.info.livekit.connectionState !== 'unavailable'}
    <details open={status === 'critical' || status === 'warning'}>
      <summary class="cursor-pointer surface-box p-4 font-medium">
        {section.title}
        {#if status}
          <span class="ms-2 inline-flex items-center gap-1 align-middle text-sm text-muted">
            <span aria-hidden="true" class={['iconify', statusIcon[status]]}></span>{labels[status]}
          </span>
        {:else}
          <span class="ms-2 text-sm text-muted"
            >{m('admin.system.livekit.state_not_configured')}</span
          >
        {/if}
      </summary>
      <div class="mt-4 flex flex-col gap-6">
        {#if section.id === 'broker'}<BrokerPanel connection={system.info.connection} />
        {:else if section.id === 'backlog'}<Streams />
        {:else if section.id === 'projections'}<Projections />
        {:else if section.id === 'workers'}<Workers />
        {:else}<LiveKit />{/if}
      </div>
    </details>
  {/if}
{/each}
