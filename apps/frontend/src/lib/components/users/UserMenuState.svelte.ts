import { on } from 'svelte/events';
import type { Attachment } from 'svelte/attachments';
import { contextMenuTrigger, type ContextMenuTriggerDetails } from '$lib/ui';

export type UserMenuTrigger = HTMLElement | ContextMenuTriggerDetails;

/** Timeline buttons rely on native contextmenu. Other hosts also recognize a held touch. */
export function userMenuTrigger(
  open: (trigger: UserMenuTrigger) => void,
  options?: { longPress: boolean }
): Attachment<HTMLElement> {
  const pointer = options?.longPress
    ? contextMenuTrigger(open)
    : (node: HTMLElement) =>
        on(node, 'contextmenu', (event) => {
          event.preventDefault();
          event.stopPropagation();
          open({ position: { x: event.clientX, y: event.clientY }, presentation: 'auto' });
        });
  return (node) => {
    const detach = pointer(node);
    // Keyboard context menus can report synthetic pointer coordinates.
    const off = on(node, 'keydown', (event) => {
      if (event.key !== 'ContextMenu' && !(event.shiftKey && event.key === 'F10')) return;
      event.preventDefault();
      event.stopPropagation();
      open(node);
    });
    return () => {
      off();
      detach?.();
    };
  };
}

type MenuSelection<T> = {
  target: T;
  anchor?: HTMLElement;
  position?: ContextMenuTriggerDetails['position'];
  presentation: ContextMenuTriggerDetails['presentation'];
};

/**
 * Owns one user menu per host. Targets can be IDs resolved from live state or
 * include host-specific context, such as the selected call audio source.
 * The host owns permissions, user data, and actions; closing clears the target.
 */
export class UserMenuState<T> {
  #selection = $state.raw<MenuSelection<T> | null>(null);

  /** Optional close callback runs before clearing the target, for host-owned focus restoration. */
  constructor(
    private readonly onopen?: () => void,
    private readonly onclose?: () => void
  ) {}

  /** Current target and placement, or null when the menu is closed. */
  get selection() {
    return this.#selection;
  }

  /** Selected host target. Null is reserved for a closed menu. */
  get target(): T | null {
    return this.#selection?.target ?? null;
  }

  /** Open at a button or other clicked element. */
  open(target: T, event: MouseEvent): void {
    this.onopen?.();
    this.#selection = {
      target,
      anchor: event.currentTarget as HTMLElement,
      presentation: 'auto'
    };
  }

  /** Toggle a button menu for the same target; ID targets use value equality. */
  toggle(target: T, event: MouseEvent): void {
    if (this.target === target) this.close();
    else this.open(target, event);
  }

  /** Resolve the target when a right-click or touch long-press occurs. */
  trigger(getTarget: () => T | null) {
    return userMenuTrigger(
      (trigger) => {
        const target = getTarget();
        if (target === null) return;
        this.onopen?.();
        this.#selection =
          trigger instanceof HTMLElement
            ? { target, anchor: trigger, presentation: 'auto' }
            : { target, ...trigger };
      },
      { longPress: true }
    );
  }

  /** Bound callback for dismissal and host actions that replace the menu. */
  close = (): void => {
    if (this.target !== null) this.onclose?.();
    this.#selection = null;
  };
}
