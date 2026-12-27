import '../../../app.css';
import { beforeEach, afterEach, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { page } from 'vitest/browser';
import { Code, ConnectError } from '@connectrpc/connect';
import { AdminUserService } from '@chatto/api-types/admin/v1/members_connect';
import { AdminPermissionService } from '@chatto/api-types/admin/v1/permissions_connect';
import {
  PermissionDecision,
  PermissionDecisionLevel
} from '@chatto/api-types/admin/v1/permissions_pb';
import { RoleService } from '@chatto/api-types/api/v1/roles_connect';
import { UserService } from '@chatto/api-types/api/v1/user_service_connect';
import { mockService, receivedRequest } from '@chatto/client/testing/fakeServer';
import { getUserStore, clearUserStores } from '@chatto/client/server/users';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import { queryClient } from '$lib/query/client';
import {
  refreshRegisteredAdminQueries,
  refreshRegisteredServerQueries
} from '$lib/query/cacheRegistry';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import LocalRoleAssignments from './LocalRoleAssignments.svelte';
import LocalRoleRoster from './LocalRoleRoster.svelte';

vi.mock(
  '$lib/state/server/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);
const admin = mockService(AdminUserService);
const roles = mockService(RoleService);
const users = mockService(UserService);
const permissions = mockService(AdminPermissionService);
const room = { tier: 'room', roomId: 'r' } as const;
const target = { target: { case: 'roomId', value: 'r' } } as const;
const assignment = { target, roleName: 'owner' };
const row = { userId: 'u', assignment };
function setup(enabled = true, inspect = false, viewer = 'viewer-1') {
  return createTestServerScope({
    viewer: { id: viewer },
    serverInfo: { supportsScopedRoleAssignments: enabled },
    permissions: { canAdminManageRoles: inspect },
    routes: (router) =>
      router
        .service(AdminUserService, admin)
        .service(RoleService, roles)
        .service(UserService, users)
        .service(AdminPermissionService, permissions),
    store: {
      projection: {
        users: getUserStore('server-1', 'server-1-session'),
        rooms: new Map([['r', { room: { name: 'announcements', groupId: 'g' } }]]),
        roomGroups: [{ id: 'g', name: 'Engineering' }]
      }
    }
  });
}
beforeEach(async () => {
  vi.resetAllMocks();
  await loadLocaleMessages('en-GB');
  setReactiveLocale('en-GB');
  admin.listLocalRoleAssignments.mockReturnValue({ assignments: [row] });
  admin.getUserLocalRoleAssignments.mockImplementation(({ target, userId }) => ({
    assignments: {
      target,
      userId,
      roleNames: ['owner'],
      assignableRoleNames: ['publisher'],
      revocableRoleNames: []
    }
  }));
  roles.listRoles.mockReturnValue({
    roles: [
      { name: 'everyone' },
      { name: 'owner', requiresShieldMode: true },
      { name: 'publisher', displayName: 'Publisher' }
    ]
  });
  users.batchGetUsers.mockReturnValue({
    users: [
      { user: { id: 'u', login: 'pat', displayName: 'Pat' }, roles: ['publisher', 'everyone'] }
    ]
  });
});
afterEach(() => {
  queryClient.clear();
  clearUserStores('server-1');
  setReactiveLocale('en-GB');
});
it('does not request assignments or a catalog without discovery', () => {
  setup(false);
  render(LocalRoleAssignments, { props: { target: room } });
  expect(admin.listLocalRoleAssignments).not.toHaveBeenCalled();
  expect(roles.listRoles).not.toHaveBeenCalled();
  expect(document.querySelector('input')).toBeNull();
});
it('distinguishes inherited roles and submits only an allowed exact local change', async () => {
  setup(true, true);
  admin.assignLocalRole.mockReturnValue({});
  permissions.explainLocalPermissions.mockReturnValue({
    assignments: [{ roleName: 'publisher', assignedOnServer: true, localTargets: [target] }],
    explanations: [
      {
        permission: 'message.post',
        state: PermissionDecision.DENY,
        trace: [
          {
            roleName: 'everyone',
            decision: PermissionDecision.DENY,
            level: PermissionDecisionLevel.ROOM,
            applied: true
          },
          {
            roleName: 'publisher',
            decision: PermissionDecision.ALLOW,
            level: PermissionDecisionLevel.SERVER
          }
        ]
      }
    ]
  });
  render(LocalRoleAssignments, { props: { target: room } });
  await expect.element(page.getByText('Pat @pat')).toBeVisible();
  expect(admin.getUserLocalRoleAssignments).not.toHaveBeenCalled();
  await page.getByRole('button', { name: 'Edit' }).click();
  await expect.element(page.getByText('Group owner · Engineering')).toBeVisible();
  await expect.element(page.getByRole('combobox')).toHaveAttribute('aria-expanded', 'false');
  await expect.element(page.getByText(/Server · Publisher/)).toBeVisible();
  await expect.element(page.getByRole('checkbox', { name: /Room owner/ })).toBeDisabled();
  await expect.element(page.getByRole('checkbox', { name: /everyone/ })).toBeDisabled();
  const publisher = page.getByRole('checkbox', { name: /Publisher/ });
  await expect.element(publisher).not.toBeChecked();
  await page.getByText('Publisher', { exact: true }).first().click();
  await expect
    .poll(() => receivedRequest(admin.assignLocalRole))
    .toMatchObject({ userId: 'u', assignment: { roleName: 'publisher', target } });
  expect(admin.assignRole).not.toHaveBeenCalled();
  expect(permissions.explainLocalPermissions).not.toHaveBeenCalled();
  await page.getByRole('button', { name: 'Explain permissions' }).click();
  await page.getByText(/message.post/).click();
  await expect
    .element(page.getByText(/Decides access/))
    .toHaveTextContent('everyone · Room · Denied');
  await expect.element(page.getByText(/publisher · Server · Granted/)).toBeVisible();
});
it('reports a hidden parent, never retries a rejected local removal as server-wide', async () => {
  setup();
  admin.getUserLocalRoleAssignments.mockImplementation(({ target, userId }) => {
    if (target?.target.case === 'groupId') throw new ConnectError('hidden', Code.PermissionDenied);
    return { assignments: { target, userId, roleNames: ['owner'], revocableRoleNames: ['owner'] } };
  });
  admin.revokeLocalRole.mockImplementation(() => {
    throw new ConnectError('unsupported', Code.Unimplemented);
  });
  render(LocalRoleAssignments, { props: { target: room } });
  await page.getByRole('button', { name: 'Edit' }).click();
  await expect.element(page.getByText(/Some inherited roles/)).toBeVisible();
  expect(document.body.textContent).not.toContain('Engineering');
  await page
    .getByText(/Room owner ·/)
    .first()
    .click();
  await expect.poll(() => receivedRequest(admin.revokeLocalRole)).toMatchObject(row);
  expect(admin.revokeRole).not.toHaveBeenCalled();
  expect(permissions.explainLocalPermissions).not.toHaveBeenCalled();
});
it('retries a failed parent read without treating it as denied', async () => {
  setup();
  let unavailable = true;
  admin.getUserLocalRoleAssignments.mockImplementation(({ target, userId }) => {
    if (target?.target.case === 'groupId' && unavailable) {
      throw new ConnectError('temporary', Code.Unavailable);
    }
    return { assignments: { target, userId, roleNames: ['owner'] } };
  });
  render(LocalRoleAssignments, { props: { target: room } });
  await page.getByRole('button', { name: 'Edit' }).click();
  const retry = page.getByRole('button', { name: 'Try again' });
  await expect.element(retry).toBeVisible();
  unavailable = false;
  await retry.click();
  await expect.element(page.getByText('Group owner · Engineering')).toBeVisible();
});

it('requires confirmation before revoking the current viewer’s local assignment', async () => {
  setup(true, false, 'u');
  admin.getUserLocalRoleAssignments.mockImplementation(({ target, userId }) => ({
    assignments: { target, userId, roleNames: ['owner'], revocableRoleNames: ['owner'] }
  }));
  admin.revokeLocalRole.mockReturnValue({});
  render(LocalRoleAssignments, { props: { target: room } });
  await page.getByRole('button', { name: 'Edit' }).click();
  const owner = page.getByText(/Room owner ·/).first();
  await owner.click();
  await page.getByRole('button', { name: 'Cancel' }).click();
  expect(admin.revokeLocalRole).not.toHaveBeenCalled();
  await owner.click();
  await page.getByRole('button', { name: 'Confirm' }).click();
  await expect.poll(() => receivedRequest(admin.revokeLocalRole)).toMatchObject(row);
});

it('drops an open editor and roster while Shield authority is checked again', async () => {
  setup();
  render(LocalRoleAssignments, { props: { target: room } });
  await page.getByRole('button', { name: 'Edit' }).click();
  await expect.element(page.getByRole('checkbox', { name: /Room owner/ })).toBeVisible();
  admin.listLocalRoleAssignments.mockImplementation(() => new Promise(() => {}));
  refreshRegisteredAdminQueries('server-1');
  await expect.poll(() => document.body.textContent).not.toContain('Pat');
  expect(document.querySelector('input')).toBeNull();
  admin.listLocalRoleAssignments.mockImplementation(() => {
    throw new ConnectError('denied', Code.PermissionDenied);
  });
  await refreshRegisteredServerQueries('server-1');
  expect(document.body.textContent).not.toContain('Pat');
});
it('labels exact group, room and thread keys in German and uses IDs outside the projection', async () => {
  await loadLocaleMessages('de-DE');
  setReactiveLocale('de-DE');
  setup();
  admin.listLocalRoleAssignments.mockReturnValue({
    assignments: [
      row,
      row,
      ...[
        { case: 'groupId' as const, value: 'g' },
        { case: 'thread' as const, value: { roomId: 'hidden', threadRootEventId: 'root' } }
      ].map((key) => ({ userId: 'u', assignment: { roleName: 'owner', target: { target: key } } }))
    ]
  });
  render(LocalRoleRoster, { filter: { userId: 'u' } });
  await expect.element(page.getByText(/Gruppeninhaber · Engineering/)).toBeVisible();
  await expect.element(page.getByText(/Threadinhaber ·/)).toHaveTextContent(/hidden.*root/s);
  expect(document.body.textContent?.match(/#announcements/g)).toHaveLength(1);
  expect(receivedRequest(admin.listLocalRoleAssignments)?.userId).toBe('u');
  expect(users.batchGetUsers).not.toHaveBeenCalled();
  expect(document.querySelector('input')).toBeNull();
});
