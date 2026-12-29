import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import {
  createChattoClient,
  type ConnectAPIConfig,
  skipAuthenticationRequired
} from './connect.js';
import { ViewerService } from '@chatto/api-types/api/v1/viewer_connect';
import {
  TimeFormat,
  type GetViewerResponse,
  type PrivilegedModeState,
  type ServerViewerPermissions,
  type ViewerCapabilities as APIViewerCapabilities
} from '@chatto/api-types/api/v1/viewer_pb';
import { type RoleAssignment, encodeAssignment, decodeAssignment } from './roleAssignment.js';
import { presenceStatusOrOffline } from './enumDefaults.js';
import { mapCustomStatus, type CustomUserStatus } from './userSummary.js';
import { timeFormatOrAuto } from './timeFormat.js';
import {
  usernameChangeAvailabilityFromAPI,
  type UsernameChangeAvailability,
  type PasswordChangeAvailability,
  type AccountDeletionAvailability,
  type DisplayNameChangeAvailability
} from './actionAvailability.js';

export type CurrentUser = {
  id: string;
  login: string;
  displayName: string;
  /** Public account identity used by shared name renderers. */
  isBot?: boolean;
  deleted?: boolean;
  avatarUrl?: string | null;
  bio?: string | null;
  /** Time zone currently exposed on this user's public profile. */
  publicTimezone?: string | null;
  customStatus?: CustomUserStatus | null;
  presenceStatus: PresenceStatus;
  supportsMessageReports?: boolean;
  deletionGraceDays?: number;
  canReviewReports?: boolean;
  hasVerifiedEmail: boolean;
  hasPassword: boolean;
  /** Resource-scoped account action snapshots, absent on older servers. */
  actions?: {
    changeUsername?: UsernameChangeAvailability;
    changePassword?: PasswordChangeAvailability;
    deleteAccount?: AccountDeletionAvailability;
    changeDisplayName?: DisplayNameChangeAvailability;
  };
  /** Legacy fallback for servers without actions.deleteAccount. */
  viewerCanDeleteAccount: boolean;
  lastLoginChange?: string | null;
  settings?: {
    timezone?: string | null;
    timeFormat: TimeFormat;
    /** Present when the server supports private time-zone preferences. */
    shareTimezone?: boolean;
  } | null;
};

export type ViewerCapabilities = {
  canViewAdmin: boolean;
  canStartDMs: boolean;
  canAdminViewUsers: boolean;
  canAdminManageAccounts: boolean;
  canAssignRoles: boolean;
  canAdminViewRoles: boolean;
  canAdminManageRoles: boolean;
  canAdminViewSystem: boolean;
  canAdminViewAudit: boolean;
  canManageUserPermissions: boolean;
  canManageInvites: boolean;
};

export type ViewerState = ViewerCapabilities & {
  user: CurrentUser;
  viewerPermissions: Record<string, boolean>;
  viewerHasUnreadRooms: boolean;
  privilegedMode: {
    available: boolean;
    /** Assigned protected roles. Absent on servers with legacy all-role activation. */
    availableRoles?: string[];
    /** List protected local keys separately when this hint is true. */
    hasProtectedScopedAssignments?: boolean;
    /** Stored selection until expiry, including revoked entries. */
    activeAssignments?: RoleAssignment[];
    active: boolean;
    expiresAt: string | null;
  };
};

/** Maximum total entries for one exact activation, including server roles. */
export const MAX_PRIVILEGED_ASSIGNMENTS = 64;

/** True when this client can offer at least one privileged assignment. */
export function canActivatePrivilegedMode(mode: PrivilegedModeState | undefined): boolean {
  return !!(mode?.available || mode?.roleSelection?.hasProtectedScopedAssignments);
}

export type PrivilegedModeAPI = {
  /** List a raw page of protected assignments. Skip unsupported targets
   * for display, but count them when advancing the page offset. */
  listAssignments(
    offset: number,
    limit: number,
    options?: { signal?: AbortSignal }
  ): Promise<{ assignments: RoleAssignment[]; rawCount: number; hasMore: boolean }>;
  /** Pass exact assignments or server role names. Omit the argument to
   * activate all protected server roles. A scoped request never falls back. */
  activate(selection?: RoleAssignment[] | string[]): Promise<PrivilegedModeUpdate>;
  deactivate(): Promise<PrivilegedModeUpdate>;
  refresh(): Promise<GetViewerResponse>;
};

export type PrivilegedModeUpdate = {
  privilegedMode: PrivilegedModeState;
  capabilities: APIViewerCapabilities;
  viewerPermissions: ServerViewerPermissions;
};

export function createPrivilegedModeAPI(config: ConnectAPIConfig): PrivilegedModeAPI {
  const client = createChattoClient(ViewerService, config);
  return {
    async listAssignments(offset, limit, options) {
      const response = await client.listPrivilegedAssignments({ page: { offset, limit } }, options);
      return {
        rawCount: response.assignments.length,
        assignments: response.assignments.flatMap((a) => {
          try {
            return [decodeAssignment(a)];
          } catch {
            return [];
          }
        }),
        hasMore: response.page?.hasMore ?? false
      };
    },
    async activate(selection) {
      // A 0.6 reader must see no legacy names for a mixed selection.
      const items = selection?.map((a) =>
        encodeAssignment(typeof a === 'string' ? { roleName: a } : a)
      );
      const response =
        items === undefined
          ? await client.activatePrivilegedMode({})
          : await client.activatePrivilegedRoles(
              items.some((a) => a.scope !== undefined)
                ? { assignments: items }
                : { roleNames: items.map((a) => a.roleName) }
            );
      if (!response.privilegedMode)
        throw new Error('privileged-mode response did not include state');
      if (!response.capabilities || !response.viewerPermissions)
        throw new Error('privileged-mode response did not include effective permissions');
      return {
        privilegedMode: response.privilegedMode,
        capabilities: response.capabilities,
        viewerPermissions: response.viewerPermissions
      };
    },
    async deactivate() {
      const response = await client.deactivatePrivilegedMode({});
      if (!response.privilegedMode)
        throw new Error('privileged-mode response did not include state');
      if (!response.capabilities || !response.viewerPermissions)
        throw new Error('privileged-mode response did not include effective permissions');
      return {
        privilegedMode: response.privilegedMode,
        capabilities: response.capabilities,
        viewerPermissions: response.viewerPermissions
      };
    },
    refresh() {
      return client.getViewer({});
    }
  };
}

const capabilityKeys = {
  reviewReports: 'message.review-reports',
  adminView: 'admin.view',
  dmStart: 'dm.start',
  adminViewUsers: 'admin.view-users',
  adminManageAccounts: 'user.manage-accounts',
  assignRoles: 'role.assign',
  adminViewRoles: 'role.view',
  adminManageRoles: 'role.manage',
  adminViewSystem: 'admin.view-system',
  adminViewAudit: 'admin.view-audit',
  manageUserPermissions: 'user.manage-permissions',
  manageInvites: 'user.manage-invites'
} as const;

/**
 * Read the viewer for a caller that owns its own reaction to authentication loss.
 *
 * An `Unauthenticated` result does not request a new sign-in, because
 * `CurrentUserState` makes that decision and ignores superseded loads. Other
 * viewer reads must use a client that keeps the transport's default handling.
 */
export async function getViewerStateViaConnect(
  config: ConnectAPIConfig,
  options: { signal?: AbortSignal; timeoutMs?: number } = {}
): Promise<ViewerState> {
  const client = createChattoClient(ViewerService, config);
  const response = await client.getViewer(
    {},
    {
      ...skipAuthenticationRequired(),
      timeoutMs: options.timeoutMs,
      signal: options.signal
    }
  );
  return viewerResponseToState(response);
}

export function viewerResponseToState(response: GetViewerResponse): ViewerState {
  if (!response.user) {
    throw new Error('viewer response did not include a user');
  }
  if (!response.user.profile) {
    throw new Error('viewer response did not include a user profile');
  }
  const user = response.user.profile;
  return {
    user: {
      id: user.id,
      login: user.login,
      displayName: user.displayName,
      isBot: !!user.bot,
      deleted: user.deleted ?? false,
      avatarUrl: user.avatarUrl ?? null,
      bio: user.bio ?? null,
      publicTimezone: user.timezone ?? null,
      customStatus: mapCustomStatus(user.customStatus),
      presenceStatus: presenceStatusOrOffline(user.presenceStatus),
      supportsMessageReports: response.user.supportsMessageReports,
      deletionGraceDays: response.user.deletionGraceDays,
      canReviewReports: response.capabilities?.grants.some(
        (grant) => grant.capability === capabilityKeys.reviewReports && grant.granted
      ),
      hasVerifiedEmail: response.user.hasVerifiedEmail,
      hasPassword: response.user.hasPassword ?? false,
      actions: response.user.actions
        ? {
            changeUsername: usernameChangeAvailabilityFromAPI(response.user.actions.changeUsername),
            changePassword: response.user.actions.changePassword,
            deleteAccount: response.user.actions.deleteAccount,
            changeDisplayName: response.user.actions.changeDisplayName
          }
        : undefined,
      viewerCanDeleteAccount: response.user.viewerCanDeleteAccount ?? false,
      lastLoginChange: response.user.lastLoginChange?.toDate().toISOString() ?? null,
      settings: response.user.settings
        ? {
            timezone: response.user.settings.timezone ?? null,
            timeFormat: timeFormatOrAuto(response.user.settings.timeFormat),
            shareTimezone: response.user.settings.shareTimezone
          }
        : null
    },
    ...viewerAuthorizationFromAPI(response.capabilities?.grants, response.viewerPermissions),
    viewerHasUnreadRooms: response.viewerState?.hasUnreadRooms ?? false,
    privilegedMode: {
      hasProtectedScopedAssignments:
        response.privilegedMode?.roleSelection?.hasProtectedScopedAssignments ?? false,
      activeAssignments: response.privilegedMode?.activeAssignments?.map(decodeAssignment),
      availableRoles: response.privilegedMode?.roleSelection?.availableRoles,
      available: response.privilegedMode?.available ?? false,
      active: response.privilegedMode?.active ?? false,
      expiresAt: response.privilegedMode?.expiresAt?.toDate().toISOString() ?? null
    }
  };
}

/** Decode permission and capability decisions from an effective or preview snapshot. */
export function viewerAuthorizationFromAPI(
  capabilities: APIViewerCapabilities['grants'] | undefined,
  permissions: ServerViewerPermissions | undefined
) {
  const grants = mapCapabilityGrants(capabilities);
  const viewerPermissions = mapPermissionGrants(permissions?.permissions);
  const can = (capability: string) => grants[capability] ?? false;
  return {
    canViewAdmin: can(capabilityKeys.adminView),
    canStartDMs: can(capabilityKeys.dmStart),
    canAdminViewUsers: can(capabilityKeys.adminViewUsers),
    canAdminManageAccounts: can(capabilityKeys.adminManageAccounts),
    canAssignRoles: can(capabilityKeys.assignRoles),
    canAdminViewRoles: can(capabilityKeys.adminViewRoles),
    canAdminManageRoles: can(capabilityKeys.adminManageRoles),
    canAdminViewSystem: can(capabilityKeys.adminViewSystem),
    canAdminViewAudit: can(capabilityKeys.adminViewAudit),
    canManageUserPermissions: can(capabilityKeys.manageUserPermissions),
    canManageInvites: can(capabilityKeys.manageInvites),
    viewerPermissions
  };
}

function mapPermissionGrants(
  grants: Array<{ permission: string; granted: boolean }> | undefined
): Record<string, boolean> {
  return Object.fromEntries((grants ?? []).map((grant) => [grant.permission, grant.granted]));
}

function mapCapabilityGrants(
  grants: Array<{ capability: string; granted: boolean }> | undefined
): Record<string, boolean> {
  return Object.fromEntries((grants ?? []).map((grant) => [grant.capability, grant.granted]));
}

export async function getCurrentUserViaConnect(config: ConnectAPIConfig): Promise<CurrentUser> {
  // Bound session restoration independently of the connection's retry timer.
  return (await getViewerStateViaConnect(config, { timeoutMs: 10_000 })).user;
}
