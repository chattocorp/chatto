import type { PublicEmojiDisplay } from '@chatto/client/api/server';
import { loadPublicServerImage } from './publicServerImage';
import { emojiAssetUrl } from '@chatto/client/util/assetUrls';
import type { ServerStateStore } from '@chatto/client/server/store';

export type EmojiSource = {
  readonly connection: Pick<ServerStateStore['connection'], 'connectBaseUrl'>;
  readonly customEmojis: Pick<ServerStateStore['customEmojis'], 'byName'>;
};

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
    return raw && emojiAssetUrl(raw, source.connection.connectBaseUrl);
  };
}

/** Discovery entries belong only to the two texts in the same response. */
export function publicEmojiImages(
  entries: readonly PublicEmojiDisplay[] | undefined,
  reducedMotion: boolean
): EmojiImage | undefined {
  if (!entries?.length) return;
  const images = new Map(
    entries.map(({ name, imageUrl, stillUrl }) => [
      name.toLowerCase(),
      reducedMotion ? (stillUrl ?? imageUrl) : imageUrl
    ])
  );
  return (name) => images.get(name.toLowerCase());
}

/** Update only shortcode elements. Unchanged animated images keep playing. */
export function updateCustomEmojis(root: HTMLElement, resolve?: EmojiImage, publicProfile = false) {
  const cleanups: (() => void)[] = [];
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
    target.replaceChildren(image);
    if (publicProfile) {
      const dispose = loadPublicServerImage(url)(image);
      if (dispose) cleanups.push(dispose);
    } else image.src = url;
  }
  if (cleanups.length)
    return () => {
      for (const dispose of cleanups) dispose();
    };
}
