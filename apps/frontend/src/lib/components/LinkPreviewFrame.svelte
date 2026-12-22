<!--
@component

The frame that every link preview in a message shares: the rim, the context menu,
and the delete action for people who may remove the preview.
`LinkPreviewCard` owns both actions.
-->
<script module lang="ts">
  /** The actions that `LinkPreviewCard` passes to each preview renderer. */
  export type LinkPreviewFrameActions = {
    onContextMenu?: (event: MouseEvent) => void;
    /** Omit it when the viewer may not delete the preview. */
    onDelete?: () => void;
  };
</script>

<script lang="ts">
  import type { Snippet } from 'svelte';
  import { m } from '$lib/i18n/messages';
  import { PreviewToolbar, PreviewAction } from '$lib/ui';

  let {
    children,
    testid,
    mediaStyle,
    onContextMenu,
    onDelete
  }: {
    children: Snippet;
    testid?: string;
    /** Sizes the frame to one image or video, from `videoFrameStyle`. */
    mediaStyle?: string;
  } & LinkPreviewFrameActions = $props();
</script>

<!-- Context menu only. The same actions stay available from the message action menu. -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class={[
    'group/preview relative my-1.5 preview-frame',
    mediaStyle ? 'preview-media-frame' : 'w-full max-w-md'
  ]}
  style={mediaStyle}
  data-testid={testid}
  oncontextmenu={onContextMenu}
>
  {@render children()}
  {#if onDelete}
    <PreviewToolbar>
      <PreviewAction label={m('preview.delete')} icon="icon-[uil--times]" onclick={onDelete} />
    </PreviewToolbar>
  {/if}
</div>
