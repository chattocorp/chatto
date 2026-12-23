import type { PublicEmojiDisplay } from '@chatto/client/api/server';
import { loadPublicServerImage } from './publicServerImage';
import { emojiAssetUrl } from '@chatto/client/util/assetUrls';
import type { ServerStateStore } from '@chatto/client/server/store';

export type EmojiSource = {
  readonly connection: Pick<ServerStateStore['connection'], 'connectBaseUrl'>;
  readonly customEmojis: Pick<ServerStateStore['customEmojis'], 'byName'>;
};

export type EmojiImage = (name: string) => { name: string; url: string } | undefined;

/** Resolve against one server only. The client already excludes built-in conflicts. */
export function emojiImages(
  source: EmojiSource | null | undefined,
  reducedMotion: boolean
): EmojiImage | undefined {
  const catalogue = source?.customEmojis?.byName;
  if (!catalogue || !source) return;
  return (name) => {
    const display = catalogue.get(name.toLowerCase())?.display;
    if (!display) return;
    const raw = reducedMotion ? (display.stillUrl ?? display.imageUrl) : display.imageUrl;
    const url = raw && emojiAssetUrl(raw, source.connection.connectBaseUrl);
    if (url) return { name: display.name, url };
  };
}

export type ProfileEmojis = readonly PublicEmojiDisplay[] | EmojiSource;
type ProfileInfo = Pick<
  ServerStateStore['serverInfo'],
  'discovery' | 'description' | 'welcomeMessage'
>;

/** Never pair a newer projected text with emoji from an earlier discovery response. */
export function discoveryEmojis(info: ProfileInfo, field: 'description' | 'welcomeMessage') {
  const snapshot = info.discovery;
  return snapshot && snapshot[field] === info[field] ? snapshot.customEmojis : undefined;
}

/** Signed-in views follow replacements and deletions as soon as the catalogue is ready. */
export function profileEmojis(
  store:
    | {
        connection: EmojiSource['connection'];
        isAuthenticated: boolean;
        customEmojis: Pick<ServerStateStore['customEmojis'], 'byName' | 'status'>;
        serverInfo: ProfileInfo;
      }
    | undefined,
  field: 'description' | 'welcomeMessage'
): ProfileEmojis | undefined {
  if (!store) return;
  // A warm refresh retains usable rows. A complete empty catalogue also
  // overrides discovery, including after deletion of the last emoji.
  if (
    store.isAuthenticated &&
    store.customEmojis &&
    (store.customEmojis.status === 'complete' || store.customEmojis.byName.size > 0)
  )
    return store;
  return discoveryEmojis(store.serverInfo, field);
}

export function publicEmojiImages(
  entries: ProfileEmojis | undefined,
  reducedMotion: boolean
): EmojiImage | undefined {
  if (entries && 'customEmojis' in entries) return emojiImages(entries, reducedMotion);
  if (!entries?.length) return;
  const images = new Map(
    entries.map(({ name, imageUrl, stillUrl }) => [
      name.toLowerCase(),
      { name, url: reducedMotion ? (stillUrl ?? imageUrl) : imageUrl }
    ])
  );
  return (name) => images.get(name.toLowerCase());
}

/** Update only shortcode elements. Unchanged animated images keep playing. */
export function updateCustomEmojis(root: HTMLElement, resolve?: EmojiImage, publicProfile = false) {
  const cleanups: (() => void)[] = [];
  const message = !!root.closest('.message-prose');
  for (const target of root.querySelectorAll<HTMLElement>('[data-custom-emoji]')) {
    const name = target.dataset.customEmoji!;
    const literal = `:${name}:`;
    const emoji = resolve?.(name);
    const current = target.firstElementChild;
    if (!emoji) {
      target.removeAttribute('title');
      target.classList.remove('emoji-resolved');
      if (current) target.textContent = literal;
      continue;
    }
    // The wrapper receives pointer events so that users can select the text.
    const { url } = emoji;
    const title = `:${emoji.name}:`;
    if (target.title !== title) target.title = title;
    if (current instanceof HTMLImageElement && current.src === url) continue;
    const image = new Image();
    image.className = 'inline-block size-[1.25em] align-[-0.25em] object-contain outline-none';
    // Let a pointer drag start a text selection, as it does on a Unicode emoji.
    image.draggable = false;
    // Selection.toString() ignores image alt text. Keep the original text
    // selectable in messages and avoid a second copy from the image alt.
    image.alt = message ? '' : literal;
    image.referrerPolicy = 'no-referrer';
    image.onerror = () => {
      if (image.parentNode === target) {
        target.removeAttribute('title');
        target.classList.remove('emoji-resolved');
        target.textContent = literal;
      }
    };
    target.classList.add('emoji-resolved');
    target.replaceChildren(image);
    if (message) {
      const shortcode = document.createElement('span');
      shortcode.className = 'emoji-shortcode';
      shortcode.textContent = literal;
      target.append(shortcode);
    }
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
