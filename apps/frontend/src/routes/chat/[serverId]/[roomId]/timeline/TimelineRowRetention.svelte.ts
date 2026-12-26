import { tick } from 'svelte';
import { SvelteSet } from 'svelte/reactivity';
import { focusIfLost } from '$lib/utils/focusIfLost';
import {
  keptIndexes,
  selectionEndpointKeys,
  timelineItemKey,
  type TimelineSelectionKeys
} from './timelineSelection';
import type { VirtualItem } from './virtualItems';

/**
 * A timeline overlay can outlive the rendered range of its trigger. Retain
 * only the control that had focus at open, never a bystander (e.g. the
 * composer during a right-click). The host contains this overlay alone.
 */
export class TimelineOverlayFocus {
  host?: HTMLElement;
  #origin = $state.raw<{ key: string; control: HTMLElement } | null>(null);

  constructor(private readonly container: () => HTMLElement | undefined) {}

  get key() {
    return this.#origin?.key;
  }

  open(trigger: HTMLElement | string | null) {
    const control = document.activeElement;
    const container = this.container();
    const key = container && timelineItemKey(control, container);
    this.#origin =
      key && control instanceof HTMLElement && (trigger === key || trigger === control)
        ? { key, control }
        : null;
  }

  async close() {
    const origin = this.#origin;
    if (!origin) return;
    if (this.host?.contains(document.activeElement)) {
      // Let the action or a replacement dialog take focus before releasing
      // the row. A new overlay or navigation cancels the return.
      await tick();
      if (this.#origin !== origin) return;
      focusIfLost(origin.control);
    }
    this.clear();
  }

  clear() {
    this.#origin = null;
  }
}

/** Keeps focus, selection ranges and playing media mounted for one timeline instance. */
export class TimelineRowRetention {
  readonly actions: TimelineOverlayFocus;
  readonly users: TimelineOverlayFocus;

  constructor(container: () => HTMLElement | undefined) {
    this.actions = new TimelineOverlayFocus(container);
    this.users = new TimelineOverlayFocus(container);
  }

  clearOverlays() {
    this.actions.clear();
    this.users.clear();
  }

  focusedKey = $state<string | null>(null);
  #selectionKeys = $state<TimelineSelectionKeys | null>(null);
  #playingMediaKeys = new SvelteSet<string>();

  /** Record both endpoints before a scroll can unmount either of them. */
  trackSelection(container: Element | undefined): void {
    const next = container ? selectionEndpointKeys(document.getSelection(), container) : null;
    if (
      next?.anchor === this.#selectionKeys?.anchor &&
      next?.focus === this.#selectionKeys?.focus
    ) {
      return;
    }
    this.#selectionKeys = next;
  }

  /** Bind playback reports to the stable key of the row that owns the player. */
  playbackHandler = (key: string) => (active: boolean) => {
    if (active) this.#playingMediaKeys.add(key);
    else this.#playingMediaKeys.delete(key);
  };

  /** Resolve the retained keys against the current window, including after pagination. */
  keepMounted(items: readonly VirtualItem[]): number[] | undefined {
    const selectionKeys = this.#selectionKeys;
    const focusedKey = this.focusedKey;
    const actionKey = this.actions.key;
    const userKey = this.users.key;
    const hasRetainedRows =
      focusedKey !== null ||
      actionKey !== undefined ||
      userKey !== undefined ||
      this.#playingMediaKeys.size > 0;
    if (!selectionKeys && !hasRetainedRows) return undefined;

    const selectionIndexes = selectionKeys ? keptIndexes(items, selectionKeys) : [];
    const rowIndexes = hasRetainedRows
      ? items.flatMap((item, index) =>
          item.key === focusedKey ||
          item.key === actionKey ||
          item.key === userKey ||
          this.#playingMediaKeys.has(item.key)
            ? [index]
            : []
        )
      : [];
    const indexes = [...selectionIndexes, ...rowIndexes].sort((a, b) => a - b);
    return indexes.length > 0 ? indexes.filter((index, i) => index !== indexes[i - 1]) : undefined;
  }
}
