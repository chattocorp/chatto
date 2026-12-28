<!--
@component

A small dialog that asks the user to confirm an action. Built on top of
`FormDialog` so it shares the standard chrome, action layout,
Enter-to-confirm behavior, and tone-driven button color.

Use the `tone` prop to communicate the weight of the action:

- `danger` (default) — destructive or irreversible (delete, leave, ban).
- `warning` — significant but reversible (kick from a call, force refresh).
- `info` — non-destructive confirmation (sign out, apply changes).

```svelte
<ConfirmDialog
  title="Sign Out"
  tone="info"
  actionLabel="Sign Out"
  actionIcon="iconify icon-[uil--signout] rtl:-scale-x-100"
  onconfirm={signOut}
  onclose={close}
>
  This will disconnect all instances and sign you out.
</ConfirmDialog>
```
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { m } from '$lib/i18n/messages';
  import FormDialog from './FormDialog.svelte';

  type Tone = 'danger' | 'warning' | 'info';

  let {
    children,
    visible = $bindable(true),
    title,
    tone = 'danger',
    actionLabel = m('common.confirm'),
    actionIcon,
    actionLoadingLabel,
    loading = false,
    onconfirm,
    onclose
  }: {
    children: Snippet;
    visible?: boolean;
    title: string;
    /** Communicates the weight of the action. Drives the confirm button's color and default icon. */
    tone?: Tone;
    actionLabel?: string;
    /** Iconify class for the confirm button. Defaults to a sensible icon per tone. */
    actionIcon?: string;
    /** Optional localized label to show while the confirmation is running. */
    actionLoadingLabel?: string;
    loading?: boolean;
    onconfirm: () => void;
    onclose: () => void;
  } = $props();

  const defaultIcons: Record<Tone, string> = {
    danger: 'iconify icon-[uil--exclamation-triangle]',
    warning: 'iconify icon-[uil--exclamation-triangle]',
    info: 'iconify icon-[uil--check]'
  };

  const resolvedIcon = $derived(actionIcon ?? defaultIcons[tone]);
</script>

<FormDialog
  bind:visible
  {title}
  size="sm"
  submitLabel={actionLabel}
  submitTone={tone === 'info' ? 'action' : tone}
  submitIcon={resolvedIcon}
  submitLoadingText={actionLoadingLabel ?? m('ui.dialog.submit_loading', { label: actionLabel })}
  {loading}
  onsubmit={() => onconfirm()}
  {onclose}
>
  <div class="wrap-anywhere text-muted">{@render children()}</div>
</FormDialog>
