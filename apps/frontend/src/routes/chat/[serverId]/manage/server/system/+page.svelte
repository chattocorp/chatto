<!-- @component Show problems immediately. Keep routine infrastructure details folded. -->
<script lang="ts">
  import { Hint, PaneContent, StatCard } from '$lib/ui';
  import PaneSection from '$lib/components/chat/PaneSection.svelte';
  import { m } from '$lib/i18n/messages';
  import { useSystem } from './systemContext';
  import { overallHealth, systemHealthChecks, type HealthCheckId } from './systemHealth';
  import { checkDetail, healthLabels, statusIcon } from './healthPresentation';
  import BrokerPanel from './BrokerPanel.svelte';
  import Projections from './Projections.svelte';
  import Workers from './Workers.svelte';
  import LiveKitPanel from './LiveKitPanel.svelte';
  import { formatBytes, formatNumber } from '$lib/components/admin';
  import Resources from './Resources.svelte';
  import { tick } from 'svelte';
  import { page } from '$app/state';
  const system = useSystem();
  const checks = $derived(systemHealthChecks(system.info));
  const labels = $derived(healthLabels());
  const overall = $derived(overallHealth(checks));
  const overallTitle = $derived(
    overall === 'critical'
      ? m('admin.system.health.overall_critical')
      : overall === 'warning'
        ? m('admin.system.health.overall_warning')
        : m('admin.system.health.overall_ok')
  );

  const systemInfo = $derived(system.info);
  const metrics = $derived.by(() => {
    const { nats, natsAvailable } = systemInfo;
    const { stats, statsAvailable } = systemInfo;
    return [
      {
        label: m('admin.system.overview.users'),
        icon: 'icon-[uil--users-alt]',
        value: statsAvailable ? formatNumber(stats.userCount) : '—'
      },
      {
        label: m('admin.system.overview.rooms'),
        icon: 'icon-[uil--comments]',
        value: statsAvailable ? formatNumber(stats.channelRoomCount) : '—',
        note: statsAvailable
          ? m('admin.system.overview.direct_messages_count', { count: stats.dmRoomCount })
          : undefined
      },
      {
        label: m('admin.system.overview.stored_data'),
        icon: 'icon-[uil--database]',
        value: natsAvailable ? formatBytes(nats.totalBytes) : '—'
      }
    ];
  });
  const sections = $derived([
    { id: 'broker', title: m('admin.system.broker') },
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
    if (hash === '#system-storage') panes.storage?.expand();
    else if (section) panes[section.id]?.expand();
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

<PaneContent edgeToEdge>
  <div {@attach followBookmark}>
    <PaneSection items={[]}>
      {#snippet content()}
        <div class="flex flex-col gap-4 px-2 py-3">
          {#if system.error}<Hint tone="danger">{system.error}</Hint>{/if}
          <h2 data-testid="system-health-overall" class="flex items-center gap-2 title-section">
            <span aria-hidden="true" class={['iconify shrink-0', statusIcon[overall]]}
            ></span>{overallTitle}
          </h2>
          {#if overall === 'ok' && checks.some((check) => check.status === 'unknown')}<p
              class="text-sm text-muted"
            >
              {m('admin.system.health.overall_partial_summary')}
            </p>{/if}
          <div class="grid gap-2 sm:grid-cols-3 sm:gap-3">
            {#each metrics as card, index (index)}
              <StatCard
                compact
                icon={`iconify ${card.icon}`}
                label={card.label}
                value={card.value}
                subtitle={card.note}
              />
            {/each}
          </div>
        </div>
      {/snippet}
    </PaneSection>
    {@render row('storage', m('admin.system.storage'))}
    <div id="system-diagnostics">
      {#each sections as section (section.id)}
        {#if section.id !== 'voice_calls' || system.info.livekit.connectionState !== 'unavailable'}
          {@render row(section.id, section.title)}
        {/if}
      {/each}
    </div>
  </div></PaneContent
>
{#snippet row(id: HealthCheckId, title: string)}
  {@const check = checks.find((item) => item.id === id)}
  {@const hasProblem = check?.status === 'critical' || check?.status === 'warning'}
  <div id={'system-' + id} class="@container">
    <PaneSection
      bind:this={panes[id]}
      label={title}
      items={[]}
      separated
      defaultCollapsed={id !== 'storage' && !hasProblem}
    >
      {#snippet headerActions()}
        {#if check}
          <span
            data-health={check.status}
            class="flex max-w-[48cqw] items-center gap-1 px-2 text-start text-sm wrap-anywhere text-muted"
          >
            <span
              role="img"
              aria-label={labels[check.status]}
              class={['iconify shrink-0', statusIcon[check.status]]}
            ></span>{checkDetail(check)}
          </span>
        {:else}<span class="max-w-[48cqw] px-2 text-end text-sm wrap-anywhere text-muted"
            >{m('admin.system.livekit.state_not_configured')}</span
          >{/if}
      {/snippet}
      {#snippet content()}
        <div class="flex flex-col gap-4 px-2 pt-2 pb-4">
          {#if id === 'storage'}<Resources />
          {:else if id === 'broker'}<BrokerPanel connection={system.info.connection} />
          {:else if id === 'projections'}<Projections />
          {:else if id === 'workers'}<Workers />
          {:else}<LiveKitPanel status={system.info.livekit} />{/if}
        </div>
      {/snippet}</PaneSection
    >
  </div>
{/snippet}
