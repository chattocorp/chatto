<!-- @component Load one shared diagnostics snapshot and provide manual refresh. -->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { getAdminSystemInfo } from '$lib/api/adminDiagnostics';
  import { m } from '$lib/i18n/messages';
  import { adminQueryKeys } from '$lib/query/admin';
  import { createQuery } from '$lib/query/client';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { IconButton, Hint, LoadingDots, PageTitle, PaneContent, PaneHeader } from '$lib/ui';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { provideSystem } from './systemContext';
  let { children }: { children: Snippet } = $props();

  const serverScope = useServerScope();

  const systemInfoQuery = createQuery(() => {
    const activeConnection = serverScope.connection;
    return {
      queryKey: adminQueryKeys.systemInfo(serverScope),
      queryFn: ({ signal }) => getAdminSystemInfo(activeConnection.apiConfig, { signal })
    };
  });

  const systemInfo = $derived(systemInfoQuery.data ?? null);
  const loading = $derived(systemInfoQuery.isPending);
  const error = $derived(systemInfoQuery.error ? errorMessage(systemInfoQuery.error) : null);

  provideSystem({
    get info() {
      return systemInfo!;
    }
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
