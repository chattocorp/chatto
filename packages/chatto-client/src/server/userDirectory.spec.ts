import { describe, expect, it, vi } from 'vitest';
import {
  USER_DIRECTORY_LOAD_LIMIT,
  UserDirectoryLoad,
  type UserDirectoryPage
} from './userDirectory.js';

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

/** A page of a directory of `totalCount` users; `next` names the page after it. */
function page(totalCount: number, hasMore: boolean, next = '', publish = vi.fn()) {
  return { totalCount, hasMore, next, publish } satisfies UserDirectoryPage;
}

async function settle(): Promise<void> {
  for (let i = 0; i < 10; i++) await Promise.resolve();
}

describe('UserDirectoryLoad', () => {
  it('follows the pages in sequence, publishes each one, and completes', async () => {
    const pages: Record<string, UserDirectoryPage> = {
      first: page(1200, true, 'second'),
      second: page(1200, true, 'third'),
      third: page(1200, false)
    };
    const readPage = vi.fn(async (next: string | null) => pages[next ?? 'first']!);
    const load = new UserDirectoryLoad(readPage);
    expect(load.status).toBe('idle');

    load.start();
    expect(load.status).toBe('loading');
    await settle();

    expect(readPage.mock.calls.map(([next]) => next)).toEqual([null, 'second', 'third']);
    for (const read of Object.values(pages)) expect(read.publish).toHaveBeenCalledOnce();
    expect(load.status).toBe('complete');
  });

  it('reports whether a load started and reports its outcome one time', async () => {
    const onSettled = vi.fn();
    const load = new UserDirectoryLoad(async () => page(1, false), onSettled);

    expect(load.start()).toBe(true);
    expect(load.start()).toBe(false);
    expect(onSettled).not.toHaveBeenCalled();
    await settle();

    expect(onSettled).toHaveBeenCalledExactlyOnceWith('complete');
    expect(load.start()).toBe(false);
  });

  it('reports a skipped load and does not report a load that a reset stopped', async () => {
    const onSettled = vi.fn();
    const skipped = new UserDirectoryLoad(
      async () => page(USER_DIRECTORY_LOAD_LIMIT + 1, true, 'more'),
      onSettled
    );
    skipped.start();
    await settle();
    expect(onSettled).toHaveBeenCalledExactlyOnceWith('skipped');

    onSettled.mockClear();
    const stopped = new UserDirectoryLoad(async () => page(1, false), onSettled);
    stopped.start();
    stopped.reset();
    await settle();
    expect(onSettled).not.toHaveBeenCalled();
  });

  it('does not start again while a load is in progress or complete', async () => {
    const readPage = vi.fn(async () => page(1, false));
    const load = new UserDirectoryLoad(readPage);

    load.start();
    load.start();
    await settle();
    load.start();
    await settle();

    expect(readPage).toHaveBeenCalledOnce();
    expect(load.status).toBe('complete');
  });

  it('skips a directory above the limit and publishes none of its users', async () => {
    const first = page(USER_DIRECTORY_LOAD_LIMIT + 1, true, 'more');
    const readPage = vi.fn(async () => first);
    const load = new UserDirectoryLoad(readPage);

    load.start();
    await settle();

    expect(load.status).toBe('skipped');
    expect(first.publish).not.toHaveBeenCalled();
    expect(readPage).toHaveBeenCalledOnce();
  });

  it('loads a directory at the limit', async () => {
    const load = new UserDirectoryLoad(async () => page(USER_DIRECTORY_LOAD_LIMIT, false));

    load.start();
    await settle();

    expect(load.status).toBe('complete');
  });

  it('keeps the error of a failed page and retries on the next start', async () => {
    const failure = new Error('offline');
    const onSettled = vi.fn();
    const readPage = vi
      .fn<(next: string | null) => Promise<UserDirectoryPage>>()
      .mockRejectedValueOnce(failure)
      .mockResolvedValue(page(1, false));
    const load = new UserDirectoryLoad(readPage, onSettled);

    load.start();
    await settle();
    expect(load.status).toBe('failed');
    expect(load.error).toBe(failure);
    expect(onSettled).toHaveBeenCalledExactlyOnceWith('failed');

    load.start();
    await settle();
    expect(load.status).toBe('complete');
    expect(load.error).toBeNull();
  });

  it('fails when publishing a page fails', async () => {
    const failure = new Error('superseded');
    const load = new UserDirectoryLoad(async () =>
      page(
        1,
        false,
        '',
        vi.fn(() => {
          throw failure;
        })
      )
    );

    load.start();
    await settle();

    expect(load.status).toBe('failed');
    expect(load.error).toBe(failure);
  });

  it('aborts the request and drops a late page after a reset', async () => {
    const pending = deferred<UserDirectoryPage>();
    const signals: AbortSignal[] = [];
    const readPage = vi.fn((_next: string | null, signal: AbortSignal) => {
      signals.push(signal);
      return pending.promise;
    });
    const load = new UserDirectoryLoad(readPage);
    const late = page(1, false);

    load.start();
    load.reset();
    expect(load.status).toBe('idle');
    expect(signals[0]?.aborted).toBe(true);

    pending.resolve(late);
    await settle();
    expect(late.publish).not.toHaveBeenCalled();
    expect(load.status).toBe('idle');
  });

  it('keeps the state of a newer load when an older request fails late', async () => {
    const first = deferred<UserDirectoryPage>();
    const readPage = vi
      .fn<(next: string | null) => Promise<UserDirectoryPage>>()
      .mockReturnValueOnce(first.promise)
      .mockResolvedValue(page(1, false));
    const load = new UserDirectoryLoad(readPage);

    load.start();
    load.reset();
    load.start();
    await settle();
    expect(load.status).toBe('complete');

    first.reject(new Error('aborted'));
    await settle();
    expect(load.status).toBe('complete');
    expect(load.error).toBeNull();
  });
});
