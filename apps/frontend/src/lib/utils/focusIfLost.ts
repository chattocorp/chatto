import { tick } from 'svelte';

/** Restore focus after replacing a control, unless the viewer has moved on. */
export function focusIfLost(target: HTMLElement | undefined, fallback?: () => void) {
  if (document.activeElement !== document.body) return;
  if (target?.isConnected) target.focus({ preventScroll: true });
  else fallback?.();
}

/** Remember the focused action before loading disables it. Restore it only if
 * the control survives the update and the viewer has not moved on. */
export function rememberActionFocus() {
  const trigger = document.activeElement;
  return async () => {
    await tick();
    if (trigger instanceof HTMLElement) focusIfLost(trigger);
  };
}
