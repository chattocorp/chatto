import { signal } from '../reactivity/index.js';

/** Number of users in one directory page. This is the server maximum. */
export const USER_DIRECTORY_PAGE_SIZE = 500;

/**
 * The largest directory that the client loads completely from a server
 * without the sync read (`UserService.SyncUsers`). Such a server with more
 * users keeps on-demand profile reads. The client reads it again in offset
 * pages after each projection reset, and a server release without
 * page-scoped profile reads decrypts every profile for each page. A server
 * with the sync read has no limit: after the first load, the client asks
 * only for the users that changed.
 */
export const USER_DIRECTORY_LOAD_LIMIT = 20_000;

/**
 * State of the complete user directory load of one server.
 *
 * - `idle`: no load is in progress. The known users are those that other reads supplied.
 * - `loading`: pages are in progress.
 * - `complete`: the load read every page. Realtime events keep the users current.
 * - `skipped`: the server has no sync read, and its directory is larger than
 *   {@link USER_DIRECTORY_LOAD_LIMIT}.
 * - `failed`: a page read failed. See {@link UserDirectoryLoad.error}.
 */
export type UserDirectoryStatus = 'idle' | 'loading' | UserDirectoryOutcome;

/** The state in which a load ends, unless a reset stops it. */
export type UserDirectoryOutcome = 'complete' | 'skipped' | 'failed';

/** One directory page that the owner has read but not yet published. */
export type UserDirectoryPage = {
  /**
   * Whether the owner does not load a directory of this size. The load then
   * ends as `skipped` and does not publish this page.
   */
  tooLarge: boolean;
  /** Whether the directory has users after this page. */
  hasMore: boolean;
  /**
   * The position of the page after this one, for the owner's own use. The
   * load gives it back to the owner's page reader and does not read it.
   */
  next: string;
  /** Publish the users of this page to the owner's stores. */
  publish(): void;
};

/**
 * Loads the user directory of one server, one page after another.
 *
 * The owner starts a load after a complete realtime catch-up and resets it
 * when its projection resets. A reset or a newer start stops the pages of an
 * older load: their results are not published. The load reads pages in
 * sequence to keep the server load of one client low.
 *
 * The owner decides what a page is: a part of the complete directory, or a
 * part of the changes since an earlier load. The load only follows the pages
 * to their end and reports the outcome.
 */
export class UserDirectoryLoad {
  readonly #readPage: (next: string | null, signal: AbortSignal) => Promise<UserDirectoryPage>;
  readonly #onSettled: (outcome: UserDirectoryOutcome) => void;
  readonly #statusSignal = signal<UserDirectoryStatus>('idle');
  readonly #errorSignal = signal<unknown>(null);
  #abort: AbortController | null = null;

  /**
   * @param readPage Reads one page. `next` is null for the first page of a
   *   load, and the `next` value of the page before for each later page. The
   *   load publishes the page.
   * @param onSettled Runs when a load ends with an outcome. It does not run
   *   for a load that a reset stopped.
   */
  constructor(
    readPage: (next: string | null, signal: AbortSignal) => Promise<UserDirectoryPage>,
    onSettled: (outcome: UserDirectoryOutcome) => void = () => {}
  ) {
    this.#readPage = readPage;
    this.#onSettled = onSettled;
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
    let status: UserDirectoryOutcome = 'complete';
    try {
      let next: string | null = null;
      for (;;) {
        const page: UserDirectoryPage = await this.#readPage(next, abort.signal);
        if (abort.signal.aborted) return;
        if (page.tooLarge) {
          status = 'skipped';
          break;
        }
        page.publish();
        if (!page.hasMore) break;
        next = page.next;
      }
    } catch (error) {
      if (abort.signal.aborted) return;
      this.#errorSignal.set(error);
      status = 'failed';
    }
    if (this.#abort === abort) this.#abort = null;
    this.#statusSignal.set(status);
    this.#onSettled(status);
  }
}
