import { describe, expect, it } from 'vitest';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import type { PublicRoom } from '@chatto/client/api/rooms';
import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
import type { AdminManagedRoom } from '$lib/api/adminRoomLayout';
import {
  applyRoomSettingsResponse,
  buildRoomDetailsPatch,
  type RoomDetailsValues
} from './roomSettings';

const original: RoomDetailsValues = { name: 'general', description: 'General discussion' };

describe('buildRoomDetailsPatch', () => {
  it('omits the description from a name-only update', () => {
    expect(buildRoomDetailsPatch({ ...original, name: 'announcements' }, original)).toEqual({
      name: 'announcements'
    });
  });

  it('clears an emptied description and omits the unchanged name', () => {
    expect(buildRoomDetailsPatch({ ...original, description: '   ' }, original)).toEqual({
      description: null
    });
  });

  it('normalizes the name before comparing it', () => {
    expect(buildRoomDetailsPatch({ ...original, name: 'Küche' }, original)).toEqual({
      name: 'Küche'
    });
    expect(buildRoomDetailsPatch({ ...original }, original)).toEqual({});
  });
});

describe('applyRoomSettingsResponse', () => {
  it('takes the threading mode with a format change, because Forum selects Required', () => {
    const current = {
      format: RoomFormat.CHAT,
      threadingMode: RoomThreadingMode.ENABLED,
      name: 'general'
    } as AdminManagedRoom;
    const updated = {
      format: RoomFormat.FORUM,
      threadingMode: RoomThreadingMode.REQUIRED,
      name: 'renamed elsewhere'
    } as PublicRoom;

    expect(applyRoomSettingsResponse(current, updated, { format: RoomFormat.FORUM })).toEqual({
      format: RoomFormat.FORUM,
      threadingMode: RoomThreadingMode.REQUIRED,
      name: 'general'
    });
  });
});
