import { it, expect } from 'vitest';
import { MyAccountService } from '@chatto/api-types/api/v1/account_connect';
import { CustomEmojiService } from '@chatto/api-types/api/v1/custom_emojis_connect';
import { fakeServer } from '../testing/fakeServer.js';
import { setCustomStatus } from './userStatus.js';
import { createCustomEmojiAPI } from './customEmojis.js';

it('sends one status selection and retains the stable ID beside the compatibility glyph', async () => {
  const config = fakeServer((router) =>
    router.service(MyAccountService, {
      setCustomStatus(request) {
        expect(request.emoji).toBe('');
        expect(request.customEmojiId).toBe('em');
        return { status: { emoji: '💬', customEmojiId: 'em', text: request.text } };
      }
    })
  );
  const status = await setCustomStatus(
    { ...config, serverId: 'server' },
    { emoji: ':MyCat:', customEmojiId: 'em', text: 'Hi' }
  );
  expect(status).toMatchObject({ emoji: '💬', customEmojiId: 'em', text: 'Hi' });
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
