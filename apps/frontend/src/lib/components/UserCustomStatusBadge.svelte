<!--
@component

Displays a user's custom status emoji with optional text. The status is
independent of presence and hides itself after its expiry timestamp.

**Props:**
- `status` - The custom user status to display.
- `showText` - Whether to show the status text next to the emoji.
- `layout` - `inline` (default) for compact rows; `row` for an information
  row with the emoji in the icon column and base-size text.
-->
<script lang="ts">
  import type { CustomUserStatus } from '@chatto/client/api/userSummary';
  import { formatCustomStatusText } from '$lib/customStatusTemplates';
  import Deadline from '$lib/lifecycle/Deadline.svelte';

  let {
    status,
    showText = false,
    layout = 'inline',
    class: className = ''
  }: {
    status?: CustomUserStatus | null;
    showText?: boolean;
    layout?: 'inline' | 'row';
    class?: string;
  } = $props();

  let expiryTick = $state(0);

  const activeStatus = $derived.by(() => {
    void expiryTick;
    if (!status) return null;
    if (!status.expiresAt) return status;
    return new Date(status.expiresAt).getTime() > Date.now() ? status : null;
  });
  const displayText = $derived(activeStatus?.text ? formatCustomStatusText(activeStatus.text) : '');
  const title = $derived(
    activeStatus ? `${activeStatus.emoji}${displayText ? ` ${displayText}` : ''}` : undefined
  );
</script>

{#if activeStatus}
  {#if activeStatus.expiresAt}
    <Deadline at={activeStatus.expiresAt} onreached={() => (expiryTick += 1)} />
  {/if}
  {#if layout === 'row'}
    <!-- Matches ProfileInfoRow: the emoji takes the icon column. -->
    <div class={['menu-entry-layout items-start', className]} {title} role="img" aria-label={title}>
      <span class="mt-0.5 menu-entry-leading" aria-hidden="true">{activeStatus.emoji}</span>
      {#if displayText}
        <bdi class="min-w-0 break-words" aria-hidden="true">{displayText}</bdi>
      {/if}
    </div>
  {:else}
    <span
      class={[
        'inline-flex min-w-0 shrink-0 items-center align-middle leading-none',
        showText ? 'gap-1 text-xs text-muted' : 'text-sm',
        className
      ]}
      {title}
      role="img"
      aria-label={title}
    >
      <span aria-hidden="true">{activeStatus.emoji}</span>
      {#if showText && displayText}
        <bdi class="min-w-0 truncate">{displayText}</bdi>
      {/if}
    </span>
  {/if}
{/if}
