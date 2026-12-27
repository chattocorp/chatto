<!-- @component Show problems immediately. Keep routine infrastructure details folded. -->
<script lang="ts">
  import { Hint, PaneContent } from '$lib/ui';
  import PaneSection from '$lib/components/chat/PaneSection.svelte';
  import { m } from '$lib/i18n/messages';
  import { useSystem } from './systemContext';
  import { systemHealthChecks, type HealthCheckId } from './systemHealth';
  import { healthLabels, statusIcon } from './healthPresentation';
  import BrokerPanel from './BrokerPanel.svelte';
  import Projections from './Projections.svelte';
  import Workers from './Workers.svelte';
  import LiveKitPanel from './LiveKitPanel.svelte';
  import SystemHealthPanel from './SystemHealthPanel.svelte';
  import Resources from './Resources.svelte';
  import { tick } from 'svelte';
  import { page } from '$app/state';
  const system = useSystem();
  const checks = $derived(systemHealthChecks(system.info));
  const labels = $derived(healthLabels());
  const sections = $derived([
    { id: 'broker', title: m('admin.system.health.broker') },
    { id: 'projections', title: m('admin.system.tabs.projections') },
    { id: 'workers', title: m('admin.system.tabs.workers') },
    { id: 'voice_calls', title: m('admin.system.tabs.livekit') }
  ] satisfies { id: HealthCheckId; title: string }[]);
  const panes = $state<Partial<Record<HealthCheckId, { expand: () => void }>>>({});
  const bookmark = $derived(page.url.hash);
  async function reveal(hash: string) {
    await tick();
    const target = document.getElementById(hash.slice(1));
    if (!target) return;
    const section = sections.find((item) => '#system-' + item.id === hash);
    if (section) panes[section.id]?.expand();
    // A section near the bottom can only scroll into view after it unfolds.
    await tick();
    const transitions = target
      .getAnimations({ subtree: true })
      .filter(
        (animation) =>
          animation instanceof CSSTransition &&
          animation.transitionProperty === 'grid-template-rows'
      );
    await Promise.allSettled(transitions.map((animation) => animation.finished));
    if (target.isConnected && window.location.hash === hash) target.scrollIntoView();
  }
  // The target may not exist when the router first handles a saved link.
  function followBookmark() {
    if (bookmark.startsWith('#system-')) void reveal(bookmark);
  }
</script>

<PaneContent>
  <div class="flex flex-col gap-6">
    {#if system.error}<Hint tone="danger">{system.error}</Hint>{/if}
    <SystemHealthPanel reveal={(id) => reveal('#system-' + id)} />

    <section id="system-storage" class="flex flex-col gap-4">
      <h2 class="title-section">{m('admin.system.tabs.resources')}</h2>
      <Resources />
    </section>
  </div>
  {#snippet edgeToEdge()}
    <section id="system-diagnostics" {@attach followBookmark}>
      <h2 class="mb-2 px-4 title-section md:px-6">{m('admin.system.tabs.diagnostics')}</h2>
      {#each sections as section, i (section.id)}
        {@const status = checks.find((check) => check.id === section.id)?.status}
        {@const hasProblem = status === 'critical' || status === 'warning'}
        {#if section.id !== 'voice_calls' || system.info.livekit.connectionState !== 'unavailable'}
          <div id={'system-' + section.id}>
            <PaneSection
              bind:this={panes[section.id]}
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
                  <span class="text-sm text-muted"
                    >{m('admin.system.livekit.state_not_configured')}</span
                  >
                {/if}
              {/snippet}
              {#snippet content()}
                <div class="flex flex-col gap-6 py-2">
                  {#if section.id === 'broker'}<BrokerPanel connection={system.info.connection} />
                  {:else if section.id === 'projections'}<Projections />
                  {:else if section.id === 'workers'}<Workers />
                  {:else}<LiveKitPanel status={system.info.livekit} />{/if}
                </div>
              {/snippet}
            </PaneSection>
          </div>
        {/if}
      {/each}
    </section>
  {/snippet}
</PaneContent>
