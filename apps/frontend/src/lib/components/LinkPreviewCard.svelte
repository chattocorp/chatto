<!--
@component

Displays an OpenGraph link preview card with image, title, description, and site name.
Recognized YouTube and Vimeo videos, social posts, and image or GIF links render rich embeds instead. The composer uses `ComposerLinkPreviewCard` instead.
When `canDelete` is true, right-click / long-press opens a context menu with Open link, Copy URL, and Delete.

**Props:**
- `preview` - The LinkPreview data to display
- `canDelete` - Whether the user can delete this preview (default: false)
- `serverId` - Server ID (required when canDelete is true, for confirmation dialog)
- `roomId` - Room ID (required when canDelete is true, for confirmation dialog)
- `eventId` - Message body ID (required when canDelete is true, for confirmation dialog)
-->
<script lang="ts">
  import type { LinkPreviewView } from '@chatto/client/timeline/linkPreviews';
  import { pushState } from '$app/navigation';
  import { m } from '$lib/i18n/messages';
  import { ContextMenu, MenuItem, MenuSection, LoadingFog } from '$lib/ui';
  import { copyToClipboard } from '$lib/utils/copyToClipboard';
  import {
    renderedLinkTarget,
    handleRenderedLinkClick,
    openRenderedLink
  } from '$lib/navigation/renderedLink';
  import LinkPreviewFrame from './LinkPreviewFrame.svelte';
  import VideoEmbed from './VideoEmbed.svelte';
  import { vimeoEmbedUrl } from './vimeoEmbed';
  import SocialPostEmbed from './SocialPostEmbed.svelte';
  import MediaPreviewEmbed from './MediaPreviewEmbed.svelte';

  let {
    preview,
    canDelete = false,
    serverId,
    roomId,
    eventId
  }: {
    preview: LinkPreviewView;
    canDelete?: boolean;
    serverId?: string;
    roomId?: string;
    eventId?: string;
  } = $props();

  const isYouTube = $derived(preview.embedType === 'youtube' && Boolean(preview.embedId));
  const video = $derived.by(() => {
    if (isYouTube) {
      return {
        provider: 'youtube' as const,
        src: `https://www.youtube-nocookie.com/embed/${preview.embedId}`,
        title: m('preview.youtube_title')
      };
    }
    const src = vimeoEmbedUrl(preview.url);
    return src ? { provider: 'vimeo' as const, src, title: preview.title || 'Vimeo' } : null;
  });
  const actions = $derived({
    onContextMenu: handleContextMenu,
    onDelete: canDelete ? openDeleteConfirmation : undefined
  });
  let contextMenu = $state<{ position: { x: number; y: number }; focusOrigin: HTMLElement } | null>(
    null
  );
  let settledImageUrl = $state<string | null>(null);

  function openDeleteConfirmation() {
    if (!serverId || !roomId || !eventId) return;
    pushState('', {
      modal: {
        type: 'deleteLinkPreview',
        serverId,
        roomId,
        eventId,
        previewUrl: preview.url
      }
    });
  }

  function handleContextMenu(e: MouseEvent) {
    if (!canDelete) return;
    e.preventDefault();
    e.stopPropagation();
    contextMenu = {
      position: { x: e.clientX, y: e.clientY },
      focusOrigin: e.currentTarget as HTMLElement
    };
  }

  async function handleCopyUrl() {
    await copyToClipboard(preview.url);
    contextMenu = null;
  }

  function handleOpenLink() {
    openRenderedLink(preview.url);
    contextMenu = null;
  }

  function handleDeleteFromMenu() {
    openDeleteConfirmation();
    contextMenu = null;
  }
</script>

{#if video}
  <VideoEmbed {...video} {...actions} />
{:else if preview.media}
  <MediaPreviewEmbed url={preview.url} media={preview.media} title={preview.title} {...actions} />
{:else if preview.socialPost}
  <SocialPostEmbed url={preview.url} post={preview.socialPost} {...actions} />
{:else if preview.imageUrl || preview.title || preview.description || preview.siteName}
  <LinkPreviewFrame {...actions}>
    <a
      {...renderedLinkTarget(preview.url)}
      onclick={(event) => handleRenderedLinkClick(event, preview.url)}
      data-testid="link-preview-card"
      class="flex flex-col"
    >
      <div class="preview-content">
        {#if preview.imageUrl}
          <div class="relative aspect-[1.91/1] w-full overflow-hidden">
            {#if settledImageUrl !== preview.imageUrl}
              <LoadingFog class="h-full w-full rounded-none" />
            {/if}
            <img
              src={preview.imageUrl}
              alt=""
              class="absolute inset-0 h-full w-full object-cover outline-none"
              onload={(event) => {
                (event.currentTarget as HTMLImageElement).style.visibility = '';
                settledImageUrl = event.currentTarget.getAttribute('src');
              }}
              onerror={(e) => {
                // Keep the image frame in the virtualized message row.
                (e.currentTarget as HTMLImageElement).style.visibility = 'hidden';
                settledImageUrl = e.currentTarget.getAttribute('src');
              }}
            />
          </div>
        {/if}
        <div
          class={[
            'flex min-w-0 flex-col gap-0.5 px-3 pt-3 pb-2',
            !preview.imageUrl && 'preview-actions-clearance'
          ]}
        >
          {#if preview.siteName}
            <span class="text-xs tracking-wide text-muted uppercase">{preview.siteName}</span>
          {/if}
          {#if preview.title}
            <span class="line-clamp-2 text-sm leading-snug font-medium">{preview.title}</span>
          {/if}
          {#if preview.description}
            <span class="line-clamp-2 text-xs text-muted">{preview.description}</span>
          {/if}
        </div>
      </div>
    </a>
  </LinkPreviewFrame>
{/if}

{#if contextMenu}
  <ContextMenu {...contextMenu} onclose={() => (contextMenu = null)}>
    <MenuSection>
      <MenuItem icon="icon-[uil--external-link-alt]" onclick={handleOpenLink}>
        {isYouTube ? m('preview.youtube_open') : m('preview.open_link')}
      </MenuItem>
      <MenuItem icon="icon-[uil--copy]" onclick={handleCopyUrl}>
        {m('preview.copy_url')}
      </MenuItem>
      {#if canDelete}
        <MenuItem icon="icon-[uil--trash-alt]" tone="danger" onclick={handleDeleteFromMenu}>
          {isYouTube ? m('preview.youtube_delete_embed') : m('preview.delete')}
        </MenuItem>
      {/if}
    </MenuSection>
  </ContextMenu>
{/if}
