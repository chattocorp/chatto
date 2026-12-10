import { createContext, onMount, type Snippet } from 'svelte';

/** The header route key of the new-topic page of a Forum room (`[roomId]/new`). */
export const NEW_TOPIC_HEADER_ROUTE = 'new-topic';

/**
 * The header route key of a room route: the thread ID on a thread route,
 * `NEW_TOPIC_HEADER_ROUTE` on the new-topic page, or null for the room itself.
 */
export function roomHeaderRoute(
  threadId: string | null | undefined,
  newTopic: boolean
): string | null {
  return threadId || (newTopic ? NEW_TOPIC_HEADER_ROUTE : null);
}

/**
 * What a format view shows in the room header in place of the room, for
 * example a Forum topic page or the new-topic page (FDR-070). The room moves
 * to the subtitle.
 */
export type RoomHeaderView = {
  /**
   * The route that the view belongs to, as `roomHeaderRoute` gives it. A view
   * unregisters when its component is destroyed, one update after its route
   * ends, and its snippets are gone by then. The shell shows the view only
   * while its route is current.
   */
  route: string;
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

  /** The view to show on a route from `roomHeaderRoute`, or null for the room header. */
  viewFor(route: string | null): RoomHeaderView | null {
    if (!route) return null;
    const view = this.#views.at(-1)?.();
    return view?.route === route ? view : null;
  }

  /**
   * Show a view until the returned function removes it. The shell reads the
   * view getter, so the view follows the state that the getter reads.
   */
  register(view: () => RoomHeaderView): () => void {
    this.#views = [...this.#views, view];
    return () => {
      this.#views = this.#views.filter((entry) => entry !== view);
    };
  }
}

const [getRoomHeaderViews, setRoomHeaderViews] = createContext<RoomHeaderViews>();

/** Provide the header views of a room shell. Call during component initialization. */
export function provideRoomHeaderViews(views: RoomHeaderViews): void {
  setRoomHeaderViews(views);
}

/**
 * Show a header view in the surrounding room shell while the calling
 * component is mounted. Call during component initialization.
 */
export function useRoomHeaderView(view: () => RoomHeaderView): void {
  const views = getRoomHeaderViews();
  onMount(() => views.register(view));
}
