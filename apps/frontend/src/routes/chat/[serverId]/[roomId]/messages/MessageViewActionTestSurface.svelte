<script lang="ts">
  import type { Attachment } from 'svelte/attachments';
  import type { Snippet } from 'svelte';

  let {
    eventId,
    body,
    echoedToChannel = false,
    actorMenu,
    onActorClick,
    oncontextmenu,
    onmousedown,
    onmouseup,
    onmouseleave,
    ontouchstart,
    ontouchend,
    ontouchmove,
    ontouchcancel,
    bodyElement = $bindable(),
    prelude,
    afterBody,
    actions
  }: {
    eventId: string;
    body?: string | null;
    echoedToChannel?: boolean;
    actorMenu?: Attachment<HTMLButtonElement>;
    onActorClick?: (event: MouseEvent) => void;
    oncontextmenu?: (event: MouseEvent) => void;
    onmousedown?: (event: MouseEvent) => void;
    onmouseup?: (event: MouseEvent) => void;
    onmouseleave?: (event: MouseEvent) => void;
    ontouchstart?: (event: TouchEvent) => void;
    ontouchend?: (event: TouchEvent) => void;
    ontouchmove?: (event: TouchEvent) => void;
    ontouchcancel?: (event: TouchEvent) => void;
    bodyElement?: HTMLElement;
    prelude?: Snippet;
    afterBody?: Snippet;
    actions?: Snippet;
  } = $props();
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="message-row"
  data-testid="message-row"
  data-event-id={eventId}
  {oncontextmenu}
  {onmousedown}
  {onmouseup}
  {onmouseleave}
  {ontouchstart}
  {ontouchend}
  {ontouchmove}
  {ontouchcancel}
>
  {@render prelude?.()}
  <button data-testid="author" onclick={onActorClick} {@attach actorMenu}>Author</button>
  <span data-testid="message-body" bind:this={bodyElement}>{body}</span>
  {#if echoedToChannel}
    <span class="echoed-to-channel-marker" role="img" aria-label="Also sent to channel"></span>
  {/if}
  {@render afterBody?.()}
  {@render actions?.()}
</div>
