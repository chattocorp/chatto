import { beforeEach, describe, expect, it, vi } from 'vitest';
import { Code, ConnectError } from '@connectrpc/connect';
import { flushSync } from 'svelte';
import { render } from 'vitest-browser-svelte';
import { q } from '$lib/test-utils';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { StaleResponseError } from '@chatto/client/api/connect';
import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
import {
  refreshRegisteredServerQueries,
  removeRegisteredServerQueries
} from '$lib/query/cacheRegistry';
import { toast } from '$lib/ui/toast';

const { mocks } = vi.hoisted(() => ({
  mocks: {
    createRoom: vi.fn(),
    joinRoom: vi.fn(),
    onroomcreated: vi.fn(),
    scopeCurrent: true,
    users: new Map(),
    canManageServer: false,
    canStartDMs: true,
    listUsers: vi.fn(),
    addMember: vi.fn(),
    invite: vi.fn(),
    accessLost: vi.fn(),
    ensureRoomAvailable: vi.fn(),
    visibleRooms: () => [] as { id: string; name: string }[],
    supportsRoomFormats: false,
    supportsPrivateRooms: false
  }
}));

vi.mock('$lib/state/servers/scope.svelte', () => ({
  hasServerScope: () => true,
  useServerScope: () => ({
    serverId: 'origin',
    store: {
      onRoomAccessLost: mocks.accessLost,
      permissions: { canStartDMs: mocks.canStartDMs, canManageServer: mocks.canManageServer },
      projectionViewerId: 'viewer',
      roomList: {
        get rooms() {
          return [
            ...mocks.visibleRooms(),
            { id: 'a', name: 'Straße chat' },
            { id: 'b', name: 'Other' }
          ];
        },
        roomGroups: [
          { id: 'group-1', roomIds: ['a', 'room-1'] },
          { id: 'group-2', roomIds: ['b'] }
        ]
      },
      projection: { users: mocks.users },
      ensureRoomAvailable: mocks.ensureRoomAvailable,
      get serverInfo() {
        return {
          supportsPrivateRooms: mocks.supportsPrivateRooms,
          supportsPrivateRoomHistory: mocks.supportsPrivateRooms,
          supportsRoomFormats: mocks.supportsRoomFormats
        };
      }
    },
    connection: {
      serverId: 'origin',
      connectBaseUrl: 'https://chat.example.test/api/connect',
      bearerToken: 'token',
      getAPI: (factory: (config: never) => unknown) => factory({} as never)
    },
    isCurrent: () => mocks.scopeCurrent
  })
}));

vi.mock('@chatto/client/api/rooms', () => ({
  createRoomCommandAPI: () => ({
    createRoom: mocks.createRoom,
    joinRoom: mocks.joinRoom,
    addMember: mocks.addMember
  })
}));

vi.mock('@chatto/client/api/memberDirectory', async (original) => ({
  ...(await original<typeof import('@chatto/client/api/memberDirectory')>()),
  createMemberDirectoryAPI: () => ({
    listUsers: mocks.listUsers,
    batchGetRoomMembers: async () => []
  })
}));
vi.mock('@chatto/client/api/roomInvitations', () => ({
  createRoomInvitationAPI: () => ({ createInvitation: mocks.invite })
}));
const defaults = {
  group: { id: 'group-1', name: 'Lobby' },
  onopenroom: mocks.onroomcreated,
  onopensettings: vi.fn()
};
function fillName(container: HTMLElement, name: string): void {
  const input = q(container, '#room-name') as HTMLInputElement;
  input.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, key: 'a' }));
  input.value = name;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();
}

async function fillNameAndSubmit(container: HTMLElement, name = 'general'): Promise<void> {
  fillName(container, name);
  (q(container, 'button[type="submit"]') as HTMLButtonElement).click();
}

import CreateRoom from './CreateRoom.svelte';
import CreateConversation from './CreateConversation.svelte';

beforeEach(() => {
  vi.clearAllMocks();
  mocks.accessLost.mockReturnValue(() => {});
  toast.clear();
  mocks.scopeCurrent = true;
  mocks.users.clear();
  mocks.canManageServer = false;
  mocks.canStartDMs = true;
  mocks.addMember.mockReset().mockResolvedValue({});
  mocks.supportsPrivateRooms = false;
  mocks.supportsRoomFormats = false;
  mocks.listUsers.mockImplementation(async (search: string) => ({
    members: [
      { id: 'viewer', login: 'me' },
      { id: 'bot', isBot: true, login: 'bot' },
      { id: search, login: search, displayName: search }
    ],
    hasMore: false
  }));
  mocks.createRoom.mockResolvedValue({ id: 'room-1', name: 'general', description: '' });
  mocks.joinRoom.mockResolvedValue({ id: 'room-1', name: 'general', description: '' });
});

describe('CreateRoom', () => {
  it('uses the standard modal form actions', async () => {
    const onclose = vi.fn();
    const { container, getByRole } = await render(CreateRoom, { ...defaults, onclose });

    await expect.element(getByRole('dialog', { name: 'New room' })).toBeInTheDocument();
    await expect.element(getByRole('button', { name: 'Cancel' })).toBeInTheDocument();
    const form = q(container, 'form') as HTMLFormElement;
    const submit = q(container, 'button[type="submit"]');
    expect(submit).toMatchTextContent('Create room');
    expect(submit).toHaveAttribute('form', form.id);
    expect(container.querySelector('#room-description')).toBeNull();
    expect(container.querySelector('#room-universal')).toBeNull();
    expect(container.querySelector('#room-group')).toBeNull();
    await expect.element(getByRole('radio', { name: 'Chat room' })).toBeChecked();
    await expect.element(getByRole('radio', { name: 'Voice room' })).toBeDisabled();
    expect(container.textContent).toContain('This server does not support voice rooms.');
    expect(container.querySelectorAll('input[type="radio"]')).toHaveLength(2);
    expect(container.querySelector('#create-room-people')).toBeNull();

    await getByRole('button', { name: 'Cancel' }).click();
    await vi.waitFor(() => expect(onclose).toHaveBeenCalled());
  });

  it('joins an open room in the fixed group and waits for Open room', async () => {
    const { container, getByRole } = await render(CreateRoom, { ...defaults });

    await fillNameAndSubmit(container);

    await expect.element(getByRole('dialog', { name: '#general is ready' })).toBeVisible();
    await expect.element(getByRole('combobox')).toHaveFocus();
    expect(container.querySelectorAll('footer button')).toHaveLength(2);
    expect(container.textContent).toContain('Server admins can change these permissions.');
    expect(mocks.onroomcreated).not.toHaveBeenCalled();
    await getByRole('button', { name: 'Open room', exact: true }).click();
    await vi.waitFor(() => {
      expect(mocks.onroomcreated).toHaveBeenCalledWith('room-1');
    });
    expect(mocks.createRoom).toHaveBeenCalledWith({
      name: 'general',
      description: null,
      groupId: 'group-1',
      universal: false,
      private: false,
      threadingMode: RoomThreadingMode.ENABLED
    });
    expect(mocks.joinRoom).toHaveBeenCalledWith('room-1');
  });

  it('accepts spaces, punctuation, emoji, and normalizes Unicode before creation', async () => {
    const { container } = await render(CreateRoom, { ...defaults });

    await fillNameAndSubmit(container, '  Team chat 💬 / Ku\u0308che!  ');

    await vi.waitFor(() => {
      expect(mocks.createRoom).toHaveBeenCalledWith({
        name: 'Team chat 💬 / Küche!',
        description: null,
        groupId: 'group-1',
        universal: false,
        private: false,
        threadingMode: RoomThreadingMode.ENABLED
      });
    });
  });

  it('creates a private room without a name and does not join it', async () => {
    mocks.supportsPrivateRooms = true;
    const { container } = await render(CreateRoom, { ...defaults });
    const submit = q(container, 'button[type="submit"]') as HTMLButtonElement;
    expect(submit.disabled).toBe(true);

    expect(q(container, 'button[role=radio]')).toMatchTextContent('Open');
    (q(container, 'button[role=radio]:last-child') as HTMLButtonElement).click();
    flushSync();
    expect(submit.disabled).toBe(false);
    expect(q(container, '#room-name')).toHaveAccessibleName('Room name (optional)');
    expect(container.textContent).toContain('Only people you invite can join. It stays private.');
    submit.click();

    await vi.waitFor(() => expect(container.textContent).toContain('Your private room is ready'));
    expect(mocks.createRoom).toHaveBeenCalledWith(
      expect.objectContaining({ name: '', groupId: 'group-1', private: true })
    );
    expect(mocks.joinRoom).not.toHaveBeenCalled();
  });

  it.each([
    ['an invisible-only name', '\u200d\u2060', 'Room name is required'],
    ['a name containing a line separator', 'Team\u2028chat', 'control characters'],
    ['a name longer than 30 code points', '𐐀'.repeat(31), '30 characters']
  ])('rejects %s locally', async (_description, name, errorText) => {
    const { container } = await render(CreateRoom, { ...defaults });

    fillName(container, name);
    const submit = q(container, 'button[type="submit"]') as HTMLButtonElement;

    expect(submit.disabled).toBe(true);
    expect(container.textContent).toContain(errorText);
    expect(mocks.createRoom).not.toHaveBeenCalled();
  });

  it('keeps the name, access and fixed group when switching to voice', async () => {
    mocks.supportsPrivateRooms = true;
    mocks.supportsRoomFormats = true;
    const { getByRole, container } = await render(CreateRoom, { ...defaults });
    expect(container.querySelectorAll('input[type="radio"]')).toHaveLength(2);
    expect(container.querySelector('#create-room-people')).toBeNull();
    fillName(container, 'Lounge');
    await getByRole('radio', { name: /Private/ }).click();
    await getByRole('radio', { name: 'Voice room' }).click();
    expect(container.querySelector('#create-room-people')).toBeNull();
    await getByRole('button', { name: 'Create room' }).click();
    await vi.waitFor(() => expect(container.textContent).toContain('is ready'));
    expect(mocks.createRoom).toHaveBeenCalledWith(
      expect.objectContaining({
        groupId: 'group-1',
        name: 'Lounge',
        private: true,
        format: RoomFormat.CALL
      })
    );
    expect(mocks.addMember).not.toHaveBeenCalled();
  });

  it('omits the permission warning for a server manager', async () => {
    mocks.canManageServer = true;
    const { container, getByRole } = await render(CreateRoom, defaults);
    await fillNameAndSubmit(container);
    await expect.element(getByRole('dialog', { name: '#general is ready' })).toBeVisible();
    expect(container.textContent).not.toContain('Server admins');
  });

  it('warns only for another room in this group and still allows creation', async () => {
    const { container, getByRole } = await render(CreateRoom, defaults);
    const warning = 'Another room in this group has this name.';
    fillName(container, 'Other');
    expect(container.textContent).not.toContain(warning);
    fillName(container, 'STRASSE  chat');
    expect(container.textContent).toContain(warning);
    await getByRole('button', { name: 'Create room' }).click();
    expect(mocks.createRoom).toHaveBeenCalledOnce();
  });

  it('does not warn when the new room arrives before creation finishes', async () => {
    const ready = Promise.withResolvers<void>();
    let rooms = $state<{ id: string; name: string }[]>([]);
    mocks.visibleRooms = () => rooms;
    mocks.ensureRoomAvailable.mockReturnValueOnce(ready.promise);
    try {
      const { container, getByRole } = await render(CreateRoom, defaults);
      await fillNameAndSubmit(container);
      await vi.waitFor(() => expect(mocks.ensureRoomAvailable).toHaveBeenCalledWith('room-1'));
      rooms = [{ id: 'room-1', name: 'general' }];
      flushSync();
      expect(container.textContent).not.toContain('Another room in this group has this name.');
      ready.resolve();
      await expect.element(getByRole('dialog', { name: '#general is ready' })).toBeVisible();
    } finally {
      mocks.visibleRooms = () => [];
      ready.resolve();
    }
  });

  it('localises a duplicate open name on the field and clears it on edit', async () => {
    mocks.createRoom.mockRejectedValueOnce(new ConnectError('raw error', Code.AlreadyExists));
    const { container, getByRole } = await render(CreateRoom, defaults);
    await fillNameAndSubmit(container);
    await expect.element(getByRole('textbox')).toHaveAttribute('aria-invalid', 'true');
    expect(container.textContent).toContain('An open room with this name already exists.');
    expect(container.textContent).not.toContain('raw error');
    const submit = getByRole('button', { name: 'Create room' });
    await expect.element(submit).toBeDisabled();
    fillName(container, 'different');
    await expect.element(getByRole('textbox')).not.toHaveAttribute('aria-invalid');
    await expect.element(submit).toBeEnabled();
  });

  it('disables the room templates if the destination no longer allows creation', async () => {
    mocks.supportsPrivateRooms = true;
    mocks.supportsRoomFormats = true;
    const { getByRole, container } = await render(CreateRoom, { ...defaults, canCreate: false });
    fillName(container, 'Lounge');
    expect(container.textContent).toContain('You can no longer create rooms in this group.');
    await expect.element(getByRole('radio', { name: 'Chat room' })).toBeDisabled();
    await expect.element(getByRole('radio', { name: 'Voice room' })).toBeDisabled();
    await expect.element(getByRole('button', { name: 'Create room' })).toBeDisabled();
  });

  it('does not create another room if joining the new open room fails', async () => {
    mocks.joinRoom.mockRejectedValueOnce(new Error('Join failed'));
    const { container, getByRole } = await render(CreateRoom, { ...defaults });
    await fillNameAndSubmit(container);
    await expect
      .element(getByRole('alert'))
      .toMatchTextContent('This action is currently unavailable.');
    expect(container.textContent).not.toContain('Join failed');
    await getByRole('button', { name: 'Retry' }).click();
    await vi.waitFor(() => expect(container.textContent).toContain('is ready'));
    expect(mocks.createRoom).toHaveBeenCalledOnce();
    expect(mocks.joinRoom).toHaveBeenCalledTimes(2);
  });

  it('retries a failed room refresh without creating or joining the room again', async () => {
    mocks.ensureRoomAvailable.mockRejectedValueOnce(new Error('Conversation is unavailable'));
    const { getByRole, container } = await render(CreateRoom, { ...defaults });
    await fillNameAndSubmit(container);
    await expect
      .element(getByRole('alert'))
      .toMatchTextContent('Could not open the room. Try again.');
    expect(container.textContent).not.toContain('Conversation is unavailable');
    expect(mocks.onroomcreated).not.toHaveBeenCalled();
    await getByRole('button', { name: 'Retry' }).click();
    await vi.waitFor(() => expect(container.textContent).toContain('is ready'));
    expect(mocks.createRoom).toHaveBeenCalledOnce();
    expect(mocks.joinRoom).toHaveBeenCalledOnce();
    expect(mocks.ensureRoomAvailable).toHaveBeenCalledTimes(2);
  });

  it('keeps an idle room draft during a permission refresh', async () => {
    const onclose = vi.fn();
    const { container, getByRole } = await render(CreateRoom, { ...defaults, onclose });
    fillName(container, 'Keep me');
    await refreshRegisteredServerQueries('origin');
    await expect.element(getByRole('textbox')).toHaveValue('Keep me');
    expect(onclose).not.toHaveBeenCalled();
  });

  it('finishes creation when creator grants refresh permissions before the response', async () => {
    const pending = Promise.withResolvers<{ id: string }>();
    mocks.createRoom.mockReturnValueOnce(pending.promise);
    const onclose = vi.fn();
    const { container } = await render(CreateRoom, { ...defaults, onclose });
    await fillNameAndSubmit(container);
    expect(mocks.createRoom).toHaveBeenCalledOnce();
    await refreshRegisteredServerQueries('origin');
    pending.resolve({ id: 'room-1' });
    await vi.waitFor(() => expect(container.textContent).toContain('is ready'));
    expect(onclose).not.toHaveBeenCalled();
    expect(mocks.joinRoom).toHaveBeenCalledWith('room-1');
    expect(mocks.ensureRoomAvailable).toHaveBeenCalledWith('room-1');
  });

  it('keeps a deactivated invitee and reports the failure instead of opening the room', async () => {
    const { container, getByRole } = await render(CreateRoom, defaults);
    await fillNameAndSubmit(container);
    await getByRole('combobox').fill('sam');
    await getByRole('option').click();
    mocks.users.set('sam', { user: { deactivated: true } });
    const send = getByRole('button', { name: 'Send invitations and open room' });
    await send.click();
    await expect.element(getByRole('alert')).toMatchTextContent('sam');
    await expect.element(send).toBeEnabled();
    expect(mocks.invite).not.toHaveBeenCalled();
    expect(mocks.onroomcreated).not.toHaveBeenCalled();
  });

  it('keeps only failed invitations for retry and opens once', async () => {
    const { container, getByRole } = await render(CreateRoom, defaults);
    await fillNameAndSubmit(container);
    for (const name of ['sam', 'lee']) {
      await getByRole('combobox').fill(name);
      await getByRole('option', { name: new RegExp(name) }).click();
    }
    mocks.invite.mockResolvedValueOnce({}).mockRejectedValueOnce(new Error());
    const send = getByRole('button', { name: 'Send invitations and open room' });
    await send.click();
    await expect.element(getByRole('alert')).toMatchTextContent('lee');
    expect(mocks.onroomcreated).not.toHaveBeenCalled();
    await send.click();
    await vi.waitFor(() => expect(mocks.onroomcreated).toHaveBeenCalledOnce());
    expect(mocks.invite.mock.calls).toEqual([
      ['room-1', 'sam'],
      ['room-1', 'lee'],
      ['room-1', 'lee']
    ]);
    expect(mocks.createRoom).toHaveBeenCalledOnce();
  });

  it('clears private invitees on a refresh and discards the result on a full reset', async () => {
    const onclose = vi.fn();
    const { container, getByRole } = await render(CreateRoom, { ...defaults, onclose });
    await fillNameAndSubmit(container);
    await getByRole('combobox').fill('sam');
    await getByRole('option', { name: /sam/ }).click();
    await expect
      .element(getByRole('button', { name: 'Send invitations and open room' }))
      .toBeVisible();
    await refreshRegisteredServerQueries('origin');
    await expect.element(getByRole('button', { name: 'Open room', exact: true })).toBeVisible();
    expect(onclose).not.toHaveBeenCalled();
    removeRegisteredServerQueries('origin');
    expect(onclose).toHaveBeenCalledOnce();
    expect(mocks.invite).not.toHaveBeenCalled();
    expect(mocks.onroomcreated).not.toHaveBeenCalled();
  });

  it('discards the success step on access loss without navigating', async () => {
    const onclose = vi.fn();
    const { container, getByRole } = await render(CreateRoom, { ...defaults, onclose });
    await fillNameAndSubmit(container);
    await expect.element(getByRole('combobox')).toBeVisible();
    mocks.accessLost.mock.calls[0][0]({ roomId: 'room-1', removed: true, messagesOnly: false });
    expect(onclose).toHaveBeenCalledOnce();
    expect(mocks.onroomcreated).not.toHaveBeenCalled();
  });

  it('dismisses the submitted form on a reset and ignores a late create response', async () => {
    const pending = Promise.withResolvers<{ id: string }>();
    mocks.createRoom.mockReturnValueOnce(pending.promise);
    const onclose = vi.fn();
    const { container } = await render(CreateRoom, { ...defaults, onclose });
    await fillNameAndSubmit(container);
    expect(mocks.createRoom).toHaveBeenCalledOnce();
    removeRegisteredServerQueries('origin');
    expect(onclose).toHaveBeenCalledOnce();
    pending.resolve({ id: 'room-1' });
    await pending.promise;
    expect(mocks.joinRoom).not.toHaveBeenCalled();
    expect(mocks.onroomcreated).not.toHaveBeenCalled();
  });

  it('does not present a discarded mutation as a failed create that can be retried', async () => {
    mocks.createRoom.mockRejectedValueOnce(new StaleResponseError(true));
    const onclose = vi.fn();
    const { container } = await render(CreateRoom, { ...defaults, onclose });
    await fillNameAndSubmit(container);
    await vi.waitFor(() => expect(onclose).toHaveBeenCalledOnce());
    expect(container.textContent).not.toContain('Response discarded');
    expect(container.querySelector('[role="alert"]')).toBeNull();
  });

  it('does not publish a completed room after its server scope is replaced', async () => {
    const joining = Promise.withResolvers<void>();
    mocks.joinRoom.mockReturnValueOnce(joining.promise);
    const { container } = await render(CreateRoom, { ...defaults });
    await fillNameAndSubmit(container);
    await vi.waitFor(() => expect(mocks.joinRoom).toHaveBeenCalledWith('room-1'));
    mocks.scopeCurrent = false;
    joining.resolve();
    await joining.promise;
    expect(mocks.ensureRoomAvailable).not.toHaveBeenCalled();
    expect(mocks.onroomcreated).not.toHaveBeenCalled();
  });
});

describe('CreateConversation', () => {
  it('keeps selected people in an idle conversation during a permission refresh', async () => {
    mocks.supportsPrivateRooms = true;
    const onclose = vi.fn();
    const { getByRole } = await render(CreateConversation, {
      onclose,
      onroomcreated: mocks.onroomcreated
    });
    await getByRole('combobox').fill('sam');
    await getByRole('option').click();
    await refreshRegisteredServerQueries('origin');
    expect(onclose).not.toHaveBeenCalled();
    await getByRole('button', { name: 'Start conversation' }).click();
    await vi.waitFor(() =>
      expect(mocks.addMember).toHaveBeenCalledWith(expect.objectContaining({ userId: 'sam' }))
    );
  });

  it('still dismisses a pending conversation when permissions refresh', async () => {
    mocks.supportsPrivateRooms = true;
    const pending = Promise.withResolvers<{ id: string }>();
    mocks.createRoom.mockReturnValueOnce(pending.promise);
    const onclose = vi.fn();
    const { getByRole } = await render(CreateConversation, {
      onclose,
      onroomcreated: mocks.onroomcreated
    });
    await getByRole('combobox', { name: 'Add people' }).fill('bob');
    await getByRole('option').click();
    await getByRole('button', { name: 'Start conversation' }).click();
    expect(mocks.createRoom).toHaveBeenCalledOnce();
    await refreshRegisteredServerQueries('origin');
    expect(onclose).toHaveBeenCalledOnce();
    pending.resolve({ id: 'room-1' });
    await pending.promise;
    expect(mocks.ensureRoomAvailable).not.toHaveBeenCalled();
    expect(mocks.addMember).not.toHaveBeenCalled();
    expect(mocks.onroomcreated).not.toHaveBeenCalled();
  });

  it('creates a conversation without a group, a name, or a private option', async () => {
    mocks.supportsPrivateRooms = true;
    const { container } = await render(CreateConversation, { onroomcreated: mocks.onroomcreated });
    expect(container.textContent).toContain('New group conversation');
    expect(container.querySelector('#create-room-people')).not.toBeNull();
    expect(container.querySelector('#room-group')).toBeNull();
    expect(container.querySelector('input[type="radio"]')).toBeNull();
    expect(container.querySelector('#room-name')).toBeNull();

    expect(container.querySelector('#room-access')).toBeNull();

    const submit = q(container, 'button[type="submit"]') as HTMLButtonElement;
    expect(submit.disabled).toBe(false);
    submit.click();

    await vi.waitFor(() => expect(mocks.onroomcreated).toHaveBeenCalledWith('room-1'));
    expect(mocks.createRoom).toHaveBeenCalledWith(
      expect.objectContaining({ name: '', private: true })
    );
    expect(mocks.createRoom.mock.calls[0][0].groupId).toBeUndefined();
    expect(mocks.addMember).not.toHaveBeenCalled();
    expect(mocks.joinRoom).not.toHaveBeenCalled();
  });

  it('does not offer a conversation on a server without private rooms', async () => {
    const { container } = await render(CreateConversation, { onroomcreated: mocks.onroomcreated });
    expect((q(container, 'button[type="submit"]') as HTMLButtonElement).disabled).toBe(true);
  });

  it('waits for the directory and stops a series of adds if the session changes', async () => {
    mocks.supportsPrivateRooms = true;
    const directory = Promise.withResolvers<void>();
    const adding = Promise.withResolvers<void>();
    mocks.ensureRoomAvailable.mockReturnValueOnce(directory.promise);
    mocks.addMember.mockReturnValueOnce(adding.promise);
    const { getByRole } = await render(CreateConversation, { onroomcreated: mocks.onroomcreated });
    for (const name of ['bob', 'steffi']) {
      await getByRole('combobox', { name: 'Add people' }).fill(name);
      await getByRole('option').click();
    }
    await getByRole('button', { name: 'Start conversation' }).click();
    await vi.waitFor(() => expect(mocks.ensureRoomAvailable).toHaveBeenCalledWith('room-1'));
    expect(mocks.addMember).not.toHaveBeenCalled();
    expect(mocks.onroomcreated).not.toHaveBeenCalled();
    directory.resolve();
    await vi.waitFor(() => expect(mocks.addMember).toHaveBeenCalledOnce());
    mocks.scopeCurrent = false;
    adding.resolve();
    await adding.promise;
    expect(mocks.addMember).toHaveBeenCalledOnce();
    expect(mocks.onroomcreated).not.toHaveBeenCalled();
  });

  it('retries only failed adds in the same private conversation', async () => {
    mocks.supportsPrivateRooms = true;
    mocks.addMember
      .mockResolvedValueOnce({})
      .mockRejectedValueOnce(new Error('Unavailable'))
      .mockResolvedValueOnce({});
    const { getByRole, container } = await render(CreateConversation, {
      onroomcreated: mocks.onroomcreated
    });
    for (const name of ['bob', 'steffi']) {
      await getByRole('combobox', { name: 'Add people' }).fill(name);
      await getByRole('listbox').getByRole('option').click();
    }
    await expect
      .element(getByRole('combobox', { name: 'Add people' }))
      .toHaveAttribute('placeholder', 'Find more people…');
    await getByRole('button', { name: 'Start conversation' }).click();
    await vi.waitFor(() => expect(container.textContent).toContain('Could not add steffi'));
    expect(container.textContent).toContain('Conversation started');
    expect(container.textContent).not.toContain('Room created');
    expect(container.textContent).not.toContain('Unavailable');
    await expect.element(getByRole('button', { name: 'Open conversation' })).toBeEnabled();
    expect(mocks.onroomcreated).not.toHaveBeenCalled();
    await getByRole('button', { name: 'Try again' }).click();
    await vi.waitFor(() => expect(mocks.onroomcreated).toHaveBeenCalledWith('room-1'));
    expect(mocks.createRoom).toHaveBeenCalledOnce();
    expect(mocks.joinRoom).not.toHaveBeenCalled();
    expect(mocks.addMember.mock.calls).toEqual([
      [{ roomId: 'room-1', userId: 'bob', includeHistory: false }],
      [{ roomId: 'room-1', userId: 'steffi', includeHistory: false }],
      [{ roomId: 'room-1', userId: 'steffi', includeHistory: false }]
    ]);
  });

  it('lets the sender skip a failed add when retrying the others', async () => {
    mocks.supportsPrivateRooms = true;
    mocks.addMember
      .mockRejectedValueOnce(new Error('first'))
      .mockRejectedValueOnce(new Error('second'));
    const { getByRole, getByText } = await render(CreateConversation, {
      onroomcreated: mocks.onroomcreated
    });
    for (const name of ['bob', 'steffi']) {
      await getByRole('combobox', { name: 'Add people' }).fill(name);
      await getByRole('option').click();
    }
    await getByRole('button', { name: 'Start conversation' }).click();
    const bob = getByRole('checkbox', { name: /Could not add bob/ });
    const steffi = getByRole('checkbox', { name: /Could not add steffi/ });
    await expect.element(bob).toBeChecked();
    await getByText(/Could not add bob/).click();
    await getByText(/Could not add steffi/).click();
    await expect.element(steffi).not.toBeChecked();
    await expect.element(getByRole('button', { name: 'Try again' })).toBeDisabled();
    await expect.element(getByRole('button', { name: 'Open conversation' })).toBeEnabled();
    await getByText(/Could not add bob/).click();
    await getByRole('button', { name: 'Try again' }).click();
    await vi.waitFor(() => expect(mocks.onroomcreated).toHaveBeenCalledWith('room-1'));
    expect(mocks.createRoom).toHaveBeenCalledOnce();
    expect(mocks.addMember.mock.calls).toEqual([
      [{ roomId: 'room-1', userId: 'bob', includeHistory: false }],
      [{ roomId: 'room-1', userId: 'steffi', includeHistory: false }],
      [{ roomId: 'room-1', userId: 'bob', includeHistory: false }]
    ]);
  });

  it('keeps the DM partner and adds one more person to a separate private conversation', async () => {
    mocks.supportsPrivateRooms = true;
    mocks.supportsRoomFormats = true;
    const { getByRole, container } = await render(CreateConversation, {
      dmPartner: { id: 'bob', displayName: 'Bob', login: 'bob' },
      onroomcreated: mocks.onroomcreated
    });
    expect(container.textContent).toContain('Bob');
    expect(container.querySelector('input[type=radio]')).toBeNull();
    await expect.element(getByRole('button', { name: 'Start conversation' })).toBeDisabled();
    await getByRole('combobox', { name: 'Add people' }).fill('jill');
    await getByRole('option').click();
    await getByRole('button', { name: 'Start conversation' }).click();
    await vi.waitFor(() => expect(mocks.onroomcreated).toHaveBeenCalledWith('room-1'));
    expect(mocks.createRoom).toHaveBeenCalledWith(
      expect.objectContaining({ private: true, name: '' })
    );
    expect(mocks.addMember.mock.calls).toEqual([
      [{ roomId: 'room-1', userId: 'bob', includeHistory: false }],
      [{ roomId: 'room-1', userId: 'jill', includeHistory: false }]
    ]);
  });

  it('disables conversation creation without DM permission', async () => {
    mocks.supportsPrivateRooms = true;
    mocks.canStartDMs = false;
    const { getByRole } = await render(CreateConversation);
    await expect.element(getByRole('button', { name: 'Start conversation' })).toBeDisabled();
  });
});
