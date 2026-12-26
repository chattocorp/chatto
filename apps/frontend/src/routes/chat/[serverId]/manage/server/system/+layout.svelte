<!--
@component

Shared frame of the System page sections. It loads the diagnostics snapshot,
renders the header with the refresh action and the section tabs, and provides
the snapshot to the Overview, Streams, Projections, Workers, and LiveKit pages
through `systemContext`. A tab shows a status dot when a health check that
its section explains reports a warning or a problem.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { getAdminSystemInfo } from '$lib/api/adminDiagnostics';
  import { m } from '$lib/i18n/messages';
  import { serverIdToSegment } from '$lib/navigation';
  import { adminQueryKeys } from '$lib/query/admin';
  import { getLocale } from '$lib/i18n/runtime';
  import { formatMessageTime, timeFormatSettingsFor } from '$lib/utils/formatTime';
  import { Select } from '$lib/ui/form';
  import { nextSnapshot, type SystemSnapshot } from './systemReadings';
  import { createQuery } from '$lib/query/client';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import {
    IconButton,
    Hint,
    LoadingDots,
    PageTitle,
    PaneContent,
    PaneHeader,
    TabNav,
    type TabNavItem
  } from '$lib/ui';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { provideSystem } from './systemContext';
  import { systemHealthChecks } from './systemHealth';
  import {
    systemSectionRoutes,
    systemSectionStatus,
    visibleSystemSections,
    type SystemSection
  } from './systemSections';

  let { children }: { children: Snippet } = $props();

  const serverScope = useServerScope();
  const serverSegment = serverIdToSegment(serverScope.serverId);

  let interval = $state('0');
  const choices = $derived.by(() => {
    const seconds = new Intl.NumberFormat(getLocale(), {
      style: 'unit',
      unit: 'second',
      unitDisplay: 'short'
    });
    return [
      { value: '0', label: m('admin.system.refresh_off') },
      ...[15, 30, 60].map((value) => ({ value: String(value), label: seconds.format(value) }))
    ];
  });
  const systemInfoQuery = createQuery(() => {
    const activeConnection = serverScope.connection;
    return {
      queryKey: adminQueryKeys.systemInfo(serverScope),
      refetchInterval: Number(interval) * 1000 || false,
      queryFn: async ({ signal, client, queryKey }) => {
        const info = await getAdminSystemInfo(activeConnection.apiConfig, { signal });
        return nextSnapshot(info, client.getQueryData<SystemSnapshot>(queryKey));
      }
    };
  });

  const systemInfo = $derived(systemInfoQuery.data?.info ?? null);
  const loading = $derived(systemInfoQuery.isPending);
  const error = $derived(systemInfoQuery.error ? errorMessage(systemInfoQuery.error) : null);

  provideSystem({
    get readings() {
      return systemInfoQuery.data?.readings ?? [];
    },
    get info() {
      return systemInfo!;
    }
  });

  const sectionLabel = $derived<Record<SystemSection, string>>({
    overview: m('admin.system.tabs.overview'),
    streams: m('admin.system.tabs.streams'),
    projections: m('admin.system.tabs.projections'),
    workers: m('admin.system.tabs.workers'),
    livekit: m('admin.system.tabs.livekit')
  });

  const sectionIcon: Record<SystemSection, string> = {
    overview: 'icon-[uil--heart-rate]',
    streams: 'icon-[uil--exchange]',
    projections: 'icon-[uil--layers]',
    workers: 'icon-[uil--cog]',
    livekit: 'icon-[uil--video]'
  };

  const currentSection = $derived(
    (Object.keys(systemSectionRoutes) as SystemSection[]).find(
      (section) => systemSectionRoutes[section] === page.route.id
    ) ?? null
  );

  const sectionTabs = $derived.by<TabNavItem[]>(() => {
    const checks = systemInfo ? systemHealthChecks(systemInfo) : [];
    return visibleSystemSections(systemInfo, currentSection).map((section) => {
      const status = systemSectionStatus(checks, section);
      return {
        href: resolve(systemSectionRoutes[section], { serverId: serverSegment }),
        label: sectionLabel[section],
        icon: sectionIcon[section],
        current: section === currentSection,
        status: status
          ? status === 'critical'
            ? { tone: 'danger', label: m('admin.system.health.status_critical') }
            : { tone: 'warning', label: m('admin.system.health.status_warning') }
          : undefined
      };
    });
  });
</script>

<PageTitle
  title={m('admin.common.server_admin_page_title', { title: m('chat.management_nav.system') })}
/>

<div class="pane-page">
  <PaneHeader
    title={m('chat.management_nav.system')}
    subtitle={m('settings.overview.descriptions.system')}
  >
    {#snippet actions()}
      <IconButton
        size="header"
        icon="icon-[uil--sync]"
        label={m('admin.system.refresh')}
        disabled={systemInfoQuery.isFetching}
        onclick={() => systemInfoQuery.refetch()}
      />
    {/snippet}
    {#snippet tabs()}
      <TabNav label={m('admin.system.tabs.label')} items={sectionTabs} />
    {/snippet}
  </PaneHeader>

  <PaneContent>
    <div class="flex flex-col gap-6">
      <div class="flex flex-wrap items-center justify-between gap-2 text-sm text-muted">
        {#if systemInfo}
          <span
            >{m('admin.system.overview.updated_at', {
              time: formatMessageTime(
                new Date(systemInfoQuery.dataUpdatedAt),
                timeFormatSettingsFor(serverScope.store.currentUser.user?.settings)
              )
            })}</span
          >
        {/if}
        <div class="ms-auto flex flex-wrap items-center gap-2">
          <span aria-hidden="true">{m('admin.system.auto_refresh')}</span>
          <div class="min-w-24">
            <Select
              id="system-auto-refresh"
              label={m('admin.system.auto_refresh')}
              labelHidden
              options={choices}
              bind:value={interval}
            />
          </div>
        </div>
      </div>
      {#if loading}
        <LoadingDots class="h-40 w-full" label={m('admin.system.loading')} />
      {/if}
      {#if error}
        <Hint tone="danger">{error}</Hint>
      {/if}
      {#if systemInfo}
        {@render children()}
      {/if}
    </div>
  </PaneContent>
</div>
