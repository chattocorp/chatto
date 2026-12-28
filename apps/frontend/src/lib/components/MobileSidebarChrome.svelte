<script lang="ts">
  import type { Snippet } from 'svelte';
  import ServerGutter from '$lib/ServerGutter.svelte';
  import { gutterEnabled } from '$lib/frontendConfig';
  import { m } from '$lib/i18n/messages';
  import { sidebarNav } from '$lib/state/globals.svelte';

  let { children }: { children?: Snippet } = $props();

  const progress = $derived(sidebarNav.isMobile ? sidebarNav.progress : 1);
  const dragging = $derived(sidebarNav.dragOffset !== null);
  const mobileClosed = $derived(sidebarNav.drawerClosed);

  // A touch that outlasts the closing backdrop can generate a click on the room beneath it.
  function handleBackdropTouchEnd(event: TouchEvent) {
    if (mobileClosed && event.cancelable) event.preventDefault();
  }

  /** Use the work plane's actual width for drawer transforms and swipe progress. */
  function observePanelWidth(node: HTMLDivElement) {
    const update = () => sidebarNav.setPanelWidth(node.clientWidth);
    const observer = new ResizeObserver(update);
    update();
    observer.observe(node);
    return () => {
      observer.disconnect();
      sidebarNav.setPanelWidth(null);
    };
  }

  function dismissDrawer(event: KeyboardEvent) {
    if (
      event.key !== 'Escape' ||
      !sidebarNav.drawerOpen ||
      event.defaultPrevented ||
      document.querySelector(':popover-open, dialog[open], [role="dialog"][aria-modal="true"]')
    )
      return;
    event.preventDefault();
    sidebarNav.close();
    document.querySelector<HTMLElement>('[data-sidebar-toggle]')?.focus({ preventScroll: true });
  }
</script>

<svelte:window onkeydown={dismissDrawer} />

{#if sidebarNav.isMobile}
  <button
    type="button"
    data-app-sidebar="true"
    data-testid="mobile-sidebar-backdrop"
    data-press-feedback="none"
    class={[
      'fixed inset-x-0 mobile-sidebar-insets z-40 touch-none bg-black/50 md:hidden',
      !dragging &&
        'duration-[var(--motion-duration-pane)] ease-[var(--ease-out-expo)] motion-reduce:duration-0',
      // The panels become inert immediately. Keep blocking taps until the fade ends.
      mobileClosed ? 'invisible transition-[opacity,visibility]' : !dragging && 'transition-opacity'
    ]}
    style:opacity={progress}
    disabled={mobileClosed}
    tabindex={mobileClosed ? -1 : 0}
    aria-hidden={mobileClosed}
    ontouchend={handleBackdropTouchEnd}
    onclick={() => sidebarNav.close()}
    aria-label={m('common.close_sidebar')}
  ></button>
{/if}

<div
  {@attach observePanelWidth}
  class="flex min-h-0 flex-1 flex-row"
  data-sidebar-closed={mobileClosed}
  data-sidebar-dragging={dragging}
  style:--sidebar-progress={progress}
  style:--sidebar-width={`${sidebarNav.panelWidth}px`}
>
  {#if gutterEnabled}
    <div
      data-app-sidebar="true"
      data-testid="mobile-sidebar-panel"
      class={[
        'sidebar-drawer z-50 min-h-0 flex-col self-stretch bg-background',
        'max-md:fixed max-md:start-0 max-md:mobile-sidebar-insets max-md:w-17 max-md:touch-pan-y',
        // Mobile: always rendered so we can animate transform.
        // Desktop: hide entirely when closed (no overlay; layout reflows).
        sidebarNav.isMobile || sidebarNav.isOpen ? 'flex' : 'hidden'
      ]}
      inert={mobileClosed}
    >
      <ServerGutter />
    </div>
  {/if}

  {@render children?.()}
</div>
