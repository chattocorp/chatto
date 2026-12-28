<!--
@component
Opens a child menu beside the current floating menu. Keeping the popover
inside its parent lets the parent's outside-click handler see both as one.
On a sheet or in a narrow window, the same panel shows the child and a back
button. Set backLabel to show a title other than the trigger label.
-->
<script lang="ts">
  import { tick, type Snippet } from 'svelte';
  import { on } from 'svelte/events';
  import { m } from '$lib/i18n/messages';
  import FloatingPopover from './FloatingPopover.svelte';
  import MenuItem from './MenuItem.svelte';
  import MenuSection from './MenuSection.svelte';
  import { useMenuContext } from './menuContext.svelte';
  import { menuKeyboard } from './menuKeyboard';

  let {
    icon,
    label,
    backLabel,
    backDisabled = false,
    children
  }: {
    icon: string;
    label: string;
    backLabel?: string;
    backDisabled?: boolean;
    children: Snippet;
  } = $props();

  const host = useMenuContext();
  let anchor = $state.raw<DOMRect | null>(null);
  let closeInline: (() => void) | undefined;
  let trigger: HTMLButtonElement;
  let timer: ReturnType<typeof setTimeout>;

  function open(hover = false) {
    clearTimeout(timer);
    if (anchor || closeInline) return;
    const frame = trigger.closest('[popover]')?.getBoundingClientRect();
    // Allow room for a typical child menu and its frame on at least one side.
    if (
      host.presentation() === 'sheet' ||
      !frame ||
      Math.max(frame.left, window.innerWidth - frame.right) < 280
    ) {
      if (!hover) closeInline = host.openInline?.(inlinePanel);
      return;
    }
    const row = trigger.getBoundingClientRect();
    // Both panels use the same inset. Align the first child row with its trigger.
    const inset = row.left - frame.left;
    anchor = new DOMRect(frame.left, row.top - inset, frame.width, row.height);
  }

  async function back() {
    clearTimeout(timer);
    if (closeInline) {
      if (backDisabled) return;
      closeInline();
      closeInline = undefined;
      await tick();
    } else {
      anchor = null;
    }
    trigger.focus({ preventScroll: true });
  }

  function interactions(node: HTMLDivElement) {
    trigger = node.querySelector('button')!;
    const rtl = getComputedStyle(node).direction === 'rtl';
    const key = on(node, 'keydown', (event) => {
      if (event.key === (rtl ? 'ArrowLeft' : 'ArrowRight') && event.target === trigger) {
        event.preventDefault();
        open();
      }
    });
    const enter = on(node, 'pointerenter', (event) => {
      if (event.pointerType !== 'mouse') return;
      clearTimeout(timer);
      if (!anchor) timer = setTimeout(() => open(true), 180);
    });
    const leave = on(node, 'pointerleave', (event) => {
      clearTimeout(timer);
      // Allow diagonal movement across other rows on the way to the submenu.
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
      closeInline?.();
      closeInline = undefined;
      key();
      enter();
      leave();
    };
  }

  function navigation(node: HTMLDivElement) {
    const unregister = host.registerSubmenu?.(back);
    const cleanup = menuKeyboard(node);
    const rtl = getComputedStyle(node).direction === 'rtl';
    const off = on(node, 'keydown', (event) => {
      if (!event.defaultPrevented && event.key === (rtl ? 'ArrowRight' : 'ArrowLeft')) {
        event.preventDefault();
        void back();
      }
    });
    return () => {
      unregister?.();
      cleanup();
      off();
    };
  }
</script>

{#snippet inlinePanel()}
  <div class="flex flex-col gap-1" data-submenu {@attach navigation}>
    <MenuSection>
      <MenuItem
        icon="icon-[uil--arrow-left]"
        mirrorIconInRtl
        ariaLabel={m('common.back')}
        onclick={back}
        disabled={backDisabled}
      >
        <span class="block truncate">{backLabel ?? label}</span>
      </MenuItem>
    </MenuSection>
    {@render children()}
  </div>
{/snippet}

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
      <div data-submenu data-menu-presentation="submenu" {@attach navigation}>
        {@render children()}
      </div>
    </FloatingPopover>
  {/if}
</div>
