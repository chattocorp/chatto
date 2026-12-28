<script lang="ts">
  import { errorMessage } from '$lib/utils/errorMessage';
  import { page } from '$app/state';
  import { resolve } from '$app/paths';
  import { serverIdToSegment } from '$lib/navigation';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { createAdminEventLogAPI } from '$lib/api/adminEventLog';
  import {
    DetailItem,
    DetailList,
    Hint,
    LoadingDots,
    PageTitle,
    PaneContent,
    PaneHeader,
    Panel,
    Pill
  } from '$lib/ui';
  import { JsonCode } from '$lib/ui/code';
  import {
    formatDateTime as formatDateTimeUtil,
    timeFormatSettingsFor
  } from '$lib/utils/formatTime';
  import { m } from '$lib/i18n/messages';
  import { adminQueryKeys } from '$lib/query/admin';
  import { createQuery } from '$lib/query/client';

  const serverScope = useServerScope();
  const userSettings = $derived(
    timeFormatSettingsFor(serverScope.store.currentUser.user?.settings)
  );

  const sequence = $derived(page.params.sequence!);
  const activeServerId = serverScope.serverId;
  const entryQuery = createQuery(() => {
    const activeConnection = serverScope.connection;
    const eventSequence = sequence;
    return {
      queryKey: adminQueryKeys.event(serverScope, eventSequence),
      queryFn: ({ signal }) =>
        activeConnection.getAPI(createAdminEventLogAPI).getEvent(eventSequence, { signal })
    };
  });

  const backHref = $derived(
    resolve('/chat/[serverId]/manage/server/event-log', {
      serverId: serverIdToSegment(activeServerId)
    })
  );

  function formatTimestamp(iso: string): string {
    return formatDateTimeUtil(iso, userSettings);
  }
</script>

<PageTitle
  title={m('admin.common.server_admin_page_title', {
    title: m('admin.event_log.event_title', { sequence })
  })}
/>

<div class="pane-page">
  <PaneHeader
    title={m('admin.event_log.event_title', { sequence })}
    subtitle={m('admin.event_log.event_subtitle')}
    {backHref}
  />

  <PaneContent>
    <div class="flex min-h-0 flex-col gap-6">
      {#if entryQuery.isPending}
        <LoadingDots class="h-40 w-full" label={m('admin.event_log.loading_event')} />
      {:else if entryQuery.error}
        <Hint tone="danger">
          {errorMessage(entryQuery.error, m('admin.event_log.unavailable'))}
        </Hint>
      {:else if !entryQuery.data}
        <Hint tone="warning">{m('admin.event_log.not_found', { sequence })}</Hint>
      {:else}
        {@const entry = entryQuery.data}
        <Panel topEdge="text" bottomEdge="text" title={m('admin.event_log.metadata')}>
          <DetailList>
            <DetailItem label={m('admin.event_log.stream_sequence')} mono>
              {entry.sequence}
            </DetailItem>
            <DetailItem label={m('admin.event_log.subject')} mono>{entry.subject}</DetailItem>
            <DetailItem label={m('admin.event_log.event_type')}>
              <Pill tone="action">{entry.eventType || '—'}</Pill>
            </DetailItem>
            <DetailItem label={m('admin.event_log.aggregate')} mono>
              {#if entry.aggregateType}
                <span class="text-muted">{entry.aggregateType}.</span>{entry.aggregateId}
              {:else}
                <span class="text-muted">—</span>
              {/if}
            </DetailItem>
            <DetailItem label={m('admin.event_log.event_id')} mono>
              {entry.eventId || '—'}
            </DetailItem>
            <DetailItem label={m('admin.event_log.actor')} mono>{entry.actorId || '—'}</DetailItem>
            <DetailItem label={m('admin.event_log.created_at')}>
              {formatTimestamp(entry.createdAt)}
            </DetailItem>
          </DetailList>
        </Panel>

        <Panel title={m('admin.event_log.payload')}>
          <JsonCode text={entry.payloadJson} />
        </Panel>
      {/if}
    </div>
  </PaneContent>
</div>
