/** Focus the first available command after the popover opens. Skip disabled
 * items and leave navigation in a nested menu to its own keyboard handler. */
export function menuKeyboard(node: HTMLElement) {
  function items() {
    return Array.from(node.querySelectorAll<HTMLElement>('button:enabled, a[href]')).filter(
      (item) =>
        item.getAttribute('aria-disabled') !== 'true' &&
        item.closest('[role="menu"]') === node.closest('[role="menu"]')
    );
  }
  const frame = requestAnimationFrame(() => items()[0]?.focus({ preventScroll: true }));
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
