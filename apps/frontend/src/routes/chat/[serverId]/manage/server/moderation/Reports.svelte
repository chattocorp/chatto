<!-- @component Paginated moderation inbox. -->
<script lang="ts">
  import { getLocale } from '$lib/i18n/runtime';
  import {
    createMessageReportAPI,
    MessageReportAction as Action
  } from '@chatto/client/api/messageReports';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { adminQueryKeys } from '$lib/query/admin';
  import { createQuery } from '$lib/query/client';
  import { m } from '$lib/i18n/messages';
  import { Hint, EmptyState, LoadingDots } from '$lib/ui';
  import { Button } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import { timeFormatSettingsFor } from '$lib/utils/formatTime';
  import ReportCase from './ReportCase.svelte';
  import ResolveCaseDialog from './ResolveCaseDialog.svelte';
  const scope = useServerScope();
  const timestampLocale = $derived(getLocale());
  const timestampSettings = $derived(timeFormatSettingsFor(scope.store.currentUser.user?.settings));
  const api = scope.connection.getAPI(createMessageReportAPI);
  const pageSize = 20;
  let offset = $state(0);
  let selected = $state<{ id: string; revision: string; action: Action; author: string } | null>(
    null
  );

  let busy = $state(false);
  let error = $state<string | null>(null);
  const inbox = createQuery(() => {
    const start = offset;
    return {
      queryKey: adminQueryKeys.reports(scope, start),
      queryFn: async ({ signal }) => {
        const page = await api.list(start, signal);
        if (!signal.aborted && start > 0 && start >= page.total) {
          offset = Math.max(0, Math.ceil(page.total / pageSize) - 1) * pageSize;
        }
        return page;
      },
      gcTime: 0,
      retry: false,
      refetchInterval: 30000
    };
  });
  const now = $derived(new Date(inbox.dataUpdatedAt));
  async function submitDecision(reason: string) {
    if (!selected || busy) return;
    busy = true;
    try {
      await api.resolve(selected.id, selected.revision, selected.action, reason.trim());
      selected = null;
      await inbox.refetch();
    } catch {
      await inbox.refetch();
      const current = inbox.data?.entries.find((entry) => entry.id === selected?.id);
      if (selected && current?.revision !== selected.revision) {
        selected = null;
        toast.error(m('common.error.generic'));
      } else {
        error = m('common.error.generic');
      }
    } finally {
      busy = false;
    }
  }
</script>

{#if inbox.data}<h2 class="font-semibold">
    {m('room.moderation.reports')} ({inbox.data.total})
  </h2>{/if}
{#if inbox.isPending}<LoadingDots />
{:else if inbox.isError}
  <Hint tone="danger">{m('common.error.generic')}</Hint>
  <Button variant="secondary" onclick={() => inbox.refetch()}>{m('common.retry')}</Button>
{:else}
  {#if scope.store.currentUser.user?.deletionGraceDays === 0}
    <Hint>{m('room.moderation.no_retention')}</Hint>
  {/if}
  {#each inbox.data?.entries ?? [] as entry (entry.id)}
    {#if entry.unreadable}
      <Hint tone="danger">{m('room.moderation.case_unavailable')}</Hint>
      {#if entry.dismissible}
        <Button
          variant="secondary"
          onclick={() => {
            selected = {
              id: entry.id,
              revision: entry.revision,
              author: m('room.moderation.case_unavailable'),
              action: Action.DISMISS
            };
            error = null;
          }}>{m('common.dismiss')}</Button
        >
      {/if}
    {:else}
      <ReportCase
        {entry}
        {now}
        {timestampSettings}
        {timestampLocale}
        onchoose={(action, author) => {
          selected = { id: entry.id, revision: entry.revision, action, author };
          error = null;
        }}
      />
    {/if}
  {:else}
    <EmptyState icon="icon-[uil--check-circle]" title={m('room.moderation.empty_reports')} />
  {/each}
{/if}
<div class="flex gap-2">
  {#if offset}<Button variant="secondary" onclick={() => (offset -= pageSize)}
      >{m('common.back')}</Button
    >{/if}
  <Button variant="secondary" onclick={() => inbox.refetch()}>{m('admin.system.refresh')}</Button>
  {#if inbox.data?.more}<Button onclick={() => (offset += pageSize)}
      >{offset + pageSize + 1}–{Math.min(offset + 2 * pageSize, inbox.data.total)}</Button
    >{/if}
</div>
{#if selected}
  <ResolveCaseDialog
    {selected}
    {busy}
    {error}
    onsubmit={submitDecision}
    onclose={() => (selected = null)}
  />
{/if}
