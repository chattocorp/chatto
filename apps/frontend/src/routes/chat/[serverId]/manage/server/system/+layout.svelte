<!--
@component

Shared frame of the System page sections. It loads the diagnostics snapshot,
renders the header with the refresh action and the section tabs, and provides
the snapshot to the System pages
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
    systemTabs,
    systemTab,
    type SystemTab,
    type SystemSection
  } from './systemSections';

  let { children }: { children: Snippet } = $props();

  const serverScope = useServerScope();
  const serverSegment = serverIdToSegment(serverScope.serverId);

  const systemInfoQuery = createQuery(() => {
    const activeConnection = serverScope.connection;
    return {
      queryKey: adminQueryKeys.systemInfo(serverScope),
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

  const sectionLabel = $derived<Record<SystemTab, string>>({
    overview: m('admin.system.tabs.overview'),
    resources: m('admin.system.tabs.resources'),
    diagnostics: m('admin.system.tabs.diagnostics')
  });

  const sectionIcon: Record<SystemTab, string> = {
    overview: 'icon-[uil--heart-rate]',
    resources: 'icon-[uil--database]',
    diagnostics: 'icon-[uil--cog]'
  };

  const currentSection = $derived(
    (Object.keys(systemSectionRoutes) as SystemSection[]).find(
      (section) => systemSectionRoutes[section] === page.route.id
    ) ?? null
  );

  const sectionTabs = $derived.by<TabNavItem[]>(() => {
    const checks = systemInfo ? systemHealthChecks(systemInfo) : [];
    return systemTabs.map((section) => {
      const status = systemSectionStatus(checks, section);
      return {
        href: resolve(systemSectionRoutes[section], { serverId: serverSegment }),
        label: sectionLabel[section],
        icon: sectionIcon[section],
        current: currentSection !== null && section === systemTab(currentSection),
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
