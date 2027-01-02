import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { ImageFitMode } from '@chatto/api-types/api/v1/common_pb';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { tick } from 'svelte';
import { mockService, q, receivedRequest } from '$lib/test-utils';
import { resetPaneSectionCollapseForTests } from '$lib/components/chat/paneSectionCollapse';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import { ROOM_MEMBERS_PAGE_SIZE, type RoomMember } from '@chatto/client/room/members';
import { ServerPresence } from '@chatto/client/server/presence';
import type { RoomData } from '$lib/hooks/useRoomData.svelte';
import { getUserStore, resetUserStoresForTests } from '@chatto/client/server/users';
import { userProfileFixture } from '@chatto/client/testing/userProfile';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';
import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
import { RoomKind as SearchRoomKind } from '@chatto/client/api/roomDirectory';
import {
  MessageSearchOrder,
  MessageSearchState,
  MessageSearchStore
} from '$lib/state/servers/messageSearch';

import { RoomService } from '@chatto/api-types/api/v1/rooms_connect';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import { PRESENCE_GROUPING_DEBOUNCE_MS } from './RoomSidebar.svelte';
import RoomSidebarTestHarness from './RoomSidebarTestHarness.svelte';

import { RoomInvitationService } from '@chatto/api-types/api/v1/room_invitations_connect';
import { PendingInviteesStore } from '@chatto/client/room/pendingInvitees';
import { Timestamp } from '@bufbuild/protobuf';

const invitations = mockService(RoomInvitationService);
const rooms = mockService(RoomService);

const memberDirectoryMocks = vi.hoisted(() => ({
  listRoomMembers: vi.fn()
}));
const attachmentMocks = vi.hoisted(() => ({
  pushState: vi.fn(),
  listRoomAttachments: vi.fn(),
  refreshAssetUrls: vi.fn()
}));
vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    servers: [{ id: 'test-server' }],
    isOriginServer: () => false,
    getStore: () => server.scope.store,
    tryGetStore: () => server.scope.store,
    getServer: () => ({ id: 'test-server', url: 'https://chat.example.test' })
  }
}));

vi.mock('$app/navigation', () => ({
  goto: vi.fn(),
  pushState: attachmentMocks.pushState,
  replaceState: vi.fn()
}));
const callStore = vi.hoisted(() => ({
  voiceCall: {
    permissionsFor: () => ({
      start: true,
      join: true,
      voice: true,
      camera: true,
      screenshare: true
    }),
    canUseVoice: true,
    canUseCamera: true,
    canScreenShare: true,
    roomId: null as string | null,
    connecting: false,
    connected: false,
    isInAnyCall: false,
    isMuted: false,
    isCameraEnabled: false,
    isScreenShareEnabled: false,
    participants: [] as Array<{
      identity: string;
      name: string;
      login: string;
      avatarUrl: string | null;
      isMuted: boolean;
      isLocal: boolean;
      isLocallyMuted?: boolean;
      connectionQuality: 'excellent' | 'good' | 'poor' | 'lost' | 'unknown';
      isCameraEnabled: boolean;
      videoTrack: unknown;
      isScreenShareEnabled: boolean;
      screenShareTrack: unknown;
    }>,
    audioDevices: [],
    audioOutputDevices: [],
    videoDevices: [],
    selectedDeviceId: null,
    selectedOutputDeviceId: null,
    selectedVideoDeviceId: null,
    isInCall: vi.fn(
      (roomId: string) => callStore.voiceCall.connected && callStore.voiceCall.roomId === roomId
    ),
    join: vi.fn().mockResolvedValue(undefined),
    leave: vi.fn().mockResolvedValue(undefined),
    toggleMute: vi.fn().mockResolvedValue(undefined),
    toggleCamera: vi.fn().mockResolvedValue(undefined),
    toggleScreenShare: vi.fn().mockResolvedValue(undefined),
    toggleParticipantLocalMute: vi.fn(),
    getParticipantAudio: vi.fn(() => ({ voiceVolume: 100, streamVolume: 100 })),
    setParticipantVolume: vi.fn(),
    audioBoostAvailable: true,
    isParticipantLocallyMuted: vi.fn(
      (identity: string) =>
        !!callStore.voiceCall.participants.find((participant) => participant.identity === identity)
          ?.isLocallyMuted
    ),
    refreshDevices: vi.fn().mockResolvedValue(undefined),
    getAudioLevel: vi.fn((_identity?: string) => ({ isSpeaking: false, audioLevel: 0 })),
    getScreenShareAudioLevel: vi.fn(() => 0),
    handleParticipantLeftEvent: vi.fn(),
    handleCallEndedEvent: vi.fn()
  },
  activeCallRooms: {
    active: false,
    participants: [] as Array<{
      userId: string;
      displayName: string;
      login: string;
      avatarUrl: string | null;
    }>,
    has: vi.fn(() => callStore.activeCallRooms.active),
    getParticipants: vi.fn(() => callStore.activeCallRooms.participants),
    getParticipantCallPresenceInAnyRoom: vi.fn((_userId: string): 'voice' | 'video' | null => null)
  },
  handleVoiceCallJoinFailed: vi.fn()
}));

class MockIntersectionObserver {
  static instances: MockIntersectionObserver[] = [];

  readonly callback: IntersectionObserverCallback;
  readonly elements = new Set<Element>();

  constructor(callback: IntersectionObserverCallback) {
    this.callback = callback;
    MockIntersectionObserver.instances.push(this);
  }

  observe(element: Element) {
    this.elements.add(element);
  }

  unobserve(element: Element) {
    this.elements.delete(element);
  }

  disconnect() {
    this.elements.clear();
  }

  trigger(isIntersecting = true) {
    const entries = Array.from(this.elements).map((target) => ({
      isIntersecting,
      target
    }));
    this.callback(entries as IntersectionObserverEntry[], this as unknown as IntersectionObserver);
  }
}

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

let server: TestServerScope;
/** The presence owner of the fixture server store. */
let presence: ServerPresence;

vi.mock('@chatto/client/api/attachments', async (importActual) => ({
  ...(await importActual<typeof import('@chatto/client/api/attachments')>()),
  createAttachmentAPI: vi.fn(() => ({
    listRoomAttachments: attachmentMocks.listRoomAttachments,
    refreshAssetUrls: attachmentMocks.refreshAssetUrls
  }))
}));

vi.mock('@chatto/client/api/memberDirectory', async (importActual) => ({
  ...(await importActual<typeof import('@chatto/client/api/memberDirectory')>()),
  createMemberDirectoryAPI: vi.fn(() => ({
    listRoomMembers: async (...args: unknown[]) => {
      const result = await memberDirectoryMocks.listRoomMembers(...args);
      const users = getUserStore('test-server', server.scope.connection.queryScope);
      for (const member of result.members) users.set(member.id, userProfileFixture(member));
      return result;
    }
  }))
}));

vi.mock('$lib/state/activeServer.svelte', () => ({
  getActiveServer: () => 'test-server'
}));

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

function member(index: number): RoomMember {
  return {
    id: `user-${index}`,
    login: `user${index}`,
    displayName: `User ${index}`,
    avatarUrl: null,
    presenceStatus: PresenceStatus.ONLINE
  };
}

function buttonByText(container: Element, text: string): HTMLButtonElement | undefined {
  return Array.from(container.querySelectorAll('button')).find((button) =>
    button.textContent?.includes(text)
  );
}

/** The query methods shared by a DOM element and a {@link memberGroup} scope. */
interface ElementQueries {
  querySelector(selector: string): Element | null;
  querySelectorAll(selector: string): NodeListOf<Element>;
}

function renderedMemberTitles(container: ElementQueries): string[] {
  return Array.from(container.querySelectorAll('[title^="View profile of "]')).map(
    (element) => element.getAttribute('title') ?? ''
  );
}

function memberGroupLabels(container: Element): string[] {
  return Array.from(container.querySelectorAll('[data-testid="room-member-group-heading"]')).map(
    (element) => element.textContent?.trim() ?? ''
  );
}

/**
 * Scopes queries to the rendered heading and rows of one member group. The
 * virtualized member list renders groups as sibling items, not nested sections.
 */
function memberGroup(container: Element, label: string): ElementQueries {
  const heading = Array.from(
    container.querySelectorAll('[data-testid="room-member-group-heading"]')
  ).find((element) => element.textContent?.trim() === label);
  const groupId = heading?.closest('[data-room-group-id]')?.getAttribute('data-room-group-id');
  if (!groupId) throw new Error(`Missing room member group: ${label}`);
  const scoped = (selector: string) => `[data-room-group-id="${groupId}"] :is(${selector})`;
  return {
    querySelector: (selector) => container.querySelector(scoped(selector)),
    querySelectorAll: (selector) => container.querySelectorAll(scoped(selector))
  };
}

function presenceBadge(container: ElementQueries, label: string): Element | null {
  return container.querySelector(`[aria-label="${label}"]`);
}

function roomFileGroupHeadings(container: Element): string[] {
  return Array.from(container.querySelectorAll('[data-testid="room-file-group-heading"]')).map(
    (element) => element.textContent?.trim() ?? ''
  );
}

function roomFileGroupHeading(container: Element, label: string): HTMLButtonElement {
  const heading = Array.from(
    container.querySelectorAll<HTMLButtonElement>('[data-testid="room-file-group-heading"]')
  ).find((button) => button.textContent?.trim() === label);
  if (!heading) throw new Error(`Missing room file group heading: ${label}`);
  return heading;
}

function roomFileRowLabels(container: Element): string[] {
  return Array.from(container.querySelectorAll('[data-testid="room-file-row"]')).map(
    (element) => element.textContent?.trim() ?? ''
  );
}

async function waitForMemberSearchDebounce(): Promise<void> {
  await new Promise((resolve) => setTimeout(resolve, 300));
  await tick();
}

async function waitForRoomSearchDebounce(): Promise<void> {
  await new Promise((resolve) => setTimeout(resolve, 350));
  await tick();
}

async function waitForPresenceGrouping(delay = PRESENCE_GROUPING_DEBOUNCE_MS + 100): Promise<void> {
  await new Promise((resolve) => setTimeout(resolve, delay));
  await tick();
}

function roomData(members: RoomMember[], totalCount: number, hasMore: boolean): RoomData {
  void members;
  void totalCount;
  void hasMore;
  return {
    room: {
      id: 'room-1',
      name: 'general',
      type: RoomKind.CHANNEL,
      isUniversal: false,
      slowModeSeconds: 0,
      threadingMode: RoomThreadingMode.ENABLED
    },
    spaceName: 'Test Server',
    canReadMessages: true,
    hasLimitedMessageAccess: false,
    canPostMessage: true,
    canPostInThread: true,
    canAttach: true,
    canReact: true,
    canManageOthersMessage: false,
    canEchoMessage: false,
    canPinMessages: false,
    canManageRoom: false,
    canBanRoomMembers: false,
    slowModeNextPostAt: null
  };
}

function mockPendingInvitee() {
  const connection = server.scope.connection;
  getUserStore('test-server', connection.queryScope).set(
    'user-9',
    userProfileFixture({
      id: 'user-9',
      login: 'user9',
      displayName: 'User 9',
      deleted: false,
      avatarUrl: null
    })
  );
  invitations.listPendingInvitees.mockReturnValue({
    invitees: [
      { recipientId: 'user-9', expiresAt: Timestamp.fromDate(new Date(Date.now() + 60_000)) }
    ]
  });
  return new PendingInviteesStore(connection, 'test-server', 'room-1');
}

function mockRoomMembers(members: RoomMember[], totalCount = members.length, hasMore = false) {
  memberDirectoryMocks.listRoomMembers.mockResolvedValue(memberPage(members, totalCount, hasMore));
}

function memberPage(members: RoomMember[], totalCount = members.length, hasMore = false) {
  return {
    members: members.map((member) => ({
      ...member,
      deleted: member.deleted ?? false,
      avatarUrl: member.avatarUrl ?? null,
      customStatus: member.customStatus ?? null,
      roles: [],
      createdAt: null
    })),
    totalCount,
    hasMore
  };
}

function roomFile(
  messageEventId: string,
  threadRootEventId: string | null,
  filename: string,
  createdAt = '2026-06-15T12:00:00Z'
) {
  return {
    messageEventId,
    threadRootEventId,
    createdAt,
    attachment: {
      id: `att-${filename}`,
      filename,
      contentType: 'text/plain',
      width: 0,
      height: 0,
      assetUrl: {
        url: `/assets/files/att-${filename}?access=ticket`,
        expiresAt: '2099-01-01T00:00:00Z'
      },
      thumbnailAssetUrl: null,
      videoProcessing: null
    }
  };
}

function roomVideoFile(filename: string) {
  const base = roomFile('video-message', null, filename);
  return {
    ...base,
    attachment: {
      ...base.attachment,
      contentType: 'video/mp4',
      thumbnailAssetUrl: {
        url: `/assets/files/att-${filename}/image/120x120/cover?access=broken`,
        expiresAt: '2099-01-01T00:00:00Z'
      },
      videoProcessing: {
        status: 'COMPLETED',
        thumbnailAssetUrl: {
          url: 'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==',
          expiresAt: '2099-01-01T00:00:00Z'
        }
      }
    }
  };
}

function roomAudioFile(filename: string) {
  const base = roomFile('audio-message', null, filename);
  return {
    ...base,
    attachment: {
      ...base.attachment,
      contentType: 'audio/mpeg',
      thumbnailAssetUrl: {
        url: `/assets/files/att-${filename}/image/120x120/cover?access=broken`,
        expiresAt: '2099-01-01T00:00:00Z'
      }
    }
  };
}

// Component tests run without the app stylesheet. Give the virtualized list viewports the
// fixed, scrollable height they have in the app, so the virtualizer measures a stable viewport.
const virtualListViewportStyle = Object.assign(document.createElement('style'), {
  textContent:
    '[data-testid="room-member-list"], [data-testid="room-file-list"] { height: 480px; overflow-y: auto; }'
});
document.head.append(virtualListViewportStyle);

describe('RoomSidebar', () => {
  beforeEach(async () => {
    resetUserStoresForTests();
    resetPaneSectionCollapseForTests();
    presence = new ServerPresence();
    rooms.removeMember.mockReset().mockReturnValue({ removed: true });
    rooms.removeUser.mockReset().mockReturnValue({});
    server = createTestServerScope({
      routes: (router) =>
        router.service(RoomService, rooms).service(RoomInvitationService, invitations),
      serverId: 'test-server',
      viewer: { id: 'viewer', login: 'viewer' },
      ui: callStore,
      store: { presence }
    });
    document.documentElement.dir = 'ltr';
    await loadLocaleMessages('en-GB');
    setReactiveLocale('en-GB');
    memberDirectoryMocks.listRoomMembers.mockReset();
    attachmentMocks.listRoomAttachments.mockReset();
    attachmentMocks.pushState.mockReset();
    attachmentMocks.refreshAssetUrls.mockReset();
    memberDirectoryMocks.listRoomMembers.mockResolvedValue(memberPage([member(1)]));
    attachmentMocks.listRoomAttachments.mockResolvedValue({
      items: [],
      totalCount: 0,
      hasMore: false
    });
    attachmentMocks.refreshAssetUrls.mockResolvedValue(new Map());
    localStorage.clear();
    MockIntersectionObserver.instances = [];
    vi.stubGlobal('IntersectionObserver', MockIntersectionObserver);
    callStore.voiceCall.roomId = null;
    callStore.voiceCall.connecting = false;
    callStore.voiceCall.connected = false;
    callStore.voiceCall.isInAnyCall = false;
    callStore.voiceCall.isMuted = false;
    callStore.voiceCall.isCameraEnabled = false;
    callStore.voiceCall.isScreenShareEnabled = false;
    callStore.voiceCall.participants = [];
    callStore.voiceCall.isInCall.mockClear();
    callStore.voiceCall.join.mockClear();
    callStore.voiceCall.leave.mockClear();
    callStore.voiceCall.toggleMute.mockClear();
    callStore.voiceCall.toggleCamera.mockClear();
    callStore.voiceCall.toggleScreenShare.mockClear();
    callStore.voiceCall.toggleParticipantLocalMute.mockClear();
    callStore.voiceCall.getParticipantAudio.mockClear();
    callStore.voiceCall.setParticipantVolume.mockClear();
    callStore.voiceCall.isParticipantLocallyMuted.mockClear();
    callStore.voiceCall.refreshDevices.mockClear();
    callStore.voiceCall.getAudioLevel.mockClear();
    callStore.voiceCall.getAudioLevel.mockImplementation(() => ({
      isSpeaking: false,
      audioLevel: 0
    }));
    callStore.activeCallRooms.active = false;
    callStore.activeCallRooms.participants = [];
    callStore.activeCallRooms.has.mockClear();
    callStore.activeCallRooms.getParticipants.mockClear();
    callStore.activeCallRooms.getParticipantCallPresenceInAnyRoom.mockClear();
    callStore.activeCallRooms.getParticipantCallPresenceInAnyRoom.mockReturnValue(null);
    callStore.handleVoiceCallJoinFailed.mockClear();
  });

  it.each(['desktop', 'overlay'] as const)(
    'searches invited people separately from members in the %s pane',
    async (presentation) => {
      const { container } = await render(RoomSidebarTestHarness, {
        roomData: roomData([], 0, false),
        presentation,
        pendingInviteesStore: mockPendingInvitee()
      });
      await expect.element(page.getByTestId('room-invitee-card')).toMatchTextContent('User 9');
      expect(memberGroupLabels(container)).toEqual(['Online (1)', 'Invited (1)']);
      expect(renderedMemberTitles(container)).toEqual([
        'View profile of User 1',
        'View profile of User 9'
      ]);
      const input = container.querySelector('#room-member-search') as HTMLInputElement;
      input.value = 'user9';
      input.dispatchEvent(new Event('input', { bubbles: true }));
      await vi.waitFor(() => expect(memberGroupLabels(container)).toEqual(['Invited (1)']));
      expect(container.textContent).not.toContain('No members found.');
      expect(q(container, 'h1')?.textContent).toContain('Members (1)');
      expect(renderedMemberTitles(container)).toEqual(['View profile of User 9']);
      input.value = 'user1';
      input.dispatchEvent(new Event('input', { bubbles: true }));
      await vi.waitFor(() => expect(memberGroupLabels(container)).toEqual(['Online (1)']));
    }
  );

  it.each(['click', 'right-click', 'Enter', 'Space'] as const)(
    'opens the invitee user menu without member actions on %s',
    async (activation) => {
      server.permissions.canStartDMs = true;
      callStore.activeCallRooms.getParticipantCallPresenceInAnyRoom.mockImplementation(
        (id: string) => (id === 'user-9' ? 'voice' : null)
      );
      const onOpenProfile = vi.fn();
      const data = roomData([], 0, false);
      const view = await render(RoomSidebarTestHarness, {
        roomData: data,
        canBanRoomMembers: true,
        pendingInviteesStore: mockPendingInvitee(),
        onOpenProfile
      });
      const card = view.getByRole('group', { name: 'User 9' });
      const identity = card.getByRole('button', { name: /@user9/ });
      await expect.element(identity).toHaveAttribute('aria-haspopup', 'dialog');
      await expect.element(card).not.toHaveClass('opacity-50');
      await expect.element(identity).toHaveClass('*:opacity-50');
      await expect.element(card.getByTestId('member-call-presence-voice')).not.toBeInTheDocument();
      if (activation === 'click') await identity.click();
      else if (activation === 'right-click') await identity.click({ button: 'right' });
      else {
        (view.getByRole('button', { name: 'Invited (1)' }).element() as HTMLElement).focus();
        await userEvent.tab();
        await expect.element(identity).toHaveFocus();
        await userEvent.keyboard(activation === 'Enter' ? '{Enter}' : ' ');
      }
      await expect.element(view.getByTestId('user-menu-profile')).toMatchTextContent('User 9');
      await expect.element(view.getByTestId('copy-user-id')).toBeInTheDocument();
      await expect.element(view.getByRole('button', { name: 'Open conversation' })).toBeVisible();
      expect(view.container.textContent).not.toContain('Remove from room');
      expect(view.container.textContent).not.toContain('Remove from conversation');
      expect(view.container.textContent).not.toContain('Moderate…');
      await view.getByRole('button', { name: 'View profile', exact: true }).click();
      expect(onOpenProfile).toHaveBeenCalledWith('user-9');
    }
  );

  it('shows Add people without requesting invitees for a conversation', async () => {
    const data = roomData([], 0, false);
    const onInviteMember = vi.fn();
    const pendingInviteesStore = mockPendingInvitee();
    const retain = vi.spyOn(pendingInviteesStore, 'retain');
    const view = await render(RoomSidebarTestHarness, {
      roomData: {
        ...data,
        room: { ...data.room, isConversation: true },
        isConversationMember: true
      },
      pendingInviteesStore,
      onInviteMember
    });
    await view.getByRole('button', { name: 'Add people', exact: true }).click();
    expect(onInviteMember).toHaveBeenCalledOnce();
    expect(retain).not.toHaveBeenCalled();
    expect(view.container.textContent).not.toContain('Invited');
  });

  it.each(['desktop', 'overlay'] as const)(
    'shows the invitation action above the member list in the %s pane',
    async (presentation) => {
      const onInviteMember = vi.fn();
      const props = { roomData: roomData([], 0, false), presentation };
      const { rerender } = await render(RoomSidebarTestHarness, props);
      const action = page.getByRole('button', { name: 'Invite member', exact: true });
      await expect.element(action).not.toBeInTheDocument();

      await rerender({ ...props, onInviteMember });
      await expect.element(action).toBeVisible();
      const memberList = page.getByTestId('room-member-list').element();
      expect(
        action.element().compareDocumentPosition(memberList) & Node.DOCUMENT_POSITION_FOLLOWING
      ).toBeTruthy();
      await action.click();
      expect(onInviteMember).toHaveBeenCalledOnce();

      await rerender({ ...props, onInviteMember, activePanel: 'files' });
      await expect.element(action).not.toBeInTheDocument();
    }
  );

  it('shows search availability and recovers through the sidebar retry action', async () => {
    const getStatus = vi
      .fn()
      .mockResolvedValueOnce({ state: MessageSearchState.UNAVAILABLE, retryAfterMs: null })
      .mockResolvedValueOnce({ state: MessageSearchState.READY, retryAfterMs: null });
    const searchStore = new MessageSearchStore({ getStatus, searchMessages: vi.fn() });
    await searchStore.availability.ensureStatus();
    const rendered = await render(RoomSidebarTestHarness, {
      props: { activePanel: 'search', roomData: roomData([member(1)], 1, false), searchStore }
    });

    await expect
      .element(rendered.getByText('Search is unavailable', { exact: true }))
      .toBeVisible();
    await userEvent.click(rendered.getByRole('button', { name: 'Try again' }));
    await expect.element(rendered.getByRole('searchbox')).toBeVisible();
    await expect.element(rendered.getByRole('searchbox')).not.toHaveFocus();
    expect(getStatus).toHaveBeenCalledTimes(2);
  });

  it('automatically searches only the current room and clamps long matching messages', async () => {
    const searchMessages = vi.fn().mockResolvedValue({
      results: [
        {
          id: 'message-1',
          roomId: 'room-1',
          roomName: 'general',
          roomKind: SearchRoomKind.CHANNEL,
          actorId: 'user-1',
          actor: {
            id: 'user-1',
            login: 'alice',
            displayName: 'Alice',
            deleted: false,
            avatarUrl: null
          },
          body: 'A result from this room',
          createdAt: '2026-07-31T12:00:00.000Z',
          threadRootEventId: 'thread-root',
          attachmentCount: 0
        },
        {
          id: 'message-long',
          roomId: 'room-1',
          roomName: 'general',
          roomKind: SearchRoomKind.CHANNEL,
          actorId: 'user-1',
          actor: {
            id: 'user-1',
            login: 'alice',
            displayName: 'Alice',
            deleted: false,
            avatarUrl: null
          },
          body: 'A very long result from this room. '.repeat(80),
          createdAt: '2026-07-31T12:01:00.000Z',
          threadRootEventId: null,
          attachmentCount: 0
        }
      ],
      nextCursor: null
    });
    const searchStore = new MessageSearchStore({
      getStatus: vi.fn().mockResolvedValue({ state: MessageSearchState.READY, retryAfterMs: null }),
      searchMessages
    });
    await searchStore.availability.ensureStatus();
    const onOpenSearchResult = vi.fn();
    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'search',
        roomData: roomData([member(1)], 1, false),
        searchStore,
        onOpenSearchResult
      }
    });

    const input = container.querySelector('input') as HTMLInputElement;
    await expect.element(input).toBeVisible();
    await expect.element(input).not.toHaveFocus();
    await userEvent.fill(input, 'roadmap');
    expect(
      [...container.querySelectorAll('button')].some(
        (button) => button.textContent?.trim() === 'Search'
      )
    ).toBe(false);
    await waitForRoomSearchDebounce();

    await vi.waitFor(() => expect(searchMessages).toHaveBeenCalledOnce());
    expect(searchMessages).toHaveBeenCalledWith({
      query: 'roadmap',
      roomId: 'room-1',
      order: MessageSearchOrder.RELEVANCE
    });
    await vi.waitFor(() =>
      expect(container.querySelector('[data-room-search-result-id="message-1"]')).toBeTruthy()
    );
    const shortResult = container.querySelector('[data-room-search-result-id="message-1"]')!;
    const longResult = container.querySelector('[data-room-search-result-id="message-long"]')!;
    expect(
      shortResult.querySelector('[data-room-search-result-preview]')?.hasAttribute('inert')
    ).toBe(true);
    expect(longResult.querySelector('.max-h-40')?.classList).toContain('overflow-hidden');

    await userEvent.click(shortResult);
    expect(onOpenSearchResult).toHaveBeenCalledWith('message-1', 'thread-root');
    onOpenSearchResult.mockClear();
    (shortResult as HTMLElement).focus();
    await userEvent.keyboard('{Enter}');
    expect(onOpenSearchResult).toHaveBeenCalledOnce();
    expect(onOpenSearchResult).toHaveBeenCalledWith('message-1', 'thread-root');

    await userEvent.fill(input, 'roadmap ');
    await waitForRoomSearchDebounce();
    expect(searchMessages).toHaveBeenCalledOnce();
    expect(searchMessages).toHaveBeenLastCalledWith({
      query: 'roadmap',
      roomId: 'room-1',
      order: MessageSearchOrder.RELEVANCE
    });
    expect(input.value).toBe('roadmap ');

    await userEvent.clear(input);
    expect(searchStore.hasSearched).toBe(false);
    expect(searchStore.results).toEqual([]);
  });

  it('does not load room files for the Members panel', async () => {
    await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'members',
        roomData: roomData([member(1)], 1, false)
      }
    });

    await tick();
    expect(attachmentMocks.listRoomAttachments).not.toHaveBeenCalled();
  });

  it('keeps the member list clear while its first page loads', async () => {
    memberDirectoryMocks.listRoomMembers.mockReturnValue(new Promise(() => {}));

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false)
      }
    });

    await tick();
    const memberList = q(container, 'nav[aria-label="Members"]');
    expect(memberList?.getAttribute('aria-busy')).toBe('true');
    expect(memberList?.querySelector('.skeleton')).toBeNull();
    expect(memberList?.textContent).not.toContain('No members found.');
    expect(q(container, 'h1')?.textContent).toBe('Members');
  });

  it('shows the exact total count and eagerly loads all member pages', async () => {
    const firstPage = Array.from({ length: 100 }, (_, index) => member(index + 1));
    const secondPage = Array.from({ length: 42 }, (_, index) => member(index + 101));

    memberDirectoryMocks.listRoomMembers
      .mockResolvedValueOnce(memberPage(firstPage, 142, true))
      .mockResolvedValueOnce(memberPage(secondPage, 142, false));

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false)
      }
    });

    await expect.element(q(container, 'h1')).toMatchTextContent('Members (142)');
    await vi.waitFor(() => {
      expect(memberDirectoryMocks.listRoomMembers).toHaveBeenCalledWith(
        'room-1',
        '',
        ROOM_MEMBERS_PAGE_SIZE,
        0
      );
      expect(memberDirectoryMocks.listRoomMembers).toHaveBeenCalledWith(
        'room-1',
        '',
        ROOM_MEMBERS_PAGE_SIZE,
        100
      );
    });

    await vi.waitFor(() => {
      expect(buttonByText(container, 'Online (142)')).toBeTruthy();
    });
    expect(container.querySelector('[data-testid="room-members-load-more-sentinel"]')).toBeFalsy();
  });

  it('renders only the member rows near the visible part of a large room', async () => {
    // Names sort as User 1, User 10, User 100, …, User 99.
    const members = Array.from({ length: 500 }, (_, index) => ({
      ...member(index + 1),
      presenceStatus: index < 200 ? PresenceStatus.ONLINE : PresenceStatus.OFFLINE
    }));
    memberDirectoryMocks.listRoomMembers.mockResolvedValueOnce(memberPage(members, 500, false));

    const { container } = await render(RoomSidebarTestHarness, {
      props: { roomData: roomData([], 0, false) }
    });

    // Off-screen group headings are virtualized too, so only Online is mounted at first.
    await vi.waitFor(() => {
      expect(memberGroupLabels(container)).toEqual(['Online (200)']);
      expect(renderedMemberTitles(container)[0]).toBe('View profile of User 1');
    });
    const renderedOnline = renderedMemberTitles(container).length;
    expect(renderedOnline).toBeGreaterThan(0);
    expect(renderedOnline).toBeLessThan(40);

    // Row heights are estimates until rows render, so scroll to the current end on each retry.
    const viewport = q(container, '[data-testid="room-member-list"]')!;
    await vi.waitFor(() => {
      viewport.scrollTop = viewport.scrollHeight;
      expect(memberGroupLabels(container)).toContain('Offline (300)');
      expect(renderedMemberTitles(container)).toContain('View profile of User 99');
    });
    expect(renderedMemberTitles(container)).not.toContain('View profile of User 1');

    // Expanding Offline adds its rows to the end of the list, still virtualized.
    buttonByText(container, 'Offline (300)')!.click();
    await vi.waitFor(() => {
      expect(memberGroup(container, 'Offline (300)').querySelector('button')).toHaveAttribute(
        'aria-expanded',
        'true'
      );
    });
    await vi.waitFor(() => {
      viewport.scrollTop = viewport.scrollHeight;
      expect(renderedMemberTitles(container)).toContain('View profile of User 499');
    });
    expect(renderedMemberTitles(container).length).toBeLessThan(40);
  });

  it('aligns isolated LTR member logins to the logical start in RTL', async () => {
    document.documentElement.dir = 'rtl';
    mockRoomMembers([{ ...member(1), displayName: 'أليس', login: 'alice' }]);

    const { container } = await render(RoomSidebarTestHarness, {
      props: { roomData: roomData([], 0, false) }
    });

    await vi.waitFor(() => {
      expect(q(container, '[data-testid="room-member-login"]')).toBeTruthy();
    });
    const loginLine = q(container, '[data-testid="room-member-login"]')!;
    const login = q(loginLine, 'bdi[dir="ltr"]')!;

    expect(loginLine.classList).toContain('text-start');
    expect(window.getComputedStyle(loginLine).direction).toBe('rtl');
    expect(window.getComputedStyle(login).direction).toBe('ltr');
  });

  it('shows an offline bot in an expanded Bots-only section', async () => {
    mockRoomMembers([
      {
        ...member(1),
        login: 'helper_bot',
        isBot: true,
        presenceStatus: PresenceStatus.OFFLINE
      }
    ]);

    const { container } = await render(RoomSidebarTestHarness, {
      props: { roomData: roomData([], 0, false) }
    });

    await vi.waitFor(() => {
      expect(memberGroupLabels(container)).toEqual(['Bots (1)']);
    });
    const bots = memberGroup(container, 'Bots (1)');
    expect(bots.querySelector('[data-testid="room-member-group-heading"]')).toHaveAttribute(
      'aria-expanded',
      'true'
    );
    expect(bots.querySelector('[data-testid="bot-badge"]')).not.toBeNull();
    expect(presenceBadge(bots, 'Offline')).toBeFalsy();
    expect(bots.querySelector('[data-testid="room-member-card"] button')).not.toHaveClass(
      '*:opacity-50'
    );
    expect(q(container, 'h1')?.textContent).toContain('Members (1)');
  });

  it('shows invitees after bots and before collapsed offline members without counting invitees', async () => {
    mockRoomMembers([
      { ...member(1), displayName: 'Zara Human' },
      { ...member(2), displayName: 'Beta Bot', isBot: true },
      {
        ...member(3),
        displayName: 'Alpha Bot',
        isBot: true,
        presenceStatus: PresenceStatus.OFFLINE
      },
      { ...member(4), displayName: 'Morgan Human', presenceStatus: PresenceStatus.OFFLINE }
    ]);

    const { container } = await render(RoomSidebarTestHarness, {
      props: { roomData: roomData([], 0, false), pendingInviteesStore: mockPendingInvitee() }
    });

    await vi.waitFor(() => {
      expect(memberGroupLabels(container)).toEqual([
        'Online (1)',
        'Bots (2)',
        'Invited (1)',
        'Offline (1)'
      ]);
    });
    expect(renderedMemberTitles(memberGroup(container, 'Online (1)'))).toEqual([
      'View profile of Zara Human'
    ]);
    expect(renderedMemberTitles(memberGroup(container, 'Bots (2)'))).toEqual([
      'View profile of Alpha Bot (BOT)',
      'View profile of Beta Bot (BOT)'
    ]);
    expect(renderedMemberTitles(memberGroup(container, 'Offline (1)'))).toEqual([]);
    expect(q(container, 'h1')?.textContent).toContain('Members (4)');

    (memberGroup(container, 'Offline (1)').querySelector('button') as HTMLButtonElement).click();
    await vi.waitFor(() => {
      expect(renderedMemberTitles(memberGroup(container, 'Offline (1)'))).toEqual([
        'View profile of Morgan Human'
      ]);
    });
  });

  it('updates member labels and order when the shared profile changes', async () => {
    mockRoomMembers([
      { ...member(1), displayName: 'Zara' },
      { ...member(2), displayName: 'Bella' }
    ]);

    const { container } = await render(RoomSidebarTestHarness, {
      props: { roomData: roomData([], 0, false) }
    });
    await vi.waitFor(() => {
      expect(renderedMemberTitles(memberGroup(container, 'Online (2)'))).toEqual([
        'View profile of Bella',
        'View profile of Zara'
      ]);
    });

    getUserStore('test-server', server.scope.connection.queryScope).set(
      'user-1',
      userProfileFixture({
        id: 'user-1',
        displayName: 'Aaron',
        login: 'aaron',
        deleted: false,
        avatarUrl: null,
        presenceStatus: PresenceStatus.ONLINE
      })
    );
    await vi.waitFor(() => {
      expect(renderedMemberTitles(memberGroup(container, 'Online (2)'))).toEqual([
        'View profile of Aaron',
        'View profile of Bella'
      ]);
      expect(container.textContent).toContain('@aaron');
    });
  });

  it('renders deleted members with an italicized placeholder', async () => {
    mockRoomMembers([{ ...member(1), deleted: true }]);

    const { container } = await render(RoomSidebarTestHarness, {
      props: { roomData: roomData([], 0, false) }
    });

    await vi.waitFor(() => {
      expect(buttonByText(container, 'Offline (1)')).toBeTruthy();
    });
    buttonByText(container, 'Offline (1)')!.click();
    await vi.waitFor(() => {
      expect(container.textContent).toContain('[deleted user]');
    });
    expect(container.querySelector('em')?.textContent).toBe('[deleted user]');
  });

  it('hides the direct-message action when the scoped server denies it', async () => {
    const { container } = await render(RoomSidebarTestHarness, {
      props: { roomData: roomData([], 0, false) }
    });

    let memberButton: HTMLButtonElement | null = null;
    await vi.waitFor(() => {
      memberButton = q(container, '[title="View profile of User 1"]') as HTMLButtonElement | null;
      expect(memberButton).toBeTruthy();
    });
    memberButton!.click();
    await vi.waitFor(() => {
      expect(q(document.body, '[data-testid="copy-user-id"]')).toBeTruthy();
    });

    expect(buttonByText(document.body, 'Open conversation')).toBeUndefined();
  });

  it('shows the direct-message action when the scoped server grants it', async () => {
    server.permissions.canStartDMs = true;
    const { container } = await render(RoomSidebarTestHarness, {
      props: { roomData: roomData([], 0, false) }
    });

    let memberButton: HTMLButtonElement | null = null;
    await vi.waitFor(() => {
      memberButton = q(container, '[title="View profile of User 1"]') as HTMLButtonElement | null;
      expect(memberButton).toBeTruthy();
    });
    const login = q(container, '[data-testid="room-member-login"]')!;
    expect(login.closest('button')).toBeTruthy();
    expect(memberButton!.getAttribute('aria-haspopup')).toBe('dialog');
    login.closest('button')!.click();

    await vi.waitFor(() => {
      expect(buttonByText(document.body, 'Open conversation')).toBeTruthy();
    });
  });

  it('opens a member context menu by right-clicking the identity', async () => {
    server.permissions.canStartDMs = true;
    const { container } = await render(RoomSidebarTestHarness, {
      props: { roomData: roomData([], 0, false) }
    });
    await vi.waitFor(() => {
      expect(q(container, '[data-testid="room-member-login"]')).toBeTruthy();
    });
    const login = q(container, '[data-testid="room-member-login"]')!;
    const event = new MouseEvent('contextmenu', { bubbles: true, cancelable: true });
    login.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(true);
    await vi.waitFor(() => {
      expect(buttonByText(document.body, 'Open conversation')).toBeTruthy();
    });
  });

  it('shows call presence for members active in any room call on the server', async () => {
    mockRoomMembers([member(1), member(2)]);
    callStore.activeCallRooms.getParticipantCallPresenceInAnyRoom.mockImplementation(
      (userId: string) => (userId === 'user-2' ? 'voice' : null)
    );

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false)
      }
    });

    await vi.waitFor(() => {
      expect(q(container, '[data-testid="member-call-presence-voice"]')).toBeTruthy();
    });
    expect(callStore.activeCallRooms.getParticipantCallPresenceInAnyRoom).toHaveBeenCalledWith(
      'user-2'
    );
  });

  it('renders the call tab empty state and starts a call', async () => {
    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false),
        activePanel: 'call',
        livekitUrl: 'wss://livekit.example.test'
      }
    });

    await expect.element(q(container, 'h1')).toMatchTextContent('Call');
    await expect
      .element(q(container, '[data-testid="call-join-button"]'))
      .toMatchTextContent('Start call');
    expect(container.textContent).not.toContain('No active call');
    expect(container.textContent).not.toContain("Start one when you're ready.");

    (q(container, '[data-testid="call-join-button"]') as HTMLButtonElement).click();
    await tick();

    expect(callStore.voiceCall.join).toHaveBeenCalledWith(
      'wss://livekit.example.test',
      'room-1',
      'explicit'
    );
  });

  it('renders projected call participants before joining', async () => {
    callStore.activeCallRooms.active = true;
    callStore.activeCallRooms.participants = [
      {
        userId: 'user-2',
        login: 'bob',
        displayName: 'Bob',
        avatarUrl: null
      }
    ];

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false),
        activePanel: 'call',
        livekitUrl: 'wss://livekit.example.test'
      }
    });

    await expect.element(q(container, '[data-testid="call-observer-panel"]')).toBeInTheDocument();
    expect(container.textContent).not.toContain('1 in call');
    expect(container.textContent).not.toContain('Voice (1)');
    expect(container.textContent).not.toContain('Video (1)');
    expect(container.textContent).toContain('Bob');
    await expect.element(q(container, '[data-testid="call-participant-card"]')).toBeInTheDocument();
    await expect
      .element(q(container, '[data-testid="call-participants-list"]'))
      .toBeInTheDocument();
  });

  it('features the camera once and exposes the remaining participant and call controls', async () => {
    const videoTrack = {
      attach: vi.fn(),
      detach: vi.fn()
    };
    callStore.voiceCall.connected = true;
    callStore.voiceCall.isInAnyCall = true;
    callStore.voiceCall.roomId = 'room-1';
    callStore.voiceCall.participants = [
      {
        identity: 'viewer',
        login: 'alice',
        name: 'Alice',
        avatarUrl: null,
        isMuted: false,
        isLocal: true,
        connectionQuality: 'excellent',
        isCameraEnabled: true,
        videoTrack,
        isScreenShareEnabled: false,
        screenShareTrack: null
      },
      {
        identity: 'user-2',
        login: 'bob',
        name: 'Bob',
        avatarUrl: null,
        isMuted: true,
        isLocal: false,
        connectionQuality: 'good',
        isCameraEnabled: false,
        videoTrack: null,
        isScreenShareEnabled: false,
        screenShareTrack: null
      }
    ];

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false),
        activePanel: 'call',
        livekitUrl: 'wss://livekit.example.test'
      }
    });

    await expect
      .element(q(container, '[data-testid="call-participant-panel"]'))
      .toBeInTheDocument();
    expect(container.textContent).not.toContain('Video (1)');
    expect(container.textContent).not.toContain('Voice (1)');
    expect(container.textContent).toContain('Bob');
    expect(q(container, '[data-testid="call-device-menu-button"]')).toBeTruthy();
    const participantCards = Array.from(
      container.querySelectorAll<HTMLElement>('[data-testid="call-participant-card"]')
    );
    expect(participantCards).toHaveLength(1);
    expect(participantCards[0].textContent).toContain('Bob');
    expect(participantCards[0].className).toContain('participant-card-compact');
    expect(q(container, '[data-testid="call-featured-stage-card"] video')).toBeTruthy();
    expect(container.querySelectorAll('[data-stage-tile-key="viewer:person"]')).toHaveLength(1);
    expect(participantCards[0].querySelector('video')).toBeNull();
    const mutedIndicator = q(participantCards[0], '[data-testid="call-muted-indicator"]');
    const participantMenuButton = q(
      participantCards[0],
      '[data-testid="call-participant-menu-button"]'
    ) as HTMLButtonElement;
    participantCards[0].style.width = '280px';
    await expect
      .poll(() => q(participantCards[0], '[data-testid="call-feed-local-mute-button"]'))
      .toBeNull();
    await userEvent.click(participantMenuButton);
    expect(mutedIndicator).toBeTruthy();
    expect(q(participantCards[0], '[data-testid="voice-activity"]')).toBeTruthy();
    expect(q(participantCards[0], '[data-testid="call-speaking-indicator"]')).toBeFalsy();
    await expect
      .element(page.getByRole('button', { name: 'Mute locally', exact: true }))
      .toBeVisible();
    await expect
      .element(page.getByRole('slider', { name: /Voice volume/ }))
      .toHaveAttribute('max', '200');

    const deviceButton = q(
      container,
      '[data-testid="call-device-menu-button"]'
    ) as HTMLButtonElement;
    const muteButton = q(container, '[data-testid="call-mute-toggle"]') as HTMLButtonElement;
    const cameraButton = q(container, '[data-testid="call-camera-toggle"]') as HTMLButtonElement;
    const screenShareButton = q(
      container,
      '[data-testid="call-screen-share-toggle"]'
    ) as HTMLButtonElement;
    const leaveButton = q(container, '[data-testid="call-leave-button"]') as HTMLButtonElement;

    const controlsBar = q(container, '[data-testid="call-controls-bar"]')!;
    const participantList = q(container, '[data-testid="call-participants-list"]')!;
    expect(
      participantList.compareDocumentPosition(controlsBar) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();

    expect(deviceButton.className).toContain('pill-button');
    expect(muteButton.className).toContain('pill-button');
    expect(muteButton.className).toContain('pill-button-live');
    expect(cameraButton.className).toContain('pill-button');
    expect(screenShareButton.className).toContain('pill-button');
    expect(leaveButton.querySelector('.iconify')!.getAttribute('class')).toContain('text-danger');

    muteButton.click();
    cameraButton.click();
    screenShareButton.click();
    await page.getByRole('button', { name: 'Mute locally', exact: true }).click();
    leaveButton.click();
    await tick();

    expect(callStore.voiceCall.toggleMute).toHaveBeenCalledOnce();
    expect(callStore.voiceCall.toggleCamera).toHaveBeenCalledOnce();
    expect(callStore.voiceCall.toggleScreenShare).toHaveBeenCalledOnce();
    expect(callStore.voiceCall.toggleParticipantLocalMute).toHaveBeenCalledWith('user-2');
    expect(callStore.voiceCall.leave).toHaveBeenCalledOnce();
  });

  it('uses green only for active call media controls', async () => {
    callStore.voiceCall.connected = true;
    callStore.voiceCall.isInAnyCall = true;
    callStore.voiceCall.roomId = 'room-1';
    callStore.voiceCall.isMuted = true;
    callStore.voiceCall.isCameraEnabled = true;
    callStore.voiceCall.isScreenShareEnabled = true;

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false),
        activePanel: 'call',
        livekitUrl: 'wss://livekit.example.test'
      }
    });

    expect(q(container, '[data-testid="call-mute-toggle"]')!.className).toContain('pill-button');
    expect(q(container, '[data-testid="call-camera-toggle"]')!.className).toContain(
      'pill-button-live'
    );
    expect(q(container, '[data-testid="call-screen-share-toggle"]')!.className).toContain(
      'pill-button-live'
    );
    expect(
      q(container, '[data-testid="call-leave-button"] .iconify')!.getAttribute('class')
    ).toContain('text-danger');
  });

  it('shows voice activity for active speakers', async () => {
    callStore.voiceCall.connected = true;
    callStore.voiceCall.isInAnyCall = true;
    callStore.voiceCall.roomId = 'room-1';
    callStore.voiceCall.getAudioLevel.mockImplementation((identity?: string) => ({
      isSpeaking: identity === 'viewer',
      audioLevel: identity === 'viewer' ? 0.5 : 0
    }));
    callStore.voiceCall.participants = [
      {
        identity: 'viewer',
        login: 'alice',
        name: 'Alice',
        avatarUrl: null,
        isMuted: false,
        isLocal: true,
        connectionQuality: 'excellent',
        isCameraEnabled: false,
        videoTrack: null,
        isScreenShareEnabled: false,
        screenShareTrack: null
      }
    ];

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false),
        activePanel: 'call',
        livekitUrl: 'wss://livekit.example.test'
      }
    });

    const card = q(container, '[data-testid="call-participant-card"]') as HTMLElement;

    for (const observer of MockIntersectionObserver.instances) observer.trigger();
    await vi.waitFor(() => {
      expect(callStore.voiceCall.getAudioLevel).toHaveBeenCalledWith('viewer');
      expect(q(card, '[data-testid="voice-activity"]')?.getAttribute('data-active')).toBe('true');
    });
    expect(q(card, '[data-testid="call-speaking-indicator"]')).toBeFalsy();
  });

  it('renders one participant list without empty section labels', async () => {
    const videoTrack = {
      attach: vi.fn(),
      detach: vi.fn()
    };
    callStore.voiceCall.connected = true;
    callStore.voiceCall.isInAnyCall = true;
    callStore.voiceCall.roomId = 'room-1';
    callStore.voiceCall.participants = [
      {
        identity: 'viewer',
        login: 'alice',
        name: 'Alice',
        avatarUrl: null,
        isMuted: false,
        isLocal: true,
        connectionQuality: 'excellent',
        isCameraEnabled: true,
        videoTrack,
        isScreenShareEnabled: false,
        screenShareTrack: null
      }
    ];

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false),
        activePanel: 'call',
        livekitUrl: 'wss://livekit.example.test'
      }
    });

    expect(container.textContent).not.toContain('Video (1)');
    expect(container.textContent).not.toContain('Voice (0)');
    expect(container.textContent).not.toContain('No voice-only participants.');
    const participantList = q(container, '[data-testid="call-participants-list"]');
    expect(participantList).toBeTruthy();
    expect(participantList!.className).not.toContain('@min-[368px]:grid-cols-2');
  });

  it('features screen shares outside the scrolling participant list', async () => {
    const screenShareTrack = {
      attach: vi.fn(),
      detach: vi.fn()
    };
    const cameraTrack = {
      attach: vi.fn(),
      detach: vi.fn()
    };
    callStore.voiceCall.connected = true;
    callStore.voiceCall.isInAnyCall = true;
    callStore.voiceCall.roomId = 'room-1';
    callStore.voiceCall.participants = [
      {
        identity: 'viewer',
        login: 'alice',
        name: 'Alice',
        avatarUrl: null,
        isMuted: false,
        isLocal: true,
        connectionQuality: 'excellent',
        isCameraEnabled: false,
        videoTrack: null,
        isScreenShareEnabled: true,
        screenShareTrack
      },
      {
        identity: 'user-2',
        login: 'bob',
        name: 'Bob',
        avatarUrl: null,
        isMuted: false,
        isLocal: false,
        connectionQuality: 'good',
        isCameraEnabled: true,
        videoTrack: cameraTrack,
        isScreenShareEnabled: false,
        screenShareTrack: null
      },
      {
        identity: 'user-3',
        login: 'carol',
        name: 'Carol',
        avatarUrl: null,
        isMuted: false,
        isLocal: false,
        connectionQuality: 'good',
        isCameraEnabled: false,
        videoTrack: null,
        isScreenShareEnabled: false,
        screenShareTrack: null
      }
    ];

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false),
        activePanel: 'call',
        livekitUrl: 'wss://livekit.example.test'
      }
    });

    const participantList = q(container, '[data-testid="call-participants-list"]');
    expect(participantList).toBeTruthy();
    const cards = Array.from(participantList!.children);
    const featured = q(container, '[data-testid="call-featured-stage-card"]')!;
    expect(featured.textContent).toContain("Alice's screen");
    expect(featured.querySelector('video')?.className).toContain('object-contain');
    expect(participantList!.contains(featured)).toBe(false);
    expect(cards[0].getAttribute('data-testid')).toBe('call-participant-card');
    expect(cards[0].textContent).toContain('Bob');
    expect(cards[0].querySelector('video')?.className).toContain('object-cover');
    expect(cards[1].getAttribute('data-testid')).toBe('call-participant-card');
    expect(cards[1].textContent).toContain('Alice');
    expect(cards[2].getAttribute('data-testid')).toBe('call-participant-card');
    expect(cards[2].textContent).toContain('Carol');
    expect(participantList!.className).not.toContain('@min-[368px]:grid-cols-2');
  });

  it('uses a screen share as the featured maximized call stage', async () => {
    const screenShareTrack = {
      attach: vi.fn(),
      detach: vi.fn()
    };
    const cameraTrack = {
      attach: vi.fn(),
      detach: vi.fn()
    };
    callStore.voiceCall.connected = true;
    callStore.voiceCall.isInAnyCall = true;
    callStore.voiceCall.roomId = 'room-1';
    callStore.voiceCall.participants = [
      {
        identity: 'viewer',
        login: 'alice',
        name: 'Alice',
        avatarUrl: null,
        isMuted: false,
        isLocal: true,
        connectionQuality: 'excellent',
        isCameraEnabled: false,
        videoTrack: null,
        isScreenShareEnabled: true,
        screenShareTrack
      },
      {
        identity: 'user-2',
        login: 'bob',
        name: 'Bob',
        avatarUrl: null,
        isMuted: false,
        isLocal: false,
        connectionQuality: 'good',
        isCameraEnabled: true,
        videoTrack: cameraTrack,
        isScreenShareEnabled: false,
        screenShareTrack: null
      },
      {
        identity: 'user-3',
        login: 'carol',
        name: 'Carol',
        avatarUrl: null,
        isMuted: false,
        isLocal: false,
        connectionQuality: 'good',
        isCameraEnabled: false,
        videoTrack: null,
        isScreenShareEnabled: false,
        screenShareTrack: null
      }
    ];

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'call',
        maximized: true,
        roomData: roomData([], 0, false),
        livekitUrl: 'wss://livekit.example.test'
      }
    });

    const featured = q(container, '[data-testid="call-featured-stage-card"]');
    expect(featured).toBeTruthy();
    expect(featured!.textContent).toContain("Alice's screen");
    expect(featured!.querySelector('video')?.className).toContain('object-contain');
    const localMuteButton = q(
      featured!,
      '[data-testid="call-feed-local-mute-button"]'
    ) as HTMLButtonElement;
    expect(localMuteButton).toBeTruthy();
    expect(localMuteButton.getAttribute('aria-label')).toBe('Mute');
    localMuteButton.click();
    expect(callStore.voiceCall.toggleMute).toHaveBeenCalledOnce();
    const controlsBar = q(container, '[data-testid="call-controls-bar"]');
    expect(controlsBar).toBeTruthy();
    expect(q(container, '[data-testid="call-device-menu-button"]')).toBeTruthy();
    expect(featured!.compareDocumentPosition(controlsBar!) & Node.DOCUMENT_POSITION_FOLLOWING).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING
    );

    const secondaryList = q(container, '[data-testid="call-secondary-stage-list"]');
    expect(secondaryList).toBeTruthy();
    const secondaryCards = Array.from(secondaryList!.children);
    expect(secondaryCards).toHaveLength(3);
    expect(secondaryCards[0].textContent).toContain('Bob');
    expect(secondaryCards[0].querySelector('video')?.className).toContain('object-cover');
    expect(secondaryCards[1].textContent).toContain('Alice');
    expect(secondaryCards[2].textContent).toContain('Carol');
  });

  it('shows local mute controls without individual tile fullscreen', async () => {
    const cameraTrack = {
      attach: vi.fn(),
      detach: vi.fn()
    };
    callStore.voiceCall.connected = true;
    callStore.voiceCall.isInAnyCall = true;
    callStore.voiceCall.roomId = 'room-1';
    callStore.voiceCall.participants = [
      {
        identity: 'viewer',
        login: 'alice',
        name: 'Alice',
        avatarUrl: null,
        isMuted: false,
        isLocal: true,
        connectionQuality: 'excellent',
        isCameraEnabled: false,
        videoTrack: null,
        isScreenShareEnabled: false,
        screenShareTrack: null
      },
      {
        identity: 'user-2',
        login: 'bob',
        name: 'Bob',
        avatarUrl: null,
        isMuted: false,
        isLocal: false,
        isLocallyMuted: true,
        connectionQuality: 'good',
        isCameraEnabled: true,
        videoTrack: cameraTrack,
        isScreenShareEnabled: false,
        screenShareTrack: null
      }
    ];

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'call',
        maximized: true,
        roomData: roomData([], 0, false),
        livekitUrl: 'wss://livekit.example.test'
      }
    });

    const featured = q(container, '[data-testid="call-featured-stage-card"]')!;
    const localMuteButton = q(
      featured,
      '[data-testid="call-feed-local-mute-button"]'
    ) as HTMLButtonElement;
    const participantMenuButton = q(
      featured,
      '[data-testid="call-participant-menu-button"]'
    ) as HTMLButtonElement;

    const mediaActions = localMuteButton.closest('.pill-button-group')!;
    expect(mediaActions.className).toContain('pill-button-group-compact');
    expect(mediaActions.className).not.toContain('absolute');
    expect(q(featured, '[data-testid="call-feed-fullscreen-button"]')).toBeNull();
    expect(localMuteButton.className).toContain('pill-button');
    expect(localMuteButton.className).not.toContain('bg-black');
    expect(participantMenuButton).toBeTruthy();
    expect(q(featured, '[data-testid="call-locally-muted-indicator"]')).toBeNull();
    expect(
      q(featured, '[data-testid="call-feed-local-mute-button"]')?.getAttribute('aria-label')
    ).toBe('Mute locally');
    expect(
      q(featured, '[data-testid="call-feed-local-mute-button"]')?.getAttribute('aria-pressed')
    ).toBe('true');

    expect(localMuteButton.getAttribute('aria-label')).toBe('Mute locally');
    localMuteButton.click();

    expect(callStore.voiceCall.toggleParticipantLocalMute).toHaveBeenCalledWith('user-2');
  });

  it('falls back to a camera participant for the maximized call stage', async () => {
    const cameraTrack = {
      attach: vi.fn(),
      detach: vi.fn()
    };
    callStore.voiceCall.connected = true;
    callStore.voiceCall.isInAnyCall = true;
    callStore.voiceCall.roomId = 'room-1';
    callStore.voiceCall.participants = [
      {
        identity: 'viewer',
        login: 'alice',
        name: 'Alice',
        avatarUrl: null,
        isMuted: false,
        isLocal: true,
        connectionQuality: 'excellent',
        isCameraEnabled: false,
        videoTrack: null,
        isScreenShareEnabled: false,
        screenShareTrack: null
      },
      {
        identity: 'user-2',
        login: 'bob',
        name: 'Bob',
        avatarUrl: null,
        isMuted: false,
        isLocal: false,
        connectionQuality: 'good',
        isCameraEnabled: true,
        videoTrack: cameraTrack,
        isScreenShareEnabled: false,
        screenShareTrack: null
      }
    ];

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'call',
        maximized: true,
        roomData: roomData([], 0, false),
        livekitUrl: 'wss://livekit.example.test'
      }
    });

    const featured = q(container, '[data-testid="call-featured-stage-card"]');
    expect(featured).toBeTruthy();
    expect(featured!.textContent).toContain('Bob');
    expect(featured!.querySelector('video')?.className).toContain('object-cover');
    const secondaryList = q(container, '[data-testid="call-secondary-stage-list"]');
    expect(secondaryList).toBeTruthy();
    expect(secondaryList!.children[0].textContent).toContain('Alice');
  });

  it('shows voice-only participants in an equal maximized call grid with speaking and quality indicators', async () => {
    callStore.voiceCall.connected = true;
    callStore.voiceCall.isInAnyCall = true;
    callStore.voiceCall.roomId = 'room-1';
    callStore.voiceCall.getAudioLevel.mockImplementation((identity?: string) => ({
      isSpeaking: identity === 'viewer',
      audioLevel: identity === 'viewer' ? 0.6 : 0
    }));
    callStore.voiceCall.participants = [
      {
        identity: 'viewer',
        login: 'alice',
        name: 'Alice',
        avatarUrl: null,
        isMuted: false,
        isLocal: true,
        connectionQuality: 'poor',
        isCameraEnabled: false,
        videoTrack: null,
        isScreenShareEnabled: false,
        screenShareTrack: null
      }
    ];

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'call',
        maximized: true,
        roomData: roomData([], 0, false),
        livekitUrl: 'wss://livekit.example.test'
      }
    });

    expect(q(container, '[data-testid="call-featured-stage-card"]')).toBeFalsy();
    const grid = q(container, '[data-testid="call-stage-grid"]');
    expect(grid).toBeTruthy();
    const featured = q(grid!, '[data-testid="call-stage-tile"]');
    expect(featured).toBeTruthy();
    expect(featured!.textContent).toContain('Alice');
    expect(featured!.querySelector('video')).toBeFalsy();
    for (const observer of MockIntersectionObserver.instances) observer.trigger();
    await vi.waitFor(() => {
      expect(callStore.voiceCall.getAudioLevel).toHaveBeenCalledWith('viewer');
      expect(q(featured!, '[data-testid="voice-activity"]')?.getAttribute('data-active')).toBe(
        'true'
      );
    });
    expect(q(featured!, '[data-testid="voice-activity"]')).toBeTruthy();
    expect(q(featured!, '[aria-label="Poor connection"]')).toBeTruthy();
    const localMuteButton = q(
      featured!,
      '[data-testid="call-feed-local-mute-button"]'
    ) as HTMLButtonElement;
    expect(localMuteButton).toBeTruthy();
    expect(localMuteButton.getAttribute('aria-label')).toBe('Mute');
    localMuteButton.click();
    expect(callStore.voiceCall.toggleMute).toHaveBeenCalledOnce();
    expect(container.querySelector('[data-testid="call-secondary-stage-list"]')).toBeFalsy();
  });

  it('keeps two video participants in one column when videos have room', async () => {
    const videoTrackA = {
      attach: vi.fn(),
      detach: vi.fn()
    };
    const videoTrackB = {
      attach: vi.fn(),
      detach: vi.fn()
    };
    callStore.voiceCall.connected = true;
    callStore.voiceCall.isInAnyCall = true;
    callStore.voiceCall.roomId = 'room-1';
    callStore.voiceCall.participants = [
      {
        identity: 'viewer',
        login: 'alice',
        name: 'Alice',
        avatarUrl: null,
        isMuted: false,
        isLocal: true,
        connectionQuality: 'excellent',
        isCameraEnabled: true,
        videoTrack: videoTrackA,
        isScreenShareEnabled: false,
        screenShareTrack: null
      },
      {
        identity: 'user-2',
        login: 'bob',
        name: 'Bob',
        avatarUrl: null,
        isMuted: false,
        isLocal: false,
        connectionQuality: 'good',
        isCameraEnabled: true,
        videoTrack: videoTrackB,
        isScreenShareEnabled: false,
        screenShareTrack: null
      }
    ];

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false),
        activePanel: 'call',
        livekitUrl: 'wss://livekit.example.test'
      }
    });

    expect(container.textContent).not.toContain('Video (2)');
    const participantList = q(container, '[data-testid="call-participants-list"]');
    expect(participantList).toBeTruthy();
    expect(participantList!.className).not.toContain('@min-[368px]:grid-cols-2');
  });

  it('offers a switch action while connected to another room call', async () => {
    callStore.activeCallRooms.active = true;
    callStore.voiceCall.connected = true;
    callStore.voiceCall.isInAnyCall = true;
    callStore.voiceCall.roomId = 'other-room';

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false),
        activePanel: 'call',
        livekitUrl: 'wss://livekit.example.test'
      }
    });

    const joinButton = q(container, '[data-testid="call-join-button"]');
    await expect.element(joinButton).toBeEnabled();
    await expect.element(joinButton).toMatchTextContent('Switch call');
    expect(callStore.voiceCall.join).not.toHaveBeenCalled();
  });

  it('filters room members locally without changing the canonical total count', async () => {
    memberDirectoryMocks.listRoomMembers.mockResolvedValueOnce(
      memberPage([member(1), { ...member(2), displayName: 'Boris Member' }])
    );

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false)
      }
    });

    await vi.waitFor(() => {
      expect(renderedMemberTitles(container)).toHaveLength(2);
    });

    const input = container.querySelector('#room-member-search') as HTMLInputElement;
    input.value = 'bor';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await waitForMemberSearchDebounce();

    await vi.waitFor(() => {
      expect(renderedMemberTitles(container)).toEqual(['View profile of Boris Member']);
      expect(q(container, 'h1')?.textContent).toContain('Members (2)');
    });
    expect(memberDirectoryMocks.listRoomMembers).toHaveBeenCalledTimes(1);
  });

  it('keeps matching bots in their own section during member search', async () => {
    mockRoomMembers([
      { ...member(1), displayName: 'Helper Human' },
      {
        ...member(2),
        displayName: 'Helper Bot',
        isBot: true,
        presenceStatus: PresenceStatus.OFFLINE
      },
      { ...member(3), displayName: 'Other Bot', isBot: true }
    ]);

    const { container } = await render(RoomSidebarTestHarness, {
      props: { roomData: roomData([], 0, false) }
    });

    await vi.waitFor(() => {
      expect(memberGroupLabels(container)).toEqual(['Online (1)', 'Bots (2)']);
    });

    const input = container.querySelector('#room-member-search') as HTMLInputElement;
    input.value = 'helper';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await waitForMemberSearchDebounce();

    await vi.waitFor(() => {
      expect(memberGroupLabels(container)).toEqual(['Online (1)', 'Bots (1)']);
    });
    await vi.waitFor(() => {
      expect(renderedMemberTitles(memberGroup(container, 'Bots (1)'))).toEqual([
        'View profile of Helper Bot (BOT)'
      ]);
    });
    expect(q(container, 'h1')?.textContent).toContain('Members (3)');
    expect(memberDirectoryMocks.listRoomMembers).toHaveBeenCalledTimes(1);
  });

  it('keeps the member search fixed below a scroll-faded member list', async () => {
    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false)
      }
    });

    await vi.waitFor(() => {
      expect(renderedMemberTitles(container)).toHaveLength(1);
    });

    const searchBlock = q(container, '[data-testid="room-member-search-block"]');
    const memberList = q(container, '[data-testid="room-member-list"]');
    const scrollFader = memberList?.parentElement;

    expect(scrollFader?.nextElementSibling).toBe(searchBlock);
    expect(searchBlock?.classList).not.toContain('overflow-y-auto');
    expect(memberList?.classList).toContain('overflow-y-auto');
    expect(q(searchBlock!, 'form')).toHaveClass('chat-input-surface');
    expect(q(memberList!, 'nav[aria-label="Members"]')).toBeTruthy();
    expect(scrollFader?.querySelector('.bg-gradient-to-b')).toBeTruthy();
    expect(scrollFader?.querySelector('.bg-gradient-to-t')).toBeTruthy();
  });

  it('keeps room search fixed below its scroll-faded results', async () => {
    const searchStore = new MessageSearchStore({
      getStatus: vi.fn().mockResolvedValue({ state: MessageSearchState.READY, retryAfterMs: null }),
      searchMessages: vi.fn()
    });
    await searchStore.availability.ensureStatus();
    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'search',
        roomData: roomData([member(1)], 1, false),
        searchStore
      }
    });

    const searchBlock = q(container, '[data-testid="room-search-input-block"]');
    const scrollFader = searchBlock?.previousElementSibling;
    const scrollRegion = scrollFader?.querySelector('.overflow-y-auto');

    expect(scrollRegion).toBeTruthy();
    expect(searchBlock?.classList).not.toContain('overflow-y-auto');
    expect(q(searchBlock!, 'form')).toHaveClass('chat-input-surface');
    expect(scrollFader?.querySelector('.bg-gradient-to-b')).toBeTruthy();
    expect(scrollFader?.querySelector('.bg-gradient-to-t')).toBeTruthy();
  });

  it('clears the member search with the Chatto-styled clear button without refetching', async () => {
    memberDirectoryMocks.listRoomMembers.mockResolvedValueOnce(
      memberPage([member(1), { ...member(2), displayName: 'Boris Member' }])
    );

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false)
      }
    });

    await vi.waitFor(() => {
      expect(renderedMemberTitles(container)).toHaveLength(2);
    });

    const input = container.querySelector('#room-member-search') as HTMLInputElement;
    input.value = 'bor';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await waitForMemberSearchDebounce();

    await vi.waitFor(() => {
      expect(renderedMemberTitles(container)).toEqual(['View profile of Boris Member']);
    });

    const clearButton = q(
      container,
      'button[aria-label="Clear member search"]'
    ) as HTMLButtonElement;
    expect(clearButton).toHaveClass('field-action');
    clearButton.click();
    await tick();

    await vi.waitFor(() => {
      expect(input.value).toBe('');
      expect(renderedMemberTitles(container)).toHaveLength(2);
      expect(q(container, 'h1')?.textContent).toContain('Members (2)');
      expect(document.activeElement).toBe(input);
    });

    await new Promise((resolve) => setTimeout(resolve, 350));
    expect(memberDirectoryMocks.listRoomMembers).toHaveBeenCalledTimes(1);
  });

  it('shows an empty local search result without changing the canonical total count', async () => {
    memberDirectoryMocks.listRoomMembers.mockResolvedValueOnce(memberPage([member(1), member(2)]));

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false)
      }
    });

    await vi.waitFor(() => {
      expect(renderedMemberTitles(container)).toHaveLength(2);
    });

    const input = container.querySelector('#room-member-search') as HTMLInputElement;
    input.value = 'no-match';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await waitForMemberSearchDebounce();

    await vi.waitFor(() => {
      expect(container.textContent).toContain('No members found.');
      expect(q(container, 'h1')?.textContent).toContain('Members (2)');
      expect(renderedMemberTitles(container)).toEqual([]);
    });

    await new Promise((resolve) => setTimeout(resolve, 350));
    expect(memberDirectoryMocks.listRoomMembers).toHaveBeenCalledTimes(1);
  });

  it('filters the loaded member directory without refetching', async () => {
    const consoleErrorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    memberDirectoryMocks.listRoomMembers.mockResolvedValueOnce(
      memberPage([member(1), { ...member(2), displayName: 'Boris Member' }])
    );

    try {
      const { container } = await render(RoomSidebarTestHarness, {
        props: {
          roomData: roomData([], 0, false)
        }
      });

      await vi.waitFor(() => {
        expect(renderedMemberTitles(container)).toHaveLength(2);
      });

      const input = container.querySelector('#room-member-search') as HTMLInputElement;
      input.value = 'bor';
      input.dispatchEvent(new Event('input', { bubbles: true }));
      await waitForMemberSearchDebounce();

      await vi.waitFor(() => {
        expect(renderedMemberTitles(container)).toEqual(['View profile of Boris Member']);
      });
      expect(memberDirectoryMocks.listRoomMembers).toHaveBeenCalledTimes(1);
      // The virtualizer can resize the list while ResizeObserver delivers row sizes. Browsers
      // report that as a benign loop notification and deliver the rest in the next frame.
      const errors = consoleErrorSpy.mock.calls.filter(
        ([error]) => !String(error).includes('ResizeObserver loop')
      );
      expect(errors).toEqual([]);
    } finally {
      consoleErrorSpy.mockRestore();
    }
  });

  it('keeps away members present while showing the global away badge', async () => {
    const [user] = [member(1)];

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([user], 1, false)
      }
    });

    await expect.element(q(container, 'h1')).toMatchTextContent('Members (1)');
    await vi.waitFor(() => {
      expect(presenceBadge(container, 'Online')).toBeTruthy();
      expect(buttonByText(container, 'Online (1)')).toBeTruthy();
    });

    presence.set(user.id, PresenceStatus.AWAY);
    await tick();

    expect(presenceBadge(container, 'Away')).toBeTruthy();
    expect(buttonByText(container, 'Online (1)')).toBeTruthy();

    presence.set(user.id, PresenceStatus.ONLINE);
    await tick();

    expect(presenceBadge(container, 'Online')).toBeTruthy();
    expect(buttonByText(container, 'Online (1)')).toBeTruthy();
  });

  it('groups members by the known server presence instead of their member snapshot', async () => {
    const first = member(1);
    const second = member(2);
    presence.set(second.id, PresenceStatus.OFFLINE);
    memberDirectoryMocks.listRoomMembers.mockResolvedValueOnce(memberPage([first, second]));

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false)
      }
    });

    await vi.waitFor(() => {
      expect(memberGroupLabels(container)).toEqual(['Online (1)', 'Offline (1)']);
      expect(renderedMemberTitles(memberGroup(container, 'Online (1)'))).toEqual([
        'View profile of User 1'
      ]);
    });
  });

  it('keeps bots in their section across presence changes', async () => {
    const bot = { ...member(1), isBot: true };
    const human = member(2);
    mockRoomMembers([bot, human]);

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false)
      }
    });

    await vi.waitFor(() => {
      expect(memberGroupLabels(container)).toEqual(['Online (1)', 'Bots (1)']);
    });
    expect(presenceBadge(memberGroup(container, 'Bots (1)'), 'Online')).toBeTruthy();

    presence.set(bot.id, PresenceStatus.OFFLINE);
    await tick();
    await waitForPresenceGrouping();

    expect(memberGroupLabels(container)).toEqual(['Online (1)', 'Bots (1)']);
    expect(presenceBadge(memberGroup(container, 'Bots (1)'), 'Offline')).toBeFalsy();
    expect(
      memberGroup(container, 'Bots (1)').querySelector('[data-testid="room-member-card"] button')
    ).not.toHaveClass('*:opacity-50');

    presence.set(bot.id, PresenceStatus.AWAY);
    await tick();
    expect(memberGroupLabels(container)).toEqual(['Online (1)', 'Bots (1)']);
    expect(presenceBadge(memberGroup(container, 'Bots (1)'), 'Away')).toBeTruthy();

    presence.set(human.id, PresenceStatus.OFFLINE);
    await tick();
    await waitForPresenceGrouping();

    expect(memberGroupLabels(container)).toEqual(['Bots (1)', 'Offline (1)']);
    expect(renderedMemberTitles(memberGroup(container, 'Bots (1)'))).toEqual([
      'View profile of User 1 (BOT)'
    ]);
  });

  it('shows presence immediately while debouncing member group movement', async () => {
    const first = member(1);
    const second = member(2);
    memberDirectoryMocks.listRoomMembers.mockResolvedValueOnce(memberPage([first, second]));

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false)
      }
    });

    await vi.waitFor(() => {
      expect(buttonByText(container, 'Online (2)')).toBeTruthy();
    });

    presence.set(first.id, PresenceStatus.OFFLINE);
    await tick();

    expect(presenceBadge(container, 'Offline')).toBeTruthy();
    expect(buttonByText(container, 'Online (2)')).toBeTruthy();
    expect(buttonByText(container, 'Offline (1)')).toBeFalsy();

    await waitForPresenceGrouping(PRESENCE_GROUPING_DEBOUNCE_MS - 100);
    presence.set('unrelated-user', PresenceStatus.ONLINE);
    await tick();
    await waitForPresenceGrouping(200);

    expect(buttonByText(container, 'Online (1)')).toBeTruthy();
    expect(buttonByText(container, 'Offline (1)')).toBeTruthy();
    expect(container.querySelectorAll('[data-room-group-id].border-t')).toHaveLength(2);
  });

  it('separates an offline-only member group from member search', async () => {
    memberDirectoryMocks.listRoomMembers.mockResolvedValueOnce(
      memberPage([{ ...member(1), presenceStatus: PresenceStatus.OFFLINE }])
    );

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false)
      }
    });

    await vi.waitFor(() => {
      expect(buttonByText(container, 'Offline (1)')).toBeTruthy();
    });

    expect(buttonByText(container, 'Online (1)')).toBeFalsy();
    expect(container.querySelectorAll('[data-room-group-id].border-t')).toHaveLength(1);
  });

  it('coalesces a burst of presence-driven member group movement', async () => {
    const first = member(1);
    const second = member(2);
    memberDirectoryMocks.listRoomMembers.mockResolvedValueOnce(memberPage([first, second]));

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false)
      }
    });

    await vi.waitFor(() => {
      expect(buttonByText(container, 'Online (2)')).toBeTruthy();
    });

    presence.set(first.id, PresenceStatus.OFFLINE);
    await tick();
    await waitForPresenceGrouping(PRESENCE_GROUPING_DEBOUNCE_MS - 100);

    presence.set(second.id, PresenceStatus.OFFLINE);
    await tick();
    await waitForPresenceGrouping(200);

    expect(buttonByText(container, 'Online (2)')).toBeTruthy();
    expect(buttonByText(container, 'Offline (2)')).toBeFalsy();

    await waitForPresenceGrouping(PRESENCE_GROUPING_DEBOUNCE_MS);
    expect(buttonByText(container, 'Online (2)')).toBeFalsy();
    expect(buttonByText(container, 'Offline (2)')).toBeTruthy();
  });

  it('moves only the current user between presence groups immediately', async () => {
    const current = member(1);
    const other = member(2);
    memberDirectoryMocks.listRoomMembers.mockResolvedValueOnce(memberPage([current, other]));

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false),
        currentUserId: current.id
      }
    });

    await vi.waitFor(() => {
      expect(buttonByText(container, 'Online (2)')).toBeTruthy();
    });

    presence.set(other.id, PresenceStatus.OFFLINE);
    await tick();
    presence.set(current.id, PresenceStatus.OFFLINE);
    await tick();

    expect(buttonByText(container, 'Offline (1)')).toBeTruthy();
    expect(buttonByText(container, 'Online (1)')).toBeTruthy();

    await waitForPresenceGrouping();
    expect(buttonByText(container, 'Online (1)')).toBeFalsy();
    expect(buttonByText(container, 'Offline (2)')).toBeTruthy();
  });

  it('does not postpone group movement for online-like status churn', async () => {
    const first = member(1);
    const second = member(2);
    memberDirectoryMocks.listRoomMembers.mockResolvedValueOnce(memberPage([first, second]));

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([], 0, false),
        currentUserId: second.id
      }
    });

    await vi.waitFor(() => {
      expect(buttonByText(container, 'Online (2)')).toBeTruthy();
    });

    presence.set(first.id, PresenceStatus.OFFLINE);
    await tick();
    await waitForPresenceGrouping(PRESENCE_GROUPING_DEBOUNCE_MS - 100);

    presence.set(second.id, PresenceStatus.AWAY);
    await tick();
    await waitForPresenceGrouping(200);

    expect(buttonByText(container, 'Online (1)')).toBeTruthy();
    expect(buttonByText(container, 'Offline (1)')).toBeTruthy();
  });

  it('calls onClose when the room extras close button is clicked', async () => {
    const onClose = vi.fn();
    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([member(1)], 1, false),
        onClose
      }
    });

    const closeButton = container.querySelector(
      '[aria-label="Hide room extras"]'
    ) as HTMLButtonElement | null;
    expect(closeButton).toBeTruthy();

    closeButton!.click();
    await tick();

    expect(onClose).toHaveBeenCalledOnce();
  });

  it.each(['members', 'search', 'files', 'pins', 'call'] as const)(
    'uses one back arrow to exit the %s overlay',
    async (activePanel) => {
      const onClose = vi.fn();
      const { container } = await render(RoomSidebarTestHarness, {
        props: {
          roomData: roomData([member(1)], 1, false),
          activePanel,
          presentation: 'overlay',
          onClose
        }
      });
      const exits = container.querySelectorAll<HTMLButtonElement>(
        '[aria-label="Hide room extras"]'
      );
      expect(exits).toHaveLength(1);
      expect(exits[0].querySelector('[class~="icon-[uil--arrow-left]"]')).toBeTruthy();
      expect(container.querySelector('[class~="icon-[uil--times]"]')).toBeNull();
      exits[0].click();
      await tick();
      expect(onClose).toHaveBeenCalledOnce();
    }
  );

  it('shows a desktop call maximize action and toggles to minimize copy', async () => {
    callStore.voiceCall.connected = true;
    callStore.voiceCall.roomId = 'room-1';
    const onToggleMaximized = vi.fn();
    const fullscreenTargets: Element[] = [];
    const requestFullscreen = vi
      .spyOn(HTMLElement.prototype, 'requestFullscreen')
      .mockImplementation(function (this: HTMLElement) {
        fullscreenTargets.push(this);
        return Promise.resolve();
      });
    const { container, rerender } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'call',
        hasActiveCall: true,
        livekitUrl: 'wss://livekit.example.test',
        roomData: roomData([member(1)], 1, false),
        onToggleMaximized
      }
    });

    const maximizeButton = container.querySelector(
      '[aria-label="Maximise call"]'
    ) as HTMLButtonElement | null;
    expect(maximizeButton).toBeTruthy();
    expect(maximizeButton!.querySelector('[class~="icon-[mdi--arrow-expand-left]"]')).toBeTruthy();
    const normalFullscreenButton = container.querySelector(
      '[aria-label="Fullscreen call"]'
    ) as HTMLButtonElement | null;
    expect(normalFullscreenButton).toBeTruthy();
    expect(
      normalFullscreenButton!.querySelector('[class~="icon-[mdi--monitor-share]"]')
    ).toBeTruthy();

    maximizeButton!.click();
    await tick();

    expect(onToggleMaximized).toHaveBeenCalledOnce();

    await rerender({
      activePanel: 'call',
      hasActiveCall: true,
      livekitUrl: 'wss://livekit.example.test',
      roomData: roomData([member(1)], 1, false),
      maximized: true,
      onToggleMaximized
    });

    const minimizeButton = container.querySelector(
      '[aria-label="Minimise call"]'
    ) as HTMLButtonElement | null;
    expect(minimizeButton).toBeTruthy();
    expect(
      minimizeButton!.querySelector('[class~="icon-[mdi--arrow-collapse-right]"]')
    ).toBeTruthy();
    const fullscreenButton = container.querySelector(
      '[aria-label="Fullscreen call"]'
    ) as HTMLButtonElement | null;
    expect(fullscreenButton).toBeTruthy();
    expect(fullscreenButton!.querySelector('[class~="icon-[mdi--monitor-share]"]')).toBeTruthy();

    fullscreenButton!.click();
    await Promise.resolve();

    expect(requestFullscreen).toHaveBeenCalledOnce();
    expect(fullscreenTargets[0].getAttribute('aria-label')).toBe('Room extras');
    requestFullscreen.mockRestore();
  });

  it('returns from an overlay profile to Members before closing the pane', async () => {
    const onBackToMembers = vi.fn();
    const onClose = vi.fn();
    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        roomData: roomData([member(1)], 1, false),
        presentation: 'overlay',
        activeProfileUserId: member(1).id,
        onBackToMembers,
        onClose
      }
    });
    const back = container.querySelector<HTMLButtonElement>('[aria-label="Members"]')!;
    expect(back.querySelector('[class~="icon-[uil--arrow-left]"]')).toBeTruthy();
    expect(container.querySelector('[aria-label="Hide room extras"]')).toBeNull();
    back.click();
    expect(onBackToMembers).toHaveBeenCalledOnce();
    expect(onClose).not.toHaveBeenCalled();
  });

  it.each(['desktop', 'overlay'] as const)(
    'keeps a header exit that leaves fullscreen without closing the call in %s',
    async (presentation) => {
      callStore.voiceCall.connected = true;
      callStore.voiceCall.roomId = 'room-1';
      const exitFullscreen = vi.spyOn(document, 'exitFullscreen').mockResolvedValue();
      const props = {
        presentation,
        activePanel: 'call' as const,
        hasActiveCall: true,
        livekitUrl: 'wss://livekit.example.test',
        roomData: roomData([member(1)], 1, false),
        onToggleMaximized: vi.fn(),
        onClose: vi.fn()
      };
      const { container, rerender } = await render(RoomSidebarTestHarness, { props });
      const sidebar = container.querySelector<HTMLElement>('[aria-label="Room extras"]')!;
      const matches = sidebar.matches.bind(sidebar);
      vi.spyOn(sidebar, 'matches').mockImplementation(
        (selector) => selector === ':fullscreen' || matches(selector)
      );
      const fullscreenElement = vi.spyOn(document, 'fullscreenElement', 'get');
      fullscreenElement.mockReturnValue(sidebar);
      document.dispatchEvent(new Event('fullscreenchange'));
      await tick();

      try {
        expect(container.querySelector('[aria-label="Hide room extras"]')).toBeFalsy();
        expect(container.querySelector('[aria-label="Maximise call"]')).toBeFalsy();
        expect(container.querySelector('[aria-label="Resize room extras pane"]')).toBeFalsy();
        expect(q(container, '[data-testid="call-stage-grid"]')).toBeTruthy();
        expect(q(container, '[data-testid="call-participants-list"]')).toBeFalsy();

        expect(container.querySelector('[aria-label="Fullscreen call"]')).toBeFalsy();
        expect(q(container, '[data-testid="call-exit-fullscreen-button"]')).toBeNull();
        const close = container.querySelector<HTMLButtonElement>(
          '[aria-label="Exit fullscreen call"]'
        )!;
        expect(close.closest('[data-page-reveal]')?.textContent).toContain('Call');
        expect(
          close.querySelector(
            presentation === 'overlay'
              ? '[class~="icon-[uil--arrow-left]"]'
              : '[class~="icon-[uil--times]"]'
          )
        ).toBeTruthy();
        close.click();
        await Promise.resolve();
        expect(exitFullscreen).toHaveBeenCalledOnce();
        expect(props.onClose).not.toHaveBeenCalled();
        expect(callStore.voiceCall.connected).toBe(true);

        // Ending the call also ends fullscreen.
        await rerender({ ...props, hasActiveCall: false });
        expect(exitFullscreen).toHaveBeenCalledTimes(2);
      } finally {
        fullscreenElement.mockRestore();
        exitFullscreen.mockRestore();
        vi.mocked(sidebar.matches).mockRestore();
        document.dispatchEvent(new Event('fullscreenchange'));
      }
    }
  );

  it.each([
    { hasActiveCall: false, connected: false, roomId: null },
    { hasActiveCall: true, connected: false, roomId: null },
    { hasActiveCall: true, connected: false, roomId: 'room-1' },
    { hasActiveCall: true, connected: true, roomId: 'other-room' }
  ])('hides call layout actions when not participating: %j', async (state) => {
    callStore.voiceCall.connected = state.connected;
    callStore.voiceCall.roomId = state.roomId;
    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'call',
        hasActiveCall: state.hasActiveCall,
        livekitUrl: 'wss://livekit.example.test',
        roomData: roomData([member(1)], 1, false),
        onToggleMaximized: vi.fn()
      }
    });

    expect(container.querySelector('[aria-label="Maximise call"]')).toBeFalsy();
    expect(container.querySelector('[aria-label="Fullscreen call"]')).toBeFalsy();
  });

  it('keeps call fullscreen available in overlay but maximizes only on desktop', async () => {
    callStore.voiceCall.connected = true;
    callStore.voiceCall.roomId = 'room-1';
    const onToggleMaximized = vi.fn();
    const { container, rerender } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'members',
        roomData: roomData([member(1)], 1, false),
        onToggleMaximized
      }
    });

    expect(container.querySelector('[aria-label="Maximise call"]')).toBeFalsy();
    expect(container.querySelector('[aria-label="Fullscreen call"]')).toBeFalsy();

    await rerender({
      activePanel: 'files',
      roomData: roomData([member(1)], 1, false),
      onToggleMaximized
    });
    expect(container.querySelector('[aria-label="Maximise call"]')).toBeFalsy();
    expect(container.querySelector('[aria-label="Fullscreen call"]')).toBeFalsy();

    await rerender({
      activePanel: 'call',
      hasActiveCall: true,
      presentation: 'overlay',
      livekitUrl: 'wss://livekit.example.test',
      roomData: roomData([member(1)], 1, false),
      onToggleMaximized
    });
    expect(container.querySelector('[aria-label="Maximise call"]')).toBeFalsy();
    expect(container.querySelector('[aria-label="Fullscreen call"]')).toBeTruthy();
  });

  it('renders overlay presentation without desktop resizing chrome', async () => {
    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        presentation: 'overlay',
        roomData: roomData([member(1)], 1, false)
      }
    });

    const sidebar = container.querySelector('[aria-label="Room extras"]') as HTMLElement | null;
    expect(sidebar).toBeTruthy();
    expect(sidebar!.style.width).toBe('');
    expect(container.querySelector('[aria-label="Resize room extras pane"]')).toBeFalsy();
  });

  it('renders an empty files panel', async () => {
    attachmentMocks.listRoomAttachments.mockResolvedValue({
      items: [],
      totalCount: 0,
      hasMore: false
    });

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'files',
        roomData: roomData([member(1)], 1, false)
      }
    });

    await expect.element(q(container, 'h1')).toMatchTextContent('Files');
    await vi.waitFor(() => {
      expect(container.textContent).toContain('No files in this room yet.');
    });
    expect(container.querySelector('[aria-label="Members"]')).toBeFalsy();
  });

  it('keeps the file list clear while its first page loads', async () => {
    attachmentMocks.listRoomAttachments.mockReturnValue(new Promise(() => {}));

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'files',
        roomData: roomData([member(1)], 1, false)
      }
    });

    await tick();
    const fileList = q(container, 'nav[aria-label="Files"]');
    expect(fileList?.getAttribute('aria-busy')).toBe('true');
    expect(fileList?.querySelector('.skeleton')).toBeNull();
    expect(fileList?.textContent).not.toContain('No files in this room yet.');
  });

  it('keeps the files panel usable when attachment loading fails', async () => {
    const consoleErrorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    attachmentMocks.listRoomAttachments.mockRejectedValue(new Error('attachments unavailable'));

    try {
      const { container } = await render(RoomSidebarTestHarness, {
        props: {
          activePanel: 'files',
          roomData: roomData([member(1)], 1, false)
        }
      });

      await expect.element(q(container, 'h1')).toMatchTextContent('Files');
      await vi.waitFor(() => {
        expect(container.textContent).toContain('No files in this room yet.');
      });
      expect(container.querySelector('[data-testid="room-files-load-more-sentinel"]')).toBeFalsy();
      expect(consoleErrorSpy).toHaveBeenCalled();
    } finally {
      consoleErrorSpy.mockRestore();
    }
  });

  it('previews room files, separately opens their messages, and automatically loads more', async () => {
    const onOpenFileMessage = vi.fn();
    attachmentMocks.listRoomAttachments
      .mockResolvedValueOnce({
        items: [roomFile('root-message', null, 'root.txt')],
        totalCount: 2,
        hasMore: true
      })
      .mockResolvedValueOnce({
        items: [roomFile('thread-message', 'thread-root', 'thread.txt')],
        totalCount: 2,
        hasMore: false
      });

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'files',
        roomData: roomData([member(1)], 1, false),
        onOpenFileMessage
      }
    });

    await expect.element(q(container, 'h1')).toMatchTextContent('Files');
    await vi.waitFor(() => {
      expect(container.textContent).toContain('root.txt');
      expect(container.querySelector('[data-testid="room-files-load-more-sentinel"]')).toBeTruthy();
      expect(MockIntersectionObserver.instances).toHaveLength(1);
    });

    buttonByText(container, 'root.txt')!.click();
    await tick();
    expect(onOpenFileMessage).not.toHaveBeenCalled();
    expect(attachmentMocks.pushState).toHaveBeenCalledWith('', {
      modal: {
        type: 'attachmentViewer',
        serverId: 'test-server',
        roomId: 'room-1',
        eventId: 'root-message',
        items: [roomFile('root-message', null, 'root.txt').attachment],
        index: 0
      }
    });
    attachmentMocks.pushState.mockClear();
    container.querySelector<HTMLButtonElement>('[data-testid="room-file-message"]')!.click();
    expect(onOpenFileMessage).toHaveBeenCalledWith('root-message', null);
    expect(attachmentMocks.pushState).not.toHaveBeenCalled();

    MockIntersectionObserver.instances[0].trigger();
    await tick();

    await vi.waitFor(() => {
      expect(attachmentMocks.listRoomAttachments).toHaveBeenCalledWith({
        roomId: 'room-1',
        limit: 50,
        offset: 1,
        thumbnail: {
          width: 120,
          height: 120,
          fit: ImageFitMode.COVER
        }
      });
      expect(container.textContent).toContain('thread.txt');
      expect(container.querySelector('[data-testid="room-files-load-more-sentinel"]')).toBeFalsy();
    });

    buttonByText(container, 'thread.txt')!.click();
    await tick();
    expect(onOpenFileMessage).toHaveBeenCalledTimes(1);
    expect(attachmentMocks.pushState).toHaveBeenCalledWith('', {
      modal: expect.objectContaining({
        eventId: 'thread-message',
        items: [roomFile('thread-message', 'thread-root', 'thread.txt').attachment],
        index: 0
      })
    });
    attachmentMocks.pushState.mockClear();
    container.querySelectorAll<HTMLButtonElement>('[data-testid="room-file-message"]')[1].click();
    expect(onOpenFileMessage).toHaveBeenCalledWith('thread-message', 'thread-root');
    expect(attachmentMocks.pushState).not.toHaveBeenCalled();
  });

  it('groups room files by date and appends loaded pages into the matching groups', async () => {
    const fileGroupingNow = new Date('2026-06-17T12:00:00Z');

    attachmentMocks.listRoomAttachments
      .mockResolvedValueOnce({
        items: [
          roomFile('today-message', null, 'today.txt', '2026-06-17T08:00:00Z'),
          roomFile('yesterday-message', null, 'yesterday.txt', '2026-06-16T08:00:00Z')
        ],
        totalCount: 5,
        hasMore: true
      })
      .mockResolvedValueOnce({
        items: [
          roomFile('week-message', null, 'week.txt', '2026-06-15T08:00:00Z'),
          roomFile('month-message', null, 'month.txt', '2026-06-10T08:00:00Z'),
          roomFile('older-month-message', null, 'older-month.txt', '2026-05-21T08:00:00Z')
        ],
        totalCount: 5,
        hasMore: false
      });

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'files',
        roomData: roomData([member(1)], 1, false),
        fileGroupingNow
      }
    });

    // The virtualizer mounts rows after it measures its viewport.
    await vi.waitFor(() => {
      expect(roomFileGroupHeadings(container)).toEqual(['Today', 'Yesterday']);
    });
    expect(container.querySelectorAll('[data-room-group-id].border-t')).toHaveLength(1);
    expect(roomFileRowLabels(container)).toHaveLength(2);
    expect(roomFileRowLabels(container)[0]).toContain('today.txt');
    expect(roomFileRowLabels(container)[1]).toContain('yesterday.txt');

    const yesterdayHeading = roomFileGroupHeading(container, 'Yesterday');
    await expect.element(yesterdayHeading).toHaveAttribute('aria-expanded', 'true');
    yesterdayHeading?.click();
    await expect.element(yesterdayHeading).toHaveAttribute('aria-expanded', 'false');
    await vi.waitFor(() => expect(roomFileRowLabels(container)).toHaveLength(1));
    yesterdayHeading?.click();
    await expect.element(yesterdayHeading).toHaveAttribute('aria-expanded', 'true');

    MockIntersectionObserver.instances[0].trigger();
    await vi.waitFor(() => {
      expect(roomFileGroupHeadings(container)).toEqual([
        'Today',
        'Yesterday',
        'This week',
        'This month',
        'May 2026'
      ]);
    });
    expect(container.querySelectorAll('[data-room-group-id].border-t')).toHaveLength(4);
    const labels = roomFileRowLabels(container);
    expect(labels).toHaveLength(5);
    expect(labels.filter((label) => label.includes('today.txt'))).toHaveLength(1);
    expect(labels[2]).toContain('week.txt');
    expect(labels[3]).toContain('month.txt');
    expect(labels[4]).toContain('older-month.txt');
  });

  it('renders only the file rows near the visible part of a long file list', async () => {
    const fileGroupingNow = new Date('2026-06-17T12:00:00Z');
    const files = Array.from({ length: 150 }, (_, index) =>
      roomFile(`message-${index}`, null, `file-${index}.txt`, '2026-06-17T08:00:00Z')
    );
    attachmentMocks.listRoomAttachments.mockResolvedValueOnce({
      items: files,
      totalCount: 300,
      hasMore: true
    });

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'files',
        roomData: roomData([member(1)], 1, false),
        fileGroupingNow
      }
    });

    await vi.waitFor(() => {
      expect(roomFileRowLabels(container)[0]).toContain('file-0.txt');
    });
    expect(roomFileRowLabels(container).length).toBeLessThan(30);
    // The load-more sentinel follows the full virtual height, not the mounted rows.
    expect(container.querySelector('[data-testid="room-files-load-more-sentinel"]')).toBeTruthy();

    const viewport = q(container, '[data-testid="room-file-list"]')!;
    viewport.scrollTop = viewport.scrollHeight;
    await vi.waitFor(() => {
      expect(roomFileRowLabels(container).some((label) => label.includes('file-149.txt'))).toBe(
        true
      );
    });
    expect(roomFileRowLabels(container).some((label) => label.includes('file-0.txt'))).toBe(false);
    expect(roomFileRowLabels(container).length).toBeLessThan(30);
  });

  it('localizes room file date groups with the active locale', async () => {
    await loadLocaleMessages('de-DE');
    setReactiveLocale('de-DE');
    const fileGroupingNow = new Date('2026-06-17T12:00:00Z');

    attachmentMocks.listRoomAttachments.mockResolvedValueOnce({
      items: [
        roomFile('today-message', null, 'today.txt', '2026-06-17T08:00:00Z'),
        roomFile('yesterday-message', null, 'yesterday.txt', '2026-06-16T08:00:00Z'),
        roomFile('week-message', null, 'week.txt', '2026-06-15T08:00:00Z'),
        roomFile('month-message', null, 'month.txt', '2026-06-10T08:00:00Z'),
        roomFile('older-month-message', null, 'older-month.txt', '2026-05-21T08:00:00Z')
      ],
      totalCount: 5,
      hasMore: false
    });

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'files',
        roomData: roomData([member(1)], 1, false),
        fileGroupingNow
      }
    });

    await vi.waitFor(() => {
      expect(roomFileGroupHeadings(container)).toEqual([
        'Heute',
        'Gestern',
        'Diese Woche',
        'Dieser Monat',
        'Mai 2026'
      ]);
    });
  });

  it('falls back to a file icon when a video thumbnail fails to load', async () => {
    attachmentMocks.listRoomAttachments.mockResolvedValueOnce({
      items: [roomVideoFile('clip.mp4')],
      totalCount: 1,
      hasMore: false
    });
    attachmentMocks.refreshAssetUrls.mockResolvedValueOnce(new Map());

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'files',
        roomData: roomData([member(1)], 1, false)
      }
    });

    await vi.waitFor(() => {
      const image = container.querySelector('img[src^="data:image/gif"]');
      expect(image).toBeTruthy();
      image!.dispatchEvent(new Event('error'));
    });

    await vi.waitFor(() => {
      expect(container.querySelector('img[src^="data:image/gif"]')).toBeFalsy();
      expect(container.querySelector('[class~="icon-[mdi--file-video-outline]"]')).toBeTruthy();
    });
  });

  it('renders an icon instead of a broken thumbnail for audio files', async () => {
    attachmentMocks.listRoomAttachments.mockResolvedValueOnce({
      items: [roomAudioFile('song.mp3')],
      totalCount: 1,
      hasMore: false
    });

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        activePanel: 'files',
        roomData: roomData([member(1)], 1, false)
      }
    });

    await vi.waitFor(() => {
      expect(container.textContent).toContain('song.mp3');
      expect(container.querySelector('img')).toBeFalsy();
      expect(container.querySelector('[class~="icon-[mdi--file-music-outline]"]')).toBeTruthy();
    });
  });

  it('shows the room removal action for other members when allowed', async () => {
    mockRoomMembers([
      { ...member(0), id: 'viewer', displayName: 'Viewer' },
      { ...member(1), id: 'other', displayName: 'Other Member' }
    ]);

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        currentUserId: 'viewer',
        canBanRoomMembers: true,
        roomData: roomData([], 0, false)
      }
    });

    await vi.waitFor(() => {
      expect(q(container, '[aria-label="View profile of Other Member"]')).toBeTruthy();
    });
    (q(container, '[aria-label="View profile of Other Member"]') as HTMLButtonElement).click();
    await vi.waitFor(() => {
      expect(container.textContent).toContain('Remove from room');
    });
    expect(container.textContent).not.toContain('Remove from conversation');
  });

  async function openConversationMemberMenu(canBanRoomMembers: boolean, target = 'Other Member') {
    mockRoomMembers([
      { ...member(0), id: 'viewer', displayName: 'Viewer' },
      { ...member(1), id: 'other', displayName: 'Other Member' }
    ]);
    const data = roomData([], 0, false);
    const view = await render(RoomSidebarTestHarness, {
      props: {
        currentUserId: 'viewer',
        canBanRoomMembers,
        roomData: {
          ...data,
          room: { ...data.room, isConversation: true },
          isConversationMember: true
        }
      }
    });
    await view.getByRole('button', { name: `View profile of ${target}` }).click();
    await expect.element(view.getByTestId('copy-user-id')).toBeInTheDocument();
    return view;
  }

  it.each([false, true])(
    'lets a conversation member remove a peer with canBanRoomMembers=%s',
    async (canModerate) => {
      const { container, getByRole } = await openConversationMemberMenu(canModerate);
      expect(!!buttonByText(container, 'Moderate…')).toBe(canModerate);
      await getByRole('button', { name: 'Remove from conversation' }).click();
      const confirm = getByRole('dialog', { name: 'Remove from conversation' });
      await expect.element(confirm).toMatchTextContent('They can be added again.');
      await expect.element(confirm).toMatchTextContent('others can see that you removed them');
      expect(container.querySelector('#remove-room-user-reason')).toBeNull();
      expect(container.querySelector('#remove-room-user-suspension')).toBeNull();
      expect(rooms.removeMember).not.toHaveBeenCalled();
      await confirm.getByRole('button', { name: 'Remove from conversation' }).click();
      await vi.waitFor(() => expect(rooms.removeMember).toHaveBeenCalledOnce());
      expect(receivedRequest(rooms.removeMember)).toMatchObject({
        roomId: 'room-1',
        userId: 'other'
      });
      expect(rooms.removeUser).not.toHaveBeenCalled();
    }
  );

  it('requires a reason and sends the selected suspension only for moderation', async () => {
    const { getByRole } = await openConversationMemberMenu(true);
    await getByRole('button', { name: 'Moderate…' }).click();
    const dialog = getByRole('dialog', { name: 'Remove Other Member from the conversation' });
    await expect
      .element(dialog)
      .toMatchTextContent('The conversation history will not show your name or reason.');
    const submit = dialog.getByRole('button', { name: 'Remove from conversation' });
    await expect.element(submit).toBeDisabled();
    const suspension = getByRole('combobox', { name: 'Suspension period' });
    await expect.element(suspension).toHaveValue('none');
    await suspension.selectOptions('indefinite');
    await getByRole('textbox', { name: 'Reason' }).fill('Repeated spam');
    await submit.click();
    await vi.waitFor(() => expect(rooms.removeUser).toHaveBeenCalledOnce());
    expect(receivedRequest(rooms.removeUser)).toMatchObject({
      roomId: 'room-1',
      userId: 'other',
      reason: 'Repeated spam',
      suspension: { case: 'suspendIndefinitely', value: true }
    });
    expect(rooms.removeMember).not.toHaveBeenCalled();
  });

  it('does not offer either action on the viewer’s own profile', async () => {
    const { container } = await openConversationMemberMenu(true, 'Viewer');
    expect(container.textContent).not.toContain('Remove from conversation');
    expect(container.textContent).not.toContain('Moderate…');
    expect(container.textContent).not.toContain('Remove from room');
  });

  it('hides the room removal action when member moderation is disabled', async () => {
    mockRoomMembers([
      { ...member(0), id: 'viewer', displayName: 'Viewer' },
      { ...member(1), id: 'other', displayName: 'Other Member' }
    ]);

    const { container } = await render(RoomSidebarTestHarness, {
      props: {
        currentUserId: 'viewer',
        canBanRoomMembers: false,
        roomData: roomData([], 0, false)
      }
    });

    await vi.waitFor(() => {
      expect(q(container, '[aria-label="View profile of Other Member"]')).toBeTruthy();
    });
    (q(container, '[aria-label="View profile of Other Member"]') as HTMLButtonElement).click();
    await vi.waitFor(() => {
      expect(q(container, '[data-testid="copy-user-id"]')).toBeTruthy();
    });

    expect(container.textContent).not.toContain('Remove from room');
  });
});
