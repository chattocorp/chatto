<!--
@component

A small notice/hint box for inline contextual information at the top of a page
or above a form. Use to explain a non-obvious concept ("room overrides take
precedence over space settings"), point at a related action, or warn about a
caveat — anything that isn't a hard error.

For hard errors use the danger tone or a dedicated error component
(`FormError`). For toast-style transient feedback use `toast.*` from
`$lib/ui/toast`.

The `tone` prop tints the background, border, and icon. The text keeps the
normal text color, so that it stays easy to read. The default tone is `info`,
which uses the muted surface color so it sits quietly at the top of a page
without competing with primary content.

Use `title` for a short heading above the text.

```svelte
<Hint>Room overrides take precedence over space-level role configuration.</Hint>

<Hint tone="warning" icon="icon-[uil--exclamation-triangle]">
  Changes here apply immediately to all members.
</Hint>

<Hint tone="danger" title="Invalid link">Request a new link.</Hint>
```
-->
<script lang="ts">
  import type { Snippet } from 'svelte';

  type Tone = 'info' | 'warning' | 'success' | 'danger';

  let {
    children,
    tone = 'info',
    title,
    icon,
    plain = false
  }: {
    children: Snippet;
    /** Tint of the hint. Defaults to a muted info style. */
    tone?: Tone;
    /** Short heading above the text. */
    title?: string;
    /**
     * Iconify class name (e.g. `'icon-[uil--info-circle]'`). Defaults to a sensible
     * icon per tone. Pass `null` to suppress the icon.
     */
    icon?: string | null;
    /**
     * Drop the box: a small muted note with its icon, for a footnote below a
     * form or an action. Use the boxed form for notices above content.
     */
    plain?: boolean;
  } = $props();

  const toneStyles: Record<Tone, string> = {
    info: 'border-border bg-surface text-muted',
    warning: 'border-warning/30 bg-warning/10 text-text',
    success: 'border-success/30 bg-success/10 text-text',
    danger: 'border-danger/30 bg-danger/10 text-text'
  };

  const iconStyles: Record<Tone, string> = {
    info: 'text-muted',
    warning: 'text-warning',
    success: 'text-success',
    danger: 'text-danger'
  };

  const defaultIcons: Record<Tone, string> = {
    info: 'icon-[uil--info-circle]',
    warning: 'icon-[uil--exclamation-triangle]',
    success: 'icon-[uil--check-circle]',
    danger: 'icon-[uil--times-circle]'
  };

  const resolvedIcon = $derived(icon === null ? null : (icon ?? defaultIcons[tone]));
</script>

<div
  class={[
    'flex items-start',
    plain ? ['gap-2 text-sm', iconStyles[tone]] : ['gap-3 rounded-lg border p-4', toneStyles[tone]]
  ]}
>
  {#if resolvedIcon}
    <span
      aria-hidden="true"
      class={[
        'iconify mt-0.5 shrink-0',
        plain ? 'text-base' : 'text-lg',
        iconStyles[tone],
        resolvedIcon
      ]}
    ></span>
  {/if}
  <div class="min-w-0 flex-1">
    {#if title}<p class="mb-1 font-semibold text-text-top">{title}</p>{/if}
    {@render children()}
  </div>
</div>
