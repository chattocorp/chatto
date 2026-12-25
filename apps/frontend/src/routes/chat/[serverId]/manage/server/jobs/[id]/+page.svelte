<!-- @component Safe details of one background job, with retry and delete for a failed job. -->
<script lang="ts">
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { resolve } from '$app/paths';
  import { createAdminJobsAPI, JobRetryAvailability, JobStatus } from '$lib/api/adminJobs';
  import { m } from '$lib/i18n/messages';
  import { getLocale } from '$lib/i18n/runtime';
  import { serverIdToSegment } from '$lib/navigation';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { adminQueryKeys } from '$lib/query/admin';
  import { createQuery } from '$lib/query/client';
  import {
    ConfirmDialog,
    DetailItem,
    DetailList,
    Hint,
    LoadingDots,
    PageTitle,
    PaneContent,
    PaneHeader,
    Panel
  } from '$lib/ui';
  import { Button } from '$lib/ui/form';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { formatDateTime, timeFormatSettingsFor } from '$lib/utils/formatTime';
  import { JOBS_POLL_INTERVAL_MS, jobAttemptsLabel, jobTypeLabel } from '../jobPresentation';
  import JobStatusPill from '../JobStatusPill.svelte';
  import { canDeleteJob, canRetryJob, createJobActions } from '../jobActions.svelte';

  const scope = useServerScope();
  const connection = scope.connection;
  const api = connection.getAPI(createAdminJobsAPI);
  const timeSettings = $derived(timeFormatSettingsFor(scope.store.currentUser.user?.settings));
  const locale = $derived(getLocale());

  const id = $derived(page.params.id!);
  const queryKey = $derived(adminQueryKeys.job(scope, id));
  const jobQuery = createQuery(() => ({
    queryKey,
    queryFn: ({ signal }) => api.getJob(id, { signal }),
    refetchOnMount: 'always' as const,
    // Poll while the job can still change on its own, and after a failed
    // read, so that the page recovers without a reload.
    refetchInterval: (query) =>
      query.state.status === 'error' ||
      query.state.data?.status === JobStatus.QUEUED ||
      query.state.data?.status === JobStatus.RUNNING
        ? JOBS_POLL_INTERVAL_MS
        : false
  }));
  const backHref = $derived(
    resolve('/chat/[serverId]/manage/server/jobs', { serverId: serverIdToSegment(scope.serverId) })
  );

  // A deleted job has no details, so return to the list, unless the page shows another job now.
  const jobActions = createJobActions(scope, {
    onDeleted: (deletedId) => {
      // Replace the entry, so Back does not return to the deleted job.
      if (deletedId === id) void goto(backHref, { replaceState: true });
    }
  });
  let confirmingDelete = $state(false);

  function timestamp(value: Date | null): string {
    return value ? formatDateTime(value.toISOString(), timeSettings, locale) : '—';
  }
</script>

<PageTitle
  title={m('admin.common.server_admin_page_title', {
    title: jobQuery.data ? jobTypeLabel(jobQuery.data) : m('chat.management_nav.jobs')
  })}
/>

<div class="pane-page">
  <PaneHeader
    title={jobQuery.data ? jobTypeLabel(jobQuery.data) : m('chat.management_nav.jobs')}
    subtitle={m('admin.jobs.detail_subtitle')}
    {backHref}
  />

  <PaneContent>
    <div class="flex min-h-0 flex-col gap-6">
      {#if jobQuery.isPending}
        <LoadingDots class="h-40 w-full" label={m('common.loading')} />
      {:else if jobQuery.error && jobQuery.data === undefined}
        <Hint tone="danger">{errorMessage(jobQuery.error, m('admin.jobs.load_failed'))}</Hint>
      {:else if !jobQuery.data}
        <Hint tone="warning">{m('admin.jobs.not_found')}</Hint>
      {:else}
        {@const job = jobQuery.data}
        <!-- A failed refresh keeps the last loaded job and its actions. -->
        {#if jobQuery.error}
          <Hint tone="danger">{errorMessage(jobQuery.error, m('admin.jobs.load_failed'))}</Hint>
        {/if}
        <Panel title={m('admin.jobs.details')}>
          {#snippet actions()}
            {#if job.status === JobStatus.FAILED}
              <Button
                size="sm"
                variant="secondary"
                onclick={() => jobActions.retry(job)}
                disabled={jobActions.pending || !canRetryJob(job)}
                loading={jobActions.retrying(job)}
              >
                <span aria-hidden="true" class="iconify icon-[uil--redo] rtl:-scale-x-100"></span>
                {m('common.retry')}
              </Button>
              <Button
                size="sm"
                variant="danger"
                onclick={() => (confirmingDelete = true)}
                disabled={jobActions.pending || !canDeleteJob(job)}
                loading={jobActions.deleting(job)}
              >
                <span aria-hidden="true" class="iconify icon-[uil--trash-alt]"></span>
                {m('common.delete')}
              </Button>
            {/if}
          {/snippet}
          <div class="flex flex-col gap-4">
            {#if job.status === JobStatus.FAILED && job.retry === JobRetryAvailability.EXPIRED}
              <Hint tone="warning">{m('admin.jobs.expired')}</Hint>
            {:else if job.status === JobStatus.FAILED && !canRetryJob(job)}
              <Hint tone="warning">{m('common.action_unavailable')}</Hint>
            {/if}
            <DetailList>
              <DetailItem label={m('admin.common.status')}>
                <JobStatusPill status={job.status} />
              </DetailItem>
              <DetailItem label={m('admin.common.id')} mono>{job.id}</DetailItem>
              <DetailItem label={m('admin.jobs.attempts')}>
                <span class="tabular-nums">{jobAttemptsLabel(job, locale)}</span>
              </DetailItem>
              <DetailItem label={m('admin.jobs.created')}>{timestamp(job.createdAt)}</DetailItem>
              <DetailItem label={m('admin.jobs.updated')}>{timestamp(job.updatedAt)}</DetailItem>
              {#if job.nextAttemptAt && job.status === JobStatus.QUEUED}
                <DetailItem label={m('admin.jobs.next_attempt')}>
                  {timestamp(job.nextAttemptAt)}
                </DetailItem>
              {/if}

              <DetailItem label={m('common.reason')} mono>{job.failure || '—'}</DetailItem>
            </DetailList>
          </div>
        </Panel>

        {#if confirmingDelete}
          <ConfirmDialog
            title={m('admin.jobs.delete_title')}
            actionLabel={m('admin.jobs.delete_title')}
            actionIcon="iconify icon-[uil--trash-alt]"
            onconfirm={() => {
              confirmingDelete = false;
              jobActions.delete(job);
            }}
            onclose={() => (confirmingDelete = false)}
          >
            {m('admin.jobs.delete_message')}
          </ConfirmDialog>
        {/if}
      {/if}
    </div>
  </PaneContent>
</div>
