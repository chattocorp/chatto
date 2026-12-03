import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { Code, ConnectError } from '@connectrpc/connect';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import { queryClient } from '$lib/query/client';
import { JobRetryAvailability, JobStatus, type AdminJob } from '$lib/api/adminJobs';
import { toast } from '$lib/ui/toast';
import JobsPage from './+page.svelte';

const JOBS_URL = 'https://chat.example.test/chat/-/manage/server/jobs';
const mocks = vi.hoisted(() => ({
  listJobs: vi.fn(),
  retryJob: vi.fn(),
  deleteJob: vi.fn(),
  goto: vi.fn(),
  url: new URL('https://chat.example.test/')
}));
vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Chatto' }));
vi.mock('$lib/ui/toast', () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock('$app/state', () => ({
  page: {
    get url() {
      return mocks.url;
    }
  }
}));
vi.mock('$app/navigation', () => ({
  goto: mocks.goto,
  pushState: vi.fn(),
  replaceState: vi.fn(),
  preloadData: vi.fn(),
  invalidate: vi.fn(),
  invalidateAll: vi.fn()
}));
vi.mock('$app/paths', () => ({
  base: '',
  assets: '',
  resolve: (path: string, params?: Record<string, string>) =>
    path.replace('[serverId]', params?.serverId ?? '').replace('[id]', params?.id ?? '')
}));
vi.mock(
  '$lib/state/server/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

/** Captures the table sentinel so a test can request the next page. */
let sentinel: IntersectionObserverCallback | undefined;
let originalIntersectionObserver: typeof IntersectionObserver;

beforeAll(() => loadLocaleMessages('en-GB'));
beforeEach(() => {
  queryClient.clear();
  vi.resetAllMocks();
  mocks.url = new URL(JOBS_URL);
  createTestServerScope({ api: mocks });
  originalIntersectionObserver = globalThis.IntersectionObserver;
  globalThis.IntersectionObserver = class {
    constructor(callback: IntersectionObserverCallback) {
      sentinel = callback;
    }
    observe() {}
    unobserve() {}
    disconnect() {}
    takeRecords() {
      return [];
    }
  } as unknown as typeof IntersectionObserver;
});
afterEach(() => {
  queryClient.clear();
  globalThis.IntersectionObserver = originalIntersectionObserver;
  sentinel = undefined;
});

function job(id: string, changes: Partial<AdminJob> = {}): AdminJob {
  return {
    id,
    type: 'webhook',
    status: JobStatus.FAILED,
    attempts: 3,
    maxAttempts: 5,
    failure: 'http_error',
    retry: JobRetryAvailability.ALLOWED,
    version: 'a'.repeat(64),
    createdAt: new Date('2026-11-10T12:00:00Z'),
    updatedAt: null,
    nextAttemptAt: null,
    ...changes
  };
}

describe('job queue list', () => {
  it('shows load errors and the empty state without a manual refresh', async () => {
    mocks.listJobs.mockRejectedValueOnce(new ConnectError('denied', Code.PermissionDenied));
    const screen = render(JobsPage);
    await expect.element(screen.getByText('You do not have permission to do that.')).toBeVisible();
    // A failed load is not an empty queue.
    expect(screen.container.textContent).not.toContain('No jobs yet');
    expect(screen.getByRole('button', { name: 'Refresh' }).query()).toBeNull();
    screen.unmount();

    queryClient.clear();
    mocks.listJobs.mockResolvedValue({ jobs: [], nextCursor: '' });
    const empty = render(JobsPage);
    await expect.element(empty.getByText('No jobs yet')).toBeVisible();
  });

  it('shows the attempt count alone when the job has no attempt limit', async () => {
    mocks.listJobs.mockResolvedValue({
      jobs: [job('unlimited', { attempts: 7, maxAttempts: undefined })],
      nextCursor: ''
    });
    const screen = render(JobsPage);
    await expect.element(screen.getByRole('cell', { name: '7', exact: true })).toBeVisible();
    expect(screen.container.textContent).not.toContain('7 /');
  });

  it('shows a compatibility notice instead of jobs on a server without a job queue', async () => {
    createTestServerScope({ api: mocks, serverInfo: { limitedFeatures: ['backgroundJobs'] } });
    const screen = render(JobsPage);
    await expect.element(screen.getByRole('link', { name: 'View compatibility' })).toBeVisible();
    expect(screen.container.querySelector('table')).toBeNull();
    expect(mocks.listJobs).not.toHaveBeenCalled();
  });

  it('renders one linked row per job and loads the next page from the table sentinel', async () => {
    mocks.listJobs
      .mockResolvedValueOnce({ jobs: [job('first')], nextCursor: 'next' })
      .mockResolvedValueOnce({
        jobs: [
          job('first'),
          job('second', { type: 'asset_cleanup', status: JobStatus.QUEUED, failure: '' })
        ],
        nextCursor: ''
      });
    const screen = render(JobsPage);
    const link = screen.getByRole('link', { name: 'Webhook delivery' });
    await expect
      .element(link)
      .toHaveAttribute('href', expect.stringMatching(/\/manage\/server\/jobs\/first$/));
    await expect.element(screen.getByRole('cell', { name: 'Failed' })).toBeVisible();
    await expect.element(screen.getByText('3 / 5')).toBeVisible();
    await expect.element(screen.getByText('http_error')).toBeVisible();

    await expect.poll(() => sentinel).toBeDefined();
    sentinel!([{ isIntersecting: true } as IntersectionObserverEntry], {} as IntersectionObserver);
    await expect.element(screen.getByRole('link', { name: 'File cleanup' })).toBeVisible();
    expect(screen.container.querySelectorAll('a.data-table-row-link')).toHaveLength(2);
    expect(mocks.listJobs.mock.calls[1][0]).toMatchObject({ cursor: 'next' });
  });

  it('retries a failed job from its row and shows activity for running jobs', async () => {
    mocks.listJobs
      .mockResolvedValueOnce({
        jobs: [job('failed'), job('expired', { retry: JobRetryAvailability.EXPIRED })],
        nextCursor: ''
      })
      .mockResolvedValue({
        jobs: [
          job('failed', { status: JobStatus.RUNNING, retry: JobRetryAvailability.NOT_FAILED }),
          job('expired', { retry: JobRetryAvailability.EXPIRED })
        ],
        nextCursor: ''
      });
    mocks.retryJob.mockResolvedValue(
      job('failed', { status: JobStatus.QUEUED, retry: JobRetryAvailability.NOT_FAILED })
    );
    const screen = render(JobsPage);
    const retries = screen.getByRole('button', { name: 'Try Again' });
    await expect.element(retries.nth(0)).toBeEnabled();
    await expect.element(retries.nth(1)).toBeDisabled();
    await retries.nth(0).click();
    expect(mocks.retryJob).toHaveBeenCalledExactlyOnceWith('failed', 'a'.repeat(64));
    await expect.element(screen.getByText('Running', { exact: true })).toBeVisible();
    expect(screen.container.querySelectorAll('[data-activity-indicator]')).toHaveLength(1);
    expect(screen.container.querySelectorAll('button')).toHaveLength(2);
  });

  it('deletes a failed job from its row after confirmation', async () => {
    mocks.listJobs
      .mockResolvedValueOnce({
        jobs: [
          job('doomed', { failure: 'doomed_failure', version: 'd'.repeat(64) }),
          job('expired', { retry: JobRetryAvailability.EXPIRED })
        ],
        nextCursor: ''
      })
      .mockResolvedValue({
        jobs: [job('expired', { retry: JobRetryAvailability.EXPIRED })],
        nextCursor: ''
      });
    mocks.deleteJob.mockResolvedValue(undefined);
    const screen = render(JobsPage);
    const deletes = screen.getByRole('button', { name: 'Delete' });
    // An expired job cannot be retried, but it can be deleted.
    await expect.element(deletes.nth(1)).toBeEnabled();
    await deletes.nth(0).click();
    const dialog = screen.getByRole('dialog');
    await expect.element(dialog.getByText('Delete this job?')).toBeVisible();
    await expect
      .element(dialog.getByText('The work of this job is abandoned. You cannot retry it later.'))
      .toBeVisible();
    await dialog.getByRole('button', { name: 'Delete' }).click();
    expect(mocks.deleteJob).toHaveBeenCalledExactlyOnceWith('doomed', 'd'.repeat(64));
    await expect.element(screen.getByText('doomed_failure')).not.toBeInTheDocument();
    await expect.element(screen.getByRole('dialog')).not.toBeInTheDocument();
    expect(screen.container.querySelectorAll('a.data-table-row-link')).toHaveLength(1);
  });

  it('keeps the job when the deletion is cancelled', async () => {
    mocks.listJobs.mockResolvedValue({ jobs: [job('kept')], nextCursor: '' });
    const screen = render(JobsPage);
    await screen.getByRole('button', { name: 'Delete' }).click();
    const dialog = screen.getByRole('dialog');
    await dialog.getByRole('button', { name: 'Cancel' }).click();
    await expect.element(screen.getByRole('dialog')).not.toBeInTheDocument();
    expect(mocks.deleteJob).not.toHaveBeenCalled();
    await expect.element(screen.getByRole('link', { name: 'Webhook delivery' })).toBeVisible();
  });

  it('reloads the list when another operator changed the job before the delete', async () => {
    mocks.listJobs
      .mockResolvedValueOnce({ jobs: [job('changed')], nextCursor: '' })
      .mockResolvedValue({
        jobs: [
          job('changed', { status: JobStatus.QUEUED, retry: JobRetryAvailability.NOT_FAILED })
        ],
        nextCursor: ''
      });
    mocks.deleteJob.mockRejectedValue(new ConnectError('changed', Code.FailedPrecondition));
    const screen = render(JobsPage);
    await screen.getByRole('button', { name: 'Delete' }).click();
    await screen.getByRole('dialog').getByRole('button', { name: 'Delete' }).click();
    await expect.element(screen.getByRole('cell', { name: 'Queued' })).toBeVisible();
    expect(screen.getByRole('button', { name: 'Delete' }).query()).toBeNull();
  });

  it('treats a job that is already gone as deleted', async () => {
    mocks.listJobs
      .mockResolvedValueOnce({ jobs: [job('gone')], nextCursor: '' })
      .mockResolvedValue({ jobs: [], nextCursor: '' });
    mocks.deleteJob.mockRejectedValue(new ConnectError('missing', Code.NotFound));
    const screen = render(JobsPage);
    await screen.getByRole('button', { name: 'Delete' }).click();
    await screen.getByRole('dialog').getByRole('button', { name: 'Delete' }).click();
    await expect.element(screen.getByText('No jobs yet')).toBeVisible();
    // Another operator deleted it first. That is not an error for this one.
    expect(toast.error).not.toHaveBeenCalled();
  });

  it('offers no delete for a job that is not failed', async () => {
    mocks.listJobs.mockResolvedValue({
      jobs: [job('queued', { status: JobStatus.QUEUED, retry: JobRetryAvailability.NOT_FAILED })],
      nextCursor: ''
    });
    const screen = render(JobsPage);
    await expect.element(screen.getByRole('link', { name: 'Webhook delivery' })).toBeVisible();
    expect(screen.getByRole('button', { name: 'Delete' }).query()).toBeNull();
  });

  it('keeps the selected status filter in the URL', async () => {
    mocks.listJobs.mockResolvedValue({ jobs: [job('failed')], nextCursor: '' });
    const screen = render(JobsPage);
    await expect.element(screen.getByRole('link', { name: 'Webhook delivery' })).toBeVisible();
    expect(mocks.listJobs.mock.calls[0][0]).toMatchObject({ status: JobStatus.UNSPECIFIED });
    await screen.getByRole('radio', { name: 'Failed' }).click();
    expect(mocks.goto).toHaveBeenCalledExactlyOnceWith('/chat/-/manage/server/jobs?status=failed', {
      replaceState: true,
      keepFocus: true,
      noScroll: true
    });
  });

  it('requests the status filter of the URL and clears it for All', async () => {
    mocks.url = new URL(`${JOBS_URL}?status=failed`);
    mocks.listJobs.mockResolvedValue({ jobs: [job('failed')], nextCursor: '' });
    const screen = render(JobsPage);
    await expect.element(screen.getByRole('radio', { name: 'Failed' })).toBeChecked();
    expect(mocks.listJobs.mock.calls[0][0]).toMatchObject({ status: JobStatus.FAILED });
    await screen.getByRole('radio', { name: 'All' }).click();
    expect(mocks.goto).toHaveBeenCalledExactlyOnceWith('/chat/-/manage/server/jobs', {
      replaceState: true,
      keepFocus: true,
      noScroll: true
    });
  });

  it('offers no scheduled filter when the server does not advertise it', async () => {
    // Earlier servers reject the scheduled status in a job list request.
    mocks.url = new URL(`${JOBS_URL}?status=scheduled`);
    mocks.listJobs.mockResolvedValue({ jobs: [job('failed')], nextCursor: '' });
    const screen = render(JobsPage);
    await expect.element(screen.getByRole('radio', { name: 'All' })).toBeChecked();
    expect(screen.getByRole('radio', { name: 'Scheduled' }).query()).toBeNull();
    expect(mocks.listJobs.mock.calls[0][0]).toMatchObject({ status: JobStatus.UNSPECIFIED });
  });

  it('lists scheduled jobs with their start time in place of the update time', async () => {
    createTestServerScope({ api: mocks, serverInfo: { supportsScheduledJobs: true } });
    mocks.url = new URL(`${JOBS_URL}?status=scheduled`);
    const start = new Date('2027-01-15T09:30:00Z');
    mocks.listJobs.mockResolvedValue({
      jobs: [
        job('later', {
          status: JobStatus.SCHEDULED,
          retry: JobRetryAvailability.NOT_FAILED,
          attempts: 0,
          failure: '',
          updatedAt: new Date('2026-11-10T12:00:00Z'),
          nextAttemptAt: start
        })
      ],
      nextCursor: ''
    });
    const screen = render(JobsPage);
    await expect.element(screen.getByRole('radio', { name: 'Scheduled' })).toBeChecked();
    expect(mocks.listJobs.mock.calls[0][0]).toMatchObject({ status: JobStatus.SCHEDULED });
    await expect.element(screen.getByRole('link', { name: 'Webhook delivery' })).toBeVisible();
    expect(screen.container.querySelector('thead')?.textContent).toContain('Starts');
    // The time column shows the start year, not the update year.
    const row = screen.container.querySelector('tbody')?.textContent ?? '';
    expect(row).toContain('Scheduled');
    expect(row).toContain('2027');
    expect(screen.getByRole('button', { name: 'Delete' }).query()).toBeNull();
  });

  it('lists all jobs for an unknown status filter', async () => {
    mocks.url = new URL(`${JOBS_URL}?status=succeeded`);
    mocks.listJobs.mockResolvedValue({ jobs: [job('failed')], nextCursor: '' });
    const screen = render(JobsPage);
    await expect.element(screen.getByRole('radio', { name: 'All' })).toBeChecked();
    expect(mocks.listJobs.mock.calls[0][0]).toMatchObject({ status: JobStatus.UNSPECIFIED });
  });
});
