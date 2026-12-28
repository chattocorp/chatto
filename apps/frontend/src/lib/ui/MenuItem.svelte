<!--
@component

Standard command entry for `ContextMenu`. It renders a button by default or an
anchor when `href` is set. Render it below a `ContextMenu`; review fixtures can
provide the same internal menu context directly.

Use `icon` for an Iconify glyph, `leading` for custom leading content such as
an emoji or selection marker, and `trailing` for checks or shortcuts. Omit all
three for a text-only entry.
-->
<script lang="ts">
  /* eslint-disable svelte/no-navigation-without-resolve -- callers must pass an already-resolved URL */
  import type { Snippet } from 'svelte';
  import type { ClassValue } from 'svelte/elements';

  import MenuEntryContent from './MenuEntryContent.svelte';
  import { useMenuContext } from './menuContext.svelte';

  type MenuItemRole = 'menuitem' | 'menuitemcheckbox' | 'menuitemradio';
  type MenuItemTone = 'default' | 'danger';

  let {
    href,
    icon,
    mirrorIconInRtl = false,
    tone = 'default',
    selected = false,
    disabled = false,
    ariaDisabled = false,
    busy = false,
    role,
    checked,
    pressed,
    menuExpanded,
    ariaLabel,
    title,
    dataTestid,
    onclick,
    class: className,
    leading,
    trailing,
    children
  }: {
    /** An already-resolved URL. When set, the entry renders as an anchor. */
    href?: string;
    /** Iconify utility class, for example `icon-[uil--copy]`. */
    icon?: string;
    mirrorIconInRtl?: boolean;
    tone?: MenuItemTone;
    selected?: boolean;
    disabled?: boolean;
    /** Skip the command in tab order but keep current focus when it becomes unavailable. */
    ariaDisabled?: boolean;
    /** Keep focus while handleClick prevents duplicate submissions. */
    busy?: boolean;
    role?: MenuItemRole;
    /** Checked state for checkbox and radio menu items. */
    checked?: boolean;
    /** Toggle state for a button in a dialog or action sheet; keep its label stable. */
    pressed?: boolean;
    /** Set for a button that opens a child menu. */
    menuExpanded?: boolean;
    ariaLabel?: string;
    title?: string;
    dataTestid?: string;
    onclick?: (event: MouseEvent) => unknown;
    /** Layout-only classes for exceptional placement. */
    class?: ClassValue;
    leading?: Snippet;
    trailing?: Snippet;
    children: Snippet;
  } = $props();

  const menuContext = useMenuContext();
  const isSheet = $derived(menuContext.presentation() === 'sheet');
  const effectiveRole = $derived<MenuItemRole | undefined>(
    role ?? (menuContext.containerRole() === 'menu' ? 'menuitem' : undefined)
  );
  const unavailable = $derived(disabled || ariaDisabled || busy);
  const itemClasses = $derived([
    'menu-entry',
    isSheet && 'menu-entry-sheet',
    selected && 'menu-item-active',
    tone === 'danger' && 'text-danger hover:text-danger',
    className
  ]);

  function handleClick(event: MouseEvent): void {
    if (unavailable) {
      event.preventDefault();
      event.stopPropagation();
      return;
    }
    void onclick?.(event);
  }
</script>

{#snippet content()}
  <MenuEntryContent {icon} {mirrorIconInRtl} mutedLeading={tone !== 'danger'} {leading} {trailing}>
    {@render children()}
  </MenuEntryContent>
{/snippet}

{#if href}
  <a
    {href}
    class={itemClasses}
    role={effectiveRole}
    aria-checked={checked}
    aria-disabled={unavailable || undefined}
    aria-busy={busy || undefined}
    aria-label={ariaLabel}
    {title}
    tabindex={unavailable ? -1 : undefined}
    data-testid={dataTestid}
    onclick={handleClick}
  >
    {@render content()}
  </a>
{:else}
  <button
    type="button"
    class={itemClasses}
    role={effectiveRole}
    aria-checked={checked}
    aria-pressed={pressed}
    aria-expanded={menuExpanded}
    aria-haspopup={menuExpanded === undefined ? undefined : 'menu'}
    aria-disabled={ariaDisabled || busy || undefined}
    tabindex={ariaDisabled ? -1 : undefined}
    aria-busy={busy || undefined}
    aria-label={ariaLabel}
    {title}
    {disabled}
    data-testid={dataTestid}
    onclick={handleClick}
  >
    {@render content()}
  </button>
{/if}
