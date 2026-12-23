import { ownerOfServerId } from '../server/serverIds.js';

const STABLE_ASSET_PATH_PREFIX = '/assets/files/';

function isAssetPath(pathname: string): boolean {
  return pathname.startsWith(STABLE_ASSET_PATH_PREFIX);
}

export function assetUrlForServer(
  serverId: string,
  rawUrl: string | null | undefined
): string | null {
  if (!rawUrl) return null;

  const server = ownerOfServerId(serverId)?.getServer(serverId);
  if (!server) return rawUrl;

  try {
    const serverOrigin = new URL(server.url).origin;
    const parsed = rawUrl.startsWith('/') ? new URL(rawUrl, serverOrigin) : new URL(rawUrl);

    if (!isAssetPath(parsed.pathname)) {
      return rawUrl;
    }

    // A browser page on the same origin uses a relative path. Other hosts,
    // such as bots in Node, need the absolute URL.
    if (typeof window !== 'undefined' && parsed.origin === window.location.origin) {
      return `${parsed.pathname}${parsed.search}`;
    }
    return parsed.href;
  } catch {
    return rawUrl;
  }
}

/** Resolve a versioned emoji path on the connected server, including behind a proxy. */
export function emojiAssetUrl(raw: string, base: string): string | undefined {
  try {
    const server = new URL(base);
    const url = new URL(raw, server);
    // The advertised host and scheme can differ behind a reverse proxy.
    if (
      /^https?:$/.test(server.protocol) &&
      !server.username &&
      !server.password &&
      /^https?:$/.test(url.protocol) &&
      /^\/assets\/emoji\/[^/]+\/[^/]+$/.test(url.pathname)
    )
      return new URL(url.pathname, server).href;
  } catch {
    // Invalid metadata leaves the original shortcode visible.
  }
}

type EmojiImages = { imageUrl: string; stillUrl?: string };

/** Bind both variants to the same server before exposing the image. */
export function emojiAssetUrls(display: EmojiImages, base: string): EmojiImages | undefined {
  const imageUrl = emojiAssetUrl(display.imageUrl, base);
  const stillUrl =
    display.stillUrl === undefined ? undefined : emojiAssetUrl(display.stillUrl, base);
  if (!imageUrl || (display.stillUrl !== undefined && !stillUrl)) return;
  return { imageUrl, stillUrl };
}

/** Static emoji use the same image in both modes. */
export function emojiImageUrl(images: EmojiImages, reducedMotion: boolean): string {
  return reducedMotion ? (images.stillUrl ?? images.imageUrl) : images.imageUrl;
}
