/** Restore focus after replacing a control, unless the viewer has moved on. */
export function focusIfLost(target: HTMLElement | undefined, fallback?: () => void) {
  if (document.activeElement !== document.body) return;
  if (target?.isConnected) target.focus({ preventScroll: true });
  else fallback?.();
}
