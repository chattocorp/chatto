import { SvelteSet } from 'svelte/reactivity';
import {
  keptIndexes,
  selectionEndpointKeys,
  type TimelineSelectionKeys
} from './timelineSelection';
import type { VirtualItem } from './virtualItems';

/** Keeps selection ranges and rows with playing media mounted for one timeline instance. */
export class TimelineRowRetention {
  #selectionKeys = $state<TimelineSelectionKeys | null>(null);
  #playingMediaKeys = new SvelteSet<string>();

  /** Lets the caller skip reading the item list when there are no rows to retain. */
  get hasRetainedRows(): boolean {
    return this.#selectionKeys !== null || this.#playingMediaKeys.size > 0;
  }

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
    const selectionIndexes = selectionKeys ? keptIndexes(items, selectionKeys) : [];
    const mediaIndexes = this.#playingMediaKeys.size
      ? items.flatMap((item, index) => (this.#playingMediaKeys.has(item.key) ? [index] : []))
      : [];
    const indexes = [...selectionIndexes, ...mediaIndexes].sort((a, b) => a - b);
    return indexes.length > 0 ? indexes.filter((index, i) => index !== indexes[i - 1]) : undefined;
  }
}
