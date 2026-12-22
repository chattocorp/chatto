import type { ServerStateStore } from '@chatto/client/server/store';

export type EmojiSource = {
  readonly connection: Pick<ServerStateStore['connection'], 'connectBaseUrl'>;
  readonly customEmojis: Pick<ServerStateStore['customEmojis'], 'byName'>;
};

// Only load versioned assets from the server that owns this text.
function imageUrl(raw: string, base: string): string | undefined {
  try {
    const server = new URL(base, window.location.href);
    const url = new URL(raw, server);
    // The advertised host and scheme can differ behind a reverse proxy.
    if (/^https?:$/.test(url.protocol) && url.pathname.startsWith('/assets/emoji/'))
      return new URL(url.pathname, server).href;
  } catch {
    // Invalid metadata leaves the original shortcode visible.
  }
}

export type EmojiImage = (name: string) => string | undefined;

/** Resolve against one server only. The client already excludes built-in conflicts. */
export function emojiImages(
  source: EmojiSource | null | undefined,
  reducedMotion: boolean
): EmojiImage | undefined {
  const catalogue = source?.customEmojis?.byName;
  if (!catalogue || !source) return;
  return (name) => {
    const display = catalogue.get(name.toLowerCase())?.display;
    const raw = reducedMotion ? (display?.stillUrl ?? display?.imageUrl) : display?.imageUrl;
    return raw && imageUrl(raw, source.connection.connectBaseUrl);
  };
}

/** Update only shortcode elements. Unchanged animated images keep playing. */
export function updateCustomEmojis(root: HTMLElement, resolve?: EmojiImage) {
  for (const target of root.querySelectorAll<HTMLElement>('[data-custom-emoji]')) {
    const name = target.dataset.customEmoji!;
    const literal = `:${name}:`;
    const url = resolve?.(name);
    const current = target.firstElementChild;
    if (!url) {
      if (current) target.textContent = literal;
      continue;
    }
    if (current instanceof HTMLImageElement && current.src === url) continue;
    const image = new Image();
    image.className = 'inline-block size-[1.25em] align-[-0.25em] object-contain';
    image.alt = literal;
    image.referrerPolicy = 'no-referrer';
    image.onerror = () => {
      if (image.parentNode === target) target.textContent = literal;
    };
    image.src = url;
    target.replaceChildren(image);
  }
}
