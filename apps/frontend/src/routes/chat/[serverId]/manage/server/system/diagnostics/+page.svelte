<!-- @component Show problems immediately. Keep routine infrastructure details folded. -->
<script lang="ts">
  import PaneSection from '$lib/components/chat/PaneSection.svelte';
  import { m } from '$lib/i18n/messages';
  import { useSystem } from '../systemContext';
  import { systemHealthChecks, type HealthCheckId } from '../systemHealth';
  import { healthLabels, statusIcon } from '../healthPresentation';
  import BrokerPanel from '../BrokerPanel.svelte';
  import Projections from '../projections/+page.svelte';
  import Workers from '../workers/+page.svelte';
  import LiveKit from '../livekit/+page.svelte';
  const system = useSystem();
  const checks = $derived(systemHealthChecks(system.info));
  const labels = $derived(healthLabels());
  const sections = $derived([
    { id: 'broker', title: m('admin.system.health.broker') },
    { id: 'projections', title: m('admin.system.tabs.projections') },
    { id: 'workers', title: m('admin.system.tabs.workers') },
    { id: 'voice_calls', title: m('admin.system.tabs.livekit') }
  ] satisfies { id: HealthCheckId; title: string }[]);
</script>

<div>
  {#each sections as section, i (section.id)}
    {@const status = checks.find((check) => check.id === section.id)?.status}
    {@const hasProblem = status === 'critical' || status === 'warning'}
    {#if section.id !== 'voice_calls' || system.info.livekit.connectionState !== 'unavailable'}
      <PaneSection
        label={section.title}
        items={[]}
        separated={i > 0}
        defaultCollapsed={!hasProblem}
      >
        {#snippet headerActions()}
          {#if status}
            <span class="inline-flex items-center gap-1 text-sm text-muted">
              <span aria-hidden="true" class={['iconify', statusIcon[status]]}></span>{labels[
                status
              ]}
            </span>
          {:else}
            <span class="text-sm text-muted">{m('admin.system.livekit.state_not_configured')}</span>
          {/if}
        {/snippet}
        {#snippet content()}
          <div class="flex flex-col gap-6 py-2">
            {#if section.id === 'broker'}<BrokerPanel connection={system.info.connection} />
            {:else if section.id === 'projections'}<Projections />
            {:else if section.id === 'workers'}<Workers />
            {:else}<LiveKit />{/if}
          </div>
        {/snippet}
      </PaneSection>
    {/if}
  {/each}
</div>
