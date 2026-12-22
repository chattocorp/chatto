import type { CustomEmoji } from '@chatto/api-types/api/v1/custom_emojis_pb';
import { emojiAssetUrl } from '@chatto/client/util/assetUrls';
import type { EmojiResult } from './emoji';
import type { EmojiSource } from './markdownCustomEmojis';
import { hasServerScope, useServerScope } from './state/server/scope.svelte';

export type PickerSource = EmojiSource & {
  customEmojis: { byId: ReadonlyMap<string, CustomEmoji> };
};

/** Popovers can also run outside a chat route, for example in the status editor. */
export function usePickerSource() {
  const scope = hasServerScope() ? useServerScope() : undefined;
  return (serverId: string) => (scope?.serverId === serverId ? scope.store : undefined);
}

export function choice(row: CustomEmoji, base: string): EmojiResult | undefined {
  const display = row.display;
  if (!display) return;
  const imageUrl = emojiAssetUrl(display.imageUrl, base);
  const stillUrl = display.stillUrl && emojiAssetUrl(display.stillUrl, base);
  if (!imageUrl || (display.stillUrl && !stillUrl)) return;
  return {
    name: display.name,
    emoji: `:${display.name}:`,
    tags: [],
    custom: { id: row.id, imageUrl, stillUrl }
  };
}

export function customChoices(source?: EmojiSource): EmojiResult[] {
  if (!source?.customEmojis) return [];
  const base = source.connection.connectBaseUrl;
  const choices: EmojiResult[] = [];
  for (const row of source.customEmojis.byName.values()) {
    const entry = choice(row, base);
    if (entry) choices.push(entry);
  }
  return choices.sort((a, b) => a.name.localeCompare(b.name));
}

/** Unicode stays compatible with existing history. Never rebind an old ID by name. */
export function recentChoices(history: readonly string[], source?: PickerSource): EmojiResult[] {
  const entries: EmojiResult[] = [];
  for (const key of history) {
    if (!key.startsWith('custom:')) {
      entries.push({ name: key, emoji: key, tags: [] });
      continue;
    }
    const row = source?.customEmojis?.byId.get(key.slice('custom:'.length));
    if (
      !source ||
      !row?.display ||
      source.customEmojis.byName.get(row.display.name.toLowerCase())?.id !== row.id
    )
      continue;
    const entry = choice(row, source.connection.connectBaseUrl);
    if (entry) entries.push(entry);
  }
  return entries;
}
