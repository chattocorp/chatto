<!-- @component A keyed list of sortable rows. Moves are relative to the next visible row. -->
<script module lang="ts">
  export type SortableItem = {
    id: string;
    name: string;
    description?: string | null;
    url?: boolean;
    icon?: { className: string; text: string };
    pill?: string;
    href?: string;
    hideMenu?: boolean;
  };
</script>

<script lang="ts" generics="T extends SortableItem">
  /* eslint-disable svelte/no-navigation-without-resolve -- Callers resolve row destinations. */
  import { onDestroy, tick, type Snippet } from 'svelte';
  import { flip } from 'svelte/animate';
  import { fromAction } from 'svelte/attachments';
  import { dragHandle, dragHandleZone, SOURCES, TRIGGERS, type DndEvent } from 'svelte-dnd-action';
  import { userPreferences } from '$lib/state/userPreferences.svelte';
  import { orderVisibleItems } from '$lib/utils/orderVisibleItems';
  import { focusIfLost } from '$lib/utils/focusIfLost';
  import { m } from '$lib/i18n/messages';
  import ContextMenu from './ContextMenu.svelte';
  import IconButton from './IconButton.svelte';
  import Pill from './Pill.svelte';
  import MenuSection from './MenuSection.svelte';
  import MenuItem from './MenuItem.svelte';
  import { menuKeyboard } from './menuKeyboard';
  import { toast } from './toast';

  let {
    items,
    label,
    move,
    canSave,
    onqueue,
    commands,
    extra,
    fallback
  }: {
    items: T[];
    label: string;
    /** Resolve after the server order has been reconciled. Reject to discard dependent moves. */
    move?: (item: T, before?: T) => Promise<void>;
    /** Check the original session and authority before each queued request, even after navigation. */
    canSave?: () => boolean;
    /** Report when the current batch will finish, including moves queued before it drains. */
    onqueue?: (drained: Promise<void>) => void;
    commands?: Snippet<[T, () => void]>;
    extra?: Snippet<[T]>;
    fallback?: () => void;
  } = $props();
  const type = $props.id();
  const duration = $derived(userPreferences.reducedMotion ? 0 : 160);
  let list = $state<HTMLUListElement>();
  let menu = $state.raw<{
    id: string;
    index: number;
    trigger: HTMLElement;
    anchor: DOMRect;
  } | null>(null);
  let message = $state('');
  let drag = $state.raw<{ id: string; keyboard: boolean; rows: T[]; start: number } | null>(null);
  let removed = $state(false);
  let keyboardDrop = false;
  let pending = $state.raw<string[] | null>(null);
  const ordered = $derived(pending ? orderVisibleItems(items, pending) : items);
  const rows = $derived(drag?.rows ?? ordered);
  const selected = $derived(items.find((row) => row.id === menu?.id));
  const menuIndex = $derived(rows.findIndex((row) => row.id === menu?.id));
  const queue: { item: T; before?: T; save: NonNullable<typeof move>; allowed?: () => boolean }[] =
    [];
  let disposed = false;
  onDestroy(() => {
    // Accepted drops outlive this view. Only the unfinished drag is cancelled.
    disposed = true;
  });
  async function drain() {
    while (queue.length) {
      const { save, item, before, allowed } = queue[0];
      if (allowed && !allowed()) {
        queue.length = 0;
        break;
      }
      try {
        await save(item, before);
      } catch {
        queue.length = 0;
        break;
      }
      queue.shift();
    }
    if (disposed) return;
    // Reconciliation can move a focused keyed row through a detached fragment.
    const focused = document.activeElement;
    pending = null;
    if (focused instanceof HTMLElement && list?.contains(focused)) {
      await tick();
      focusIfLost(focused);
    }
  }
  function announce(row: T, index: number, picked = false) {
    const params = { name: row.name, position: index + 1, count: rows.length };
    message = picked ? m('admin.layout.pickup', params) : m('admin.layout.position', params);
  }
  function commit(next: T[], id: string, start: number) {
    const index = next.findIndex((row) => row.id === id);
    if (!move || index < 0 || index === start) return;
    pending = next.map((row) => row.id);
    queue.push({ item: next[index], before: next[index + 1], save: move, allowed: canSave });
    if (queue.length === 1) {
      const drained = drain();
      onqueue?.(drained);
    }
  }
  function shift(delta: number) {
    const index = menuIndex;
    const next = rows.slice();
    const [item] = next.splice(index, 1);
    next.splice(index + delta, 0, item);
    closeMenu();
    commit(next, item.id, index);
    announce(item, index + delta);
    void tick().then(() => focusIfLost(button(index + delta, '[aria-haspopup]')));
  }
  function button(index: number, selector = '[data-handle]') {
    return list?.children[index]?.querySelector<HTMLElement>(selector) ?? undefined;
  }
  export function focusHandle(id: string) {
    button(rows.findIndex((row) => row.id === id))?.focus();
  }
  export function focusLink(id: string) {
    button(
      rows.findIndex((r) => r.id === id),
      'a'
    )?.focus();
  }
  function closeMenu() {
    const trigger = menu?.trigger;
    menu = null;
    trigger?.focus({ preventScroll: true });
  }
  function keys(e: KeyboardEvent) {
    if (!drag?.keyboard) return;
    // The library also emits dragStopped when the zone unmounts (e.g. on
    // permission loss). Only an explicit drop key authorises a keyboard save.
    keyboardDrop = e.key === ' ' || e.key === 'Enter';
    if (['Tab', 'ArrowLeft', 'ArrowRight'].includes(e.key)) {
      e.preventDefault();
      e.stopPropagation();
    }
  }
  function events(node: HTMLUListElement) {
    const handler = (event: Event) => update(event as CustomEvent<DndEvent<T>>);
    node.addEventListener('consider', handler);
    node.addEventListener('finalize', handler);
    return () => {
      node.removeEventListener('consider', handler);
      node.removeEventListener('finalize', handler);
    };
  }
  function update(event: CustomEvent<DndEvent<T>>) {
    if (disposed) return;
    const { items: next, info } = event.detail;
    const id = String(info.id);
    const keyboard = info.source === SOURCES.KEYBOARD;
    if (info.trigger === TRIGGERS.DRAG_STARTED) {
      removed = false;
      keyboardDrop = false;
      const start = ordered.findIndex((item) => item.id === id);
      drag = { id, keyboard, start, rows: next };
      if (keyboard) announce(ordered[start], start, true);
      return;
    }
    if (!drag) return;
    const index = next.findIndex((item) => item.id === id);
    // Keyboard finalize is an arrow step. Only dragStopped is the drop.
    if (keyboard ? info.trigger !== TRIGGERS.DRAG_STOPPED : event.type !== 'finalize') {
      drag = { ...drag, rows: next };
      if (keyboard && index >= 0) announce(next[index], index);
      return;
    }
    const start = drag.start;
    drag = null;
    if (
      removed ||
      (keyboard && !keyboardDrop) ||
      index < 0 ||
      !items.some((item) => item.id === id)
    )
      message = m('admin.layout.cancelled');
    else {
      commit(next, id, start);
      announce(next[index], index);
    }
    if (removed) recoverFocus(start);
    else if (keyboard)
      void tick().then(() => {
        if (!disposed) button(rows.findIndex((r) => r.id === id))?.focus({ preventScroll: true });
      });
  }
  // Releasing the keyboard zone cancels the library’s active keyboard drag
  // before its click handler can pick up a second row.
  function pointerDown() {
    if (!drag?.keyboard) return;
    drag = null;
    keyboardDrop = false;
    zone = makeZone();
    message = m('admin.layout.cancelled');
  }
  const makeZone = () =>
    fromAction(dragHandleZone, () => ({
      items: rows,
      type,
      flipDurationMs: duration,
      dropAnimationDisabled: removed || !duration,
      dropFromOthersDisabled: true,
      useCursorForDetection: true,
      autoAriaDisabled: true,
      zoneTabIndex: -1,
      zoneItemTabIndex: -1,
      dropTargetStyle: {},
      transformDraggedElement: (el?: HTMLElement) => {
        if (!el) return;
        // The library copies the row's transparent background into the clone's inline style.
        el.style.backgroundColor = 'var(--color-background)';
        el.classList.add('shadow-lg', 'ring-1', 'ring-action/30', 'cursor-grabbing');
      }
    }));
  let zone = $state.raw(makeZone());
  // Keep the focus position before Svelte removes the keyed row. A dialog or
  // menu can own focus in the meantime, so only restore it if it was lost.
  let focusedRow: { id: string; index: number } | undefined;
  function watchItems() {
    if (drag) return;
    const ids = rows.map((item) => item.id);
    if (focusedRow) {
      const index = ids.indexOf(focusedRow.id);
      if (index >= 0) focusedRow.index = index;
      else {
        recoverFocus(focusedRow.index);
        focusedRow = undefined;
      }
    }
  }
  // reactive-escape-hatch: report a concurrent removal once and let the drag library release its own placeholder.
  $effect(() => {
    const lost = drag?.id ?? menu?.id;
    if (lost && !items.some((row) => row.id === lost) && !(drag && removed)) {
      const index = drag?.start ?? menu?.index ?? 0;
      // Pointer finalization reads the shadow row's bounds. Keep it in
      // the frozen list until release, even if the source item is gone.
      if (drag && !drag.keyboard) removed = true;
      else if (drag) {
        drag = null;
        zone = makeZone();
      }
      menu = null;
      if (!drag) recoverFocus(index);
      toast.error(m('admin.layout.gone'));
    }
  });
  function recoverFocus(index: number) {
    void tick().then(() => {
      if (!disposed) focusIfLost(button(Math.min(index, rows.length - 1)), fallback);
    });
  }
</script>

<svelte:window onpointerdowncapture={pointerDown} onkeydowncapture={keys} />
<div class="sr-only" role="status" aria-live="polite">{message}</div>
<ul
  bind:this={list}
  aria-label={label}
  aria-busy={!!pending}
  class="selectable-list"
  {@attach watchItems}
  {@attach move ? zone : undefined}
  {@attach events}
>
  {#each rows as row, index (row.id)}
    {@const picked = drag?.keyboard && drag.id === row.id}
    <li
      data-sort-id={row.id}
      animate:flip={{ duration }}
      onfocusin={() => {
        focusedRow = { id: row.id, index };
      }}
      class={[
        '@container relative flex items-center gap-2 selectable-list-item px-1',
        picked && 'ring-1 ring-action/30 outline-2 outline-action'
      ]}
    >
      {#if move}
        <span
          use:dragHandle
          data-sidebar-swipe-ignore
          data-handle
          role="button"
          tabindex="0"
          aria-label={m('admin.layout.reorder', { name: row.name })}
          class="relative z-10 flex h-11 w-10 shrink-0 items-center justify-center rounded-md text-muted/70 hover:text-text focus-visible:outline-2 focus-visible:outline-action @min-[40rem]:compact-input:h-10 @min-[40rem]:compact-input:w-8"
          ><span class="iconify icon-[uil--draggabledots] text-lg" aria-hidden="true"></span></span
        >
      {/if}
      {#if row.icon}<span
          class={[
            'flex size-5 shrink-0 items-center justify-center text-muted',
            row.icon.className
          ]}
          aria-hidden="true">{row.icon.text}</span
        >{/if}
      <div
        class="flex min-h-14 min-w-0 flex-1 flex-col justify-center @min-[40rem]:grid @min-[40rem]:min-h-10 @min-[40rem]:grid-cols-[minmax(0,14rem)_minmax(0,1fr)_auto] @min-[40rem]:items-center @min-[40rem]:gap-3"
      >
        {#if row.href}<a
            class="block truncate font-semibold text-text-top after:absolute after:inset-0 after:rounded-md focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:outline-action"
            href={row.href}
            title={row.name}><bdi>{row.name}</bdi></a
          >
        {:else}<div class="truncate font-semibold text-text-top" title={row.name}>
            <bdi>{row.name}</bdi>
          </div>{/if}
        <div class="truncate text-sm text-muted">
          {#if row.pill}<span class="@min-[40rem]:hidden"
              >{row.pill}{row.description ? ' · ' : ''}</span
            >{/if}
          <bdi dir={row.url ? 'ltr' : 'auto'}>{row.description ?? ''}</bdi>
        </div>
        {#if row.pill}<span class="hidden @min-[40rem]:inline"
            ><Pill tone="muted">{row.pill}</Pill></span
          >{/if}
      </div>
      {#if row.href}<span
          aria-hidden="true"
          class="iconify icon-[uil--angle-right-b] hidden text-muted @min-[40rem]:inline-block rtl:-scale-x-100"
        ></span>{/if}
      {@render extra?.(row)}
      {#if !row.hideMenu}
        <IconButton
          class="relative z-10 h-11 w-10 shrink-0 aria-expanded:bg-surface-strong @min-[40rem]:compact-input:size-8"
          icon="icon-[uil--ellipsis-v]"
          menuExpanded={menu?.id === row.id}
          label={m('admin.layout.actions', { name: row.name })}
          onclick={(e) => {
            menu = {
              id: row.id,
              index,
              trigger: e.currentTarget,
              anchor: e.currentTarget.getBoundingClientRect()
            };
          }}
        />
      {/if}
    </li>
  {/each}
</ul>
{#if menu && selected}
  <ContextMenu
    scrollDismissal="all"
    anchor={menu.anchor}
    ariaLabel={selected.name}
    onclose={closeMenu}
  >
    <div class="flex flex-col gap-1" {@attach menuKeyboard}>
      {#if move}
        <MenuSection>
          <MenuItem icon="icon-[uil--arrow-up]" disabled={menuIndex === 0} onclick={() => shift(-1)}
            >{m('chat.server_gutter.move_up')}</MenuItem
          >
          <MenuItem
            icon="icon-[uil--arrow-down]"
            disabled={menuIndex === rows.length - 1}
            onclick={() => shift(1)}>{m('chat.server_gutter.move_down')}</MenuItem
          >
        </MenuSection>
      {/if}
      {@render commands?.(selected, closeMenu)}
    </div>
  </ContextMenu>
{/if}
