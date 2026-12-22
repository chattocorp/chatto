<script lang="ts">
  import type { Snippet } from 'svelte';

  let {
    element = $bindable(),
    type = 'button',
    variant = 'action',
    size = 'md',
    loading = false,
    disabled = false,
    fullWidth = false,
    defaultAction = false,
    loadingText,
    href,
    download,
    opensInNewTab = false,
    form,
    onclick,
    label,
    describedBy,
    menuExpanded,
    title,
    children
  }: {
    /** The rendered control, for callers that manage focus. */
    element?: HTMLButtonElement | HTMLAnchorElement;
    type?: 'button' | 'submit' | 'reset';
    /**
     * `danger-ghost` rests like a quiet ghost button and turns danger on hover,
     * for a state that becomes a destructive action, such as Joined → Leave.
     */
    variant?:
      | 'action'
      | 'neutral'
      | 'secondary'
      | 'ghost'
      | 'warning'
      | 'danger'
      | 'danger-secondary'
      | 'danger-ghost';
    /** `compact` fits a 24 px header line; `xs` and `sm` have a 32 px minimum height. `icon` is a square 40 px control; pass `label` as its accessible name. */
    size?: 'compact' | 'xs' | 'sm' | 'md' | 'lg' | 'icon';
    loading?: boolean;
    disabled?: boolean;
    fullWidth?: boolean;
    /** Marks this as its containing dialog's action for the Enter key. */
    defaultAction?: boolean;
    loadingText?: string;
    /** When provided, renders as an <a> link instead of a <button> */
    href?: string;
    /** Suggest this filename when the link downloads a file. */
    download?: string;
    /** Opens an href in a separate browsing context without opener access. */
    opensInNewTab?: boolean;
    /** ID of the form this button submits when rendered outside that form. */
    form?: string;
    onclick?: (e: MouseEvent) => void;
    /** Accessible name for icon-only buttons. */
    label?: string;
    /** IDs of elements that describe this action. */
    describedBy?: string;
    /** Set only on a button that opens a menu. Reports whether the menu is open. */
    menuExpanded?: boolean;
    /** Optional native hover hint. */
    title?: string;
    children: Snippet;
  } = $props();

  const variantClasses = {
    action: 'btn-action',
    neutral: 'btn-neutral',
    secondary: 'btn-secondary',
    ghost: 'btn-ghost',
    warning: 'btn-warning',
    danger: 'btn-danger',
    'danger-secondary': 'btn-danger-secondary',
    'danger-ghost': 'btn-danger-ghost'
  };

  const sizeClasses = {
    compact: 'btn-compact',
    xs: 'btn-xs',
    sm: 'btn-sm',
    md: '',
    lg: 'btn-lg',
    icon: 'btn-icon'
  };

  function handleClick(e: MouseEvent) {
    if (disabled || loading) {
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    onclick?.(e);
  }
</script>

{#snippet content()}
  {#if loading}
    {#if loadingText}
      {loadingText}
    {:else}
      <span class="inline-flex items-center gap-2">
        <span class="h-4 w-4 animate-spin rounded-full border-2 border-current border-t-transparent"
        ></span>
        {@render children()}
      </span>
    {/if}
  {:else}
    {@render children()}
  {/if}
{/snippet}

{#if href}
  <!-- eslint-disable svelte/no-navigation-without-resolve -- href is a prop; callers pass resolved app paths or external URLs -->
  <a
    bind:this={element}
    {href}
    {download}
    target={opensInNewTab ? '_blank' : undefined}
    rel={download !== undefined
      ? 'external noopener noreferrer'
      : opensInNewTab
        ? 'noopener noreferrer'
        : undefined}
    onclick={handleClick}
    aria-busy={loading || undefined}
    aria-disabled={disabled || loading || undefined}
    aria-label={label}
    aria-describedby={describedBy}
    {title}
    data-dialog-default={defaultAction || undefined}
    tabindex={disabled || loading ? -1 : undefined}
    class={[
      variantClasses[variant],
      sizeClasses[size],
      label && 'rounded-md',
      'shrink-0 whitespace-nowrap',
      fullWidth ? 'w-full' : '',
      disabled || loading ? 'pointer-events-none opacity-60' : ''
    ]}
  >
    <span class="inline-flex button-content items-center gap-2 [&>.iconify]:shrink-0">
      {@render content()}
    </span>
  </a>
  <!-- eslint-enable svelte/no-navigation-without-resolve -->
{:else}
  <button
    bind:this={element}
    {type}
    {form}
    onclick={handleClick}
    disabled={disabled || loading}
    aria-haspopup={menuExpanded === undefined ? undefined : 'menu'}
    aria-expanded={menuExpanded}
    aria-busy={loading || undefined}
    aria-label={label}
    aria-describedby={describedBy}
    {title}
    data-dialog-default={defaultAction || undefined}
    class={[
      variantClasses[variant],
      sizeClasses[size],
      label && 'rounded-md',
      'shrink-0 whitespace-nowrap',
      fullWidth ? 'w-full' : ''
    ]}
  >
    <span class="inline-flex button-content items-center gap-2 [&>.iconify]:shrink-0">
      {@render content()}
    </span>
  </button>
{/if}
