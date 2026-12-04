/** Align the host's window buttons while this header is mounted. */
export function alignWindowButtons(header: HTMLElement): (() => void) | undefined {
  const buttons = window.chattoDesktop?.windowButtons;
  if (!buttons) return;

  const update = () => {
    const minimumHeight = buttons.minimumHeaderHeight();
    if (!Number.isFinite(minimumHeight) || minimumHeight <= 0) return;
    header.style.setProperty('--app-header-native-min-height', `${minimumHeight}px`);
    const { height } = header.getBoundingClientRect();
    if (height > 0) buttons.alignToHeader(height);
  };

  const observer = new ResizeObserver(update);
  observer.observe(header);
  // A page zoom can change the native height while the CSS height stays the same.
  window.addEventListener('resize', update);
  return () => {
    observer.disconnect();
    window.removeEventListener('resize', update);
    header.style.removeProperty('--app-header-native-min-height');
  };
}
