import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushSync } from 'svelte';
import { render } from 'vitest-browser-svelte';
import { q } from '$lib/test-utils';
import { RoomThreadingMode } from '@chatto/client/util/roomThreading';

const { mocks } = vi.hoisted(() => ({
  mocks: {
    createRoom: vi.fn(),
    joinRoom: vi.fn(),
    onroomcreated: vi.fn(),
    scopeCurrent: true,
    supportsPrivateRooms: false
  }
}));

vi.mock('$lib/state/server/scope.svelte', () => ({
  useServerScope: () => ({
    serverId: 'origin',
    store: {
      get serverInfo() {
        return { supportsPrivateRooms: mocks.supportsPrivateRooms };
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
    joinRoom: mocks.joinRoom
  })
}));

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

beforeEach(() => {
  vi.clearAllMocks();
  mocks.scopeCurrent = true;
  mocks.supportsPrivateRooms = false;
  mocks.createRoom.mockResolvedValue({ id: 'room-1', name: 'general', description: '' });
  mocks.joinRoom.mockResolvedValue({ id: 'room-1', name: 'general', description: '' });
});

describe('CreateRoom', () => {
  it('uses the standard modal form actions', async () => {
    const onclose = vi.fn();
    const { container, getByRole } = render(CreateRoom, {
      groupId: 'group-1',
      onclose,
      onroomcreated: mocks.onroomcreated
    });

    await expect.element(getByRole('dialog', { name: 'Create room' })).toBeInTheDocument();
    await expect.element(getByRole('button', { name: 'Cancel' })).toBeInTheDocument();
    const form = q(container, 'form') as HTMLFormElement;
    const submit = q(container, 'button[type="submit"]');
    expect(submit).toHaveTextContent('Create and configure');
    expect(submit).toHaveAttribute('form', form.id);
    expect(container.querySelector('#room-description')).toBeNull();
    expect(container.querySelector('#room-universal')).toBeNull();
    expect(container.querySelector('#room-private')).toBeNull();
    expect(container.querySelector('[role="radiogroup"]')).toBeNull();

    await getByRole('button', { name: 'Cancel' }).click();
    await vi.waitFor(() => expect(onclose).toHaveBeenCalled());
  });

  it('creates a normal room through ConnectRPC and joins it', async () => {
    const { container } = render(CreateRoom, {
      groupId: 'group-1',
      onroomcreated: mocks.onroomcreated
    });

    await fillNameAndSubmit(container);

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
    const { container } = render(CreateRoom, {
      groupId: 'group-1',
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
      onroomcreated: mocks.onroomcreated
    });
    const submit = q(container, 'button[type="submit"]') as HTMLButtonElement;
    expect(submit.disabled).toBe(true);

    (q(container, '#room-private') as HTMLInputElement).click();
    flushSync();
    expect(submit.disabled).toBe(false);
    submit.click();

    await vi.waitFor(() => expect(mocks.onroomcreated).toHaveBeenCalledWith('room-1'));
    expect(mocks.createRoom).toHaveBeenCalledWith(
      expect.objectContaining({ name: '', private: true })
    );
    expect(mocks.joinRoom).not.toHaveBeenCalled();
  });

  it('creates a conversation without a group, a name, or a private option', async () => {
    mocks.supportsPrivateRooms = true;
    const { container } = render(CreateRoom, { onroomcreated: mocks.onroomcreated });
    expect(container.textContent).toContain('New conversation');
    expect(container.querySelector('#room-name')).toBeNull();
    expect(container.textContent).not.toContain('Create and configure');
    expect(container.querySelector('#room-private')).toBeNull();

    const submit = q(container, 'button[type="submit"]') as HTMLButtonElement;
    expect(submit.disabled).toBe(false);
    submit.click();

    await vi.waitFor(() => expect(mocks.onroomcreated).toHaveBeenCalledWith('room-1'));
    expect(mocks.createRoom).toHaveBeenCalledWith(
      expect.objectContaining({ name: '', groupId: undefined, private: true })
    );
    expect(mocks.joinRoom).not.toHaveBeenCalled();
  });

  it('does not offer a conversation on a server without private rooms', () => {
    const { container } = render(CreateRoom, { onroomcreated: mocks.onroomcreated });
    expect((q(container, 'button[type="submit"]') as HTMLButtonElement).disabled).toBe(true);
  });

  it.each([
    ['an invisible-only name', '\u200d\u2060', 'Room name is required'],
    ['a name containing a line separator', 'Team\u2028chat', 'control characters'],
    ['a name longer than 30 code points', '𐐀'.repeat(31), '30 characters']
  ])('rejects %s locally', async (_description, name, errorText) => {
    const { container } = render(CreateRoom, {
      groupId: 'group-1',
      onroomcreated: mocks.onroomcreated
    });

    fillName(container, name);
    const submit = q(container, 'button[type="submit"]') as HTMLButtonElement;

    expect(submit.disabled).toBe(true);
    expect(container.textContent).toContain(errorText);
    expect(mocks.createRoom).not.toHaveBeenCalled();
  });

  it('does not publish a completed room after its server scope is replaced', async () => {
    let finishJoining: (() => void) | undefined;
    mocks.joinRoom.mockImplementation(
      () =>
        new Promise((resolve) => {
          finishJoining = () => resolve({ id: 'room-1', name: 'general', description: '' });
        })
    );
    const { container } = render(CreateRoom, {
      groupId: 'group-1',
      onroomcreated: mocks.onroomcreated
    });

    await fillNameAndSubmit(container);
    await vi.waitFor(() => expect(mocks.joinRoom).toHaveBeenCalledWith('room-1'));

    mocks.scopeCurrent = false;
    finishJoining?.();

    await vi.waitFor(() => {
      expect((q(container, 'button[type="submit"]') as HTMLButtonElement).disabled).toBe(false);
    });
    expect(mocks.onroomcreated).not.toHaveBeenCalled();
  });
});
