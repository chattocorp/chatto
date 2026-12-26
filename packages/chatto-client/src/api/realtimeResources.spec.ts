// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from 'vitest';
import { RoomDirectoryService } from '@chatto/api-types/api/v1/room_directory_connect';
import { fakeServer } from '../testing/fakeServer.js';
import { createRealtimeResourceAPI } from './realtimeResources.js';

describe('realtime read tags', () => {
  it.each([
    ['same', 'same', true],
    ['same', 'other', false],
    ['same', '', false],
    ['', 'same', false]
  ] as const)('checks both pages (%s, %s)', async (first, second, reusable) => {
    const api = createRealtimeResourceAPI(
      fakeServer((router) =>
        router.service(RoomDirectoryService, {
          listRooms(req, ctx) {
            const tag = req.page?.offset ? second : first;
            if (tag) ctx.responseHeader.set('Chatto-Realtime-Read-Tag', tag);
            return {
              rooms: [{ room: { id: String(req.page?.offset) } }],
              page: { hasMore: !req.page?.offset }
            };
          }
        })
      )
    );
    const [update] = await api.read('rooms', 'cursor');
    expect(update.readTag === 'same').toBe(reusable);
  });
});
