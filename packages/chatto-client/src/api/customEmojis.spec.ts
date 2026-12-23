import { it, expect } from 'vitest';
import { MyAccountService } from '@chatto/api-types/api/v1/account_connect';
import { CustomEmojiService } from '@chatto/api-types/api/v1/custom_emojis_connect';
import { fakeServer } from '../testing/fakeServer.js';
import { setCustomStatus } from './userStatus.js';
import { createCustomEmojiAPI } from './customEmojis.js';

it('round trips a stable custom status ID without a Unicode marker', async () => {
  const config = fakeServer((router) =>
    router.service(MyAccountService, {
      setCustomStatus(request) {
        expect(request.emojiRef?.value).toEqual({ case: 'customEmojiId', value: 'em' });
        return { status: { emojiRef: request.emojiRef, text: request.text } };
      }
    })
  );
  const status = await setCustomStatus(
    { ...config, serverId: 'server' },
    { customEmojiId: 'em', text: 'Hi' }
  );
  expect(status).toEqual({ customEmojiId: 'em', text: 'Hi', expiresAt: null });
});
it('sends source bytes and crop and targets replacements and deletes by stable ID', async () => {
  const seen: string[] = [];
  const api = createCustomEmojiAPI(
    fakeServer((router) =>
      router.service(CustomEmojiService, {
        createCustomEmoji({ name, image }) {
          seen.push(name);
          expect(image?.source?.image).toEqual(new Uint8Array([5]));
          return {};
        },
        replaceCustomEmojiImage({ customEmojiId, image }) {
          seen.push(customEmojiId);
          expect(image?.crop?.side).toBe(5);
          return {};
        },
        deleteCustomEmoji({ customEmojiId }) {
          seen.push(customEmojiId);
          return {};
        }
      })
    )
  );
  const image = {
    source: { image: new Uint8Array([5]), contentType: 'image/png', filename: 'foo.png' }
  };
  await api.create('MyCat', image);
  await api.replace('em', { ...image, crop: { left: 1, top: 2, side: 5 } });
  await api.remove('em');
  expect(seen).toEqual(['MyCat', 'em', 'em']);
});
