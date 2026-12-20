import { beforeEach, describe, expect, it, vi } from 'vitest';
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
    canStartDMs: true,
    listUsers: vi.fn(),
    addMember: vi.fn(),
    ensureRoomAvailable: vi.fn(),
    supportsRoomFormats: false,
    supportsPrivateRooms: false
  }
}));

vi.mock('$lib/state/server/scope.svelte', () => ({
  useServerScope: () => ({
    serverId: 'origin',
    store: {
      permissions: { canStartDMs: mocks.canStartDMs },
      projectionViewerId: 'viewer',
      projection: { users: new Map() },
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
  createMemberDirectoryAPI: () => ({ listUsers: mocks.listUsers })
}));
const groups = [
  { id: 'group-1', name: 'Lobby' },
  { id: 'group-2', name: 'Community' }
];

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
  toast.clear();
  mocks.scopeCurrent = true;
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
    const { container, getByRole } = render(CreateRoom, {
      groupId: 'group-1',
      groups,
      onclose,
      onroomcreated: mocks.onroomcreated
    });

    await expect.element(getByRole('dialog', { name: 'New room' })).toBeInTheDocument();
    await expect.element(getByRole('button', { name: 'Cancel' })).toBeInTheDocument();
    const form = q(container, 'form') as HTMLFormElement;
    const submit = q(container, 'button[type="submit"]');
    expect(submit).toHaveTextContent('Create room');
    expect(submit).toHaveAttribute('form', form.id);
    expect(container.querySelector('#room-description')).toBeNull();
    expect(container.querySelector('#room-universal')).toBeNull();
    expect(container.querySelector('#room-access')).toBeNull();
    await expect.element(getByRole('radio', { name: 'Chat room' })).toBeChecked();
    await expect.element(getByRole('radio', { name: 'Voice room' })).toBeDisabled();
    await expect
      .element(getByRole('radio', { name: 'Chat room' }))
      .toHaveAccessibleDescription('A chat for your team or a topic.');
    await expect
      .element(getByRole('radio', { name: 'Voice room' }))
      .toHaveAccessibleDescription('This server does not support voice rooms.');
    expect(container.querySelectorAll('input[type="radio"]')).toHaveLength(2);
    expect(container.querySelector('#create-room-people')).toBeNull();

    await getByRole('button', { name: 'Cancel' }).click();
    await vi.waitFor(() => expect(onclose).toHaveBeenCalled());
  });

  it('creates a normal room after changing groups and joins it', async () => {
    const { container, getByRole } = render(CreateRoom, {
      groupId: 'group-1',
      groups,
      onroomcreated: mocks.onroomcreated
    });

    await getByRole('combobox', { name: 'Room group' }).selectOptions('group-2');
    await fillNameAndSubmit(container);

    await vi.waitFor(() => {
      expect(mocks.onroomcreated).toHaveBeenCalledWith('room-1');
    });
    expect(mocks.createRoom).toHaveBeenCalledWith({
      name: 'general',
      description: null,
      groupId: 'group-2',
      universal: false,
      private: false,
      threadingMode: RoomThreadingMode.ENABLED
    });
    expect(mocks.joinRoom).toHaveBeenCalledWith('room-1');
  });

  it('accepts spaces, punctuation, emoji, and normalizes Unicode before creation', async () => {
    const { container } = render(CreateRoom, {
      groupId: 'group-1',
      groups,
      onroomcreated: mocks.onroomcreated
    });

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
    const { container } = render(CreateRoom, {
      groupId: 'group-1',
      groups,
      onroomcreated: mocks.onroomcreated
    });
    const submit = q(container, 'button[type="submit"]') as HTMLButtonElement;
    expect(submit.disabled).toBe(true);

    const access = q(container, '#room-access') as HTMLSelectElement;
    expect(container.textContent).not.toContain('A private room stays private');
    access.value = 'private';
    access.dispatchEvent(new Event('change', { bubbles: true }));
    flushSync();
    expect(submit.disabled).toBe(false);
    expect(q(container, '#room-name')).toHaveAccessibleName('Room Name (optional)');
    expect(access).toHaveAccessibleDescription('A private room stays private for its lifetime.');
    submit.click();

    await vi.waitFor(() => expect(mocks.onroomcreated).toHaveBeenCalledWith('room-1'));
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
    const { container } = render(CreateRoom, {
      groupId: 'group-1',
      groups,
      onroomcreated: mocks.onroomcreated
    });

    fillName(container, name);
    const submit = q(container, 'button[type="submit"]') as HTMLButtonElement;

    expect(submit.disabled).toBe(true);
    expect(container.textContent).toContain(errorText);
    expect(mocks.createRoom).not.toHaveBeenCalled();
  });

  it('keeps the name, access and selected group when switching to voice', async () => {
    mocks.supportsPrivateRooms = true;
    mocks.supportsRoomFormats = true;
    const { getByRole, container } = render(CreateRoom, {
      groupId: 'group-1',
      groups,
      onroomcreated: mocks.onroomcreated
    });
    expect(container.querySelectorAll('input[type="radio"]')).toHaveLength(2);
    expect(container.querySelector('#create-room-people')).toBeNull();
    fillName(container, 'Lounge');
    await getByRole('combobox', { name: 'Room group' }).selectOptions('group-2');
    await getByRole('combobox', { name: 'Access' }).selectOptions('private');
    await getByRole('radio', { name: 'Voice room' }).click();
    expect(container.querySelector('#create-room-people')).toBeNull();
    await getByRole('button', { name: 'Create room' }).click();
    await vi.waitFor(() => expect(mocks.onroomcreated).toHaveBeenCalledWith('room-1'));
    expect(mocks.createRoom).toHaveBeenCalledWith(
      expect.objectContaining({
        groupId: 'group-2',
        name: 'Lounge',
        private: true,
        format: RoomFormat.CALL
      })
    );
    expect(mocks.addMember).not.toHaveBeenCalled();
  });

  it('disables the room templates if the destination no longer allows creation', async () => {
    mocks.supportsPrivateRooms = true;
    mocks.supportsRoomFormats = true;
    const { getByRole, container } = render(CreateRoom, { groupId: 'group-1', groups: [] });
    fillName(container, 'Lounge');
    await expect.element(getByRole('radio', { name: 'Chat room' })).toBeDisabled();
    await expect.element(getByRole('radio', { name: 'Voice room' })).toBeDisabled();
    await expect.element(getByRole('button', { name: 'Create room' })).toBeDisabled();
  });

  it('does not create another room if joining the new public room fails', async () => {
    mocks.joinRoom.mockRejectedValueOnce(new Error('Join failed'));
    const { container, getByRole } = render(CreateRoom, {
      groups,
      groupId: 'group-1',
      onroomcreated: mocks.onroomcreated
    });
    await fillNameAndSubmit(container);
    await expect
      .element(getByRole('alert'))
      .toHaveTextContent('This action is currently unavailable.');
    expect(container.textContent).not.toContain('Join failed');
    await getByRole('button', { name: 'Try Again' }).click();
    await vi.waitFor(() => expect(mocks.onroomcreated).toHaveBeenCalledWith('room-1'));
    expect(mocks.createRoom).toHaveBeenCalledOnce();
    expect(mocks.joinRoom).toHaveBeenCalledTimes(2);
  });

  it('retries a failed room refresh without creating or joining the room again', async () => {
    mocks.ensureRoomAvailable.mockRejectedValueOnce(new Error('Conversation is unavailable'));
    const { getByRole, container } = render(CreateRoom, {
      groups,
      groupId: 'group-1',
      onroomcreated: mocks.onroomcreated
    });
    await fillNameAndSubmit(container);
    await expect
      .element(getByRole('alert'))
      .toHaveTextContent('Could not open the room. Try again.');
    expect(container.textContent).not.toContain('Conversation is unavailable');
    expect(mocks.onroomcreated).not.toHaveBeenCalled();
    await getByRole('button', { name: 'Try Again' }).click();
    await vi.waitFor(() => expect(mocks.onroomcreated).toHaveBeenCalledWith('room-1'));
    expect(mocks.createRoom).toHaveBeenCalledOnce();
    expect(mocks.joinRoom).toHaveBeenCalledOnce();
    expect(mocks.ensureRoomAvailable).toHaveBeenCalledTimes(2);
  });

  it('finishes creation when creator grants refresh permissions before the response', async () => {
    const pending = Promise.withResolvers<{ id: string }>();
    mocks.createRoom.mockReturnValueOnce(pending.promise);
    const onclose = vi.fn();
    const { container } = render(CreateRoom, {
      groups,
      groupId: 'group-1',
      onclose,
      onroomcreated: mocks.onroomcreated
    });
    await fillNameAndSubmit(container);
    expect(mocks.createRoom).toHaveBeenCalledOnce();
    await refreshRegisteredServerQueries('origin');
    pending.resolve({ id: 'room-1' });
    await vi.waitFor(() => expect(mocks.onroomcreated).toHaveBeenCalledWith('room-1'));
    expect(onclose).not.toHaveBeenCalled();
    expect(mocks.joinRoom).toHaveBeenCalledWith('room-1');
    expect(mocks.ensureRoomAvailable).toHaveBeenCalledWith('room-1');
  });

  it('dismisses the submitted form on a reset and ignores a late create response', async () => {
    const pending = Promise.withResolvers<{ id: string }>();
    mocks.createRoom.mockReturnValueOnce(pending.promise);
    const onclose = vi.fn();
    const { container } = render(CreateRoom, {
      groups,
      groupId: 'group-1',
      onclose,
      onroomcreated: mocks.onroomcreated
    });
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
    const { container } = render(CreateRoom, { groups, groupId: 'group-1', onclose });
    await fillNameAndSubmit(container);
    await vi.waitFor(() => expect(onclose).toHaveBeenCalledOnce());
    expect(container.textContent).not.toContain('Response discarded');
    expect(container.querySelector('[role="alert"]')).toBeNull();
  });

  it('does not publish a completed room after its server scope is replaced', async () => {
    const joining = Promise.withResolvers<void>();
    mocks.joinRoom.mockReturnValueOnce(joining.promise);
    const { container } = render(CreateRoom, {
      groupId: 'group-1',
      groups,
      onroomcreated: mocks.onroomcreated
    });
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
  it('still dismisses a pending conversation when permissions refresh', async () => {
    mocks.supportsPrivateRooms = true;
    const pending = Promise.withResolvers<{ id: string }>();
    mocks.createRoom.mockReturnValueOnce(pending.promise);
    const onclose = vi.fn();
    const { getByRole } = render(CreateConversation, {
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
    const { container } = render(CreateConversation, { onroomcreated: mocks.onroomcreated });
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

  it('does not offer a conversation on a server without private rooms', () => {
    const { container } = render(CreateConversation, { onroomcreated: mocks.onroomcreated });
    expect((q(container, 'button[type="submit"]') as HTMLButtonElement).disabled).toBe(true);
  });

  it('waits for the directory and stops a series of adds if the session changes', async () => {
    mocks.supportsPrivateRooms = true;
    const directory = Promise.withResolvers<void>();
    const adding = Promise.withResolvers<void>();
    mocks.ensureRoomAvailable.mockReturnValueOnce(directory.promise);
    mocks.addMember.mockReturnValueOnce(adding.promise);
    const { getByRole } = render(CreateConversation, { onroomcreated: mocks.onroomcreated });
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
    const { getByRole, container } = render(CreateConversation, {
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
    await getByRole('button', { name: 'Try Again' }).click();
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
    const { getByRole, getByText } = render(CreateConversation, {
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
    await expect.element(getByRole('button', { name: 'Try Again' })).toBeDisabled();
    await expect.element(getByRole('button', { name: 'Open conversation' })).toBeEnabled();
    await getByText(/Could not add bob/).click();
    await getByRole('button', { name: 'Try Again' }).click();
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
    const { getByRole, container } = render(CreateConversation, {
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
    const { getByRole } = render(CreateConversation);
    await expect.element(getByRole('button', { name: 'Start conversation' })).toBeDisabled();
  });
});
