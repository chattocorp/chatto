<script lang="ts">
  import Reports from './Reports.svelte';
  import RoomSuspensions from './RoomSuspensions.svelte';
  import { IconButton, SegmentedControl, PaneHeader, PaneContent, PageTitle } from '$lib/ui';
  import { adminQueryKeys } from '$lib/query/admin';
  import { queryClient } from '$lib/query/client';
  import { m } from '$lib/i18n/messages';
  import { useServerScope } from '$lib/state/servers/scope.svelte';
  const scope = useServerScope();
  const canReview = $derived(scope.store.currentUser.user?.canReviewReports);
  let tab = $state('reports');
  let scrollContainer = $state<HTMLDivElement>();
  const showReports = $derived(canReview && tab === 'reports');
  let refreshing = $state(false);

  /** Reload the visible list. A failed request shows in the list itself. */
  async function refresh() {
    refreshing = true;
    const queryKey = showReports
      ? adminQueryKeys.reportsRoot(scope)
      : adminQueryKeys.suspensions(scope);
    await queryClient.refetchQueries({ queryKey, type: 'active' });
    refreshing = false;
  }
</script>

<PageTitle
  title={m('admin.common.server_admin_page_title', { title: m('chat.management_nav.moderation') })}
/>

<div class="pane-page">
  <PaneHeader
    title={m('chat.management_nav.moderation')}
    subtitle={m('settings.overview.descriptions.moderation')}
  >
    {#snippet actions()}
      <IconButton
        size="header"
        icon="icon-[uil--sync]"
        label={m('admin.system.refresh')}
        disabled={refreshing}
        onclick={refresh}
      />
    {/snippet}
  </PaneHeader>

  <PaneContent bind:scrollContainer>
    <div class="flex flex-col gap-6">
      {#if canReview}
        <SegmentedControl
          label={m('chat.management_nav.moderation')}
          value={tab}
          onchange={(v) => (tab = v)}
          options={[
            { value: 'reports', label: m('room.moderation.reports') },
            { value: 'suspensions', label: m('admin.moderation.suspensions_title') }
          ]}
        />
      {/if}
      {#if showReports}
        <Reports />
      {:else}
        <RoomSuspensions {scrollContainer} />
      {/if}
    </div></PaneContent
  >
</div>
