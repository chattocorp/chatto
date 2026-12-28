/** Browser-local default for new emoji selections, shared across servers. */
import { Codecs, globalSlot } from '@chatto/client/storage/slot';
import { emojiTones, type EmojiTone } from '$lib/emojiTones';

const slot = globalSlot<EmojiTone | null>(
  'emojiSkinTone',
  null,
  Codecs.json((value): value is EmojiTone => emojiTones.some((option) => option.tone === value))
);

/** Owns the reactive preference and saves explicit changes without an effect. */
export class EmojiPreferences {
  #tone = $state(slot.get());

  /** Null means the user has not chosen yet. Zero is an explicit choice of yellow. */
  get savedTone(): EmojiTone | null {
    return this.#tone;
  }

  set savedTone(value: EmojiTone | null) {
    this.#tone = value;
    if (value === null) slot.remove();
    else slot.set(value);
  }

  get tone(): EmojiTone {
    return this.#tone ?? 0;
  }
}

/** Shared by all picker and autocomplete instances in the browser app. */
export const emojiPreferences = new EmojiPreferences();
