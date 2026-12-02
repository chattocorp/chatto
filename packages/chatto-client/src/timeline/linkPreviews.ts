import type { LinkPreview, MediaPreview } from '@chatto/api-types/api/v1/link_previews_pb';

/**
 * Link-preview data normalized for rendering. Generated protobuf timestamps
 * and empty scalar values are converted at the API boundary.
 */
export type LinkPreviewView = {
  url: string;
  title?: string | null;
  description?: string | null;
  imageUrl?: string | null;
  siteName?: string | null;
  embedType?: string | null;
  embedId?: string | null;
  socialPost?: SocialPostPreviewView | null;
  /** Inline image or animated GIF, when the URL points at an image (embed type "media"). */
  media?: MediaPreviewView | null;
};

/**
 * Inline image or animated GIF of a link preview. The server stores a copy, so
 * readers do not contact the original site.
 */
export type MediaPreviewView = {
  /** Stored original image. An animated GIF keeps its animation. */
  url: string;
  width: number;
  height: number;
  animated: boolean;
  /** Content type of the stored original, such as "image/gif". */
  contentType: string;
  /** Muted MP4 converted from an animated GIF. Show it as a looping video instead of the GIF. */
  videoUrl?: string | null;
};

/** Normalize the media of an API link preview. */
export function mediaPreviewView(media?: MediaPreview): MediaPreviewView | null {
  if (!media?.url) return null;
  return {
    url: media.url,
    width: media.width,
    height: media.height,
    animated: media.animated,
    contentType: media.contentType,
    videoUrl: media.videoUrl || null
  };
}

export type SocialPostPreviewView = {
  provider: string;
  url?: string | null;
  author?: {
    displayName: string;
    handle: string;
    avatarUrl?: string | null;
  } | null;
  text: string;
  publishedAt?: string | null;
  externalLink?: {
    url: string;
    title?: string | null;
    description?: string | null;
    imageUrl?: string | null;
  } | null;
  contentWarning?: string | null;
  images: Array<{
    url: string;
    alt?: string | null;
    width?: number | null;
    height?: number | null;
  }>;
  quotedPost?: SocialPostPreviewView | null;
};

/**
 * Normalize an API link preview for rendering. The room timeline and the
 * composer use this one mapping, so a new preview field is added once.
 */
export function linkPreviewView(preview: LinkPreview): LinkPreviewView {
  return {
    url: preview.url,
    title: preview.title || null,
    description: preview.description || null,
    imageUrl: preview.imageUrl || null,
    siteName: preview.siteName || null,
    embedType: preview.embedType || null,
    embedId: preview.embedId || null,
    socialPost: socialPostPreviewView(preview.socialPost),
    media: mediaPreviewView(preview.media)
  };
}

/** Normalize a social-post snapshot. Quotes inside a quoted post are dropped. */
function socialPostPreviewView(
  post: LinkPreview['socialPost'],
  quoteDepth = 0
): SocialPostPreviewView | null {
  if (!post) return null;
  return {
    provider: post.provider,
    url: post.url || null,
    author: post.author
      ? {
          displayName: post.author.displayName,
          handle: post.author.handle,
          avatarUrl: post.author.avatarUrl || null
        }
      : null,
    text: post.text,
    publishedAt: post.publishedAt ? post.publishedAt.toDate().toISOString() : null,
    externalLink: post.externalLink
      ? {
          url: post.externalLink.url,
          title: post.externalLink.title || null,
          description: post.externalLink.description || null,
          imageUrl: post.externalLink.imageUrl || null
        }
      : null,
    contentWarning: post.contentWarning || null,
    images: post.images.map((image) => ({
      url: image.url,
      alt: image.alt || null,
      width: image.width || null,
      height: image.height || null
    })),
    quotedPost: quoteDepth === 0 ? socialPostPreviewView(post.quotedPost, quoteDepth + 1) : null
  };
}
