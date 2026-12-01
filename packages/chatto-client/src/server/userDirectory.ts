import { signal } from '../reactivity/index.js';

/** Number of users in one directory page. This is the server maximum. */
export const USER_DIRECTORY_PAGE_SIZE = 500;

/**
 * The largest directory that the client loads completely. A server with more
 * users keeps on-demand profile reads. A server release without page-scoped
 * profile reads decrypts every profile for each page, so the limit also bounds
 * the cost for such a server.
 */
export const USER_DIRECTORY_LOAD_LIMIT = 20_000;

/**
 * State of the complete user directory load of one server.
 *
 * - `idle`: no load is in progress. The known users are those that other reads supplied.
 * - `loading`: pages are in progress.
 * - `complete`: the load read every page. Realtime events keep the users current.
 * - `skipped`: the directory is larger than {@link USER_DIRECTORY_LOAD_LIMIT}.
 * - `failed`: a page read failed. See {@link UserDirectoryLoad.error}.
 */
export type UserDirectoryStatus = 'idle' | 'loading' | 'complete' | 'skipped' | 'failed';

/** One directory page that the owner has read but not yet published. */
export type UserDirectoryPage = {
  /** Number of users in this page. */
  count: number;
  /** Number of users in the complete directory. */
  totalCount: number;
  /** Whether the directory has users after this page. */
  hasMore: boolean;
  /** Publish the users of this page to the owner's stores. */
  publish(): void;
};

/**
 * Loads the complete user directory of one server, one page after another.
 *
 * The owner starts a load after a complete realtime catch-up and resets it
 * when its projection resets. A reset or a newer start stops the pages of an
 * older load: their results are not published. The load reads pages in
 * sequence to keep the server load of one client low.
 *
 * Offset pages are live reads. An account deletion during the load can move a
 * user across a page boundary, so `complete` does not prove that every user
 * is known. On-demand profile reads stay available for a missing user.
 */
export class UserDirectoryLoad {
  readonly #readPage: (offset: number, signal: AbortSignal) => Promise<UserDirectoryPage>;
  readonly #onComplete: () => void;
  readonly #statusSignal = signal<UserDirectoryStatus>('idle');
  readonly #errorSignal = signal<unknown>(null);
  #abort: AbortController | null = null;

  /**
   * @param readPage Reads the page at an offset. The load publishes it.
   * @param onComplete Runs after the last page of a load is published.
   */
  constructor(
    readPage: (offset: number, signal: AbortSignal) => Promise<UserDirectoryPage>,
    onComplete: () => void = () => {}
  ) {
    this.#readPage = readPage;
    this.#onComplete = onComplete;
  }

  get status(): UserDirectoryStatus {
    return this.#statusSignal.get();
  }

  /** The error of the last failed load, or null. */
  get error(): unknown {
    return this.#errorSignal.get();
  }

  /**
   * Start a load unless one is in progress or complete. A failed or skipped
   * load starts again, so a later catch-up retries it. Returns whether a load
   * started.
   */
  start(): boolean {
    if (this.status === 'loading' || this.status === 'complete') return false;
    const abort = new AbortController();
    this.#abort = abort;
    this.#errorSignal.set(null);
    this.#statusSignal.set('loading');
    void this.#run(abort);
    return true;
  }

  /** Stop a load in progress and forget a completed one. */
  reset(): void {
    this.#abort?.abort();
    this.#abort = null;
    this.#errorSignal.set(null);
    this.#statusSignal.set('idle');
  }

  async #run(abort: AbortController): Promise<void> {
    try {
      let offset = 0;
      for (;;) {
        const page = await this.#readPage(offset, abort.signal);
        if (abort.signal.aborted) return;
        if (page.totalCount > USER_DIRECTORY_LOAD_LIMIT) {
          this.#statusSignal.set('skipped');
          return;
        }
        page.publish();
        if (!page.hasMore) break;
        // The server omits accounts without a readable profile, so a page
        // can be empty before the end. The offset then cannot advance, and
        // the directory is not complete.
        if (page.count === 0) throw new Error('user directory page is empty before the end');
        offset += page.count;
      }
      this.#statusSignal.set('complete');
      this.#onComplete();
    } catch (error) {
      if (abort.signal.aborted) return;
      this.#errorSignal.set(error);
      this.#statusSignal.set('failed');
    } finally {
      if (this.#abort === abort) this.#abort = null;
    }
  }
}
