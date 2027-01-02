<!-- @component A delayed hover or focus preview and a touch preview sheet. Metadata loads only on interaction. -->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { useLinkPreview } from './linkPreviewContext';
  import type { LinkPreviewView } from '@chatto/client/timeline/linkPreviews';
  import { registerQueryCacheRemovalListener } from '$lib/query/cacheRegistry';
  import { ContextMenu, FloatingPopover, contextMenuTrigger } from '$lib/ui';
  import { on } from 'svelte/events';
  import { m } from '$lib/i18n/messages';
  import LinkPreviewActions from './LinkPreviewActions.svelte';
  import { hasServerScope, useServerScope } from '$lib/state/servers/scope.svelte';
  import LinkHoverContent, { type HoverIdentity } from './LinkHoverContent.svelte';
  import { handleRenderedLinkClick, renderedLinkTarget } from '$lib/navigation/renderedLink';

  let {
    href,
    local,
    children
  }: {
    href: string;
    local?: HoverIdentity;
    children: Snippet<[Snippet<[() => void]>]>;
  } = $props();
  const scope = hasServerScope() ? useServerScope() : undefined;
  const { lookup: existingPreview, isLoading: existingLoading } = useLinkPreview();
  const cardId = $props.id();
  const destination = $derived(renderedLinkTarget(href));
  let trigger: HTMLSpanElement | undefined;
  let card = $state<HTMLAnchorElement>();
  let anchor = $state<DOMRect | null>(null);
  let closeTimer: ReturnType<typeof setTimeout> | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let fetchedPreview = $state.raw<LinkPreviewView | null>();
  const preview = $derived(existingPreview(href) ?? fetchedPreview);
  let loading = $state(false);
  let sheetOpen = $state(false);
  // Input modality is event bookkeeping, not rendered state.
  let touchInput = false;
  // Menu surfaces own pointer interaction until they are removed.
  function hasOpenMenu() {
    return document.querySelector('[data-menu-presentation]') !== null;
  }
  function close() {
    clearTimeout(timer);
    clearTimeout(closeTimer);
    anchor = null;
    sheetOpen = false;
  }
  function keepOpen() {
    clearTimeout(closeTimer);
  }
  function leave() {
    // Opening a modal moves focus off the trigger. Touch sheets close through
    // their own dismissal controls, never through the hover leave timer.
    if (sheetOpen) return;
    // Pointer movement must not dismiss the card while its link has keyboard focus.
    if (trigger?.matches(':focus-within') || card?.matches(':focus-within')) return;
    clearTimeout(closeTimer);
    closeTimer = setTimeout(close, 180);
  }
  function activate(event: MouseEvent) {
    if (event.defaultPrevented) return;
    handleRenderedLinkClick(event, href);
    close();
  }

  // The trigger owns timers and listeners, including cleanup when its URL changes.
  function attachTrigger(node: HTMLSpanElement) {
    const url = href;
    const identity = local;
    let disposed = false;
    let generation = 0;
    let started = false;
    let stopPreview: (() => void) | undefined;
    fetchedPreview = undefined;
    loading = false;
    const stopRemoval = registerQueryCacheRemovalListener((serverId) => {
      if (serverId !== scope?.serverId) return;
      generation++;
      stopPreview?.();
      stopPreview = undefined;
      started = false;
      fetchedPreview = undefined;
      loading = false;
      close();
    });
    async function loadPreview() {
      if (identity || !scope || started || existingPreview(url)) return;
      started = true;
      loading = true;
      const current = generation;
      try {
        const { observeLinkHover } = await import('$lib/query/linkHover');
        if (disposed || current !== generation) return;
        if (!sheetOpen && (!anchor || hasOpenMenu())) {
          started = false;
          loading = false;
          close();
          return;
        }
        stopPreview = observeLinkHover(scope, url, (data, pending) => {
          fetchedPreview = data;
          loading = pending;
        });
      } catch {
        if (disposed || current !== generation) return;
        loading = false;
        started = false;
      }
    }
    trigger = node;
    const link = node.querySelector('a');
    const title = link?.getAttribute('title');
    const enter = () => {
      if (sheetOpen || touchInput || hasOpenMenu()) return;
      // The hover card replaces the browser tooltip; do not display both.
      link?.removeAttribute('title');
      clearTimeout(timer);
      keepOpen();
      timer = setTimeout(() => {
        if (hasOpenMenu()) return;
        anchor = node.getBoundingClientRect();
        void loadPreview();
      }, 350);
    };
    const exit = () => {
      if (title != null) link?.setAttribute('title', title);
      clearTimeout(timer);
      leave();
    };
    const closeHover = () => {
      if (!sheetOpen) close();
    };
    const cleanups = [
      on(node, 'mouseenter', enter),
      on(node, 'mouseleave', exit),
      on(node, 'focusin', enter),
      on(node, 'focusout', exit),
      on(node, 'click', close),
      // Pills stop bubbling to keep the message menu closed. Cancel first.
      on(node, 'contextmenu', closeHover, { capture: true }),
      on(node, 'pointerdown', (event) => {
        touchInput = event.pointerType === 'touch';
        if (touchInput) closeHover();
      }),
      // Mouse pointer entry precedes mouseenter, so hover works immediately
      // when a hybrid-device user switches from touch to a mouse.
      on(node, 'pointerover', (event) => {
        if (event.pointerType === 'mouse') touchInput = false;
      })
    ];
    // Entity pills already own a long-press menu. They render the same preview
    // snippet in that menu, so only ordinary links need this trigger.
    const stopTouch = link?.hasAttribute('data-entity-kind')
      ? undefined
      : contextMenuTrigger(
          () => {
            close();
            sheetOpen = true;
            void loadPreview();
          },
          { touchOnly: true }
        )(node);
    return () => {
      stopTouch?.();
      for (const cleanup of cleanups) cleanup();
      disposed = true;
      stopPreview?.();
      stopRemoval();
      if (title != null) link?.setAttribute('title', title);
      close();
    };
  }

  // Add the card to the anchor's description only for the card's lifetime.
  function describeTrigger() {
    const link = trigger?.querySelector('a');
    if (!link) return;
    const previous = link.getAttribute('aria-describedby');
    link.setAttribute('aria-describedby', [previous, cardId].filter(Boolean).join(' '));
    return () => {
      if (previous === null) link.removeAttribute('aria-describedby');
      else link.setAttribute('aria-describedby', previous);
    };
  }
</script>

<svelte:window
  onkeydown={(event) => {
    touchInput = false;
    if (event.key === 'Escape') {
      if (document.activeElement === card) trigger?.querySelector('a')?.focus();
      // Restoring focus can schedule another open; cancel that timer too.
      close();
    }
  }}
/>
{#snippet sheetPreview(onclose: () => void)}
  <div class="preview-frame" data-testid="link-touch-preview">
    <LinkHoverContent {href} {local} {preview} loading={loading || existingLoading(href)} />
  </div>
  <LinkPreviewActions {href} {onclose} />
{/snippet}

<span class="link-preview-trigger" data-link-preview-trigger {@attach attachTrigger}
  >{@render children(sheetPreview)}</span
>{#if sheetOpen}
  <ContextMenu
    presentation="sheet"
    role="dialog"
    ariaLabel={m('preview.open_link')}
    onclose={close}
  >
    {@render sheetPreview(close)}
  </ContextMenu>
{:else if anchor}
  <FloatingPopover
    animate
    {anchor}
    onclose={close}
    onmouseenter={keepOpen}
    onmouseleave={leave}
    class="max-h-[calc(100dvh-1rem)] preview-surface max-w-[calc(100vw-1rem)] overflow-x-hidden overflow-y-auto"
  >
    <a
      bind:this={card}
      {...destination}
      data-content-href={href}
      id={cardId}
      {@attach describeTrigger}
      class="link-hover-card block cursor-pointer rounded-md text-text no-underline outline-offset-2 focus-visible:outline-2 focus-visible:outline-action"
      data-testid="link-hover-card"
      onfocus={keepOpen}
      onblur={leave}
      onclick={activate}
      oncontextmenu={(event) => event.stopPropagation()}
      onauxclick={(event) => {
        if (event.button === 1) activate(event);
      }}
    >
      <LinkHoverContent {href} {local} {preview} loading={loading || existingLoading(href)} />
    </a>
  </FloatingPopover>
{/if}
