import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { page } from 'vitest/browser';
import { getToasts, toast } from '$lib/ui/toast';
import { ConnectError, Code } from '@connectrpc/connect';
import { RoomInvitationService } from '@chatto/api-types/api/v1/room_invitations_connect';
import { UserService } from '@chatto/api-types/api/v1/user_service_connect';
import { RoomService } from '@chatto/api-types/api/v1/rooms_connect';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import { mockService, receivedRequest } from '$lib/test-utils';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import type { RoomsListItem } from '$lib/state/servers/navigation';
import InviteRoomMemberDialog from './InviteRoomMemberDialog.svelte';
import { UserStore } from '@chatto/client/server/users';
import { DirectoryMember } from '@chatto/api-types/api/v1/member_directory_pb';

let profiles: UserStore;

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);
const invitations = mockService(RoomInvitationService);
const users = mockService(UserService);
const rooms = mockService(RoomService);
const room: RoomsListItem = {
  id: 'room-1',
  name: 'Project',
  type: RoomKind.CHANNEL,
  isUniversal: false,
  viewerIsMember: true,
  viewerCanJoinRoom: true,
  viewerCanManageRoom: false,
  viewerCanInvite: true,
  viewerNotificationCount: 0,
  viewerImportantNotificationCount: 0,
  members: []
};

beforeEach(() => {
  vi.clearAllMocks();
  toast.clear();
  profiles = new UserStore();
  createTestServerScope({
    store: { projection: { users: profiles }, serverInfo: { supportsPrivateRoomHistory: true } },
    routes: (router) => {
      router.service(RoomInvitationService, invitations);
      router.service(UserService, users);
      router.service(RoomService, rooms);
    }
  });
  users.listUsers.mockReturnValue({
    users: [{ user: { id: 'recipient-1', login: 'bob', displayName: 'Bob' } }],
    page: { hasMore: false, totalCount: 1n }
  });
  rooms.batchGetMembers.mockReturnValue({ members: [] });
  invitations.createRoomInvitation.mockReturnValue({ invitation: { id: 'invite-1' } });
});

describe('Invite room member dialog', () => {
  it('hides and restores cached candidates on account status changes', async () => {
    await render(InviteRoomMemberDialog, { room, onclose: vi.fn() });
    await page.getByRole('combobox', { name: 'Members' }).fill('bob');
    await expect.element(page.getByRole('option')).toBeVisible();
    profiles.set('recipient-1', new DirectoryMember({ user: { id: 'recipient-1', login: 'bob' } }));
    profiles.setDeactivated('recipient-1', true);
    await expect.element(page.getByRole('option')).not.toBeInTheDocument();
    profiles.setDeactivated('recipient-1', false);
    await expect.element(page.getByRole('option')).toBeVisible();
  });
  it('retains a deactivated recipient until removed or retried', async () => {
    const onclose = vi.fn();
    await render(InviteRoomMemberDialog, { room, onclose });
    await page.getByRole('combobox').fill('bob');
    await page.getByRole('option').click();
    profiles.set('recipient-1', new DirectoryMember({ user: { id: 'recipient-1', login: 'bob' } }));
    profiles.setDeactivated('recipient-1', true);
    const send = page.getByRole('button', { name: 'Send invitations' });
    await send.click();
    await expect.element(page.getByRole('alert')).toMatchTextContent('Bob');
    expect(invitations.createRoomInvitation).not.toHaveBeenCalled();
    expect(onclose).not.toHaveBeenCalled();
    profiles.setDeactivated('recipient-1', false);
    await send.click();
    await vi.waitFor(() => expect(onclose).toHaveBeenCalledOnce());
  });

  it('searches existing members and submits the selected recipient', async () => {
    const onclose = vi.fn();
    await render(InviteRoomMemberDialog, { room, onclose });
    const submit = page.getByRole('button', { name: 'Send invitations', exact: true });
    await expect.element(submit).toBeDisabled();
    await page.getByRole('combobox', { name: 'Members' }).fill('bob');
    await page.getByRole('option').click();
    const pill = page.getByTestId('combobox-selection');
    await expect.element(pill).toBeVisible();
    expect(pill.element().querySelector('[role="img"][aria-label="bob"]')).not.toBeNull();
    await submit.click();
    await vi.waitFor(() => expect(invitations.createRoomInvitation).toHaveBeenCalledOnce());
    expect(receivedRequest(invitations.createRoomInvitation)).toMatchObject({
      roomId: 'room-1',
      recipientId: 'recipient-1'
    });
    expect(onclose).toHaveBeenCalledOnce();
  });
  it.each([false, true])(
    'sends a private invitation with includeHistory %s',
    async (includeHistory) => {
      await render(InviteRoomMemberDialog, {
        room: { ...room, isPrivate: true, viewerCanShareHistory: true },
        onclose: vi.fn()
      });
      const checkbox = page.getByRole('checkbox', { name: /Include previous conversations/ });
      await expect.element(checkbox).not.toBeChecked();
      await expect
        .element(
          page.getByText(
            'Leave unchecked to share only conversations started after you invite each person.'
          )
        )
        .toBeVisible();
      await page.getByRole('combobox', { name: 'Members' }).fill('bob');
      await page.getByRole('option').click();
      if (includeHistory) {
        await page.getByText('Include previous conversations', { exact: true }).click();
      }
      await page.getByRole('button', { name: 'Send invitations', exact: true }).click();
      await vi.waitFor(() => expect(invitations.createRoomInvitation).toHaveBeenCalledOnce());
      expect(receivedRequest(invitations.createRoomInvitation)).toMatchObject({
        roomId: 'room-1',
        recipientId: 'recipient-1',
        includeHistory
      });
    }
  );
  it.each([false, true])(
    'adds a conversation member directly with includeHistory %s',
    async (includeHistory) => {
      rooms.addMember.mockReturnValue({});
      const onclose = vi.fn();
      await render(InviteRoomMemberDialog, {
        room: { ...room, isConversation: true, isPrivate: true, viewerCanShareHistory: true },
        onclose
      });
      const checkbox = page.getByRole('checkbox', { name: /Include previous conversations/ });
      await expect.element(checkbox).not.toBeChecked();
      await expect
        .element(
          page.getByText(
            'Leave unchecked to share only conversations started after each person joins.'
          )
        )
        .toBeVisible();
      await page.getByRole('combobox', { name: 'Members' }).fill('bob');
      await page.getByRole('option').click();
      if (includeHistory)
        await page.getByText('Include previous conversations', { exact: true }).click();
      await page.getByRole('button', { name: 'Add people', exact: true }).click();
      await vi.waitFor(() => expect(onclose).toHaveBeenCalledOnce());
      expect(receivedRequest(rooms.addMember)).toMatchObject({
        roomId: 'room-1',
        userId: 'recipient-1',
        includeHistory
      });
      expect(invitations.createRoomInvitation).not.toHaveBeenCalled();
    }
  );

  it('explains invitation history when the sender cannot share earlier conversations', async () => {
    await render(InviteRoomMemberDialog, {
      room: { ...room, isPrivate: true, viewerCanShareHistory: false },
      onclose: vi.fn()
    });
    await expect
      .element(page.getByText('New members can read conversations started after you invite them.'))
      .toBeVisible();
  });
  it.each([false, true])(
    'explains unavailable members with conversation=%s',
    async (isConversation) => {
      rooms.batchGetMembers.mockReturnValue({
        members: [{ user: { id: 'recipient-1', login: 'bob', displayName: 'Bob' } }]
      });
      await render(InviteRoomMemberDialog, { room: { ...room, isConversation }, onclose: vi.fn() });
      await page.getByRole('combobox', { name: 'Members' }).fill('bob');
      const option = page.getByRole('option');
      await expect.element(option).toBeDisabled();
      await expect
        .element(option)
        .toMatchTextContent(
          isConversation ? 'Already in this conversation' : 'Already in this room'
        );
      await expect
        .element(
          page.getByRole('button', { name: isConversation ? 'Add people' : 'Send invitations' })
        )
        .toBeDisabled();
      expect(invitations.createRoomInvitation).not.toHaveBeenCalled();
    }
  );

  it('keeps failed recipients selected and retries only them', async () => {
    const onclose = vi.fn();
    users.listUsers.mockReturnValue({
      users: [
        { user: { id: 'bob', login: 'bob', displayName: 'Bob' } },
        { user: { id: 'carol', login: 'carol', displayName: 'Carol' } }
      ],
      page: { hasMore: false, totalCount: 2n }
    });
    invitations.createRoomInvitation.mockImplementation((request) => {
      if (request.recipientId === 'carol')
        throw new ConnectError('Please try again', Code.Unavailable);
      return { invitation: { id: 'invite-bob' } };
    });
    await render(InviteRoomMemberDialog, { room, onclose });
    await expect
      .element(page.getByRole('dialog', { name: 'Invite members to #Project' }))
      .toBeVisible();
    await expect
      .element(page.getByText('Invited users will receive a notification', { exact: false }))
      .toBeVisible();
    const search = page.getByRole('combobox', { name: 'Members' });
    await search.fill('b');
    await page.getByRole('option', { name: 'Bob', exact: false }).click();
    await search.fill('c');
    await page.getByRole('option', { name: 'Carol', exact: false }).click();
    await page.getByRole('button', { name: 'Send invitations' }).click();
    await expect.element(page.getByRole('alert')).toMatchTextContent('Could not invite Carol');
    await expect.element(page.getByRole('button', { name: 'Remove Bob' })).not.toBeInTheDocument();
    await expect.element(page.getByRole('button', { name: 'Remove Carol' })).toBeVisible();
    expect(onclose).not.toHaveBeenCalled();
    expect(
      invitations.createRoomInvitation.mock.calls.map(([request]) => request.recipientId)
    ).toEqual(['bob', 'carol']);
    invitations.createRoomInvitation.mockReturnValue({ invitation: { id: 'invite-carol' } });
    await page.getByRole('button', { name: 'Send invitations' }).click();
    await vi.waitFor(() => expect(onclose).toHaveBeenCalledOnce());
    expect(
      invitations.createRoomInvitation.mock.calls.map(([request]) => request.recipientId)
    ).toEqual(['bob', 'carol', 'carol']);
  });
  it('stops the batch when the dialog closes during its first request', async () => {
    const onclose = vi.fn();
    users.listUsers.mockReturnValue({
      users: [
        { user: { id: 'bob', login: 'bob', displayName: 'Bob' } },
        { user: { id: 'carol', login: 'carol', displayName: 'Carol' } }
      ],
      page: { hasMore: false, totalCount: 2n }
    });
    let finish!: () => void;
    invitations.createRoomInvitation.mockImplementation(
      () =>
        new Promise((resolve) => {
          finish = () => resolve({ invitation: { id: 'invite-bob' } });
        })
    );
    await render(InviteRoomMemberDialog, { room, onclose });
    const search = page.getByRole('combobox', { name: 'Members' });
    await search.fill('b');
    await page.getByRole('option', { name: 'Bob', exact: false }).click();
    await search.fill('c');
    await page.getByRole('option', { name: 'Carol', exact: false }).click();
    await page.getByRole('button', { name: 'Send invitations' }).click();
    await vi.waitFor(() => expect(invitations.createRoomInvitation).toHaveBeenCalledOnce());
    await expect.element(search).toBeDisabled();
    (
      page.getByRole('button', { name: 'Close', exact: true }).element() as HTMLButtonElement
    ).click();
    expect(onclose).not.toHaveBeenCalled();
    finish();
    await vi.waitFor(() =>
      expect(invitations.createRoomInvitation.mock.settledResults[0]?.type).toBe('fulfilled')
    );
    // Let the browser flush the remaining Connect response and render microtasks.
    await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
    expect(invitations.createRoomInvitation).toHaveBeenCalledOnce();
    expect(getToasts()).toEqual([]);
    await vi.waitFor(() => expect(onclose).toHaveBeenCalledOnce());
  });
});
