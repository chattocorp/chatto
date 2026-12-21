<!--
@component

The disclosure heading of a collapsible pane section. `PaneSection`
renders it above its items. Virtualized lists render it directly as a list
item, so their headings look and behave like every other sidebar section.
The caller owns the collapsed state (see `paneSectionCollapse.ts`), the
surrounding padding, and the section divider.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { Attachment } from 'svelte/attachments';

  interface Props {
    label: string;
    collapsed: boolean;
    ontoggle: () => void;
    /** Optional controls aligned to the end of the heading. */
    headerActions?: Snippet;
    /** Optional right-click/long-press behavior for the heading. */
    contextMenuTrigger?: Attachment<HTMLElement>;
    /** Optional stable selector for the disclosure button. */
    testid?: string;
  }

  let { label, collapsed, ontoggle, headerActions, contextMenuTrigger, testid }: Props = $props();
</script>

<div
  class="flex min-h-8 w-full min-w-0 shrink-0 items-center rounded-md text-muted transition-colors feedback-quick hover:text-text"
  {@attach contextMenuTrigger}
>
  <button
    type="button"
    onclick={ontoggle}
    aria-expanded={!collapsed}
    data-testid={testid ?? 'pane-section-header'}
    class="flex min-w-0 flex-1 cursor-pointer items-center gap-2 rounded-md px-1 py-1 text-start section-label focus-visible:text-text focus-visible:outline-2 focus-visible:outline-action"
  >
    <span class="relative sidebar-icon">
      <span
        class={[
          'iconify icon-[uil--angle-right-b] transition-transform',
          collapsed ? 'rtl:-scale-x-100' : 'rotate-90'
        ]}
        aria-hidden="true"
        data-testid="pane-section-disclosure-icon"
      ></span>
    </span>
    <span class="min-w-0 flex-1 truncate">{label}</span>
  </button>
  {#if headerActions}
    <div class="flex shrink-0 items-center gap-0.5">
      {@render headerActions()}
    </div>
  {/if}
</div>
