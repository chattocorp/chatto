import { Code, ConnectError } from '@connectrpc/connect';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AdminRoomLayoutService } from '@chatto/api-types/admin/v1/room_layout_connect';
import { createAdminRoomLayoutAPI } from './adminRoomLayout';
import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
import {
  fakeServer,
  mockService,
  receivedContext,
  receivedRequest
} from '@chatto/client/testing/fakeServer';

const mocks = mockService(AdminRoomLayoutService);

function roomLayoutAPI() {
  return createAdminRoomLayoutAPI(
    fakeServer((router) => router.service(AdminRoomLayoutService, mocks))
  );
}

describe('createAdminRoomLayoutAPI', () => {
  beforeEach(() => {
    vi.resetAllMocks();
  });

  it('sends the minimum cursor and preserves explicit room permissions in layout order', async () => {
    mocks.getRoomGroupLayout.mockReturnValue({
      group: {
        id: 'g1',
        items: [
          { item: { case: 'room', value: { id: 'r1' } }, viewerCanManageRoom: false },
          { item: { case: 'sidebarLink', value: { id: 'docs' } } },
          { item: { case: 'room', value: { id: 'r2', archived: true } }, viewerCanManageRoom: true }
        ]
      }
    });
    const layout = await roomLayoutAPI().getRoomGroupLayout('g1', { minimumCursor: 'after-move' });
    expect(receivedRequest(mocks.getRoomGroupLayout)).toMatchObject({ groupId: 'g1' });
    expect(
      receivedContext(mocks.getRoomGroupLayout)?.requestHeader.get('Chatto-Realtime-Minimum-Cursor')
    ).toBe('after-move');
    expect(layout.items).toMatchObject([
      { id: 'room:r1', manageable: false },
      { id: 'link:docs' },
      { id: 'room:r2', manageable: true }
    ]);
  });

  it('reads layout and sends group, room, link, and reorder commands through Connect', async () => {
    mocks.getRoom.mockReturnValue({
      room: { id: 'r2', name: 'Private project', private: true },
      viewerCanManageRoom: false,
      viewerCanManagePermissions: true
    });
    mocks.getRoomGroup.mockReturnValue({
      group: { id: 'g1', name: 'Lobby', items: [] },
      viewerCanManageGroup: true,
      viewerCanManagePermissions: true
    });
    mocks.listRoomGroups.mockReturnValue({
      groups: [
        {
          id: 'g1',
          name: 'Lobby',
          description: 'Main rooms',
          canCreateRoom: true,
          items: [
            {
              item: {
                case: 'room',
                value: {
                  id: 'r1',
                  name: 'general',
                  archived: true
                }
              }
            }
          ]
        }
      ]
    });
    mocks.createRoomGroup.mockReturnValue({
      group: { id: 'g2', name: 'Projects', description: 'Project rooms', items: [] }
    });
    mocks.updateRoomGroup.mockReturnValue({ group: { id: 'g2', name: 'Renamed', items: [] } });
    mocks.deleteRoomGroup.mockReturnValue({});
    mocks.moveRoomGroup.mockReturnValue({ groups: [] });
    mocks.moveSidebarItem.mockReturnValue({ group: undefined });
    mocks.createSidebarLink.mockReturnValue({
      sidebarLink: { id: 'docs', label: 'Docs', url: '/docs' }
    });
    mocks.updateSidebarLink.mockReturnValue({
      sidebarLink: { id: 'docs', label: 'Docs', url: '/help' }
    });
    mocks.deleteSidebarLink.mockReturnValue({});

    const api = roomLayoutAPI();

    await expect(api.getRoom('r2')).resolves.toMatchObject({
      id: 'r2',
      name: 'Private project',
      isPrivate: true,
      canManageRoom: false,
      canManagePermissions: true
    });
    await expect(api.getRoomGroup('g1')).resolves.toMatchObject({
      group: { id: 'g1', name: 'Lobby' },
      canManageGroup: true,
      canManagePermissions: true
    });

    await expect(api.listRoomGroups()).resolves.toEqual([
      {
        id: 'g1',
        name: 'Lobby',
        description: 'Main rooms',
        canCreateRoom: true,
        rooms: [
          {
            id: 'r1',
            name: 'general',
            description: null,
            archived: true,
            isUniversal: false,
            isPrivate: false,
            isConversation: false,
            slowModeSeconds: 0,
            threadingMode: RoomThreadingMode.ENABLED
          }
        ],
        items: [
          {
            id: 'room:r1',
            kind: 'room',
            room: {
              id: 'r1',
              name: 'general',
              description: null,
              archived: true,
              isUniversal: false,
              isPrivate: false,
              isConversation: false,
              slowModeSeconds: 0,
              threadingMode: RoomThreadingMode.ENABLED
            }
          }
        ]
      }
    ]);
    await expect(api.createRoomGroup({ name: 'Projects' })).resolves.toEqual({
      id: 'g2',
      name: 'Projects',
      description: 'Project rooms',
      canCreateRoom: false,
      rooms: [],
      items: []
    });
    await api.updateRoomGroup({ groupId: 'g2', name: 'Renamed' });
    await api.deleteRoomGroup('g2');
    await api.moveRoomGroup({ groupId: 'g2', beforeGroupId: 'g1' });
    await api.moveSidebarItem({
      item: { kind: 'room', id: 'room-1' },
      groupId: 'g2',
      before: { kind: 'link', id: 'docs' }
    });
    await api.createSidebarLink({ groupId: 'g2', label: 'Docs', url: '/docs' });
    await api.updateSidebarLink({ linkId: 'docs', label: 'Docs', url: '/help' });
    await api.deleteSidebarLink('docs');

    expect(receivedRequest(mocks.getRoom)).toMatchObject({ roomId: 'r2' });
    expect(receivedRequest(mocks.getRoomGroup)).toMatchObject({ groupId: 'g1' });
    expect(mocks.listRoomGroups).toHaveBeenCalledOnce();
    expect(receivedRequest(mocks.createRoomGroup)).toMatchObject({
      name: 'Projects',
      description: ''
    });
    expect(receivedRequest(mocks.updateRoomGroup)).toMatchObject({
      groupId: 'g2',
      name: 'Renamed',
      description: undefined,
      updateMask: { paths: ['name'] }
    });
    expect(receivedRequest(mocks.deleteRoomGroup)).toMatchObject({ groupId: 'g2' });
    expect(receivedRequest(mocks.moveRoomGroup)).toMatchObject({
      groupId: 'g2',
      beforeGroupId: 'g1'
    });
    expect(receivedContext(mocks.moveSidebarItem)?.timeoutMs()).toBeGreaterThan(9_000);
    expect(receivedRequest(mocks.moveSidebarItem)).toMatchObject({
      item: { item: { case: 'roomId', value: 'room-1' } },
      groupId: 'g2',
      before: { item: { case: 'sidebarLinkId', value: 'docs' } }
    });
    expect(receivedRequest(mocks.createSidebarLink)).toMatchObject({
      groupId: 'g2',
      label: 'Docs',
      url: '/docs'
    });
    expect(receivedRequest(mocks.updateSidebarLink)).toMatchObject({
      linkId: 'docs',
      label: 'Docs',
      url: '/help',
      updateMask: { paths: ['label', 'url'] }
    });
    expect(receivedRequest(mocks.deleteSidebarLink)).toMatchObject({ linkId: 'docs' });
  });

  it('forwards cancellation signals for room detail snapshots', async () => {
    const api = roomLayoutAPI();

    await expect(api.getRoom('r1', { signal: AbortSignal.abort() })).rejects.toMatchObject({
      code: Code.Canceled
    });
    await expect(api.getRoomGroup('g1', { signal: AbortSignal.abort() })).rejects.toMatchObject({
      code: Code.Canceled
    });
  });

  it('propagates Connect errors', async () => {
    mocks.createRoomGroup.mockImplementation(() => {
      throw new ConnectError('authentication required', Code.Unauthenticated);
    });

    await expect(roomLayoutAPI().createRoomGroup({ name: 'Projects' })).rejects.toMatchObject({
      code: Code.Unauthenticated,
      rawMessage: 'authentication required'
    });
  });
});
