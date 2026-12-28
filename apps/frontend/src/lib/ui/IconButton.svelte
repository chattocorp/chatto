<!--
@component

The standard quiet icon-only button. It is transparent at rest and shows a
faint tint on hover, so it takes the colour of the surface beneath it. Set
`href` to render a link instead of a button. Other native attributes pass
through unchanged.

Choose `size` by context:

- `md` (default): 40 px, for rows, dialogs, and banners.
- `sm`: 32 px, for the leading or trailing slot of a text field.
- `header`: 40 px, or 44 px with touch input, for `PaneHeader` toolbars.

Use `tone="active"` only to mark the panel that the button currently
shows. For an on/off setting, change the icon and label; do not add a
selected background.

```svelte
<IconButton icon="icon-[uil--trash-alt]" label="Delete" onclick={remove} />
<IconButton size="header" icon="icon-[uil--users-alt]" label="Hide members" tone="active" onclick={toggle} />
<IconButton size="header" icon="icon-[uil--cog]" label="Settings" href="/settings" />
```

Use `Button size="icon"` for a filled action, and `PreviewAction` in preview
toolbars.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { ClassValue, HTMLButtonAttributes } from 'svelte/elements';

  type Size = 'sm' | 'md' | 'header';
  type Tone = 'default' | 'active' | 'danger';
  type IconSize = 'sm' | 'md' | 'lg' | 'xl';

  let {
    icon,
    children,
    label,
    href,
    size = 'md',
    tone = 'default',
    iconSize = 'md',
    mirrorInRtl = false,
    menuExpanded,
    title = label,
    class: className,
    element = $bindable(),
    ...attributes
  }: Omit<HTMLButtonAttributes, 'aria-label' | 'class'> & {
    /** Iconify utility class (e.g. `'icon-[uil--bell]'`). */
    icon?: string;
    /** A glyph that is not an icon, such as an emoji. Replaces `icon`. */
    children?: Snippet;
    /** Accessible name. Also the default `title` (hover hint). */
    label: string;
    /** Render as a link. Pass an already-resolved path. Button attributes are ignored. */
    href?: string;
    size?: Size;
    /**
     * - `default`: muted, then full text colour on hover
     * - `active`: action tint that marks the panel this button currently shows
     * - `danger`: muted, then danger colour on hover
     */
    tone?: Tone;
    /** Fine-tune the optical glyph size when icon sets read unevenly. */
    iconSize?: IconSize;
    /** Mirror a directional glyph when the document uses right-to-left layout. */
    mirrorInRtl?: boolean;
    /**
     * Set when the button opens a menu: whether that menu is open. The button
     * then announces itself as a menu button.
     */
    menuExpanded?: boolean;
    /** Layout classes for the owner, such as margins. Do not change colours here. */
    class?: ClassValue;
    /** The rendered button, for focus management. Not set for links. */
    element?: HTMLButtonElement;
  } = $props();

  const sizeClasses: Record<Size, string> = {
    sm: 'field-action',
    md: 'icon-action',
    header: 'pane-header-icon-button'
  };
  const toneClasses: Record<Tone, string> = {
    default: '',
    active: 'pane-header-icon-button-active',
    danger: 'icon-action-danger'
  };
  const iconSizeClasses: Record<IconSize, string> = {
    sm: 'text-sm',
    md: 'text-base',
    lg: 'text-lg',
    xl: 'text-xl'
  };

  const buttonClass = $derived([sizeClasses[size], toneClasses[tone], className]);
</script>

{#snippet glyph()}
  {#if children}
    <span aria-hidden="true">{@render children()}</span>
  {:else}
    <span
      class={[
        'pane-header-icon-glyph',
        iconSizeClasses[iconSize],
        icon,
        mirrorInRtl && 'rtl:-scale-x-100'
      ]}
      aria-hidden="true"
    ></span>
  {/if}
{/snippet}

{#if href}
  <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- href is a prop; callers pass already-resolved paths -->
  <a {href} class={buttonClass} {title} aria-label={label}>
    {@render glyph()}
  </a>
{:else}
  <button
    type="button"
    aria-haspopup={menuExpanded === undefined ? undefined : 'menu'}
    aria-expanded={menuExpanded}
    {...attributes}
    bind:this={element}
    class={buttonClass}
    {title}
    aria-label={label}
  >
    {@render glyph()}
  </button>
{/if}
