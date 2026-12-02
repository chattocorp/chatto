import type { MediaPreview } from '@chatto/api-types/api/v1/link_previews_pb';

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
