import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import type { RoomMember } from '$lib/state/room';
import { MessageUserInteractionState } from './messageUserInteractions.svelte';
import UserContextMenuStub from './MessageUserOverlaysUserContextMenuStub.svelte';

import { RoomService } from '@chatto/api-types/api/v1/rooms_connect';
import { mockService, receivedRequest } from '$lib/test-utils';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveBotOwnerUserId: (_userId: string, fallback: string | null) => fallback,
  getLiveBio: () => null,
  getLiveTimezone: () => null,
  getLiveAvatarUrl: (_userId: string, fallback: string | null) => fallback,
  getLiveAvatarUrlLarge: (_userId: string, fallback: string | null) => fallback,
  isCustomStatusActive: (status: unknown) => !!status,
  getLiveCustomStatus: (_userId: string, fallback: unknown) => fallback,
  getLiveDisplayName: (_userId: string, fallback: string) => fallback,
  getLiveLogin: (_userId: string, fallback: string) => fallback
}));

const rooms = mockService(RoomService);

import MessageUserOverlays from './MessageUserOverlays.svelte';

const member: RoomMember = {
  id: 'user-1',
  login: 'alice',
  displayName: 'Alice',
  deleted: false,
  avatarUrl: null,
  customStatus: null,
  presenceStatus: PresenceStatus.ONLINE
};

describe('MessageUserOverlays', () => {
  beforeEach(() => {
    rooms.removeMember.mockReset().mockReturnValue({ removed: true });
    rooms.removeUser.mockReset().mockReturnValue({});
    createTestServerScope({
      viewer: { id: 'current-user' },
      routes: (router) => router.service(RoomService, rooms)
    });
  });

  async function openAuthorMenu(canBanRoomMembers: boolean, members: RoomMember[] = [member]) {
    const interactions = new MessageUserInteractionState(() => members);
    interactions.showUser(member, document.body);
    const view = await render(MessageUserOverlays, {
      props: {
        interactions,
        serverId: 'server-1',
        roomId: 'room-1',
        currentUserId: 'current-user',
        canStartDMs: true,
        isConversation: true,
        isConversationMember: true,
        canBanRoomMembers
      }
    });
    await expect.element(view.getByTestId('copy-user-id')).toBeInTheDocument();
    return view;
  }

  it.each([false, true])(
    'removes a message author as a participant with moderation=%s',
    async (canModerate) => {
      const view = await openAuthorMenu(canModerate);
      expect(view.container.textContent?.includes('Moderate…')).toBe(canModerate);
      await view.getByRole('button', { name: 'Remove from conversation' }).click();
      const confirm = view.getByRole('dialog', { name: 'Remove from conversation' });
      await expect.element(confirm).toMatchTextContent('others can see that you removed them');
      await confirm.getByRole('button', { name: 'Remove from conversation' }).click();
      await vi.waitFor(() => expect(rooms.removeMember).toHaveBeenCalledOnce());
      expect(receivedRequest(rooms.removeMember)).toMatchObject({
        roomId: 'room-1',
        userId: member.id
      });
      expect(rooms.removeUser).not.toHaveBeenCalled();
    }
  );

  it('moderates a message author without attributing the removal in the conversation', async () => {
    const view = await openAuthorMenu(true);
    await view.getByRole('button', { name: 'Moderate…' }).click();
    const dialog = view.getByRole('dialog', { name: 'Remove Alice from the conversation' });
    await expect
      .element(dialog)
      .toMatchTextContent('The conversation history will not show your name or reason.');
    const submit = dialog.getByRole('button', { name: 'Remove from conversation' });
    await expect.element(submit).toBeDisabled();
    await dialog.getByRole('textbox', { name: 'Reason' }).fill('Spam');
    await submit.click();
    await vi.waitFor(() => expect(rooms.removeUser).toHaveBeenCalledOnce());
    expect(receivedRequest(rooms.removeUser)).toMatchObject({
      roomId: 'room-1',
      userId: member.id,
      reason: 'Spam'
    });
    expect(rooms.removeMember).not.toHaveBeenCalled();
  });

  it('offers no removal for an author who left the conversation', async () => {
    const view = await openAuthorMenu(true, []);
    expect(view.container.textContent).not.toContain('Remove from conversation');
    expect(view.container.textContent).not.toContain('Moderate…');
    expect(view.container.textContent).not.toContain('Remove from room');
  });

  it('can dismiss the user menu while its deferred module is still loading', async () => {
    let resolveUserMenu!: (
      module: typeof import('$lib/components/menus/UserContextMenu.svelte')
    ) => void;
    const userMenuModule = new Promise<
      typeof import('$lib/components/menus/UserContextMenu.svelte')
    >((resolve) => {
      resolveUserMenu = resolve;
    });
    const interactions = new MessageUserInteractionState(() => [member]);
    interactions.showUser(member, { position: { x: 25, y: 30 }, presentation: 'auto' });

    await render(MessageUserOverlays, {
      props: {
        interactions,
        serverId: 'server-1',
        roomId: 'room-1',
        currentUserId: 'current-user',
        canStartDMs: true,
        canBanRoomMembers: true,
        userContextMenuLoader: () => userMenuModule
      }
    });

    await vi.waitFor(() => {
      expect(document.querySelector('[aria-busy="true"]')).not.toBeNull();
    });

    const loading = document.querySelector<HTMLElement>('[popover]')!;
    expect(loading.style.left).toBe('25px');
    expect(loading.style.top).toBe('30px');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));

    await vi.waitFor(() => {
      expect(interactions.user).toBeNull();
      expect(interactions.placement).toBeNull();
    });

    resolveUserMenu({
      default: UserContextMenuStub
    } as unknown as typeof import('$lib/components/menus/UserContextMenu.svelte'));
  });

  it('shows a dismissible dialog while the deferred ban modal is loading', async () => {
    const interactions = new MessageUserInteractionState(() => [member]);
    interactions.showUser(member, document.body);

    await render(MessageUserOverlays, {
      props: {
        interactions,
        serverId: 'server-1',
        roomId: 'room-1',
        currentUserId: 'current-user',
        canStartDMs: true,
        canBanRoomMembers: true,
        userContextMenuLoader: async () =>
          ({
            default: UserContextMenuStub
          }) as unknown as typeof import('$lib/components/menus/UserContextMenu.svelte'),
        banRoomMemberModalLoader: () => new Promise(() => {})
      }
    });

    let banButton: HTMLButtonElement | null = null;
    await vi.waitFor(() => {
      banButton =
        Array.from(document.querySelectorAll<HTMLButtonElement>('button')).find(
          (button) => button.textContent?.trim() === 'Remove from room'
        ) ?? null;
      expect(banButton).not.toBeNull();
    });
    banButton!.click();

    let dialog: HTMLDialogElement | null = null;
    await vi.waitFor(() => {
      dialog = document.querySelector<HTMLDialogElement>('dialog[open]');
      expect(dialog).not.toBeNull();
      expect(dialog?.querySelector('[data-loading-dots][aria-busy="true"]')).toBeTruthy();
    });

    dialog!.dispatchEvent(new Event('cancel', { cancelable: true }));

    await vi.waitFor(() => {
      expect(dialog?.open).toBe(false);
    });
  });
});
