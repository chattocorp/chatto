import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { LocalRoleAssignment } from '@chatto/api-types/api/v1/role_assignments_pb';
import { PrivilegedAssignmentSelection } from '@chatto/api-types/api/v1/viewer_pb';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import { tick } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import '../../app.css';
import { refreshServerQueries } from '$lib/query/queryClient';
import { q } from '$lib/test-utils';
import { toast } from '$lib/ui/toast';

import { presencePreferences } from '$lib/state/server/presencePreference';
import { ServerPresence } from '@chatto/client/server/presence';
import { UserStore } from '@chatto/client/server/users';
import { setPresenceStatus } from '$lib/state/server/presenceTracking';
import { deleteCustomStatus, setCustomStatus } from '@chatto/client/api/userStatus';
import type { AppUiState } from '$lib/state/appUi.svelte';
import { getRoomSidebarPanelState } from '$lib/storage/roomSidebarPanel';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';
import CurrentUserBarTestHarness from './CurrentUserBarTestHarness.svelte';

let presencePreference: ReturnType<typeof presencePreferences.get>;
let presence: ServerPresence;

vi.mock('@chatto/client/api/userStatus', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@chatto/client/api/userStatus')>()),
  deleteCustomStatus: vi.fn(async () => null),
  setCustomStatus: vi.fn(async (_config, status) => ({ ...status }))
}));

vi.mock('$lib/state/server/presenceTracking', () => ({
  refreshPresencePreference: vi.fn(),
  setPresenceStatus: vi.fn(async (scope, mode) => {
    presencePreferences.get(scope).accept(mode, 'saved');
  })
}));

function computedBackgroundColor(color: string): string {
  const element = document.createElement('span');
  element.style.backgroundColor = color;
  document.body.append(element);
  const computed = window.getComputedStyle(element).backgroundColor;
  element.remove();
  return computed;
}

type MockRoomMember = {
  id: string;
  login: string;
  displayName: string;
  avatarUrl: string | null;
  presenceStatus: PresenceStatus;
};

type MockRoom = {
  id: string;
  name: string;
  type: RoomKind;
  members: MockRoomMember[];
};

const {
  voiceCallState,
  roomsState,
  inputCapabilities,
  customStatusEditorModuleLoaded,
  projectionState,
  privilegedModeActions
} = vi.hoisted(() => ({
  voiceCallState: {
    canUseVoice: true,
    canUseCamera: true,
    canScreenShare: true,
    connected: false,
    participants: [] as { isLocal: boolean; connectionQuality: 'poor' | 'lost' | 'excellent' }[],
    roomId: null as string | null,
    isMuted: false,
    refreshDevices: vi.fn(),
    audioDevices: [],
    audioOutputDevices: [],
    videoDevices: [],
    isMicrophonePending: false,
    isCameraEnabled: false,
    isCameraPending: false,
    isScreenShareEnabled: false,
    isScreenSharePending: false,
    isNativeScreenSharePending: false,
    getAudioLevel: () => ({ isSpeaking: false, audioLevel: 0 }),
    toggleMute: vi.fn(),
    toggleCamera: vi.fn(),
    toggleScreenShare: vi.fn(),
    startNativeScreenShare: vi.fn(),
    leave: vi.fn()
  },
  roomsState: {
    rooms: [
      {
        id: 'room-1',
        name: 'general',
        // RoomKind.CHANNEL; vi.hoisted cannot reference module imports.
        type: 1 as RoomKind,
        members: []
      }
    ] as MockRoom[]
  },
  inputCapabilities: {
    prefersTouchActions: false,
    supportsHoverActions: true
  },
  customStatusEditorModuleLoaded: vi.fn(),
  projectionState: {
    rooms: new Map(),
    viewer: null as null | {
      privilegedMode?: {
        roleSelection?: { availableRoles: string[]; hasProtectedLocalAssignments?: boolean };
        available: boolean;
        active: boolean;
        expiresAt?: { toDate(): Date };
      };
    }
  },
  privilegedModeActions: {
    listAssignments: vi.fn(),
    set: vi.fn(),
    expire: vi.fn()
  }
}));
const navigation = vi.hoisted(() => ({
  goto: vi.fn(),
  pushState: vi.fn()
}));

vi.mock('$lib/state/activeServer.svelte', () => ({
  getActiveServer: () => 'origin'
}));

vi.mock(
  '$lib/state/server/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

let server: TestServerScope;

vi.mock('$app/navigation', () => ({
  goto: navigation.goto,
  pushState: navigation.pushState
}));

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveBotOwnerUserId: (_userId: string, fallback: string | null) => fallback,
  getLiveBio: () => null,
  getLiveTimezone: () => null,
  getLiveLogin: (_userId: string, fallback: string) => fallback,
  getLiveAvatarUrl: (_userId: string, fallback: string | null) => fallback,
  getLiveAvatarUrlLarge: (_userId: string, fallback: string | null) => fallback,
  isCustomStatusActive: (status: unknown) => !!status,
  getLiveCustomStatus: (_userId: string, fallback: unknown) => fallback,
  getLiveDisplayName: (_userId: string, fallback: string) => fallback
}));

vi.mock('$lib/utils/inputCapabilities', () => ({
  prefersTouchActions: () => inputCapabilities.prefersTouchActions,
  supportsHoverActions: () => inputCapabilities.supportsHoverActions
}));

vi.mock('./UserCustomStatusEditor.svelte', async (importOriginal) => {
  customStatusEditorModuleLoaded();
  return importOriginal();
});

describe('CurrentUserBar', () => {
  beforeEach(() => {
    document.documentElement.dir = 'ltr';
    localStorage.clear();
    sessionStorage.clear();
    presence = new ServerPresence();
    server = createTestServerScope({
      serverId: 'origin',
      api: { listAssignments: privilegedModeActions.listAssignments },
      viewer: {
        id: 'user-1',
        login: 'alice',
        displayName: 'Alice',
        avatarUrl: null,
        presenceStatus: PresenceStatus.OFFLINE,
        customStatus: null,
        hasVerifiedEmail: true
      },
      permissions: { loaded: false },
      ui: { voiceCall: voiceCallState },
      store: {
        navigation: roomsState,
        mentionRoles: {
          load: vi.fn(),
          roles: [{ name: 'moderator', displayName: 'Room Moderator' }]
        },
        projection: {
          ...projectionState,
          roomGroups: [{ id: 'g', name: 'Engineering' }],
          users: new UserStore(),
          get viewer() {
            return projectionState.viewer;
          }
        },
        presence,
        setPrivilegedMode: privilegedModeActions.set,
        expirePrivilegedMode: privilegedModeActions.expire
      }
    });
    presencePreferences.clear();
    presencePreference = presencePreferences.get({ serverId: 'origin', userId: 'user-1' });
    presencePreference.status = PresenceStatus.ONLINE;
    presencePreference.ready = true;
    voiceCallState.connected = false;
    voiceCallState.participants = [];
    voiceCallState.roomId = null;
    voiceCallState.isMuted = false;
    voiceCallState.refreshDevices.mockClear();
    voiceCallState.isMicrophonePending = false;
    voiceCallState.isCameraEnabled = false;
    voiceCallState.isCameraPending = false;
    voiceCallState.isScreenShareEnabled = false;
    voiceCallState.isScreenSharePending = false;
    voiceCallState.isNativeScreenSharePending = false;
    voiceCallState.toggleMute.mockClear();
    voiceCallState.toggleCamera.mockClear();
    voiceCallState.toggleScreenShare.mockClear();
    voiceCallState.startNativeScreenShare.mockClear();
    voiceCallState.leave.mockClear();
    navigation.goto.mockClear();
    roomsState.rooms = [
      {
        id: 'room-1',
        name: 'general',
        type: RoomKind.CHANNEL,
        members: []
      }
    ];
    inputCapabilities.prefersTouchActions = false;
    inputCapabilities.supportsHoverActions = true;
    customStatusEditorModuleLoaded.mockClear();
    vi.mocked(deleteCustomStatus).mockReset().mockResolvedValue(null);
    vi.mocked(setPresenceStatus).mockClear();
    projectionState.viewer = null;
    privilegedModeActions.listAssignments.mockReset();
    privilegedModeActions.set.mockReset();
    privilegedModeActions.set.mockResolvedValue(undefined);
    privilegedModeActions.expire.mockReset();
    delete window.chattoDesktop;
  });

  it('shows only the local participant network warning on the current-user card', async () => {
    voiceCallState.connected = true;
    voiceCallState.participants = [
      { isLocal: false, connectionQuality: 'poor' },
      { isLocal: true, connectionQuality: 'lost' }
    ];
    const screen = render(CurrentUserBarTestHarness);
    await screen.getByRole('button', { name: 'Connection lost', exact: true }).click();
    await expect
      .element(screen.getByRole('dialog', { name: 'Connection lost' }))
      .toBeInTheDocument();
    await expect
      .element(screen.getByRole('button', { name: 'Poor connection', exact: true }))
      .not.toBeInTheDocument();
    await userEvent.keyboard('{Escape}');
    await expect
      .element(screen.getByRole('dialog', { name: 'Connection lost' }))
      .not.toBeInTheDocument();
  });

  it('asks before enabling privileged mode for this server', async () => {
    projectionState.viewer = {
      privilegedMode: { available: true, active: false }
    };
    const { getByRole, getByTestId } = render(CurrentUserBarTestHarness);

    const toggle = getByTestId('privileged-mode-toggle').element();
    expect(toggle.querySelector('.iconify')).toHaveClass('icon-[uil--lock-alt]');
    await userEvent.click(getByRole('button', { name: 'Enable privileged mode' }));
    await expect
      .element(getByRole('heading', { name: 'Enable privileged mode' }))
      .toBeInTheDocument();
    expect(privilegedModeActions.set).not.toHaveBeenCalled();

    await userEvent.click(getByRole('button', { name: 'Enable privileged mode' }).last());
    expect(privilegedModeActions.set).toHaveBeenCalledWith(true, undefined);
  });

  it('disables activation when the server offers an empty role selection', async () => {
    projectionState.viewer = {
      privilegedMode: { available: true, active: false, roleSelection: { availableRoles: [] } }
    };
    const { getByRole } = render(CurrentUserBarTestHarness);
    await userEvent.click(getByRole('button', { name: 'Enable privileged mode' }));
    await expect
      .element(getByRole('button', { name: 'Enable privileged mode' }).last())
      .toBeDisabled();
    expect(privilegedModeActions.set).not.toHaveBeenCalled();
  });

  it('preselects the only available role but waits for confirmation', async () => {
    projectionState.viewer = {
      privilegedMode: {
        available: true,
        active: false,
        roleSelection: { availableRoles: ['moderator'] }
      }
    };
    const { getByRole } = render(CurrentUserBarTestHarness);
    await userEvent.click(getByRole('button', { name: 'Enable privileged mode' }));
    await expect.element(getByRole('checkbox', { name: /Room Moderator/ })).toBeChecked();
    expect(privilegedModeActions.set).not.toHaveBeenCalled();

    await userEvent.click(getByRole('button', { name: 'Enable privileged mode' }).last());
    expect(privilegedModeActions.set).toHaveBeenCalledWith(true, ['moderator']);
  });

  it('starts with no roles selected and activates only the checked role', async () => {
    projectionState.viewer = {
      privilegedMode: {
        available: true,
        active: false,
        roleSelection: { availableRoles: ['owner', 'moderator'] }
      }
    };
    const { getByRole, getByText } = render(CurrentUserBarTestHarness);
    await userEvent.click(getByRole('button', { name: 'Enable privileged mode' }));
    const confirm = getByRole('button', { name: 'Enable privileged mode' }).last();
    await expect.element(confirm).toBeDisabled();
    await expect.element(getByText('moderator', { exact: true })).toHaveClass('text-muted');
    await userEvent.click(getByText('Room Moderator', { exact: true }));
    await userEvent.click(confirm);
    expect(privilegedModeActions.set).toHaveBeenCalledWith(true, ['moderator']);
  });

  it('distinguishes overlapping owner assignments and activates only the confirmed room', async () => {
    projectionState.viewer = {
      privilegedMode: {
        available: true,
        active: false,
        roleSelection: { availableRoles: ['owner'], hasProtectedLocalAssignments: true }
      }
    };
    const room = new LocalRoleAssignment({
      roleName: 'owner',
      target: { target: { case: 'roomId', value: 'room-1' } }
    });
    projectionState.rooms.set('room-1', { room: { name: 'announcements' } });
    privilegedModeActions.listAssignments.mockResolvedValue({
      assignments: [
        new LocalRoleAssignment({
          roleName: 'owner',
          target: { target: { case: 'groupId', value: 'g' } }
        }),
        room,
        new LocalRoleAssignment({
          roleName: 'owner',
          target: {
            target: { case: 'thread', value: { roomId: 'room-1', threadRootEventId: 'event-2' } }
          }
        })
      ],
      hasMore: false
    });
    const { getByRole, getByText } = render(CurrentUserBarTestHarness);
    await userEvent.click(getByRole('button', { name: 'Enable privileged mode' }));
    const confirm = getByRole('button', { name: 'Enable privileged mode' }).last();
    await expect.element(getByRole('checkbox', { name: /Server owner/ })).not.toBeChecked();
    await expect
      .element(getByRole('checkbox', { name: /Group owner.*Engineering/ }))
      .not.toBeChecked();
    await expect
      .element(getByRole('checkbox', { name: /Thread owner.*event-2/ }))
      .not.toBeChecked();
    await expect.element(confirm).toBeDisabled();
    await userEvent.click(getByText('Room owner', { exact: false }));
    await expect
      .element(getByRole('checkbox', { name: /Room owner.*announcements/ }))
      .toBeChecked();
    expect(privilegedModeActions.set).not.toHaveBeenCalled();
    await userEvent.click(confirm);
    expect(privilegedModeActions.set).toHaveBeenCalledWith(
      true,
      new PrivilegedAssignmentSelection({ localAssignments: [room] })
    );
    projectionState.rooms.clear();
  });

  it('skips unknown targets and keeps revoked selections visible until unchecked', async () => {
    projectionState.viewer = {
      privilegedMode: {
        available: false,
        active: false,
        roleSelection: { availableRoles: [], hasProtectedLocalAssignments: true }
      }
    };
    const room = (id: string) =>
      new LocalRoleAssignment({
        roleName: 'owner',
        target: { target: { case: 'roomId', value: id } }
      });
    const remaining = room('second-room');
    const unknown = new LocalRoleAssignment({ roleName: 'unknown-target' });
    privilegedModeActions.listAssignments
      .mockResolvedValueOnce({
        assignments: [unknown, room('first-room'), remaining],
        hasMore: false
      })
      .mockResolvedValue({ assignments: [unknown, remaining], hasMore: false });
    const { getByRole, getByText } = render(CurrentUserBarTestHarness);
    await userEvent.click(getByRole('button', { name: 'Enable privileged mode' }));
    await userEvent.click(getByText('first-room'));
    await expect.element(getByText('unknown-target')).not.toBeInTheDocument();
    await refreshServerQueries(server.serverId);
    expect(privilegedModeActions.listAssignments).toHaveBeenCalledTimes(2);
    const revoked = getByRole('checkbox', { name: /Room owner.*first-room/ });
    await expect.element(revoked).toBeChecked();
    await userEvent.click(getByText('first-room'));
    await expect.element(revoked).not.toBeInTheDocument();
    const confirm = getByRole('button', { name: 'Enable privileged mode' }).last();
    await expect.element(confirm).toBeDisabled();
    await userEvent.click(getByText('second-room'));
    await userEvent.click(confirm);
    expect(privilegedModeActions.set).toHaveBeenCalledWith(
      true,
      new PrivilegedAssignmentSelection({ localAssignments: [remaining] })
    );
  });

  it('offers local-only activation with ID fallback on a narrow screen', async () => {
    await page.viewport(375, 510);
    try {
      projectionState.viewer = {
        privilegedMode: {
          available: false,
          active: false,
          roleSelection: { availableRoles: [], hasProtectedLocalAssignments: true }
        }
      };
      const room = new LocalRoleAssignment({
        roleName: 'moderator',
        target: { target: { case: 'roomId', value: 'unreadable-room' } }
      });
      privilegedModeActions.listAssignments.mockResolvedValue({
        assignments: [room],
        hasMore: false
      });
      const { getByRole, getByText } = render(CurrentUserBarTestHarness);
      await userEvent.click(getByRole('button', { name: 'Enable privileged mode' }));
      const choice = getByRole('checkbox', { name: /Room Moderator.*moderator.*unreadable-room/ });
      await expect.element(choice).not.toBeChecked();
      await userEvent.click(getByText('unreadable-room'));
      await expect.element(choice).toBeChecked();
      expect(privilegedModeActions.set).not.toHaveBeenCalled();
      await userEvent.click(getByRole('button', { name: 'Enable privileged mode' }).last());
      expect(privilegedModeActions.set).toHaveBeenCalledWith(
        true,
        new PrivilegedAssignmentSelection({ localAssignments: [room] })
      );
    } finally {
      await page.viewport(1280, 720);
    }
  });

  it.each([true, false])('can deactivate when role availability is %s', async (available) => {
    projectionState.viewer = {
      privilegedMode: {
        available,
        active: true,
        expiresAt: { toDate: () => new Date(Date.now() + 60_000) }
      }
    };
    const { getByRole } = render(CurrentUserBarTestHarness);

    const toggle = getByRole('button', { name: 'Disable privileged mode' });
    expect(toggle.element().querySelector('.iconify')).toHaveClass('icon-[uil--unlock-alt]');
    await userEvent.click(toggle);

    expect(privilegedModeActions.set).toHaveBeenCalledWith(false);
  });

  it('expires privileged mode when its server deadline is reached', async () => {
    projectionState.viewer = {
      privilegedMode: {
        available: true,
        active: true,
        expiresAt: { toDate: () => new Date(Date.now() - 1) }
      }
    };

    render(CurrentUserBarTestHarness);

    await expect.poll(() => privilegedModeActions.expire.mock.calls.length).toBe(1);
  });

  it('opens the user context menu from the card and keeps avatar clicks for presence', async () => {
    const screen = render(CurrentUserBarTestHarness);
    const card = q(screen.container, '[data-testid="current-user-identity-card"]')!;
    const event = new MouseEvent('contextmenu', {
      bubbles: true,
      cancelable: true,
      clientX: 120,
      clientY: 80
    });
    card.dispatchEvent(event);

    expect(event.defaultPrevented).toBe(true);
    await expect
      .element(screen.getByRole('dialog', { name: 'User profile', exact: true }))
      .toBeVisible();
    await expect.element(screen.getByTestId('copy-user-id')).toBeVisible();
    await userEvent.keyboard('{Escape}');
    await expect.element(screen.getByTestId('copy-user-id')).not.toBeInTheDocument();

    await screen.getByTestId('current-user-presence-menu').click();
    await expect
      .element(screen.getByRole('menuitemradio', { name: 'Away', exact: true }))
      .toBeVisible();
  });

  it('uses the chosen presence instead of the first-login offline fallback', () => {
    const { container } = render(CurrentUserBarTestHarness);

    expect(q(container, '[title="Presence: Online"]')).toBeTruthy();
    expect(q(container, '[aria-label="Offline"]')).toBeFalsy();
    const presenceDot = q(
      container,
      '[data-testid="current-user-presence-menu"] [aria-label="Online"] span'
    )!;
    expect(presenceDot.className).toContain('bg-presence-online');
    expect(container.textContent).toContain('Alice');
    expect(container.textContent).toContain('@alice');
  });

  it('uses the server-reported presence instead of the chosen presence for the current user dot', () => {
    presencePreference.status = PresenceStatus.AWAY;
    presence.set('user-1', PresenceStatus.ONLINE);

    const { container } = render(CurrentUserBarTestHarness);

    expect(q(container, '[title="Presence: Online"]')).toBeTruthy();
    const presenceDot = q(
      container,
      '[data-testid="current-user-presence-menu"] [aria-label="Online"] span'
    )!;
    expect(presenceDot.className).toContain('bg-presence-online');
    expect(presenceDot.className).not.toContain('bg-presence-away');
  });

  it('renders the current user dot from a server-reported away presence', () => {
    presencePreference.status = PresenceStatus.ONLINE;
    presence.set('user-1', PresenceStatus.AWAY);

    const { container } = render(CurrentUserBarTestHarness);

    expect(q(container, '[title="Presence: Away"]')).toBeTruthy();
    const presenceDot = q(
      container,
      '[data-testid="current-user-presence-menu"] [aria-label="Away"] span'
    )!;
    expect(presenceDot.className).toContain('bg-presence-away');
  });

  it('follows server-reported presence changes and falls back to the chosen presence', async () => {
    presencePreference.status = PresenceStatus.DO_NOT_DISTURB;
    const screen = render(CurrentUserBarTestHarness);
    const dot = (label: string) =>
      q(screen.container, `[data-testid="current-user-presence-menu"] [aria-label="${label}"]`);

    expect(dot('Do not disturb')).toBeTruthy();

    presence.set('user-1', PresenceStatus.AWAY);
    await expect.poll(() => dot('Away')).toBeTruthy();
    expect(dot('Do not disturb')).toBeFalsy();

    presence.clear();
    await expect.poll(() => dot('Do not disturb')).toBeTruthy();
    expect(dot('Away')).toBeFalsy();
  });

  it('ignores server-reported presence of other users', () => {
    presence.set('user-2', PresenceStatus.AWAY);

    const { container } = render(CurrentUserBarTestHarness);

    expect(q(container, '[title="Presence: Online"]')).toBeTruthy();
    expect(q(container, '[title="Presence: Away"]')).toBeFalsy();
  });

  it('keeps the username line when display name and username match', () => {
    server.currentUser.user = {
      ...server.currentUser.user!,
      displayName: 'alice',
      login: 'alice'
    };

    const { container } = render(CurrentUserBarTestHarness);

    const card = q(container, '[data-testid="current-user-identity-card"]')!;
    expect(card.textContent).toContain('alice');
    expect(card.textContent).toContain('@alice');
  });

  it('aligns an isolated LTR login to the logical start in RTL', () => {
    document.documentElement.dir = 'rtl';

    const { container } = render(CurrentUserBarTestHarness);
    const loginLine = q(container, '[data-testid="current-user-login"]')!;
    const login = q(loginLine, 'bdi[dir="ltr"]')!;

    expect(loginLine.classList).toContain('text-start');
    expect(window.getComputedStyle(loginLine).direction).toBe('rtl');
    expect(window.getComputedStyle(login).direction).toBe('ltr');
  });

  it('returns focus to the avatar on Escape from the status menu', async () => {
    const screen = render(CurrentUserBarTestHarness);
    const trigger = screen.getByTestId('current-user-presence-menu');
    (trigger.element() as HTMLElement).focus();
    await userEvent.keyboard('{Enter}');
    const away = screen.getByRole('menuitemradio', { name: 'Away', exact: true });
    await expect.element(away).toBeVisible();
    (away.element() as HTMLElement).focus();
    await userEvent.keyboard('{Escape}');
    await expect.element(away).not.toBeInTheDocument();
    await expect.element(trigger).toHaveFocus();
  });

  it('opens the combined presence menu with a custom status action from the avatar', async () => {
    const { container } = render(CurrentUserBarTestHarness);

    (q(container, '[data-testid="current-user-presence-menu"]') as HTMLButtonElement).click();
    await vi.waitFor(() => {
      expect(container.textContent).toContain('Do not disturb');
      expect(container.textContent).toContain('Look offline');
      expect(container.textContent).toContain('Set custom status');
      expect(q(container, '[data-testid="custom-status-editor"]')).toBeFalsy();
    });
    expect(q(container, '[data-testid="current-user-edit-status"]')).toBeFalsy();
  });

  it('renders the away presence menu dot in the semantic warm-gold tone', async () => {
    const { container } = render(CurrentUserBarTestHarness);

    (q(container, '[data-testid="current-user-presence-menu"]') as HTMLButtonElement).click();

    await vi.waitFor(() => {
      const awayOption = Array.from(container.querySelectorAll('[role="menuitemradio"]')).find(
        (item) => item.textContent?.includes('Away')
      )!;
      const awayDot = awayOption.querySelector('.rounded-full')!;
      const presenceAway = window
        .getComputedStyle(document.documentElement)
        .getPropertyValue('--color-presence-away')
        .trim();

      expect(awayDot.className).toContain('bg-presence-away');
      expect(window.getComputedStyle(awayDot).backgroundColor).toBe(
        computedBackgroundColor(presenceAway)
      );
    });
  });

  it('closes the presence menu after choosing a presence mode', async () => {
    const remote = { serverId: 'remote', userId: 'user-1' };
    presencePreferences.get(remote).accept(PresenceStatus.OFFLINE, 'remote');
    const { container } = render(CurrentUserBarTestHarness);

    (q(container, '[data-testid="current-user-presence-menu"]') as HTMLButtonElement).click();
    await vi.waitFor(() => {
      expect(container.textContent).toContain('Away');
    });

    (q(container, '[role="menuitemradio"][aria-checked="false"]') as HTMLButtonElement).click();

    await vi.waitFor(() => {
      expect(container.textContent).not.toContain('Do not disturb');
    });
    expect(presencePreference.status).toBe(PresenceStatus.AWAY);
    expect(presencePreferences.get(remote).status).toBe(PresenceStatus.OFFLINE);
  });

  it('shows a saved presence choice before the server reports it', async () => {
    presence.set('user-1', PresenceStatus.ONLINE);
    const { container } = render(CurrentUserBarTestHarness);

    (q(container, '[data-testid="current-user-presence-menu"]') as HTMLButtonElement).click();
    const away = await vi.waitFor(() => {
      const item = Array.from(container.querySelectorAll('[role="menuitemradio"]')).find(
        (candidate) => candidate.textContent?.includes('Away')
      ) as HTMLButtonElement | undefined;
      expect(item).toBeTruthy();
      return item!;
    });
    away.click();

    await vi.waitFor(() => {
      expect(q(container, '[title="Presence: Away"]')).toBeTruthy();
    });
    expect(presence.get('user-1')).toBe(PresenceStatus.AWAY);
  });

  it('keeps the previous selection and reports a failed presence save', async () => {
    const { container } = render(CurrentUserBarTestHarness);
    (q(container, '[data-testid="current-user-presence-menu"]') as HTMLButtonElement).click();
    await vi.waitFor(() => expect(container.textContent).toContain('Away'));
    vi.mocked(setPresenceStatus).mockRejectedValueOnce(new Error('Server unavailable'));
    const notify = vi.spyOn(toast, 'error');
    try {
      (q(container, '[role="menuitemradio"][aria-checked="false"]') as HTMLButtonElement).click();
      await vi.waitFor(() => expect(notify).toHaveBeenCalledWith('Failed to save status'));
      expect(presencePreference.status).toBe(PresenceStatus.ONLINE);
      expect(container.textContent).toContain('Presence on this server');
    } finally {
      notify.mockRestore();
      toast.clear();
    }
  });

  it('omits the clear status action when no custom status is set', async () => {
    const screen = render(CurrentUserBarTestHarness);
    await screen.getByTestId('current-user-presence-menu').click();
    await expect.element(screen.getByTestId('current-user-custom-status-action')).toBeVisible();
    await expect
      .element(screen.getByTestId('current-user-clear-status-action'))
      .not.toBeInTheDocument();
  });

  it('clears the custom status directly and prevents duplicate requests', async () => {
    server.currentUser.user!.customStatus = { emoji: '🍜', text: 'Lunch', expiresAt: null };
    const pending = Promise.withResolvers<null>();
    vi.mocked(deleteCustomStatus).mockReturnValueOnce(pending.promise);
    const notify = vi.spyOn(toast, 'success');
    const screen = render(CurrentUserBarTestHarness);
    try {
      await screen.getByTestId('current-user-presence-menu').click();
      const clear = screen.getByTestId('current-user-clear-status-action');
      const edit = screen.getByTestId('current-user-custom-status-action');
      await expect.element(clear).toHaveTextContent('Clear status');
      expect(
        clear.element().compareDocumentPosition(edit.element()) & Node.DOCUMENT_POSITION_FOLLOWING
      ).toBeTruthy();
      await clear.click();
      await expect.element(clear).toBeDisabled();
      await expect.element(edit).toBeDisabled();
      (clear.element() as HTMLButtonElement).click();
      expect(deleteCustomStatus).toHaveBeenCalledExactlyOnceWith(server.scope.connection.apiConfig);
      pending.resolve(null);
      await vi.waitFor(() => expect(server.currentUser.user!.customStatus).toBeNull());
      await expect.element(clear).not.toBeInTheDocument();
      expect(notify).not.toHaveBeenCalled();
      expect(setPresenceStatus).not.toHaveBeenCalled();
      expect(customStatusEditorModuleLoaded).not.toHaveBeenCalled();
      await screen.getByTestId('current-user-presence-menu').click();
      await expect.element(edit).toBeVisible();
      await expect.element(clear).not.toBeInTheDocument();
    } finally {
      notify.mockRestore();
      toast.clear();
    }
  });

  it('preserves the custom status when clearing fails and allows retry', async () => {
    const status = { emoji: '🍜', text: 'Lunch', expiresAt: null };
    server.currentUser.user!.customStatus = status;
    vi.mocked(deleteCustomStatus).mockRejectedValueOnce(new Error('Server unavailable'));
    const notify = vi.spyOn(toast, 'error');
    const screen = render(CurrentUserBarTestHarness);
    try {
      await screen.getByTestId('current-user-presence-menu').click();
      const clear = screen.getByTestId('current-user-clear-status-action');
      await clear.click();
      await vi.waitFor(() => expect(notify).toHaveBeenCalledWith('Failed to clear status'));
      expect(server.currentUser.user!.customStatus).toEqual(status);
      await expect.element(clear).toBeEnabled();
      expect(customStatusEditorModuleLoaded).not.toHaveBeenCalled();
      await clear.click();
      await vi.waitFor(() => expect(server.currentUser.user!.customStatus).toBeNull());
    } finally {
      notify.mockRestore();
      toast.clear();
    }
  });

  it('does not apply a pending clear to a different account', async () => {
    const status = { emoji: '🍜', text: 'Lunch', expiresAt: null };
    server.currentUser.user!.customStatus = status;
    const pending = Promise.withResolvers<null>();
    vi.mocked(deleteCustomStatus).mockReturnValueOnce(pending.promise);
    const screen = render(CurrentUserBarTestHarness);
    await screen.getByTestId('current-user-presence-menu').click();
    await screen.getByTestId('current-user-clear-status-action').click();
    server.currentUser.accept({ ...server.currentUser.user!, id: 'user-2' });
    pending.resolve(null);
    await expect.element(screen.getByTestId('current-user-clear-status-action')).toBeEnabled();
    expect(server.currentUser.user?.customStatus).toEqual(status);
  });

  it('loads the editor on demand and links to the status limitation on older servers', async () => {
    Object.assign(server.scope.store.serverInfo, { limitedFeatures: ['customStatus'] });
    const { container } = render(CurrentUserBarTestHarness);

    await tick();
    await Promise.resolve();
    expect(customStatusEditorModuleLoaded).not.toHaveBeenCalled();
    expect(q(container, '[data-testid="custom-status-editor"]')).toBeFalsy();

    (q(container, '[data-testid="current-user-presence-menu"]') as HTMLButtonElement).click();
    await vi.waitFor(() => {
      expect(q(container, '[data-testid="current-user-custom-status-action"]')).toBeTruthy();
    });
    (
      q(container, '[data-testid="current-user-custom-status-action"]') as HTMLButtonElement
    ).click();

    await vi.waitFor(() => {
      expect(customStatusEditorModuleLoaded).toHaveBeenCalledOnce();
      expect(
        q(container, '[data-testid="feature-compatibility-notice"] a')?.getAttribute('href')
      ).toBe('/chat/-/info#customStatus');
      expect(q(container, '[data-testid="custom-status-editor"]')).toBeTruthy();
    }, 10_000);
  });

  it('opens the custom status dialog from the status menu', async () => {
    server.currentUser.user = {
      ...server.currentUser.user!,
      customStatus: {
        emoji: '🍜',
        text: 'chatto:status:out_for_lunch',
        expiresAt: null
      }
    };

    const { container } = render(CurrentUserBarTestHarness);

    (q(container, '[data-testid="current-user-presence-menu"]') as HTMLButtonElement).click();
    await vi.waitFor(() => {
      expect(q(container, '[data-testid="current-user-custom-status-action"]')).toBeTruthy();
    });

    (
      q(container, '[data-testid="current-user-custom-status-action"]') as HTMLButtonElement
    ).click();

    await vi.waitFor(() => {
      expect(container.textContent).toContain('Set a status');
      expect(container.textContent).toContain('Suggestions');
      expect(container.textContent).toContain('Clear status');
      expect(q(container, '[data-testid="custom-status-editor"]')).toBeTruthy();
    });
  });

  it('shows a custom clear time field after choosing the custom expiry preset', async () => {
    const { container } = render(CurrentUserBarTestHarness);

    (q(container, '[data-testid="current-user-presence-menu"]') as HTMLButtonElement).click();
    await vi.waitFor(() => {
      expect(q(container, '[data-testid="current-user-custom-status-action"]')).toBeTruthy();
    });
    (
      q(container, '[data-testid="current-user-custom-status-action"]') as HTMLButtonElement
    ).click();

    const preset = await vi.waitFor(() => {
      const select = q(
        container,
        '[data-testid="settings-custom-status-expiry-preset"]'
      ) as HTMLSelectElement;
      expect(select).toBeTruthy();
      return select;
    });
    expect(q(container, '[data-testid="settings-custom-status-expires-at"]')).toBeNull();

    preset.value = 'custom';
    preset.dispatchEvent(new Event('change', { bubbles: true }));

    await vi.waitFor(() => {
      expect(preset.value).toBe('custom');
      const custom = q(
        container,
        '[data-testid="settings-custom-status-expires-at"]'
      ) as HTMLInputElement;
      expect(custom.type).toBe('datetime-local');
      expect(custom.value).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/);
    });
  });

  async function openStatusDialog(container: HTMLElement) {
    (q(container, '[data-testid="current-user-presence-menu"]') as HTMLButtonElement).click();
    await vi.waitFor(() => {
      expect(q(container, '[data-testid="current-user-custom-status-action"]')).toBeTruthy();
    });
    (
      q(container, '[data-testid="current-user-custom-status-action"]') as HTMLButtonElement
    ).click();
    return vi.waitFor(() => {
      const dialog = document.querySelector<HTMLDialogElement>('dialog[open]');
      expect(dialog?.querySelector('[data-testid="custom-status-editor"]')).toBeTruthy();
      return dialog!;
    });
  }

  function footerButton(dialog: HTMLDialogElement, label: string) {
    return Array.from(dialog.querySelectorAll<HTMLButtonElement>('footer button')).find(
      (button) => button.textContent?.trim() === label
    );
  }

  it.each([null, { emoji: '🍜', text: 'Lunch', expiresAt: null }])(
    'saves a custom status from the dialog and closes it without a success toast (previous: %j)',
    async (status) => {
      server.currentUser.user!.customStatus = status;
      const notify = vi.spyOn(toast, 'success');
      vi.mocked(setCustomStatus).mockClear();
      const { container } = render(CurrentUserBarTestHarness);
      try {
        const dialog = await openStatusDialog(container);
        const text = dialog.querySelector<HTMLInputElement>(
          '[data-testid="settings-custom-status-text"]'
        )!;
        await userEvent.fill(text, 'Deep work');
        footerButton(dialog, 'Save status')!.click();

        await vi.waitFor(() => {
          expect(setCustomStatus).toHaveBeenCalledOnce();
          expect(q(container, '[data-testid="custom-status-editor"]')).toBeFalsy();
        });
        expect(vi.mocked(setCustomStatus).mock.calls[0][1]).toMatchObject({ text: 'Deep work' });
        expect(server.currentUser.user!.customStatus?.text).toBe('Deep work');
        expect(notify).not.toHaveBeenCalled();
      } finally {
        notify.mockRestore();
        toast.clear();
      }
    }
  );

  it('closes the status dialog with Cancel without saving', async () => {
    vi.mocked(setCustomStatus).mockClear();
    const { container } = render(CurrentUserBarTestHarness);
    const dialog = await openStatusDialog(container);

    footerButton(dialog, 'Cancel')!.click();

    await vi.waitFor(() => {
      expect(q(container, '[data-testid="custom-status-editor"]')).toBeFalsy();
    });
    expect(setCustomStatus).not.toHaveBeenCalled();
  });

  it('clears an active status from the status dialog footer', async () => {
    const notify = vi.spyOn(toast, 'success');
    server.currentUser.user!.customStatus = { emoji: '🍜', text: 'Lunch', expiresAt: null };
    const { container } = render(CurrentUserBarTestHarness);
    try {
      const dialog = await openStatusDialog(container);

      footerButton(dialog, 'Clear status')!.click();

      await vi.waitFor(() => {
        expect(deleteCustomStatus).toHaveBeenCalledOnce();
        expect(q(container, '[data-testid="custom-status-editor"]')).toBeFalsy();
      });
      expect(server.currentUser.user!.customStatus).toBeNull();
      expect(notify).not.toHaveBeenCalled();
    } finally {
      notify.mockRestore();
      toast.clear();
    }
  });

  it('returns focus to the emoji button on Escape inside the status dialog', async () => {
    const { container } = render(CurrentUserBarTestHarness);
    const dialog = await openStatusDialog(container);
    const trigger = dialog.querySelector<HTMLButtonElement>(
      '[data-testid="settings-custom-status-emoji-picker"]'
    )!;
    trigger.focus();
    await userEvent.keyboard('{Enter}');
    await vi.waitFor(() => expect(dialog.querySelector('[popover] input')).toHaveFocus());
    await userEvent.keyboard('{Escape}');
    await vi.waitFor(() => expect(dialog.querySelector('[popover] input')).toBeNull());
    expect(dialog.open).toBe(true);
    await expect.element(trigger).toHaveFocus();
  });

  it('picks an emoji inside the status dialog without submitting it', async () => {
    vi.mocked(setCustomStatus).mockClear();
    const { container } = render(CurrentUserBarTestHarness);
    const dialog = await openStatusDialog(container);

    const trigger = dialog.querySelector<HTMLButtonElement>(
      '[data-testid="settings-custom-status-emoji-picker"]'
    )!;
    await userEvent.click(trigger);
    const emoji = await vi.waitFor(() => {
      const button = dialog.querySelector<HTMLButtonElement>('.grid button[title]');
      expect(button).toBeTruthy();
      return button!;
    });
    const picked = emoji.textContent?.trim();
    await userEvent.click(emoji);

    await vi.waitFor(() => {
      expect(
        dialog.querySelector('[data-testid="settings-custom-status-emoji-picker"]')?.textContent
      ).toContain(picked);
    });
    await expect.element(trigger).toHaveFocus();
    expect(trigger.matches(':focus-visible')).toBe(false);
    expect(dialog.open).toBe(true);
    expect(setCustomStatus).not.toHaveBeenCalled();
  });

  it('shows the custom status emoji next to the display name, not on the avatar', () => {
    server.currentUser.user = {
      ...server.currentUser.user!,
      customStatus: {
        emoji: '🍜',
        text: 'chatto:status:out_for_lunch',
        expiresAt: null
      }
    };

    const { container } = render(CurrentUserBarTestHarness);

    expect(container.querySelectorAll('[aria-label="🍜 Out for lunch"]')).toHaveLength(1);
    expect(q(container, '[data-testid="current-user-identity-card"]')!.textContent).toContain('🍜');
    expect(q(container, '[data-testid="current-user-identity-card"]')!.textContent).not.toContain(
      'Out for lunch'
    );
  });

  it('keeps the identity card at the same control height with long profile content', () => {
    server.currentUser.user = {
      ...server.currentUser.user!,
      login: 'alice-with-a-very-long-login-name-that-must-truncate',
      displayName: 'Alice With A Very Long Display Name That Must Stay Inside The User Card',
      customStatus: {
        emoji: '🍜',
        text: 'chatto:status:out_for_lunch',
        expiresAt: null
      }
    };

    const { container } = render(CurrentUserBarTestHarness);
    const bar = container.firstElementChild as HTMLElement;
    bar.style.width = '224px';

    const card = q(container, '[data-testid="current-user-identity-card"]')!;
    const cardRect = card.getBoundingClientRect();
    const controlReference = document.createElement('div');
    controlReference.className = 'h-12';
    document.body.append(controlReference);
    const expectedHeight = controlReference.getBoundingClientRect().height;
    controlReference.remove();

    expect(expectedHeight).toBeGreaterThan(0);
    expect(cardRect.height).toBe(expectedHeight);
    expect(card.scrollHeight).toBeLessThanOrEqual(card.clientHeight);

    for (const child of Array.from(card.children)) {
      const rect = child.getBoundingClientRect();
      expect(rect.top).toBeGreaterThanOrEqual(cardRect.top);
      expect(rect.bottom).toBeLessThanOrEqual(cardRect.bottom);
    }

    const presenceButton = q(card, '[data-testid="current-user-presence-menu"]')!;
    const avatar = q(presenceButton, '[aria-label]')!;
    const identityText = q(card, '[data-testid="current-user-identity-text"]')!;
    expect(identityText.querySelector('bdi:not([dir])')?.textContent).toContain('Alice');
    expect(identityText.querySelector('bdi[dir="ltr"]')?.textContent).toContain('@alice');
    const presenceRect = presenceButton.getBoundingClientRect();
    const avatarRect = avatar.getBoundingClientRect();
    const textRect = identityText.getBoundingClientRect();

    expect(presenceRect.left).toBeGreaterThanOrEqual(cardRect.left);
    expect(avatarRect.height).toBeLessThan(cardRect.height);
    expect(avatarRect.top - cardRect.top).toBeGreaterThanOrEqual(6);
    expect(cardRect.bottom - avatarRect.bottom).toBeGreaterThanOrEqual(6);
    expect(textRect.left).toBeGreaterThan(presenceRect.right);
    expect(textRect.right).toBeLessThanOrEqual(cardRect.right);
    expect(textRect.left - presenceRect.right).toBeLessThanOrEqual(12);
    expect(card.querySelector('a[href$="/settings"]')).toBeNull();
  });

  it('hides call controls when the user is not in a call', () => {
    const { container } = render(CurrentUserBarTestHarness, { callControls: true });

    expect(container.querySelector('[data-testid="app-header-call-link"]')).toBeFalsy();
    expect(container.querySelector('[data-testid="app-header-call-mute"]')).toBeFalsy();
  });

  it('keeps call controls out of the current-user card during a call', () => {
    voiceCallState.connected = true;
    voiceCallState.roomId = 'room-1';
    const { container } = render(CurrentUserBarTestHarness);
    expect(q(container, '[data-testid="current-user-identity-card"]')).toBeTruthy();
    expect(container.querySelector('[data-testid="app-header-call-card"]')).toBeNull();
    expect(container.querySelector('[data-testid="current-user-call-card"]')).toBeNull();
  });

  it('shows active call controls and links to the call room', async () => {
    voiceCallState.connected = true;
    voiceCallState.roomId = 'room-1';

    const { container } = render(CurrentUserBarTestHarness, { callControls: true });

    expect(q(container, '[data-testid="app-header-call-card"]')).toBeTruthy();
    const link = q(container, '[data-testid="app-header-call-link"]') as HTMLButtonElement;
    expect(link.getAttribute('aria-label')).toBe('Open # general');
    // The room prefix is muted and separate from the name; one server shows no logo.
    expect(link.querySelector('bdi')!.textContent).toBe('general');
    expect(link.querySelector('bdi')!.previousElementSibling?.textContent).toBe('#');
    expect(link.querySelector('bdi')!.previousElementSibling?.className).toContain('text-muted');

    const muteButton = q(container, '[data-testid="app-header-call-mute"]') as HTMLButtonElement;
    // Media toggles keep a stable name; aria-pressed reports that they send media.
    expect(muteButton.getAttribute('aria-label')).toBe('Microphone');
    expect(muteButton.getAttribute('aria-pressed')).toBe(String(!voiceCallState.isMuted));
    const cameraButton = q(
      container,
      '[data-testid="app-header-call-camera"]'
    ) as HTMLButtonElement;
    const screenShareButton = q(
      container,
      '[data-testid="app-header-call-screen-share"]'
    ) as HTMLButtonElement;
    const leaveButton = q(container, '[data-testid="app-header-call-leave"]') as HTMLButtonElement;

    expect(muteButton.className).toContain('pill-button');
    expect(muteButton.className).toContain('pill-button-live');
    expect(cameraButton.className).toContain('pill-button');
    expect(screenShareButton.className).toContain('pill-button');
    expect(leaveButton.querySelector('.iconify')!.getAttribute('class')).toContain('text-danger');

    muteButton.click();
    cameraButton.click();
    screenShareButton.click();
    leaveButton.click();
    link.click();
    await expect.poll(() => q(container, '[data-testid="app-header-call-card"]')).toBeTruthy();

    expect(navigation.goto).toHaveBeenCalledWith('/chat/-/room-1');
    expect(getRoomSidebarPanelState('origin', 'room-1')).toBe(
      window.matchMedia('(min-width: 1024px)').matches ? 'call' : undefined
    );
    expect(voiceCallState.toggleMute).toHaveBeenCalledOnce();
    expect(voiceCallState.toggleCamera).toHaveBeenCalledOnce();
    expect(voiceCallState.toggleScreenShare).toHaveBeenCalledOnce();
    expect(voiceCallState.leave).toHaveBeenCalledOnce();
  });

  it('keeps call controls visible while opening the same call sidebar and navigating', async () => {
    voiceCallState.connected = true;
    voiceCallState.roomId = 'room-1';
    let appUi!: AppUiState;
    const { container } = render(CurrentUserBarTestHarness, {
      callControls: true,
      onReady: (state) => {
        appUi = state;
      }
    });
    const toolbar = () => q(container, '[data-testid="app-header-call-card"]');
    const desktop = window.matchMedia('(min-width: 1024px)').matches;
    const open = () =>
      desktop
        ? appUi.openDesktopRoomSidebarPanel('call')
        : appUi.openMobileRoomSidebarPanel('call');
    expect(toolbar()).toBeTruthy();
    open();
    await expect.poll(toolbar).toBeTruthy();
    if (desktop) appUi.closeDesktopRoomSidebarPanel();
    else appUi.closeMobileRoomSidebarPanel();
    await expect.poll(toolbar).toBeTruthy();
    open();
    await expect.poll(toolbar).toBeTruthy();
    appUi.setActiveRoomScope('origin', 'room-2');
    open();
    await expect.poll(toolbar).toBeTruthy();
    appUi.setActiveRoomScope('origin', 'room-1');
    open();
    await expect.poll(toolbar).toBeTruthy();
    appUi.openRoomSidebarProfile('user-2', desktop ? 'desktop' : 'mobile');
    await expect.poll(toolbar).toBeTruthy();
    appUi.setActiveRoomScope('another-server', 'room-1');
    open();
    await expect.poll(toolbar).toBeTruthy();
  });

  it('opens the native chooser when the host exposes screen sharing', async () => {
    voiceCallState.connected = true;
    voiceCallState.roomId = 'room-1';
    window.chattoDesktop = {
      screenShare: {
        listSources: async () => ({
          protocolVersion: 1,
          sources: [
            {
              id: 'window:42',
              kind: 'window',
              applicationName: 'Moonring',
              bundleIdentifier: 'com.fluttermind.moonring',
              title: 'Moonring',
              width: 1920,
              height: 1080,
              preview: new Uint8Array()
            }
          ]
        }),
        startPublisher: () => 'request-1'
      }
    };

    const { getByRole } = render(CurrentUserBarTestHarness, { callControls: true });
    await tick();
    await userEvent.click(getByRole('button', { name: 'Share screen' }));

    await expect.element(getByRole('heading', { name: 'Share screen' })).toBeInTheDocument();
    expect(voiceCallState.toggleScreenShare).not.toHaveBeenCalled();

    await userEvent.click(getByRole('button', { name: /Moonring/ }));

    expect(voiceCallState.startNativeScreenShare).toHaveBeenCalledWith('window:42', 'Moonring');
  });

  it('highlights enabled controls in the header button row', () => {
    voiceCallState.connected = true;
    voiceCallState.roomId = 'room-1';
    voiceCallState.isMuted = true;
    voiceCallState.isCameraEnabled = true;
    voiceCallState.isScreenShareEnabled = true;

    const { container } = render(CurrentUserBarTestHarness, { callControls: true });

    const mute = q(container, '[data-testid="app-header-call-mute"]')!;
    expect(mute.className).not.toContain('pill-button-live');
    expect(mute.getAttribute('aria-pressed')).toBe('false');
    const camera = q(container, '[data-testid="app-header-call-camera"]')!;
    expect(camera.className).toContain('pill-button-live');
    expect(camera.getAttribute('aria-label')).toBe('Camera');
    expect(camera.getAttribute('aria-pressed')).toBe('true');
    expect(q(container, '[data-testid="app-header-call-screen-share"]')!.className).toContain(
      'pill-button-live'
    );
    expect(
      q(container, '[data-testid="app-header-call-leave"] .iconify')!.getAttribute('class')
    ).toContain('text-danger');
  });

  it('shows spinners on pending header media controls', () => {
    voiceCallState.connected = true;
    voiceCallState.roomId = 'room-1';
    voiceCallState.isMicrophonePending = true;
    voiceCallState.isCameraPending = true;
    voiceCallState.isScreenSharePending = true;

    const { container } = render(CurrentUserBarTestHarness, { callControls: true });

    for (const testId of [
      'app-header-call-mute',
      'app-header-call-camera',
      'app-header-call-screen-share'
    ]) {
      const button = q(container, `[data-testid="${testId}"]`) as HTMLButtonElement;
      expect(button.disabled).toBe(true);
      expect(button.getAttribute('aria-busy')).toBe('true');
      expect(q(button, '.animate-spin[class~="icon-[uil--spinner]"]')).toBeTruthy();
    }
  });

  it('uses the DM participant label for active direct-message calls', () => {
    voiceCallState.connected = true;
    voiceCallState.roomId = 'dm-1';
    roomsState.rooms = [
      {
        id: 'dm-1',
        name: 'dm-1',
        type: RoomKind.DM,
        members: [
          {
            id: 'user-1',
            login: 'alice',
            displayName: 'Alice',
            avatarUrl: null,
            presenceStatus: PresenceStatus.ONLINE
          },
          {
            id: 'user-2',
            login: 'bob',
            displayName: 'Bob',
            avatarUrl: null,
            presenceStatus: PresenceStatus.ONLINE
          }
        ]
      }
    ];

    const { container } = render(CurrentUserBarTestHarness, { callControls: true });

    const callLink = q(container, '[data-testid="app-header-call-link"]');
    expect(callLink).toBeTruthy();
    expect(callLink!.getAttribute('aria-label')).toBe('Open Bob');
    expect(callLink!.textContent?.trim()).toBe('Bob');
  });

  it('describes a poor own connection on the header room button', async () => {
    voiceCallState.connected = true;
    voiceCallState.roomId = 'room-1';
    voiceCallState.participants = [
      { isLocal: false, connectionQuality: 'lost' },
      { isLocal: true, connectionQuality: 'poor' }
    ];

    const { container } = render(CurrentUserBarTestHarness, { callControls: true });

    const link = q(container, '[data-testid="app-header-call-link"]')!;
    const descriptionId = link.getAttribute('aria-describedby');
    expect(descriptionId).toBeTruthy();
    expect(document.getElementById(descriptionId!)?.textContent).toBe('Poor connection');
  });

  it('hides header screen share where the browser cannot capture a screen', async () => {
    voiceCallState.connected = true;
    voiceCallState.roomId = 'room-1';
    const mediaDevices = vi
      .spyOn(navigator, 'mediaDevices', 'get')
      .mockReturnValue({} as MediaDevices);
    try {
      const { container } = render(CurrentUserBarTestHarness, { callControls: true });
      expect(q(container, '[data-testid="app-header-call-mute"]')).toBeTruthy();
      expect(container.querySelector('[data-testid="app-header-call-screen-share"]')).toBeNull();
    } finally {
      mediaDevices.mockRestore();
    }
  });

  it('keeps a running screen share stoppable without browser capture support', async () => {
    voiceCallState.connected = true;
    voiceCallState.roomId = 'room-1';
    voiceCallState.isScreenShareEnabled = true;
    const mediaDevices = vi
      .spyOn(navigator, 'mediaDevices', 'get')
      .mockReturnValue({} as MediaDevices);
    try {
      const { container } = render(CurrentUserBarTestHarness, { callControls: true });
      expect(q(container, '[data-testid="app-header-call-screen-share"]')).toBeTruthy();
    } finally {
      mediaDevices.mockRestore();
    }
  });
});
