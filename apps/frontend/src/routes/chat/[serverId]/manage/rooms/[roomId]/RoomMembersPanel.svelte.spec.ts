import { beforeAll } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';

// Standalone management components do not run the route catalog loader.
beforeAll(() => loadLocaleMessages('en-GB'));

import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { RealtimeProjectionUpdate } from '@chatto/client/realtime/eventBus';
import {
  ListRoomsResponse,
  RoomViewerState,
  RoomWithViewerState
} from '@chatto/api-types/api/v1/room_directory_pb';
import { Room } from '@chatto/api-types/api/v1/rooms_pb';
import { RealtimeResourceUpdate } from '@chatto/client/api/realtimeResources';
import { UserAccountDeletedEvent } from '@chatto/api-types/realtime/v1/events_pb';
import { RealtimeEvent as PublicRealtimeEvent } from '@chatto/api-types/realtime/v1/realtime_pb';
import { Code, ConnectError } from '@connectrpc/connect';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushSync } from 'svelte';
import { render } from 'vitest-browser-svelte';
import type {
  DirectoryMember,
  MemberDirectoryAPI,
  MemberDirectoryPage
} from '@chatto/client/api/memberDirectory';

import type { RoomCommandAPI } from '@chatto/client/api/rooms';
import { queryClient } from '$lib/query/client';
import { removeRegisteredAdminQueries } from '$lib/query/cacheRegistry';
import { accountNameToken } from '@chatto/client/timeline/accountName';
import RoomMembersPanel from './RoomMembersPanel.svelte';

const mocks = vi.hoisted(() => ({
  toastSuccess: vi.fn(),
  toastError: vi.fn(),
  projectionHandler: null as ((event: RealtimeProjectionUpdate) => void) | null,
  directoryAPI: null as MemberDirectoryAPI | null,
  commandAPI: null as RoomCommandAPI | null,
  serverId: 'server-1',
  queryScope: 'session-1',
  scopeCurrent: true,
  canViewAccounts: true,
  canShareHistory: false
}));

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveBotOwnerUserId: (_userId: string, fallback: string | null) => fallback,
  getLiveBio: () => null,
  getLiveTimezone: () => null,
  getLiveAvatarUrl: (_userId: string, fallback: string | null) => fallback,
  getLiveAvatarUrlLarge: (_userId: string, fallback: string | null) => fallback,
  isCustomStatusActive: (status: unknown) => !!status,
  getLiveCustomStatus: (_userId: string, fallback: unknown) => fallback
}));

vi.mock('$lib/state/servers/scope.svelte', () => ({
  hasServerScope: () => true,
  useServerScope: () => ({
    store: {
      projection: { users: { get: () => undefined } },
      accountId: 'viewer',
      serverInfo: { supportsPrivateRoomHistory: true },
      roomList: { rooms: [{ id: 'room-1', viewerCanShareHistory: mocks.canShareHistory }] },
      permissions: {
        canAdminViewUsers: mocks.canViewAccounts,
        canManageBots: mocks.canViewAccounts,
        canAdminManageAccounts: false
      }
    },
    get serverId() {
      return mocks.serverId;
    },
    get connection() {
      return {
        queryScope: mocks.queryScope,
        getAPI: (factory: (config: never) => unknown) => factory({} as never)
      };
    },
    isCurrent: () => mocks.scopeCurrent
  })
}));

vi.mock('@chatto/client/api/memberDirectory', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@chatto/client/api/memberDirectory')>();
  return { ...actual, createMemberDirectoryAPI: () => mocks.directoryAPI };
});

vi.mock('@chatto/client/api/rooms', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@chatto/client/api/rooms')>();
  return { ...actual, createRoomCommandAPI: () => mocks.commandAPI };
});

vi.mock('$lib/ui/toast', () => ({
  toast: {
    success: mocks.toastSuccess,
    error: mocks.toastError
  }
}));

vi.mock('$lib/ui/ConfirmDialog.svelte', async () => ({
  default: (await import('./RoomMembersConfirmDialogMock.svelte')).default
}));

vi.mock('$lib/hooks', () => ({
  useProjectionEvent: (handler: (event: RealtimeProjectionUpdate) => void) => {
    mocks.projectionHandler = handler;
  }
}));

function member(id: string, displayName = id.toUpperCase()): DirectoryMember {
  return {
    id,
    login: id,
    displayName,
    deleted: false,
    avatarUrl: null,
    presenceStatus: PresenceStatus.OFFLINE,
    customStatus: null,
    roles: ['everyone'],
    createdAt: null
  };
}

function page(members: DirectoryMember[]): MemberDirectoryPage {
  return { members, totalCount: members.length, hasMore: false };
}

function setup(
  overrides: {
    members?: DirectoryMember[];
    directoryUsers?: DirectoryMember[];
    existingSearchMembers?: DirectoryMember[];
    addError?: Error;
    removeError?: Error;
  } = {}
) {
  let current = overrides.members ?? [member('alice', 'Alice')];
  const listRoomMembers = vi.fn().mockImplementation(() => Promise.resolve(page(current)));
  const listUsers = vi.fn().mockResolvedValue(page(overrides.directoryUsers ?? []));
  const batchGetRoomMembers = vi.fn().mockResolvedValue(overrides.existingSearchMembers ?? []);
  const addMember = vi.fn().mockImplementation(async ({ userId }: { userId: string }) => {
    if (overrides.addError) throw overrides.addError;
    const added = (overrides.directoryUsers ?? []).find((user) => user.id === userId) ?? null;
    if (added) current = [...current, added];
    return added;
  });
  const removeMember = vi.fn().mockImplementation(async ({ userId }: { userId: string }) => {
    if (overrides.removeError) throw overrides.removeError;
    current = current.filter((candidate) => candidate.id !== userId);
    return true;
  });
  const directory = {
    listRoomMembers,
    listUsers,
    batchGetRoomMembers,
    getUser: vi.fn(),
    getUserByLogin: vi.fn(),
    batchGetUsers: vi.fn(),
    getRoomMember: vi.fn()
  } as unknown as MemberDirectoryAPI;
  const commands = { addMember, removeMember } as unknown as RoomCommandAPI;
  mocks.directoryAPI = directory;
  mocks.commandAPI = commands;
  return { listRoomMembers, listUsers, batchGetRoomMembers, addMember, removeMember };
}

async function renderPanel(
  overrides: Partial<{
    serverId: string;
    roomId: string;
    isUniversal: boolean;
    memberNames: boolean;
    isPrivate: boolean;
    archived: boolean;
    canManageMembers: boolean;
  }> = {}
) {
  mocks.serverId = overrides.serverId ?? 'server-1';
  return render(RoomMembersPanel, {
    props: {
      roomId: overrides.roomId ?? 'room-1',
      roomName: overrides.memberNames ? 'Alice, Bob' : 'general',
      memberNames: overrides.memberNames,
      isConversation: overrides.memberNames,
      isUniversal: overrides.isUniversal ?? false,
      isPrivate: overrides.isPrivate ?? false,
      archived: overrides.archived ?? false,
      canManageMembers: overrides.canManageMembers ?? true
    }
  });
}

async function settle(): Promise<void> {
  await vi.waitFor(() => {
    expect(queryClient.isFetching()).toBe(0);
    expect(queryClient.isMutating()).toBe(0);
  });
  flushSync();
}

async function settleDirectorySearch(): Promise<void> {
  await new Promise((resolve) => setTimeout(resolve, 220));
  await settle();
}

function buttonByText(root: ParentNode, text: string): HTMLButtonElement {
  const button = [...root.querySelectorAll('button')].find(
    (candidate) =>
      candidate.textContent?.trim() === text || candidate.getAttribute('aria-label') === text
  );
  if (!(button instanceof HTMLButtonElement)) throw new Error(`Button not found: ${text}`);
  return button;
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

function roomSnapshot(room: RoomWithViewerState | null): RealtimeProjectionUpdate {
  return new RealtimeProjectionUpdate({
    resource: new RealtimeResourceUpdate({
      resource: {
        case: 'rooms',
        value: new ListRoomsResponse({ rooms: room ? [room] : [] })
      }
    })
  });
}

function userRemoved(userId: string): RealtimeProjectionUpdate {
  return new RealtimeProjectionUpdate({
    event: new PublicRealtimeEvent({
      event: {
        case: 'userAccountDeleted',
        value: new UserAccountDeletedEvent({ userId })
      }
    })
  });
}

describe('RoomMembersPanel', () => {
  beforeEach(() => {
    queryClient.clear();
    mocks.toastSuccess.mockReset();
    mocks.toastError.mockReset();
    mocks.projectionHandler = null;
    mocks.directoryAPI = null;
    mocks.commandAPI = null;
    mocks.queryScope = 'session-1';
    mocks.scopeCurrent = true;
    mocks.canViewAccounts = true;
    mocks.canShareHistory = false;
  });

  it('searches the directory, excludes existing members, and successfully adds a user', async () => {
    const alice = member('alice', 'Alice');
    const bob = member('bob', 'Bob');
    const { addMember } = setup({
      members: [alice],
      directoryUsers: [alice, bob],
      existingSearchMembers: [alice]
    });
    const { container } = await renderPanel();
    await settle();

    const input = container.querySelector('#room-member-picker') as HTMLInputElement;
    input.value = 'bo';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await settleDirectorySearch();

    const options = [...document.querySelectorAll('[role="option"]')];
    expect(options).toHaveLength(1);
    expect(options[0].textContent).toContain('Bob');
    expect(options[0].textContent).not.toContain('Alice');
    (options[0] as HTMLButtonElement).click();
    flushSync();
    buttonByText(container, 'Add member').click();
    await settle();

    expect(addMember).toHaveBeenCalledWith({ roomId: 'room-1', userId: 'bob' });
    expect(container.textContent).toContain('Bob');
    await vi.waitFor(() =>
      expect(mocks.toastSuccess).toHaveBeenCalledWith(
        expect.objectContaining({
          text: `Added ${accountNameToken(0)} to the room`,
          accounts: [expect.objectContaining({ name: 'Bob' })]
        })
      )
    );
  });

  it('clears private-room history sharing when the manager changes the recipient', async () => {
    mocks.canShareHistory = true;
    const { addMember } = setup({
      directoryUsers: [member('bob', 'Bob'), member('carol', 'Carol')]
    });
    const { container } = await renderPanel({ isPrivate: true });
    await settle();

    const picker = container.querySelector<HTMLInputElement>('#room-member-picker')!;
    async function selectRecipient(name: string) {
      picker.value = name;
      picker.dispatchEvent(new Event('input', { bubbles: true }));
      await settleDirectorySearch();
      const option = [...document.querySelectorAll<HTMLButtonElement>('[role="option"]')].find(
        (candidate) => candidate.textContent?.includes(name)
      );
      expect(option).toBeDefined();
      option!.click();
      flushSync();
    }

    await selectRecipient('Bob');
    const history = container.querySelector<HTMLInputElement>('#room-add-member-history')!;
    expect(container.textContent).toContain(
      'Leave unchecked to share only conversations started after each person joins.'
    );
    expect(history.checked).toBe(false);
    history.click();
    flushSync();
    expect(history.checked).toBe(true);
    await selectRecipient('Carol');
    buttonByText(container, 'Add member').click();
    await settle();
    expect(addMember).toHaveBeenCalledWith({ roomId: 'room-1', userId: 'carol' });
  });

  it('names the conversation when confirming removal from an unnamed conversation', async () => {
    setup();
    const { container } = await renderPanel({ memberNames: true, isPrivate: true });
    await settle();
    buttonByText(container, 'Remove member').click();
    flushSync();
    expect(document.querySelector('dialog')?.textContent).toContain(
      'Remove Alice from the conversation with Alice, Bob?'
    );
  });

  it('requires confirmation before removing a member', async () => {
    const { removeMember } = setup();
    const { container } = await renderPanel();
    await settle();

    const navigate = vi.fn((event: Event) => event.preventDefault());
    container.querySelector('a.data-table-row-link')!.addEventListener('click', navigate);

    buttonByText(container, 'Remove member').click();
    flushSync();
    expect(removeMember).not.toHaveBeenCalled();
    expect(navigate).not.toHaveBeenCalled();
    expect(document.querySelector('dialog')?.textContent).toContain('Remove Alice from #general?');

    buttonByText(document.querySelector('dialog')!, 'Remove member').click();
    await settle();

    expect(removeMember).toHaveBeenCalledWith({ roomId: 'room-1', userId: 'alice' });
    await vi.waitFor(() =>
      expect(mocks.toastSuccess).toHaveBeenCalledWith(
        expect.objectContaining({
          text: `Removed ${accountNameToken(0)} from the room`,
          accounts: [expect.objectContaining({ name: 'Alice' })]
        })
      )
    );
  });

  it('marks bots in room membership management', async () => {
    setup({ members: [{ ...member('helper_bot', 'Helper Bot'), isBot: true }] });
    const { container } = await renderPanel();
    await settle();

    expect(container.querySelector('[data-testid="bot-badge"]')).not.toBeNull();
    expect(container.querySelector('a.data-table-row-link')?.getAttribute('href')).toContain(
      '/manage/server/bots/helper_bot'
    );
  });

  it('opens the user link when a passive row cell is clicked', async () => {
    setup();
    const { container } = await renderPanel();
    await settle();
    const link = container.querySelector<HTMLAnchorElement>('a.data-table-row-link')!;
    expect(link.getAttribute('href')).toContain('/manage/server/members/alice');
    const navigate = vi.fn((event: Event) => event.preventDefault());
    link.addEventListener('click', navigate);
    container.querySelector<HTMLTableCellElement>('tbody td:nth-child(2)')!.click();
    expect(navigate).toHaveBeenCalledOnce();
    link.focus();
    expect(document.activeElement).toBe(link);
  });

  it('keeps inaccessible accounts as plain text without disabling room management', async () => {
    mocks.canViewAccounts = false;
    setup({ members: [member('alice', 'Alice'), { ...member('bot'), isBot: true }] });
    const { container } = await renderPanel();
    await settle();
    expect(container.querySelector('a.data-table-row-link')).toBeNull();
    expect(container.textContent).toContain('Alice');
    expect(buttonByText(container, 'Remove member')).not.toBeNull();
  });

  it('hides editing controls without room.manage permission', async () => {
    setup();
    const { container } = await renderPanel({ canManageMembers: false });
    await settle();

    expect(container.textContent).toContain('Alice');
    expect(container.querySelector('#room-member-picker')).toBeNull();
    expect([...container.querySelectorAll('button')]).toHaveLength(0);
  });

  it('explains automatic Universal membership without rendering editing controls', async () => {
    setup();
    const { container } = await renderPanel({ isUniversal: true });
    await settle();

    expect(container.textContent).toContain('Membership is automatic in Universal rooms.');
    expect(container.querySelector('#room-member-picker')).toBeNull();
    expect(container.querySelector('button[aria-label="Remove member"]')).toBeNull();
  });

  it('keeps archived room membership read-only', async () => {
    setup();
    const { container } = await renderPanel({ archived: true });
    await settle();

    expect(container.textContent).toContain(
      'Membership cannot be changed while this room is archived.'
    );
    expect(container.querySelector('#room-member-picker')).toBeNull();
    expect(container.querySelector('button[aria-label="Remove member"]')).toBeNull();
  });

  it('keeps identities dormant after room removal until an authorized remount', async () => {
    const { listRoomMembers } = setup();
    const rendered = await renderPanel();
    const { container } = rendered;
    await settle();
    expect(container.textContent).toContain('Alice');

    mocks.projectionHandler?.(roomSnapshot(null));
    flushSync();

    expect(container.textContent).not.toContain('Alice');
    await settle();
    expect(listRoomMembers).toHaveBeenCalledTimes(1);
    expect(container.textContent).not.toContain('Alice');

    await rendered.unmount();
    const remounted = await renderPanel();
    await settle();
    expect(listRoomMembers).toHaveBeenCalledTimes(2);
    expect(remounted.container.textContent).toContain('Alice');
  });

  it('keeps nonmember managers current after room membership updates', async () => {
    const { listRoomMembers } = setup();
    await renderPanel();
    await settle();

    mocks.projectionHandler?.(
      roomSnapshot(
        new RoomWithViewerState({
          room: new Room({ id: 'room-1' }),
          viewerState: new RoomViewerState({ isMember: false })
        })
      )
    );
    await settle();

    expect(listRoomMembers).toHaveBeenCalledTimes(2);
  });

  it('clears a selected add candidate when the server identity changes', async () => {
    const bob = member('bob', 'Bob');
    const { addMember } = setup({ directoryUsers: [bob] });
    const rendered = await renderPanel();
    await settle();

    const input = rendered.container.querySelector('#room-member-picker') as HTMLInputElement;
    input.value = 'bob';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await settleDirectorySearch();
    (document.querySelector('[role="option"]') as HTMLButtonElement).click();
    flushSync();
    expect(buttonByText(rendered.container, 'Add member').disabled).toBe(false);

    await rendered.unmount();
    await renderPanel({
      serverId: 'server-2',
      roomId: 'room-1',
      isUniversal: false,
      archived: false,
      canManageMembers: true
    });
    await settle();

    expect(document.querySelector('#room-member-picker')).not.toBeNull();
    expect(addMember).not.toHaveBeenCalled();
  });

  it('closes a removal confirmation when the server identity changes', async () => {
    const { removeMember } = setup();
    const rendered = await renderPanel();
    await settle();

    buttonByText(rendered.container, 'Remove member').click();
    flushSync();
    expect(document.querySelector('dialog')).not.toBeNull();

    await rendered.unmount();
    await renderPanel({
      serverId: 'server-2',
      roomId: 'room-1',
      isUniversal: false,
      archived: false,
      canManageMembers: true
    });
    await settle();

    expect(document.querySelector('dialog')).toBeNull();
    expect(removeMember).not.toHaveBeenCalled();
  });

  it('clears a selected add candidate when realtime removes the user', async () => {
    const bob = member('bob', 'Bob');
    const { addMember } = setup({ directoryUsers: [bob] });
    const rendered = await renderPanel();
    await settle();

    const input = rendered.container.querySelector('#room-member-picker') as HTMLInputElement;
    input.value = 'bob';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await settleDirectorySearch();
    (document.querySelector('[role="option"]') as HTMLButtonElement).click();
    flushSync();
    expect(buttonByText(rendered.container, 'Add member').disabled).toBe(false);

    mocks.projectionHandler?.(userRemoved('bob'));
    flushSync();

    expect(buttonByText(rendered.container, 'Add member').disabled).toBe(true);
    expect(input.value).toBe('');
    expect(addMember).not.toHaveBeenCalled();
  });

  it('closes a removal confirmation when realtime removes the user', async () => {
    const { removeMember } = setup();
    const rendered = await renderPanel();
    await settle();
    buttonByText(rendered.container, 'Remove member').click();
    flushSync();
    expect(document.querySelector('dialog')).not.toBeNull();

    mocks.projectionHandler?.(userRemoved('alice'));
    flushSync();

    expect(document.querySelector('dialog')).toBeNull();
    expect(removeMember).not.toHaveBeenCalled();
  });

  it('reports add and remove API errors without claiming success', async () => {
    const bob = member('bob', 'Bob');
    setup({
      directoryUsers: [bob],
      addError: new Error('user is banned')
    });
    const addRender = await renderPanel();
    await settle();
    const input = addRender.container.querySelector('#room-member-picker') as HTMLInputElement;
    input.value = 'bob';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await settleDirectorySearch();
    (document.querySelector('[role="option"]') as HTMLButtonElement).click();
    flushSync();
    buttonByText(addRender.container, 'Add member').click();
    await settle();

    await vi.waitFor(() =>
      expect(mocks.toastError).toHaveBeenCalledWith('Failed to add member: user is banned')
    );
    await addRender.unmount();
    queryClient.clear();
    setup({ removeError: new Error('room is archived') });
    const removeRender = await renderPanel();
    await settle();
    buttonByText(removeRender.container, 'Remove member').click();
    flushSync();
    const dialogs = document.querySelectorAll('dialog');
    buttonByText(dialogs[dialogs.length - 1], 'Remove member').click();
    await settle();

    await vi.waitFor(() =>
      expect(mocks.toastError).toHaveBeenCalledWith('Failed to remove member: room is archived')
    );
  });

  it('keeps command success when the canonical membership reread fails', async () => {
    const bob = member('bob', 'Bob');
    const { listRoomMembers } = setup({ directoryUsers: [bob] });
    const rendered = await renderPanel();
    await settle();
    listRoomMembers.mockRejectedValueOnce(
      new ConnectError('projection temporarily unavailable', Code.PermissionDenied)
    );

    const input = rendered.container.querySelector('#room-member-picker') as HTMLInputElement;
    input.value = 'bob';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await settleDirectorySearch();
    (document.querySelector('[role="option"]') as HTMLButtonElement).click();
    flushSync();
    buttonByText(rendered.container, 'Add member').click();
    await settle();

    expect(mocks.toastSuccess).toHaveBeenCalledWith(
      expect.objectContaining({
        text: `Added ${accountNameToken(0)} to the room`,
        accounts: [expect.objectContaining({ name: 'Bob' })]
      })
    );
    expect(rendered.container.textContent).toContain('You do not have permission to do that.');
    expect(rendered.container.textContent).not.toContain('Bob');
  });

  it('ignores a mutation result that settles after the server removes private data', async () => {
    const bob = member('bob', 'Bob');
    const pending = deferred<null>();
    const { addMember } = setup({ directoryUsers: [bob] });
    addMember.mockReturnValueOnce(pending.promise);
    const rendered = await renderPanel();
    await settle();

    const input = rendered.container.querySelector('#room-member-picker') as HTMLInputElement;
    input.value = 'bob';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await settleDirectorySearch();
    (document.querySelector('[role="option"]') as HTMLButtonElement).click();
    flushSync();
    buttonByText(rendered.container, 'Add member').click();
    await vi.waitFor(() => expect(addMember).toHaveBeenCalled());

    removeRegisteredAdminQueries('server-1');
    pending.resolve(null);
    await vi.waitFor(() => expect(queryClient.isMutating()).toBe(0));
    await settle();

    expect(mocks.toastSuccess).not.toHaveBeenCalled();
    expect(mocks.toastError).not.toHaveBeenCalled();
  });

  it('suppresses a mutation error that settles after the server scope is destroyed', async () => {
    const bob = member('bob', 'Bob');
    const pending = deferred<null>();
    const { addMember } = setup({ directoryUsers: [bob] });
    addMember.mockReturnValueOnce(pending.promise);
    const rendered = await renderPanel();
    await settle();

    const input = rendered.container.querySelector('#room-member-picker') as HTMLInputElement;
    input.value = 'bob';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await settleDirectorySearch();
    (document.querySelector('[role="option"]') as HTMLButtonElement).click();
    flushSync();
    buttonByText(rendered.container, 'Add member').click();
    await vi.waitFor(() => expect(addMember).toHaveBeenCalled());

    mocks.scopeCurrent = false;
    await rendered.unmount();
    pending.reject(new Error('old server unavailable'));
    await vi.waitFor(() => expect(queryClient.isMutating()).toBe(0));

    expect(mocks.toastError).not.toHaveBeenCalled();
    expect(mocks.toastSuccess).not.toHaveBeenCalled();
  });
});
