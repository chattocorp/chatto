<script lang="ts">
  import Reports from './Reports.svelte';
  import RoomSuspensions from './RoomSuspensions.svelte';
  import { SegmentedControl, PaneHeader, PaneContent, PageTitle } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  const scope = useServerScope();
  const canReview = $derived(scope.store.currentUser.user?.canReviewReports);
  let tab = $state('reports');
  let scrollContainer = $state<HTMLDivElement>();
</script>

<PageTitle
  title={m('admin.common.server_admin_page_title', { title: m('chat.management_nav.moderation') })}
/>

<div class="pane-page">
  <PaneHeader title={m('chat.management_nav.moderation')} />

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
      {#if canReview && tab === 'reports'}
        <Reports />
      {:else}
        <RoomSuspensions {scrollContainer} />
      {/if}
    </div></PaneContent
  >
</div>
