import { createContext, untrack, type Snippet } from 'svelte';

/**
 * What a format view shows in the room header in place of the room, for
 * example a Forum topic page (FDR-070). The room moves to the subtitle.
 */
export type RoomHeaderView = {
  /**
   * The thread route that the view belongs to. A view unregisters in an
   * effect cleanup, one update after its route ends, and its snippets are
   * gone by then. The shell shows the view only while its route is current.
   */
  threadId: string;
  /** Plain-text title. It is also the accessible name of the header title. */
  title: string;
  /** Rich title. Without it, the header shows `title`. */
  titleContent?: Snippet;
  /** Content after the title, such as an edit action. */
  afterTitle?: Snippet;
  /** Actions before the room actions. */
  actions?: Snippet;
};

/**
 * The header views that format views below the room shell register. The
 * newest registration wins. A view registers while it is mounted.
 */
export class RoomHeaderViews {
  #views = $state.raw<(() => RoomHeaderView)[]>([]);

  /** The view to show on a thread route, or null for the room header. */
  viewFor(threadId: string | null | undefined): RoomHeaderView | null {
    if (!threadId) return null;
    const view = this.#views.at(-1)?.();
    return view?.threadId === threadId ? view : null;
  }

  /** Show a view until the returned function removes it. */
  register(view: () => RoomHeaderView): () => void {
    // Callers register from an effect. Reading the list untracked keeps that
    // effect from depending on the registrations of other views.
    untrack(() => (this.#views = [...this.#views, view]));
    return () => untrack(() => (this.#views = this.#views.filter((entry) => entry !== view)));
  }
}

const [getRoomHeaderViews, setRoomHeaderViews] = createContext<RoomHeaderViews>();

/** Provide the header views of a room shell. Call during component initialization. */
export function provideRoomHeaderViews(views: RoomHeaderViews): void {
  setRoomHeaderViews(views);
}

/** The header views of the surrounding room shell. Call during component initialization. */
export function useRoomHeaderViews(): RoomHeaderViews {
  return getRoomHeaderViews();
}
