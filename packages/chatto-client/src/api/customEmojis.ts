import { CustomEmojiService } from '@chatto/api-types/api/v1/custom_emojis_connect';
import { createChattoClient, type ConnectAPIConfig } from './connect.js';

export interface EmojiUpload {
  source: { image: Uint8Array<ArrayBuffer>; contentType: string; filename: string };
  /** Square in source pixels. Omit to pad the whole image. */
  crop?: { left: number; top: number; side: number };
}

/** Commands only. The server catalogue observes the committed facts. */
export function createCustomEmojiAPI(config: ConnectAPIConfig) {
  const client = createChattoClient(CustomEmojiService, config);
  return {
    create: (name: string, image: EmojiUpload) => client.createCustomEmoji({ name, image }),
    replace: (customEmojiId: string, image: EmojiUpload) =>
      client.replaceCustomEmojiImage({ customEmojiId, image }),
    remove: (customEmojiId: string) => client.deleteCustomEmoji({ customEmojiId })
  };
}
