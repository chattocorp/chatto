<!--
@component
Opens a child menu beside the current floating menu. Keeping the popover
inside its parent lets the parent's outside-click handler see both as one.
Sheets and narrow windows use the host's single-surface navigation instead.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { on } from 'svelte/events';
  import FloatingPopover from './FloatingPopover.svelte';
  import MenuItem from './MenuItem.svelte';
  import { useMenuContext } from './menuContext.svelte';

  let {
    icon,
    label,
    openInline,
    restoreFocus,
    children
  }: {
    icon: string;
    label: string;
    openInline: () => void;
    restoreFocus: boolean;
    children: Snippet;
  } = $props();

  const host = useMenuContext();
  let anchor = $state.raw<DOMRect | null>(null);
  let trigger: HTMLButtonElement;
  let timer: ReturnType<typeof setTimeout>;

  function open(hover = false) {
    clearTimeout(timer);
    if (anchor) return;
    const frame = trigger.closest('[popover]')?.getBoundingClientRect();
    // Allow room for a typical child menu and its frame on at least one side.
    if (
      host.presentation() === 'sheet' ||
      !frame ||
      Math.max(frame.left, window.innerWidth - frame.right) < 280
    ) {
      if (!hover) openInline();
      return;
    }
    const row = trigger.getBoundingClientRect();
    // Both panels use the same inset. Align the first child row with its trigger.
    const inset = row.left - frame.left;
    anchor = new DOMRect(frame.left, row.top - inset, frame.width, row.height);
  }

  function back() {
    clearTimeout(timer);
    anchor = null;
    trigger.focus({ preventScroll: true });
  }

  function interactions(node: HTMLDivElement) {
    trigger = node.querySelector('button')!;
    if (restoreFocus) trigger.focus({ preventScroll: true });
    const rtl = getComputedStyle(node).direction === 'rtl';
    const key = on(node, 'keydown', (event) => {
      if (event.key === (rtl ? 'ArrowLeft' : 'ArrowRight') && event.target === trigger) {
        event.preventDefault();
        open();
      } else if (event.key === (rtl ? 'ArrowRight' : 'ArrowLeft') && anchor) {
        event.preventDefault();
        back();
      }
    });
    const enter = on(node, 'pointerenter', (event) => {
      if (event.pointerType !== 'mouse') return;
      clearTimeout(timer);
      if (!anchor) timer = setTimeout(() => open(true), 180);
    });
    const leave = on(node, 'pointerleave', (event) => {
      clearTimeout(timer);
      // Give diagonal pointer movements time to cross the gap between panels.
      if (
        anchor &&
        event.relatedTarget instanceof Element &&
        trigger.closest('[popover]')?.contains(event.relatedTarget)
      ) {
        timer = setTimeout(() => {
          anchor = null;
        }, 300);
      }
    });
    return () => {
      clearTimeout(timer);
      key();
      enter();
      leave();
    };
  }

  function register() {
    return host.registerSubmenu?.(back);
  }
</script>

<div role="none" {@attach interactions}>
  <MenuItem {icon} selected={!!anchor} menuExpanded={!!anchor} onclick={() => open()}>
    {label}
    {#snippet trailing()}
      <span class="iconify icon-[uil--angle-right] text-lg rtl:-scale-x-100" aria-hidden="true"
      ></span>
    {/snippet}
  </MenuItem>
  {#if anchor}
    <FloatingPopover
      {anchor}
      anchorPlacement="side"
      role="menu"
      ariaLabel={label}
      class="min-w-48 overlay-enter menu"
    >
      <div data-menu-presentation="submenu" {@attach register}>
        {@render children()}
      </div>
    </FloatingPopover>
  {/if}
</div>
