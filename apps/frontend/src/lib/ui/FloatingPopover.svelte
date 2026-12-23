<!--
@component

Low-level primitive for floating UI: tooltips, context menus, anchored
popovers, autocompletes. Renders in the browser's top layer via the
native `popover="manual"` attribute, so it escapes every ancestor
stacking context (sticky cells, `overflow: hidden`, `contain: layout`,
etc.) and never gets clipped by the page chrome.

Use this for any new floating UI — do NOT hand-roll `position: fixed` +
z-index. Higher-level components (`ContextMenu`, `HelpTooltip`) wrap
this with their own semantics and styling; reach for them first.

Positioning modes (exactly one is required):

- **`anchor`** — anchor rect with `{ top, bottom, left }`. The popover
  is placed below the anchor by default, or above when `anchorPlacement`
  is `"top"`, with fallback to the opposite side if there is no room. It
  is horizontally clamped to the viewport. For a submenu use "side" and
  include the right edge. The submenu overlaps the parent frame slightly
  and flips to the other side if necessary.
- **`position`** — viewport point `{ x, y }`, with optional
  `alignRight` / `centerX` flags. Used for cursor-driven menus.

When `anchor`, `position`, or the popover's rendered size change, the
popover repositions reactively — callers wanting "follow the trigger on
scroll" can simply update the prop on scroll.

If `onclose` is provided, the popover dismisses itself when the user
clicks/taps outside or, by default, scrolls a container that isn't part
of it. Set `scrollDismissal` to `"user"` for interactions that should
survive programmatic scrolling but still close before an outside wheel,
touch/pointer, scrollbar, or keyboard scroll. The caller still owns Escape
handling because its dismissal contract varies between tooltips and menus.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { ClassValue } from 'svelte/elements';
  import { scale } from 'svelte/transition';
  import { expoOut, cubicInOut } from 'svelte/easing';
  import { motionPreference } from '$lib/dom/motionPreference';
  import { COMPACT_MOTION_DURATION_MS } from './motion';

  const PADDING = 8; // Min distance from viewport edge.
  const GAP = 4; // Space above or below the anchor.
  const SUBMENU_OVERLAP = 8; // Cover the frame, leaving the commands clear.

  let {
    position,
    anchor,
    anchorPlacement = 'bottom',
    open = true,
    animate = false,
    role,
    ariaLabel,
    id,
    class: className,
    onclose,
    scrollDismissal = 'all',
    onmouseenter,
    onmouseleave,
    children
  }: {
    position?: { x: number; y: number; alignRight?: boolean; centerX?: boolean };
    anchor?: { top: number; bottom: number; left: number; right?: number } | null;
    anchorPlacement?: 'top' | 'bottom' | 'side';
    open?: boolean;
    /** Zoom-fade when mounted or removed by a parent's conditional block. */
    animate?: boolean;
    role?: string;
    ariaLabel?: string;
    id?: string;
    class?: ClassValue;
    /**
     * Pointer-based dismissal hook. If provided, the popover closes on
     * outside pointerdown and on outside scroll. Escape and other
     * dismissal triggers are the caller's responsibility.
     */
    onclose?: () => void;
    /** Which outside scrolling interactions dismiss the popover. */
    scrollDismissal?: 'all' | 'user' | 'none';
    onmouseenter?: () => void;
    onmouseleave?: () => void;
    children: Snippet;
  } = $props();

  let node: HTMLDivElement | undefined;

  function zoomFade(
    element: Element,
    _: unknown,
    { direction }: { direction: 'in' | 'out' | 'both' }
  ) {
    return scale(element, {
      start: 0.95,
      duration: animate && !motionPreference().matches ? COMPACT_MOTION_DURATION_MS : 0,
      easing: direction === 'out' ? cubicInOut : expoOut
    });
  }

  function applyPosition(popover = node) {
    if (!popover || (!anchor && !position)) return;
    // The space to the right of `left` limits the automatic width. Measure from
    // the viewport edge, so the size does not depend on the previous position.
    popover.style.left = '0px';
    // Placement uses layout size, independent of the surface's entrance scale.
    const height = popover.offsetHeight;
    const width = popover.offsetWidth;
    let top: number;
    let left: number;

    if (anchor && anchorPlacement === 'side' && anchor.right !== undefined) {
      const leftEdge = anchor.left + SUBMENU_OVERLAP;
      const rightEdge = anchor.right - SUBMENU_OVERLAP;
      const roomLeft = leftEdge - PADDING;
      const roomRight = window.innerWidth - rightEdge - PADDING;
      const rtl = getComputedStyle(popover).direction === 'rtl';
      const useLeft = rtl
        ? roomLeft >= width || roomLeft > roomRight
        : roomRight < width && roomLeft > roomRight;
      const x = useLeft ? leftEdge - width : rightEdge;
      left = Math.max(PADDING, Math.min(x, window.innerWidth - width - PADDING));
      top = Math.max(PADDING, Math.min(anchor.top, window.innerHeight - height - PADDING));
    } else if (anchor) {
      const fitsBelow = anchor.bottom + GAP + height <= window.innerHeight - PADDING;
      const fitsAbove = anchor.top - GAP - height >= PADDING;
      const preferAbove = anchorPlacement === 'top';

      // Anchor mode: honor preferred side, fall back to the opposite side,
      // then pin inside the viewport.
      if (preferAbove && fitsAbove) {
        top = anchor.top - GAP - height;
      } else if (!preferAbove && fitsBelow) {
        top = anchor.bottom + GAP;
      } else if (fitsAbove) {
        top = anchor.top - GAP - height;
      } else if (fitsBelow) {
        top = anchor.bottom + GAP;
      } else {
        top = Math.max(PADDING, window.innerHeight - PADDING - height);
      }
      left = anchor.left;
      left = Math.max(PADDING, Math.min(left, window.innerWidth - PADDING - width));
    } else if (position) {
      // Point mode: prefer below/right of cursor, flip near edges.
      if (position.y + height <= window.innerHeight - PADDING) {
        top = position.y;
      } else if (position.y - height >= PADDING) {
        top = position.y - height;
      } else {
        top = Math.max(PADDING, window.innerHeight - PADDING - height);
      }

      if (position.centerX) {
        left = position.x - width / 2;
        left = Math.max(PADDING, Math.min(left, window.innerWidth - PADDING - width));
      } else if (position.alignRight) {
        left = position.x - width;
        left = Math.max(PADDING, Math.min(left, window.innerWidth - PADDING - width));
      } else if (position.x + width <= window.innerWidth - PADDING) {
        left = position.x;
      } else {
        left = Math.max(PADDING, position.x - width);
      }
    } else {
      return;
    }

    popover.style.top = `${top}px`;
    popover.style.left = `${left}px`;
  }

  function showAndPosition(popover: HTMLDivElement) {
    const wasOpen = popover.matches(':popover-open');

    if (!wasOpen) {
      popover.style.visibility = 'hidden';
      popover.showPopover();
    }

    applyPosition(popover);

    if (!wasOpen) {
      popover.style.visibility = '';
    }
  }

  // Show on mount + reposition reactively whenever anchor/position changes.
  function syncPopover(popover: HTMLDivElement) {
    node = popover;
    // Re-read reactive inputs so the effect retriggers when they change.
    void open;
    void anchor;
    void anchorPlacement;
    void position;

    if (!open) {
      if (popover.matches(':popover-open')) popover.hidePopover();
      return;
    }

    showAndPosition(popover);
  }

  // Reposition when child content changes size after the popover has opened.
  function observePopoverSize(popover: HTMLDivElement) {
    if (!open) return;
    const observer = new ResizeObserver(() => applyPosition(popover));
    observer.observe(popover);
    return () => observer.disconnect();
  }

  // Pointer-based dismissal (deferred one frame so the opening click doesn't
  // immediately close the popover).
  function closeOnOutsideInteraction(popover: HTMLDivElement) {
    if (!open || !onclose) return;
    const dismissalMode = scrollDismissal;
    const handlePointerDown = (e: PointerEvent) => {
      if (popover.contains(e.target as Node)) return;
      onclose();
    };
    const handleScroll = (e: Event) => {
      if (popover.contains(e.target as Node)) return;
      onclose();
    };
    const handleWheel = (e: WheelEvent) => {
      if (popover.contains(e.target as Node)) return;
      onclose();
    };
    const handleScrollKey = (e: KeyboardEvent) => {
      if (popover.contains(e.target as Node)) return;
      if (!['ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Home', 'End', ' '].includes(e.key)) {
        return;
      }
      onclose();
    };
    const frame = requestAnimationFrame(() => {
      document.addEventListener('pointerdown', handlePointerDown);
      if (dismissalMode === 'all') {
        window.addEventListener('scroll', handleScroll, { capture: true });
      } else if (dismissalMode === 'user') {
        document.addEventListener('wheel', handleWheel, { capture: true });
        document.addEventListener('keydown', handleScrollKey, { capture: true });
      }
    });
    return () => {
      cancelAnimationFrame(frame);
      document.removeEventListener('pointerdown', handlePointerDown);
      if (dismissalMode === 'all') {
        window.removeEventListener('scroll', handleScroll, { capture: true });
      } else if (dismissalMode === 'user') {
        document.removeEventListener('wheel', handleWheel, { capture: true });
        document.removeEventListener('keydown', handleScrollKey, { capture: true });
      }
    };
  }
</script>

<div
  in:zoomFade|global
  out:zoomFade|global
  {@attach syncPopover}
  {@attach observePopoverSize}
  {@attach closeOnOutsideInteraction}
  {id}
  popover="manual"
  class={['fixed inset-auto z-50 m-0', !open && 'hidden', className]}
  {role}
  aria-label={ariaLabel}
  {onmouseenter}
  {onmouseleave}
>
  {@render children()}
</div>
