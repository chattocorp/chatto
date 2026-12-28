<!--
@component

A reusable floating menu/popover. On hover-capable devices, positions itself at a viewport point or
anchored to an element. On pure touch-primary devices, renders as a BottomSheet instead. Handles
click-outside dismissal, Escape key, and scroll dismissal (floating), or swipe-to-close (sheet).

Built on top of `FloatingPopover` — the desktop branch is just menu-specific styling and Escape
handling around the shared positioning primitive. When focus would be lost on close,
the floating menu returns it to the control that had focus at open.
Use `MenuSubmenu` inside a section for a child menu. It handles navigation in this panel
when the menu uses a sheet or there is no space beside the parent.

**Props:**
- `position` - Viewport coordinates {x, y} for point-based positioning (context menus)
- `anchor` - A live trigger element, or a fixed rectangle for static layouts
- `role` - ARIA role (default: "menu")
- `ariaLabel` - ARIA label for the container
- `presentation` - "auto" uses input capability, "floating" or "sheet" forces a mode
- `class` - Additional CSS classes for the outer container (floating mode only)
- `scrollDismissal` - Outside user input dismisses by default. Use "all" for fixed rectangles that cannot follow their trigger.
- `onclose` - Callback when the menu should be dismissed

In floating mode, exactly one of `position` or `anchor` must be provided. In sheet mode, both are
ignored (the BottomSheet handles its own positioning).
In sheet mode, the content wrapper has `data-menu-presentation="sheet"`. Content such as the emoji
picker uses it to fill the sheet width.
-->
<script lang="ts">
  import { tick, type Snippet } from 'svelte';
  import { navigationVisits } from '$lib/navigation/mutationCompletion';
  import { focusIfLost } from '$lib/utils/focusIfLost';
  import BottomSheet from './BottomSheet.svelte';
  import FloatingPopover from './FloatingPopover.svelte';
  import { provideMenuContext } from './menuContext.svelte';
  import { prefersTouchActions, supportsHoverActions } from '$lib/utils/inputCapabilities';

  type ContextMenuPresentation = 'auto' | 'floating' | 'sheet';

  let {
    position,
    anchor,
    role = 'menu',
    ariaLabel,
    presentation = 'auto',
    class: className,
    scrollDismissal = 'user',
    onclose,
    onmouseenter,
    onmouseleave,
    children
  }: {
    position?: { x: number; y: number; alignRight?: boolean; centerX?: boolean };
    anchor?: HTMLElement | { top: number; bottom: number; left: number } | null;
    role?: string;
    ariaLabel?: string;
    presentation?: ContextMenuPresentation;
    class?: string;
    scrollDismissal?: 'all' | 'user' | 'none';
    onclose: () => void;
    onmouseenter?: () => void;
    onmouseleave?: () => void;
    /** Receives whether the content shows in a sheet, for forms that stack their actions there. */
    children: Snippet<[{ sheet: boolean }]>;
  } = $props();

  const useSheet = $derived(
    presentation === 'sheet' ||
      (presentation === 'auto' && prefersTouchActions() && !supportsHoverActions())
  );
  let inline = $state.raw<Snippet>();
  // A floating menu already has its role on the popover. In a dialog or
  // sheet the commands need their own menu container.
  const innerMenu = $derived(role === 'menu' ? useSheet : !!inline);
  let dismissSubmenu: (() => void) | undefined;
  provideMenuContext({
    presentation: () => (useSheet ? 'sheet' : 'floating'),
    containerRole: () => (inline ? 'menu' : role),
    openInline(panel) {
      inline = panel;
      return () => {
        if (inline === panel) inline = undefined;
      };
    },
    registerSubmenu(close) {
      dismissSubmenu?.();
      dismissSubmenu = close;
      return () => {
        if (dismissSubmenu === close) dismissSubmenu = undefined;
      };
    }
  });
  let sheetVisible = $state(true);

  // Actions can unmount the menu without calling onclose. Remember the last
  // focus owner because removal itself can move focus to body before teardown.
  function trackFocus(panel: HTMLElement) {
    const origin = document.activeElement;
    if (useSheet || !(origin instanceof HTMLElement) || origin === document.body) return;

    // A command can start navigation before the shell dismisses floating menus.
    const sameVisit = navigationVisits.capture();
    let inside = false;
    function rememberFocus(event: FocusEvent) {
      inside = panel.contains(event.target as Node);
    }
    document.addEventListener('focusin', rememberFocus, true);
    return () => {
      document.removeEventListener('focusin', rememberFocus, true);
      if (!inside) return;
      // Let the action finish its DOM update and focus its destination.
      // In particular, TipTap schedules focus on the next animation frame.
      void tick().then(() => {
        requestAnimationFrame(() => {
          if (sameVisit()) focusIfLost(origin);
        });
      });
    };
  }

  function handleKeydown(e: KeyboardEvent) {
    if (useSheet && !inline) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      if (dismissSubmenu) dismissSubmenu();
      else onclose();
    }
  }
</script>

<!-- Right-click can leave focus in the composer. Consume Escape before it reaches that input. -->
<svelte:window onkeydowncapture={handleKeydown} />

{#snippet content()}
  <div
    class="flex flex-col gap-1"
    {@attach trackFocus}
    data-menu-presentation={useSheet ? 'sheet' : 'floating'}
    role={innerMenu ? 'menu' : undefined}
    aria-label={innerMenu ? ariaLabel : undefined}
  >
    <!-- Keep the trigger and the state its snippet reads mounted while the child is visible. -->
    <div class={inline ? 'hidden' : 'contents'}>{@render children({ sheet: useSheet })}</div>
    {@render inline?.()}
  </div>
{/snippet}

{#if useSheet}
  <BottomSheet bind:visible={sheetVisible} {ariaLabel} {onclose}>
    {@render content()}
  </BottomSheet>
{:else}
  <FloatingPopover
    {position}
    {anchor}
    {role}
    {ariaLabel}
    class={['min-w-48 overlay-enter menu', className]}
    {scrollDismissal}
    {onclose}
    {onmouseenter}
    {onmouseleave}
  >
    {@render content()}
  </FloatingPopover>
{/if}
