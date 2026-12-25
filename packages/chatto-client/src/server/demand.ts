import { batch, signal, untrack } from '../reactivity/index.js';

/** Shared lifetime of one resource. Eager clients always have a consumer. */
export class Demand {
  #count = 0;
  #generation = 0;
  #disposed = false;
  readonly #active = signal(false);
  protected get active() {
    return this.#active.get();
  }

  constructor(
    private readonly start?: () => void,
    private readonly stop?: () => void
  ) {}

  get generation(): number | undefined {
    return !this.#disposed && (!this.start || this.#count > 0) ? this.#generation : undefined;
  }

  /** Share automatic updates until release. A no-op with createClient(). */
  retain(): () => void {
    if (!this.start || this.#disposed) return () => {};
    if (++this.#count === 1) {
      this.#active.set(true);
      untrack(this.start);
    }
    let released = false;
    return () => {
      if (released || this.#disposed) return;
      released = true;
      if (--this.#count === 0) {
        this.#generation++;
        this.#active.set(false);
        if (this.stop) untrack(this.stop);
      }
    };
  }

  dispose(): void {
    this.#disposed = true;
    this.#active.set(false);
  }
}

/** Loading state for an optional projection. Read its data from the server projection. */
export interface ResourceHandle {
  /** Share automatic updates until release. A no-op with createClient(). */
  retain(): () => void;
  /** True while an on-demand first read is pending. */
  readonly loading: boolean;
  /** Last failed on-demand read, cleared by a successful retry. */
  readonly error: unknown;
}

/** A directory needs both rooms and groups before it is readable. */
export class ProjectionDemand extends Demand implements ResourceHandle {
  readonly #pending: Set<string>;
  readonly #ready = signal(false);
  readonly #errors = signal(new Map<string, unknown>());

  constructor(
    private readonly families: string[],
    start?: () => void,
    stop?: () => void
  ) {
    super(start, () =>
      batch(() => {
        this.reset();
        stop?.();
      })
    );
    this.#pending = new Set(families);
    this.#ready.set(!start);
  }

  get ready() {
    return this.#ready.get();
  }
  get error() {
    return this.#errors.get().values().next().value ?? null;
  }
  get loading() {
    return !this.ready && !this.error && this.active;
  }

  reset() {
    this.#ready.set(false);
    this.#errors.set(new Map());
    for (const family of this.families) this.#pending.add(family);
  }

  finish(family: string, error?: unknown) {
    const errors = new Map(this.#errors.get());
    if (error) errors.set(family, error);
    else {
      errors.delete(family);
      this.#pending.delete(family);
    }
    this.#errors.set(errors);
    this.#ready.set(!this.#pending.size);
  }
}
