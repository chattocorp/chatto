import { createContext, type Snippet } from 'svelte';

/** The shell dismisses floating menus before it replaces their view. */
export function dismissFloatingMenus() {
  document.dispatchEvent(new Event('chatto:dismiss-floating-menus'));
}

export type MenuPresentation = 'floating' | 'sheet';

export type MenuContext = {
  presentation: () => MenuPresentation;
  containerRole: () => string;
  /** Show a child in this panel. The returned function reveals the parent again. */
  openInline?: (panel: Snippet) => () => void;
  /** Escape closes the active child before its parent. */
  registerSubmenu?: (close: () => void) => () => void;
};

const [getMenuContext, setMenuContext, hasMenuContext] = createContext<MenuContext>();

/** Provides presentation and semantic context to menu descendants. */
export function provideMenuContext(context: MenuContext): void {
  setMenuContext(context);
}

/** Returns the menu context provided by the owning ContextMenu or review fixture. */
export function useMenuContext(): MenuContext {
  return getMenuContext();
}

/** Pickers can also render without a surrounding menu. */
export { hasMenuContext };
