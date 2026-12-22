/** Focus the first available command after the popover opens. Skip disabled
 * items and leave navigation in a nested menu to its own keyboard handler. */
export function menuKeyboard(node: HTMLElement) {
  // Lazy content can attach after its submenu. Use the complete list (including
  // Back), but leave key events to the outer attachment.
  const panel = node.closest<HTMLElement>('[data-submenu]') ?? node;
  function items() {
    return Array.from(panel.querySelectorAll<HTMLElement>('button:enabled, a[href]')).filter(
      (item) =>
        item.getAttribute('aria-disabled') !== 'true' &&
        item.closest('[role="menu"]') === panel.closest('[role="menu"]')
    );
  }
  const frame = requestAnimationFrame(() => {
    // The user can already have moved inside the panel before lazy content attaches.
    if (panel.contains(document.activeElement)) return;
    items()[0]?.focus({ preventScroll: true });
  });
  if (panel !== node) return () => cancelAnimationFrame(frame);

  function keydown(event: KeyboardEvent) {
    if (event.defaultPrevented || !['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key))
      return;
    const commands = items();
    if (!commands.length) return;
    event.preventDefault();
    const current = commands.findIndex((item) => item === document.activeElement);
    const step = event.key === 'ArrowDown' ? 1 : -1;
    const index =
      event.key === 'Home'
        ? 0
        : event.key === 'End'
          ? commands.length - 1
          : (current + step + commands.length) % commands.length;
    commands[index]?.focus();
  }
  node.addEventListener('keydown', keydown);
  return () => {
    cancelAnimationFrame(frame);
    node.removeEventListener('keydown', keydown);
  };
}
