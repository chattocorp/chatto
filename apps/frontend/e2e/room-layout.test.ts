import { withBootstrapAdminRequest } from './fixtures/adminRequest';
import { expect, type Locator, type Page } from '@playwright/test';
import { test } from './setup';
import { createAndLoginTestUser, loginAsAdminAndUsePrimaryServer } from './fixtures/testUser';
import { withServerUser } from './fixtures/serverUser';
import { ServerAdminPage, ServerAdminRoomsPage } from './pages';
import { TIMEOUTS } from './constants';
import {
  connectPost,
  connectPostResponse,
  createRoomViaConnect,
  expectPermissionDecisionUpdate,
  type E2EPermissionDecisionUpdateResponse,
  getDefaultRoomGroupIdViaConnect,
  joinRoomViaConnect
} from './fixtures/connectHelpers';
import * as routes from './routes';

// ============================================================================
// Types
// ============================================================================

interface TestServer {
  id: string;
  name: string;
}

interface RoomGroup {
  id: string;
  name: string;
  roomIds: string[];
}

interface RoomDirectoryRoomResponse {
  id?: string;
  name?: string;
  archived?: boolean;
}

type RoomDirectoryGroupItemRoomResponse =
  | RoomDirectoryRoomResponse
  | {
      room?: RoomDirectoryRoomResponse;
    };

interface RoomDirectoryGroupItemResponse {
  room?: RoomDirectoryGroupItemRoomResponse;
}

interface RoomDirectoryGroupResponse {
  id?: string;
  name?: string;
  items?: RoomDirectoryGroupItemResponse[];
}

interface RoomDirectoryGroupsResponse {
  groups?: RoomDirectoryGroupResponse[];
}

interface RoomLayoutSnapshot {
  groups: { id: string; name: string; rooms: { id: string; name: string; archived: boolean }[] }[];
}

async function usePrimaryServerViaAPI(page: Page, _name?: string): Promise<TestServer> {
  return loginAsAdminAndUsePrimaryServer(page);
}

async function createRoomViaAPI(page: Page, name: string): Promise<string> {
  const groupId = await getDefaultRoomGroupIdViaConnect(page);
  return createRoomViaConnect(page, name, groupId);
}

async function joinRoomViaAPI(page: Page, roomId: string): Promise<void> {
  await joinRoomViaConnect(page, roomId);
}

async function denyRoomPermissionViaAPI(
  page: Page,
  roomId: string,
  roleName: string,
  permission: string
): Promise<void> {
  const decision = 'PERMISSION_DECISION_DENY';
  const scope = {
    kind: 'PERMISSION_SCOPE_KIND_ROOM',
    id: roomId
  } as const;
  const data = await connectPost<E2EPermissionDecisionUpdateResponse>(
    page,
    'chatto.admin.v1.AdminPermissionService/SetRolePermission',
    {
      roleName,
      permission,
      decision,
      scope
    }
  );
  expectPermissionDecisionUpdate(data, { permission, decision, scope });
}

// updateRoomLayoutViaAPI reshapes the room-group layout to match the
// `groups` argument using the per-key delta mutations (the bulk
// `updateRoomGroups` mutation was removed when storage was split — see
// ADR-031). The `id` on each input group is treated as a "stable name
// for this test": existing real IDs are used in place; anything else
// triggers a `createRoomGroup` call and the returned server-side ID is
// substituted in. After this returns, the server-side layout matches
// the input exactly — same group order, same room order within each
// group, no extras.
async function updateRoomLayoutViaAPI(page: Page, groups: RoomGroup[]): Promise<void> {
  // Snapshot the current state once so we can decide create vs. update.
  type CurrentGroup = { id: string; name: string; roomIds: string[] };
  const currentData = await getAdminRoomLayoutViaAPI(page);
  const currentById = new Map<string, CurrentGroup>();
  for (const g of currentData?.groups ?? []) {
    currentById.set(g.id, { id: g.id, name: g.name, roomIds: g.rooms.map((r) => r.id) });
  }

  // Resolve every desired group to a real server-side ID, creating new
  // groups as needed and renaming existing ones if the name drifted.
  const resolvedIds: string[] = [];
  for (const desired of groups) {
    const existing = currentById.get(desired.id);
    if (existing) {
      if (existing.name !== desired.name) {
        await connectPost(page, 'chatto.admin.v1.AdminRoomLayoutService/UpdateRoomGroup', {
          groupId: existing.id,
          name: desired.name
        });
      }
      resolvedIds.push(existing.id);
    } else {
      const created = await connectPost<{ group?: { id?: string } }>(
        page,
        'chatto.admin.v1.AdminRoomLayoutService/CreateRoomGroup',
        { name: desired.name }
      );
      const newId = created.group?.id;
      if (!newId) throw new Error('CreateRoomGroup did not return a group id');
      currentById.set(newId, { id: newId, name: desired.name, roomIds: [] });
      resolvedIds.push(newId);
    }
  }

  // Move every room that is not already in its target group. After this
  // pass each group's membership set matches the desired set; positions
  // may still be wrong because MoveRoomToGroup appends to the end. The
  // per-key model requires every channel room to live in some group, so
  // any room the input didn't mention is parked in the first desired
  // group — preserves the bulk-replace spirit of the old API without
  // violating the new invariant.
  const targetByRoom = new Map<string, string>();
  for (let i = 0; i < groups.length; i++) {
    for (const roomId of groups[i].roomIds) targetByRoom.set(roomId, resolvedIds[i]);
  }
  if (resolvedIds.length > 0) {
    const fallbackId = resolvedIds[0];
    for (const g of currentById.values()) {
      for (const roomId of g.roomIds) {
        if (!targetByRoom.has(roomId)) targetByRoom.set(roomId, fallbackId);
      }
    }
  }
  for (const [roomId, targetId] of targetByRoom) {
    let currentGroup = '';
    for (const g of currentById.values()) {
      if (g.roomIds.includes(roomId)) {
        currentGroup = g.id;
        break;
      }
    }
    if (currentGroup === targetId) continue;
    await connectPost(page, 'chatto.admin.v1.AdminRoomLayoutService/MoveRoomToGroup', {
      roomId,
      groupId: targetId
    });
  }

  // Reorder rooms inside each desired group so the final sequence
  // matches the input. Read fresh state to confirm the moves landed
  // before validating room sets.
  const refreshed = await getAdminRoomLayoutViaAPI(page);
  const refreshedRooms = new Map<string, string[]>();
  for (const g of refreshed?.groups ?? []) {
    refreshedRooms.set(
      g.id,
      g.rooms.map((r) => r.id)
    );
  }
  for (let i = 0; i < groups.length; i++) {
    const targetId = resolvedIds[i];
    const desired = groups[i].roomIds;
    const after = refreshedRooms.get(targetId) ?? [];
    const same = desired.length === after.length && desired.every((id, j) => id === after[j]);
    if (same) continue;
    await connectPost(page, 'chatto.admin.v1.AdminRoomLayoutService/ReorderSidebarItemsInGroup', {
      groupId: targetId,
      items: desired.map((id) => ({ roomId: id }))
    });
  }

  // Drop any pre-existing group that isn't part of the desired layout.
  // Delete requires the group be empty — moves above already evicted
  // every targeted room, but a leftover group may still hold rooms the
  // test didn't enumerate (defensive: leave those groups in place).
  const desiredSet = new Set(resolvedIds);
  for (const g of currentById.values()) {
    if (desiredSet.has(g.id)) continue;
    const fresh = refreshedRooms.get(g.id) ?? [];
    if (fresh.length > 0) continue;
    const response = await connectPost<Record<string, never>>(
      page,
      'chatto.admin.v1.AdminRoomLayoutService/DeleteRoomGroup',
      { groupId: g.id }
    );
    expect(response).toEqual({});
  }

  // Finally, force the layout's group order to match the input.
  if (resolvedIds.length > 1) {
    await connectPost(page, 'chatto.admin.v1.AdminRoomLayoutService/ReorderRoomGroups', {
      orderedGroupIds: resolvedIds
    });
  }
}

async function getRoomLayoutViaAPI(page: Page): Promise<RoomLayoutSnapshot | null> {
  const data = await connectPost<RoomDirectoryGroupsResponse>(
    page,
    'chatto.api.v1.RoomDirectoryService/ListRoomGroups',
    {}
  );
  return mapRoomLayoutResponse(data);
}

async function getAdminRoomLayoutViaAPI(page: Page): Promise<RoomLayoutSnapshot | null> {
  const data = await connectPost<RoomDirectoryGroupsResponse>(
    page,
    'chatto.admin.v1.AdminRoomLayoutService/ListRoomGroups',
    {}
  );
  return mapRoomLayoutResponse(data);
}

function mapRoomLayoutResponse(data: RoomDirectoryGroupsResponse): RoomLayoutSnapshot {
  return {
    groups: (data.groups ?? []).map((group) => ({
      id: group.id ?? '',
      name: group.name ?? '',
      rooms: (group.items ?? []).flatMap((item) => {
        const room = roomFromGroupItem(item);
        if (!room?.id) return [];
        return [
          {
            id: room.id ?? '',
            name: room.name ?? '',
            archived: room.archived ?? false
          }
        ];
      })
    }))
  };
}

function roomFromGroupItem(item: RoomDirectoryGroupItemResponse): RoomDirectoryRoomResponse | null {
  const room = item.room;
  if (!room) return null;
  if ('room' in room) return room.room ?? null;
  return room;
}

/**
 * Returns the ID of the first (seed) room group. Every server boots with a
 * "Lobby" group after #454; tests need its ID to construct layouts that
 * include the auto-created announcements/general rooms.
 */
async function getSeedSetId(page: Page): Promise<string> {
  const layout = await getRoomLayoutViaAPI(page);
  if (!layout || layout.groups.length === 0) {
    throw new Error('Expected the seed room group to exist');
  }
  return layout.groups[0].id;
}

async function archiveRoomViaAPI(page: Page, roomId: string): Promise<void> {
  const data = await connectPost<{ room?: { archived?: boolean } }>(
    page,
    'chatto.api.v1.RoomService/ArchiveRoom',
    { roomId }
  );
  expect(data.room?.archived).toBe(true);
}

async function unarchiveRoomViaAPI(page: Page, roomId: string): Promise<void> {
  const data = await connectPost<{ room?: { archived?: boolean } }>(
    page,
    'chatto.api.v1.RoomService/UnarchiveRoom',
    { roomId }
  );
  expect(data.room).toBeTruthy();
  expect(data.room?.archived ?? false).toBe(false);
}

/** Returns IDs of both default rooms (announcements, general) created for the server. */
async function getDefaultRoomIds(
  page: Page
): Promise<{ announcementsId: string; generalId: string }> {
  const layout = await getRoomLayoutViaAPI(page);
  const rooms = layout?.groups.flatMap((group) => group.rooms) ?? [];
  const gen = rooms.find((r) => r.name === 'general');
  const ann = rooms.find((r) => r.name === 'announcements');
  if (!gen) throw new Error('Default "general" room not found');
  if (!ann) throw new Error('Default "announcements" room not found');
  return { announcementsId: ann.id, generalId: gen.id };
}

async function getRoomArchivedViaAPI(page: Page, roomId: string): Promise<boolean> {
  const layout = await getAdminRoomLayoutViaAPI(page);
  const room = layout?.groups.flatMap((group) => group.rooms).find((entry) => entry.id === roomId);
  if (!room) throw new Error(`Room "${roomId}" not found in admin layout`);
  return room.archived ?? false;
}

// ============================================================================
// Sidebar Helpers
// ============================================================================

async function navigateToSpace(page: Page): Promise<void> {
  await page.goto(routes.chat);
  await expect(page.locator('.room-list')).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
}

/**
 * Wait for exactly `expectedCount` rooms to appear in the sidebar, then return their names in order.
 */
async function waitForSidebarRooms(page: Page, expectedCount: number): Promise<string[]> {
  const roomLinks = page.locator('.room-list a .truncate');
  await expect(async () => {
    expect(await roomLinks.count()).toBe(expectedCount);
  }).toPass({ timeout: TIMEOUTS.UI_STANDARD, intervals: [100, 250, 500, 1000] });

  const names = await roomLinks.allTextContents();
  return names.map((n) => n.trim());
}

/**
 * Wait for exactly `expectedCount` section headers to appear, then return their names in order.
 */
/**
 * Headers of the room-group sections. The Direct Messages section is not a
 * room group, and it shows for every member who can start a conversation.
 */
const ROOM_GROUP_HEADERS =
  '.room-list [data-room-group-sections] > [data-testid="pane-section"] [data-testid="pane-section-header"]';

async function waitForSidebarSets(page: Page, expectedCount: number): Promise<string[]> {
  const headers = page.locator(ROOM_GROUP_HEADERS);

  if (expectedCount === 0) {
    // Confirm no headers appeared — use toPass() to give time for any
    // late-rendering headers to appear before asserting their absence
    await expect(async () => {
      expect(await headers.count()).toBe(0);
    }).toPass({ timeout: TIMEOUTS.SERVER_MUTATION_SYNC, intervals: [200, 500] });
    return [];
  }

  await expect(async () => {
    expect(await headers.count()).toBe(expectedCount);
  }).toPass({ timeout: TIMEOUTS.UI_STANDARD, intervals: [100, 250, 500, 1000] });

  const names: string[] = [];
  for (let i = 0; i < expectedCount; i++) {
    const text = await headers.nth(i).textContent();
    if (text) names.push(text.trim());
  }
  return names;
}

function sidebarGroup(page: Page, name: string) {
  return page.locator('[data-testid="pane-section"]', {
    has: page.getByRole('button', { name, exact: true })
  });
}

async function dragWithPointer(
  page: Page,
  source: Locator,
  target: Locator,
  targetYRatio = 0.5
): Promise<void> {
  const sourceBox = await source.boundingBox();
  if (!sourceBox) throw new Error('Expected a visible drag source');

  const startX = sourceBox.x + sourceBox.width / 2;
  const startY = sourceBox.y + sourceBox.height / 2;

  await page.mouse.move(startX, startY);
  await page.mouse.down();
  await page.mouse.move(startX + 8, startY + 8, { steps: 2 });
  await expect(page.locator('#dnd-action-dragged-el')).toBeVisible();

  // Starting the drag inserts a shadow and can move the destination. Resolve
  // its live position only after the drag has crossed the start threshold.
  const targetBox = await target.boundingBox();
  if (!targetBox) throw new Error('Expected a visible drag target');
  const draggedBox = await page.locator('#dnd-action-dragged-el').boundingBox();
  if (!draggedBox) throw new Error('Expected a visible dragged item');
  // The library detects the dragged item's centre, not the pointer. Handles
  // sit at the leading edge, so align the item horizontally with the target
  // instead of leaving its centre near the target's far edge.
  const pointerOffsetX = draggedBox.x + draggedBox.width / 2 - (startX + 8);
  const targetX = targetBox.x + targetBox.width / 2 - pointerOffsetX;
  const targetY = targetBox.y + targetBox.height * targetYRatio;
  await page.mouse.move(targetX, targetY, { steps: 12 });
}

test.describe('Room Layout', () => {
  test.describe('Sidebar Display', () => {
    test('rooms render in their seed-set insertion order', async ({ page }) => {
      // Post-ADR-031, every channel room is in a set. A fresh server boots
      // with one seed "Lobby" group containing the auto-created announcements
      // and general rooms; subsequently-created rooms are appended in the
      // order they were created. There is no "no layout" / alphabetical
      // fallback anymore.
      await createAndLoginTestUser(page);
      await usePrimaryServerViaAPI(page);

      const charlieId = await createRoomViaAPI(page, 'charlie');
      const alphaId = await createRoomViaAPI(page, 'alpha');
      const bravoId = await createRoomViaAPI(page, 'bravo');

      await joinRoomViaAPI(page, charlieId);
      await joinRoomViaAPI(page, alphaId);
      await joinRoomViaAPI(page, bravoId);

      await navigateToSpace(page);

      // 5 rooms total: announcements + general (default) + charlie, alpha,
      // bravo (in creation order, since CreateRoom appends to the seed set).
      const roomNames = await waitForSidebarRooms(page, 5);
      expect(roomNames).toEqual(['announcements', 'general', 'charlie', 'alpha', 'bravo']);
    });

    test('layout sets render in sidebar', async ({ page }) => {
      await createAndLoginTestUser(page);
      await usePrimaryServerViaAPI(page);

      const { generalId, announcementsId } = await getDefaultRoomIds(page);
      const alphaId = await createRoomViaAPI(page, 'alpha');
      const bravoId = await createRoomViaAPI(page, 'bravo');
      const deltaId = await createRoomViaAPI(page, 'delta');

      await joinRoomViaAPI(page, alphaId);
      await joinRoomViaAPI(page, bravoId);
      await joinRoomViaAPI(page, deltaId);

      // Reshape the layout into two sets — every room must appear in exactly
      // one set (the seed set is replaced by these two named sets).
      const seedSetId = await getSeedSetId(page);
      await updateRoomLayoutViaAPI(page, [
        { id: seedSetId, name: 'General', roomIds: [announcementsId, generalId, alphaId] },
        { id: 'sec-projects', name: 'Projects', roomIds: [bravoId, deltaId] }
      ]);

      await navigateToSpace(page);

      const headers = await waitForSidebarSets(page, 2);
      expect(headers).toEqual(['General', 'Projects']);

      // Rooms in configured set order (5 total).
      const roomNames = await waitForSidebarRooms(page, 5);
      expect(roomNames).toEqual(['announcements', 'general', 'alpha', 'bravo', 'delta']);
    });

    test('empty sets are hidden from sidebar', async ({ page, browser, serverURL }) => {
      // User A (owner) loads the server and configures layout
      await createAndLoginTestUser(page);
      await usePrimaryServerViaAPI(page);

      const { generalId, announcementsId } = await getDefaultRoomIds(page);
      const secretId = await createRoomViaAPI(page, 'secret');
      await denyRoomPermissionViaAPI(page, secretId, 'everyone', 'room.list');
      const seedSetId = await getSeedSetId(page);

      // Reshape: "Public" set holds the default rooms, "Secret" holds secret.
      await updateRoomLayoutViaAPI(page, [
        { id: seedSetId, name: 'Public', roomIds: [announcementsId, generalId] },
        { id: 'sec-secret', name: 'Secret', roomIds: [secretId] }
      ]);

      // User B joins the server — implicit membership in the default global
      // rooms (announcements, general), but not in secret.
      await withServerUser(browser!, serverURL, async ({ page: page2 }) => {
        await navigateToSpace(page2);

        // User B should only see the "Public" set, not "Secret" (empty for them
        // because room.list is denied on the only room inside it).
        const headers = await waitForSidebarSets(page2, 1);
        expect(headers).toEqual(['Public']);

        const roomNames = await waitForSidebarRooms(page2, 2);
        expect(roomNames).toEqual(['announcements', 'general']);
      });
    });

    test('set collapse/expand persists across navigation', async ({ page }) => {
      await createAndLoginTestUser(page);
      await usePrimaryServerViaAPI(page);

      const { generalId, announcementsId } = await getDefaultRoomIds(page);
      const alphaId = await createRoomViaAPI(page, 'alpha');
      const bravoId = await createRoomViaAPI(page, 'bravo');

      await joinRoomViaAPI(page, alphaId);
      await joinRoomViaAPI(page, bravoId);

      const seedSetId = await getSeedSetId(page);
      await updateRoomLayoutViaAPI(page, [
        { id: seedSetId, name: 'Main', roomIds: [announcementsId, generalId, alphaId] },
        { id: 'sec-other', name: 'Other', roomIds: [bravoId] }
      ]);

      // Navigate to bravo (in the Other set) so the collapsed-but-active-room
      // visibility rule doesn't keep a Main room visible during the test.
      await page.goto(routes.room(bravoId));
      await expect(page.locator('.room-list')).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

      // Verify both sections visible with all rooms
      const headers = await waitForSidebarSets(page, 2);
      expect(headers).toEqual(['Main', 'Other']);
      await waitForSidebarRooms(page, 4);

      // Click section header to collapse "Main"
      await page
        .locator('.room-list [data-testid="pane-section-header"]', { hasText: 'Main' })
        .click();

      // "alpha", "general", "announcements" should be hidden
      await expect(
        page.locator('.room-list a .truncate', { hasText: 'general' })
      ).not.toBeVisible();
      await expect(page.locator('.room-list a .truncate', { hasText: 'alpha' })).not.toBeVisible();

      // "bravo" should still be visible (in Other section)
      await expect(page.locator('.room-list a .truncate', { hasText: 'bravo' })).toBeVisible();

      // Navigate away and back — collapsed state should persist.
      // Navigate directly to bravo (in the expanded "Other" section) so the
      // auto-redirect doesn't place the active room inside collapsed "Main".
      await page.goto('/chat');
      await page.goto(routes.room(bravoId));
      await expect(page.locator('.room-list')).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

      // Main should still be collapsed — only bravo visible
      await waitForSidebarRooms(page, 1);
      await expect(
        page.locator('.room-list a .truncate', { hasText: 'general' })
      ).not.toBeVisible();
      await expect(page.locator('.room-list a .truncate', { hasText: 'bravo' })).toBeVisible();

      // Click to expand again
      await page
        .locator('.room-list [data-testid="pane-section-header"]', { hasText: 'Main' })
        .click();
      await expect(page.locator('.room-list a .truncate', { hasText: 'general' })).toBeVisible();
    });
  });

  test.describe('Group layout', () => {
    test('reorders groups and mixed items with relative pointer moves', async ({
      page,
      browser,
      serverURL,
      serverAdminRoomsPage: editor
    }) => {
      await loginAsAdminAndUsePrimaryServer(page);
      await editor.returnToOverview();
      await editor.createGroup('Projects');
      await expect(editor.groupHeader('Projects')).toBeFocused();
      const handle = (name: string) =>
        page.getByRole('button', { name: 'Reorder ' + name, exact: true });
      await dragWithPointer(page, handle('Projects'), editor.roomRow('Lobby'), 0.2);
      await expect(page.locator('ul > li[data-sort-id]').last()).toContainText('Lobby');
      await page.mouse.up();
      await expect
        .poll(async () => (await getAdminRoomLayoutViaAPI(page))?.groups[0].name)
        .toBe('Projects');
      await editor.openLayout();
      await page.getByRole('button', { name: 'New link' }).click();
      await page.locator('#sidebar-link-label').fill('Docs');
      await page.locator('#sidebar-link-url').fill('example.org');
      await editor.dialog.getByRole('button', { name: 'Create link' }).click();
      const requests: string[] = [];
      page.on('request', (req) => {
        if (req.url().endsWith('/MoveSidebarItem')) requests.push(req.method());
      });
      await expect(handle('Docs')).toBeVisible();
      await dragWithPointer(page, handle('Docs'), editor.roomRow('general'), 0.2);
      const floating = page.locator('#dnd-action-dragged-el');
      await expect(floating).not.toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
      await expect(floating.locator(':scope > div').first()).toHaveCSS('display', 'grid');
      await expect(page.locator('ul > li[data-sort-id]').last()).toContainText('general');
      await page.mouse.up();
      await expect.poll(() => requests.length).toBe(1);
      await expect(page.locator('ul[aria-busy=true]')).toHaveCount(0);
      await page.reload();
      await expect(page.locator('ul > li[data-sort-id]').last()).toContainText('general');
      await withServerUser(browser!, serverURL, async ({ page: member }) => {
        await navigateToSpace(member);
        await expect(sidebarGroup(member, 'Lobby').locator('a.sidebar-item')).toHaveText([
          /announcements/,
          /Docs/,
          /general/
        ]);
        await editor.menu('Docs');
        await page.getByRole('menuitem', { name: 'Move to group…' }).click();
        await expect(page.getByLabel('Destination group').locator('option:checked')).toHaveText(
          'Select a group'
        );
        await page.locator('#destination-group').selectOption({ label: 'Projects' });
        await editor.dialog.getByRole('button', { name: 'Move link' }).click();
        await expect(sidebarGroup(member, 'Projects').getByText('Docs')).toBeVisible();
        // The member can see Docs before the editor has finished sliding general
        // into its place. Scrolling the moving row into view dismisses its menu.
        await expect(editor.roomRow('Docs')).toHaveCount(0);
        await expect
          .poll(() => editor.roomRow('general').evaluate((row) => row.getAnimations().length))
          .toBe(0);
        await editor.menu('general');
        await page.getByRole('menuitem', { name: 'Move to group…' }).click();
        await page.locator('#destination-group').selectOption({ label: 'Projects' });
        await editor.dialog.getByRole('button', { name: 'Move room' }).click();
        await expect(sidebarGroup(member, 'Projects').getByText('general')).toBeVisible();
      });
    });

    test('waits for queued moves before editing the same group again', async ({
      page,
      serverAdminRoomsPage: editor
    }) => {
      await loginAsAdminAndUsePrimaryServer(page);
      await createRoomViaAPI(page, 'last');
      await editor.returnToOverview();
      await editor.openLayout();
      const rows = page.locator('ul > li[data-sort-id]');
      const tabs = page.getByRole('navigation', { name: 'Group settings' });
      const move = async (direction: string) => {
        await editor.menu('announcements');
        await page.getByRole('menuitem', { name: direction }).click();
      };
      const hold = Promise.withResolvers<void>();
      await page.route(
        '**/MoveSidebarItem',
        async (route) => {
          await hold.promise;
          await route.continue();
        },
        { times: 1 }
      );
      try {
        await move('Move down');
        await move('Move down');
        await expect(rows.last()).toContainText('announcements');
        await tabs.getByRole('link', { name: 'General', exact: true }).click();
        await expect(page.getByRole('button', { name: 'Delete group' })).toBeVisible();
        await tabs.getByRole('link', { name: 'Layout' }).click();
        await expect(page.getByRole('status', { name: 'Loading rooms...' })).toBeVisible();
        await expect(rows).toHaveCount(0);
      } finally {
        hold.resolve();
      }
      await expect(rows).toHaveText([/general/, /last/, /announcements/]);
      await move('Move up');
      await expect(page.getByRole('list', { name: 'Rooms and links' })).toHaveAttribute(
        'aria-busy',
        'false'
      );
      await page.reload();
      await expect(rows).toHaveText([/general/, /announcements/, /last/]);
    });

    test('keeps long group titles on one line beside the tabs', async ({
      page,
      serverAdminRoomsPage: editor
    }) => {
      const name = 'A very long group name with many words and a very long last word';
      await loginAsAdminAndUsePrimaryServer(page);
      await editor.returnToOverview();
      await editor.createGroup(name);
      await editor.openLayout(name);
      for (const width of [390, 320]) {
        await page.setViewportSize({ width, height: 750 });
        for (const tab of ['General', 'Layout']) {
          await page
            .getByRole('navigation', { name: 'Group settings' })
            .getByRole('link', { name: tab, exact: true })
            .click();
          const title = page.getByRole('heading', { name, exact: true });
          await expect(title).toBeVisible();
          const line = await title.evaluate((el) => ({
            height: el.clientHeight,
            line: parseFloat(getComputedStyle(el).lineHeight)
          }));
          expect(line.height).toBeLessThanOrEqual(Math.ceil(line.line));
        }
      }
    });

    for (const touch of [false, true]) {
      test.describe(touch ? 'touch drag' : 'mouse drag', () => {
        test.use({ hasTouch: touch });
        test('releases the floating row when another session deletes it mid-drag', async ({
          page,
          serverURL,
          serverAdminRoomsPage: editor
        }) => {
          const errors: Error[] = [];
          page.on('pageerror', (error) => errors.push(error));
          const requests: string[] = [];
          page.on('request', (req) => {
            if (req.url().endsWith('/MoveSidebarItem')) requests.push(req.method());
          });
          await loginAsAdminAndUsePrimaryServer(page);
          const groupId = await getDefaultRoomGroupIdViaConnect(page);
          await withBootstrapAdminRequest(serverURL, async (admin) => {
            const { sidebarLink } = await connectPost<{ sidebarLink: { id: string } }>(
              admin,
              'chatto.admin.v1.AdminRoomLayoutService/CreateSidebarLink',
              { groupId, label: 'Temporary', url: '/docs' }
            );
            await editor.returnToOverview();
            await editor.openLayout();
            const handle = page.getByRole('button', { name: 'Reorder Temporary' });
            const floating = page.locator('#dnd-action-dragged-el');
            const session = touch ? await page.context().newCDPSession(page) : null;
            if (session) {
              await expect(handle).toBeVisible();
              const box = (await handle.boundingBox())!;
              const point = { x: box.x + box.width / 2, y: box.y + box.height / 2 };
              await session.send('Input.dispatchTouchEvent', {
                type: 'touchStart',
                touchPoints: [point]
              });
              await session.send('Input.dispatchTouchEvent', {
                type: 'touchMove',
                touchPoints: [{ ...point, y: point.y - 32 }]
              });
            } else await dragWithPointer(page, handle, editor.roomRow('general'), 0.2);
            await expect(floating).toBeVisible();
            await createRoomViaConnect(admin, 'new-live', groupId);
            await expect(page.getByRole('heading', { name: /Rooms and links.*4/ })).toBeVisible();
            await expect(editor.roomRow('new-live')).toHaveCount(0);
            await connectPost(admin, 'chatto.admin.v1.AdminRoomLayoutService/DeleteSidebarLink', {
              linkId: sidebarLink.id
            });
            await expect(page.getByText('This item is no longer in the group.')).toBeVisible();
            if (session) {
              await session.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
              await session.detach();
            } else await page.mouse.up();
            await expect(floating).toHaveCount(0);
            await expect(editor.roomRow('Temporary')).toHaveCount(0);
            await expect(editor.roomRow('new-live')).toBeVisible();
            expect(requests).toHaveLength(0);
            // Wait for the displaced target to finish animating back into place.
            await editor.roomRow('general').hover({ trial: true });
            await dragWithPointer(
              page,
              page.getByRole('button', { name: 'Reorder new-live' }),
              editor.roomRow('general'),
              0.2
            );
            await expect(page.locator('ul > li[data-sort-id]').last()).toContainText('general');
            await page.mouse.up();
            await expect.poll(() => requests.length).toBe(1);
            expect(errors).toEqual([]);
          });
        });
      });
    }
    for (const inherited of [false, true]) {
      test(`keeps denied rooms movable for a ${inherited ? 'server' : 'group'} manager and drops access on revocation`, async ({
        page,
        serverURL
      }) => {
        const member = await createAndLoginTestUser(page);
        await withBootstrapAdminRequest(serverURL, async (admin) => {
          const groupId = await getDefaultRoomGroupIdViaConnect(admin);
          const { room } = await connectPost<{ room: { id: string } }>(
            admin,
            'chatto.api.v1.RoomService/CreateRoom',
            { groupId, name: 'board', private: true }
          );
          const set = (permission: string, scope: { kind: string; id?: string }, deny = false) =>
            connectPost(admin, 'chatto.admin.v1.AdminPermissionService/SetUserPermission', {
              userId: member.id,
              permission,
              decision: deny ? 'PERMISSION_DECISION_DENY' : 'PERMISSION_DECISION_ALLOW',
              scope
            });
          const server = { kind: 'PERMISSION_SCOPE_KIND_SERVER' };
          const group = { kind: 'PERMISSION_SCOPE_KIND_GROUP', id: groupId };
          await set('role.manage', server);
          const url = routes.roomGroupLayout(groupId);
          await page.goto(url);
          await expect(page).toHaveURL(/\/permissions$/);
          await expect(page.getByRole('link', { name: 'Layout', exact: true })).toHaveCount(0);
          await set('room.manage', { kind: 'PERMISSION_SCOPE_KIND_ROOM', id: room.id }, true);
          await set('room.manage', inherited ? server : group);
          await page.goto(url);
          const rows = page.locator('ul > li[data-sort-id]');
          await page.getByRole('button', { name: 'Actions for board' }).click();
          await expect(page.getByRole('menuitem', { name: 'Move up' })).toBeVisible();
          await expect(page.getByRole('menuitem', { name: /Edit room|Archive room/ })).toHaveCount(
            0
          );
          await page.getByRole('menuitem', { name: 'Move up' }).click();
          await expect(rows.nth(1)).toContainText('board');
          await expect(page.getByRole('list', { name: 'Rooms and links' })).toHaveAttribute(
            'aria-busy',
            'false'
          );
          await page.reload();
          await expect(rows.nth(1)).toContainText('board');
          await set('room.manage', group, true);
          await expect(page).toHaveURL(/\/permissions$/);
          await expect(rows).toHaveCount(0);
          await navigateToSpace(page);
          expect(await waitForSidebarRooms(page, 2)).not.toContain('board');
        });
      });
    }

    test('a delegated non-member can archive and restore an unnamed room and see a remote private move', async ({
      page: admin,
      browser,
      serverURL
    }) => {
      await loginAsAdminAndUsePrimaryServer(admin);
      await withServerUser(browser, serverURL, async ({ page, user: member }) => {
        const { group } = await connectPost<{ group: { id: string } }>(
          admin,
          'chatto.admin.v1.AdminRoomLayoutService/CreateRoomGroup',
          { name: 'Board' }
        );
        const groupId = group.id;
        const { room } = await connectPost<{ room: { id: string } }>(
          admin,
          'chatto.api.v1.RoomService/CreateRoom',
          { groupId, private: true }
        );
        await connectPost(admin, 'chatto.admin.v1.AdminPermissionService/SetUserPermission', {
          userId: member.id,
          permission: 'room.manage',
          decision: 'PERMISSION_DECISION_ALLOW',
          scope: { kind: 'PERMISSION_SCOPE_KIND_GROUP', id: groupId }
        });
        await page.goto(routes.roomGroupLayout(groupId));
        const actions = page.getByRole('button', { name: 'Actions for Group conversation' });
        await actions.click();
        await page.getByRole('menuitem', { name: 'Archive room' }).click();
        const dialog = page.getByRole('dialog');
        await dialog.getByRole('button', { name: 'Archive room' }).click();
        await page.getByRole('button', { name: 'Unarchive room Group conversation' }).click();
        await dialog.getByRole('button', { name: 'Unarchive room' }).click();
        await expect(actions).toBeVisible();
        const tabs = page.getByRole('navigation', { name: 'Group settings' });
        await tabs.getByRole('link', { name: 'General', exact: true }).click();
        await expect(page.getByRole('button', { name: 'Delete group' })).toBeDisabled();
        await tabs.getByRole('link', { name: 'Layout' }).click();
        await expect(actions).toBeVisible();
        await admin.goto(routes.roomGroupLayout(groupId));
        await admin.getByRole('button', { name: 'Actions for Group conversation' }).click();
        await admin.getByRole('menuitem', { name: 'Move to group…' }).click();
        await admin.locator('#destination-group').selectOption({ label: 'Lobby' });
        const refresh = page.waitForRequest(
          (request) =>
            request.url().endsWith('/GetRoomGroupLayout') &&
            !!request.headers()['chatto-realtime-minimum-cursor']
        );
        await admin.getByRole('button', { name: 'Move room', exact: true }).click();
        await refresh;
        await expect(actions).toHaveCount(0);
        await connectPost(admin, 'chatto.admin.v1.AdminRoomLayoutService/MoveSidebarItem', {
          groupId,
          item: { roomId: room.id }
        });
        await expect(actions).toBeVisible();
        await navigateToSpace(page);
        expect(await waitForSidebarRooms(page, 2)).not.toContain('Group conversation');
      });
    });

    test.describe('delegated manager', () => {
      test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });
      test('manages an empty group on touch without server-wide management', async ({
        page,
        serverURL
      }) => {
        const member = await createAndLoginTestUser(page);
        await withBootstrapAdminRequest(serverURL, async (admin) => {
          const { group } = await connectPost<{ group: { id: string } }>(
            admin,
            'chatto.admin.v1.AdminRoomLayoutService/CreateRoomGroup',
            { name: 'Studio' }
          );

          const grant = (id: string, permission: string) =>
            connectPost(admin, 'chatto.admin.v1.AdminPermissionService/SetUserPermission', {
              userId: member.id,
              permission,
              decision: 'PERMISSION_DECISION_ALLOW',
              scope: { kind: 'PERMISSION_SCOPE_KIND_GROUP', id }
            });
          const order = async (id: string) => {
            const { groups } = await connectPost<{
              groups: {
                id: string;
                items?: { room?: { name: string }; sidebarLink?: { label: string } }[];
              }[];
            }>(admin, 'chatto.admin.v1.AdminRoomLayoutService/ListRoomGroups', {});
            return groups
              .find((g) => g.id === id)
              ?.items?.map((item) => item.room?.name ?? item.sidebarLink?.label);
          };
          const moved = () =>
            page.waitForResponse((r) => r.url().endsWith('/MoveSidebarItem') && r.ok());
          await grant(group.id, 'room.manage');
          await page.goto(routes.serverRooms);
          await page.getByRole('link', { name: 'Group settings: Studio', exact: true }).tap();
          await page.getByRole('link', { name: 'Layout' }).tap();
          const create = page.getByRole('button', { name: 'New room', exact: true });
          await expect(page.getByRole('button', { name: 'New link' })).toBeVisible();
          await expect(create).toHaveCount(0);
          const layoutURL = page.url();
          await connectPost(admin, 'chatto.api.v1.RoomService/CreateRoom', {
            groupId: group.id,
            name: 'backstage',
            private: true
          });
          for (const name of ['First', 'Second']) {
            await page.getByRole('button', { name: 'New link' }).tap();
            await page.locator('#sidebar-link-label').fill(name);
            const url = page.locator('#sidebar-link-url');
            if (name === 'First') {
              await url.fill('not a url');
              await expect(url).toHaveAccessibleDescription(
                'Enter an HTTP or HTTPS URL or a path like /docs.'
              );
              await expect(page.getByRole('button', { name: 'Create link' })).toBeDisabled();
            }
            await url.fill('/docs');
            await page.getByRole('button', { name: 'Create link' }).tap();
          }
          const rows = page.locator('ul > li[data-sort-id]');
          const sheet = page.locator('[data-menu-presentation=sheet]');
          await page.getByRole('button', { name: 'Actions for Second' }).tap();
          await expect(sheet.getByText('Move to group…')).toHaveCount(0);
          await Promise.all([moved(), sheet.getByText('Move up').tap()]);
          await page.reload();
          await expect(rows).toHaveText([/backstage/, /Second/, /First/]);
          expect(await order(group.id)).toEqual(['backstage', 'Second', 'First']);
          await dragWithPointer(
            page,
            page.getByRole('button', { name: 'Reorder backstage' }),
            rows.nth(1),
            0.6
          );
          await expect(rows.first()).toContainText('Second');
          await Promise.all([moved(), page.mouse.up()]);
          await page.reload();
          await expect(rows).toHaveText([/Second/, /backstage/, /First/]);

          const { group: other } = await connectPost<{ group: { id: string } }>(
            admin,
            'chatto.admin.v1.AdminRoomLayoutService/CreateRoomGroup',
            { name: 'Other' }
          );
          await grant(group.id, 'room.create');
          await grant(other.id, 'room.manage');
          await page.reload();
          await create.tap();
          await page.getByLabel('Room name').fill('workshop');
          await page.getByRole('button', { name: 'Create room', exact: true }).tap();
          await page.getByRole('button', { name: 'Open room', exact: true }).tap();
          await expect(page).not.toHaveURL(layoutURL);
          await page.goto(layoutURL);
          await page.getByRole('button', { name: 'Actions for workshop' }).tap();
          await Promise.all([moved(), sheet.getByText('Move up').tap()]);
          await page.reload();
          await expect(rows).toHaveText([/Second/, /backstage/, /workshop/, /First/]);
          expect(await order(group.id)).toEqual(['Second', 'backstage', 'workshop', 'First']);
          await page.getByRole('button', { name: 'Actions for First' }).tap();
          await sheet.getByText('Move to group…').tap();
          await page.locator('#destination-group').selectOption({ label: 'Other' });
          await Promise.all([moved(), page.getByRole('button', { name: 'Move link' }).tap()]);
          await page.reload();
          await expect(rows).toHaveText([/Second/, /backstage/, /workshop/]);
          expect(await order(other.id)).toEqual(['First']);
          await page.getByRole('button', { name: 'Actions for backstage' }).tap();
          await sheet.getByText('Move to group…').tap();
          await page.locator('#destination-group').selectOption({ label: 'Other' });
          await Promise.all([moved(), page.getByRole('button', { name: 'Move room' }).tap()]);
          await page.reload();
          await expect(rows).toHaveText([/Second/, /workshop/]);
          expect(await order(group.id)).toEqual(['Second', 'workshop']);
          expect(await order(other.id)).toEqual(['First', 'backstage']);
          await page.goto(routes.roomGroupLayout(other.id));
          await expect(rows).toHaveText([/First/, /backstage/]);
        });
      });
    });
  });
  test.describe('Real-time Sync', () => {
    test('layout change propagates to other users in real-time', async ({
      page,
      browser,
      serverURL
    }) => {
      // User A (owner) loads the server and rooms
      await createAndLoginTestUser(page);
      await usePrimaryServerViaAPI(page);

      const { generalId, announcementsId } = await getDefaultRoomIds(page);
      const alphaId = await createRoomViaAPI(page, 'alpha');

      await joinRoomViaAPI(page, alphaId);

      // User B opens the server
      await withServerUser(browser!, serverURL, async ({ page: page2 }) => {
        await joinRoomViaAPI(page2, alphaId);

        // User B navigates to the server — rooms render under the seed "Lobby" group.
        await navigateToSpace(page2);
        await waitForSidebarRooms(page2, 3); // announcements + general + alpha
        const headersBefore = await waitForSidebarSets(page2, 1);
        expect(headersBefore).toEqual(['Lobby']);

        // User A renames the seed set (keep the ID — renaming via the same
        // set preserves its permission grants).
        const seedSetId = await getSeedSetId(page);
        await updateRoomLayoutViaAPI(page, [
          { id: seedSetId, name: 'Organized', roomIds: [announcementsId, generalId, alphaId] }
        ]);

        // User B should see the new set name appear in real-time
        await expect(
          page2.locator('.room-list [data-testid="pane-section-header"]', { hasText: 'Organized' })
        ).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
      });
    });
  });

  test.describe('API & Permissions', () => {
    test('admin can configure room layout via API', async ({ page }) => {
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);

      const { generalId, announcementsId } = await getDefaultRoomIds(page);
      const alphaId = await createRoomViaAPI(page, 'alpha');
      const bravoId = await createRoomViaAPI(page, 'bravo');

      // Owner must join rooms to see them in layout query (rooms are filtered by membership)
      await joinRoomViaAPI(page, alphaId);
      await joinRoomViaAPI(page, bravoId);

      // Reshape the seed set to a single named "Section One". The per-key
      // model requires every channel room to live in some group, so the
      // input enumerates the full membership rather than just the rooms
      // the test cares about.
      const seedSetId = await getSeedSetId(page);
      await updateRoomLayoutViaAPI(page, [
        {
          id: seedSetId,
          name: 'Section One',
          roomIds: [bravoId, alphaId, generalId, announcementsId]
        }
      ]);

      // Query it back
      const layout = await getRoomLayoutViaAPI(page);
      expect(layout).not.toBeNull();
      expect(layout!.groups).toHaveLength(1);
      expect(layout!.groups[0].name).toBe('Section One');
      expect(layout!.groups[0].rooms.map((r) => r.id)).toEqual([
        bravoId,
        alphaId,
        generalId,
        announcementsId
      ]);
    });

    test('regular member cannot update layout (permission denied)', async ({
      page,
      browser,
      serverURL
    }) => {
      // User A (owner) loads the server
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);
      const { generalId } = await getDefaultRoomIds(page);

      // User B joins as regular member
      await withServerUser(browser!, serverURL, async ({ page: page2 }) => {
        // User B tries to mutate the room layout — should fail. Hits
        // createRoomGroup since it shares the role.manage gate with every
        // other layout mutator (the old bulk updateRoomGroups was retired
        // when storage was split per ADR-031).
        void generalId;
        const resp = await connectPostResponse(
          page2,
          'chatto.admin.v1.AdminRoomLayoutService/CreateRoomGroup',
          { name: 'Hacked' }
        );

        const body = await resp.text();
        expect(resp.status(), body).toBe(403);
        expect(body).toContain('permission denied');
      });
    });

    test('regular member does not see Rooms nav item in server admin', async ({
      page,
      browser,
      serverURL
    }) => {
      // User A (owner) loads the server
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);

      // User B joins as regular member
      await withServerUser(browser!, serverURL, async ({ page: page2 }) => {
        // Navigate to Rooms directly — User B should be denied.
        await page2.goto(routes.serverAdminRooms);
        await expect(page2.getByText('Access denied', { exact: true })).toBeVisible();

        // User B shouldn't see the Rooms nav item (requires room.manage)
        const serverAdminPage2 = new ServerAdminPage(page2);
        await expect(serverAdminPage2.roomsNavItem).not.toBeVisible();
      });
    });
  });

  test.describe('Admin UI', () => {
    test('open room layout follows changes made in another tab', async ({
      page,
      serverAdminRoomsPage
    }) => {
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);
      await serverAdminRoomsPage.goto(space.id);

      const otherPage = await page.context().newPage();
      const otherAdminRooms = new ServerAdminRoomsPage(otherPage);
      await otherAdminRooms.goto(space.id);
      await otherAdminRooms.createGroup('Remote Section');

      await serverAdminRoomsPage.expectGroupVisible('Remote Section');
      await otherPage.close();
    });

    test('admin can navigate to rooms page and see layout editor', async ({
      page,
      serverAdminPage,
      serverAdminRoomsPage
    }) => {
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);

      // Navigate to server admin
      await serverAdminPage.goto(space.id);

      // Click Rooms nav item
      await expect(serverAdminPage.roomsNavItem).toBeVisible();
      await serverAdminPage.roomsNavItem.click();

      // Should see the rooms admin page with action buttons and default rooms
      await serverAdminRoomsPage.expectVisible();
      await serverAdminRoomsPage.expectRoomVisible('general');
    });

    test('admin can create, rename, and delete sections', async ({
      page,
      serverAdminRoomsPage
    }) => {
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);

      await serverAdminRoomsPage.goto(space.id);

      // Create a section (the seed "Lobby" group is also present)
      await serverAdminRoomsPage.createGroup('My Section');
      await serverAdminRoomsPage.expectGroupVisible('My Section');

      // Rename the section
      await serverAdminRoomsPage.renameGroup('My Section', 'Renamed Section');
      await serverAdminRoomsPage.expectGroupVisible('Renamed Section');

      // Delete the section
      await serverAdminRoomsPage.deleteGroup('Renamed Section');
      await serverAdminRoomsPage.expectGroupNotVisible('Renamed Section');
    });

    test('layout auto-saves and persists', async ({ page, serverAdminRoomsPage }) => {
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);

      // Create extra rooms
      await createRoomViaAPI(page, 'alpha');
      await createRoomViaAPI(page, 'bravo');

      await serverAdminRoomsPage.goto(space.id);

      // Create a section
      await serverAdminRoomsPage.createGroup('Important');
      await serverAdminRoomsPage.expectGroupVisible('Important');

      // Verify layout auto-saves (poll API until it appears)
      await expect(async () => {
        const layout = await getAdminRoomLayoutViaAPI(page);
        expect(layout).not.toBeNull();
        // The original seed set + the new "Important" set = 2 sets.
        const names = layout!.groups.map((s) => s.name);
        expect(names).toContain('Important');
      }).toPass({ timeout: TIMEOUTS.UI_STANDARD, intervals: [250, 500, 1000] });
    });
  });

  test.describe('Edge Cases', () => {
    test('listable unjoined rooms are hidden until the group discovery row is expanded', async ({
      page,
      browser,
      serverURL
    }) => {
      // User A loads the server and creates extra rooms
      await createAndLoginTestUser(page);
      await usePrimaryServerViaAPI(page);

      const { generalId, announcementsId } = await getDefaultRoomIds(page);
      const privateId = await createRoomViaAPI(page, 'private');
      const publicId = await createRoomViaAPI(page, 'public');

      await joinRoomViaAPI(page, privateId);
      await joinRoomViaAPI(page, publicId);

      // Put every channel room into the seed set.
      const seedSetId = await getSeedSetId(page);
      await updateRoomLayoutViaAPI(page, [
        {
          id: seedSetId,
          name: 'All',
          roomIds: [announcementsId, generalId, privateId, publicId]
        }
      ]);

      // User B opens the server and joins only the public room (plus default announcements + general)
      await withServerUser(browser!, serverURL, async ({ page: page2 }) => {
        await joinRoomViaAPI(page2, publicId);

        await navigateToSpace(page2);

        // Discovery keeps joined rooms visible and reveals the unjoined room on demand.
        const initialRooms = await waitForSidebarRooms(page2, 3);
        expect(initialRooms).not.toContain('private');
        const more = sidebarGroup(page2, 'All').getByTestId('room-group-more');
        await expect(more).toContainText('1 more');
        await more.click();
        const roomNames = await waitForSidebarRooms(page2, 4);
        expect(roomNames).toContain('announcements');
        expect(roomNames).toContain('general');
        expect(roomNames).toContain('public');
        expect(roomNames).toContain('private');
        await expect(page2.getByRole('link', { name: '+ private' })).toHaveClass(/opacity-60/);
        await more.click();
        expect(await waitForSidebarRooms(page2, 3)).not.toContain('private');
      });
    });
  });

  test.describe('Archiving', () => {
    test('admin can archive a room via admin UI', async ({ page, serverAdminRoomsPage }) => {
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);
      const roomId = await createRoomViaAPI(page, 'to-archive');
      await joinRoomViaAPI(page, roomId);

      await serverAdminRoomsPage.goto(space.id);

      // Archive the room via UI (click Archive, confirm dialog)
      await page.route('**/ArchiveRoom', (route) => route.abort(), { times: 1 });
      await serverAdminRoomsPage.archiveRoom('to-archive');
      await expect(page.getByText(/Failed to archive room/)).toBeVisible();
      const retry = serverAdminRoomsPage.dialog.getByRole('button', { name: 'Archive room' });
      await expect(retry).toBeFocused();
      await retry.click();

      // Room stays in its set (archive only flips the archived flag) but
      // its row now shows the Unarchive affordance instead of Archive.
      await expect(async () => {
        await serverAdminRoomsPage.expectRoomVisible('to-archive');
        const layout = await getAdminRoomLayoutViaAPI(page);
        if (layout) {
          const allRoomIds = layout.groups.flatMap((s) => s.rooms.map((r) => r.id));
          expect(allRoomIds).toContain(roomId);
        }
        await expect(
          serverAdminRoomsPage.roomRow('to-archive').getByRole('button', { name: 'Unarchive room' })
        ).toBeVisible();
      }).toPass({ timeout: TIMEOUTS.UI_STANDARD, intervals: [100, 250, 500, 1000] });
    });

    test('admin can unarchive a room via admin UI', async ({ page, serverAdminRoomsPage }) => {
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);
      const roomId = await createRoomViaAPI(page, 'was-archived');
      await joinRoomViaAPI(page, roomId);

      // Restore two rooms in sequence to exercise both focus destinations.
      await archiveRoomViaAPI(page, roomId);
      await archiveRoomViaAPI(page, await createRoomViaAPI(page, 'another-archive'));

      await serverAdminRoomsPage.goto(space.id);

      await serverAdminRoomsPage.unarchiveRoom('another-archive');
      const remaining = page.getByRole('button', { name: 'Unarchive room #was-archived' });
      await expect(remaining).toBeFocused();
      await page.route('**/UnarchiveRoom', (route) => route.abort(), { times: 1 });
      await remaining.click();
      await serverAdminRoomsPage.dialog.getByRole('button', { name: 'Unarchive room' }).click();
      await expect(page.getByText(/Failed to unarchive room/)).toBeVisible();
      const retry = serverAdminRoomsPage.dialog.getByRole('button', { name: 'Unarchive room' });
      await expect(retry).toBeFocused();
      await retry.click();
      await expect(page.getByRole('button', { name: 'Reorder was-archived' })).toBeFocused();

      // Room should be unarchived via API
      await expect(async () => {
        expect(await getRoomArchivedViaAPI(page, roomId)).toBe(false);
      }).toPass({ timeout: TIMEOUTS.UI_STANDARD, intervals: [100, 250, 500, 1000] });
    });

    test('cancel archive dialog keeps room in place', async ({ page, serverAdminRoomsPage }) => {
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);
      const roomId = await createRoomViaAPI(page, 'stay-put');

      await serverAdminRoomsPage.goto(space.id);

      // Click Archive but cancel the dialog
      await serverAdminRoomsPage.clickArchive('stay-put');
      await serverAdminRoomsPage.cancelDialog();

      // Room should still be non-archived — verify via API
      expect(await getRoomArchivedViaAPI(page, roomId)).toBe(false);
    });

    test('archived room disappears from member sidebar', async ({ page, browser, serverURL }) => {
      // User A (owner) loads the server and rooms
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);
      const roomId = await createRoomViaAPI(page, 'will-vanish');
      await joinRoomViaAPI(page, roomId);

      // User B opens the server and enters the room
      await withServerUser(browser!, serverURL, async ({ page: page2 }) => {
        await joinRoomViaAPI(page2, roomId);

        // User B navigates to the server and sees the room
        await navigateToSpace(page2);
        const initialRooms = await waitForSidebarRooms(page2, 3);
        expect(initialRooms).toContain('will-vanish');

        // User A archives the room
        await archiveRoomViaAPI(page, roomId);

        // User B's sidebar should update — room disappears
        await expect(async () => {
          const roomNames = await waitForSidebarRooms(page2, 2);
          expect(roomNames).not.toContain('will-vanish');
        }).toPass({ timeout: TIMEOUTS.REALTIME_EVENT, intervals: [500, 1000, 2000] });
      });
    });

    test('archived room excluded from Browse Rooms', async ({ page, browser, serverURL }) => {
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);
      const visibleId = await createRoomViaAPI(page, 'visible-room');
      const hiddenId = await createRoomViaAPI(page, 'hidden-room');
      await joinRoomViaAPI(page, visibleId);
      await joinRoomViaAPI(page, hiddenId);

      // Archive one room
      await archiveRoomViaAPI(page, hiddenId);

      // User B opens the server
      await withServerUser(browser!, serverURL, async ({ page: page2 }) => {
        await page2.goto(routes.serverRooms);
        await expect(page2.getByRole('heading', { name: 'Rooms', level: 1 })).toBeVisible();

        // The non-archived room should be visible in the directory (not yet
        // joined by User B). Scope to the directory list because the sidebar
        // also shows listable non-member rooms now.
        await expect(page2.getByRole('list').getByText('visible-room')).toBeVisible();

        // The archived room should NOT be visible
        await expect(page2.getByText('hidden-room')).not.toBeVisible();
      });
    });

    test('unarchived room reappears in member sidebar', async ({ page, browser, serverURL }) => {
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);
      const roomId = await createRoomViaAPI(page, 'comeback');
      await joinRoomViaAPI(page, roomId);

      // User B opens the server and enters the room, then room gets archived
      await withServerUser(browser!, serverURL, async ({ page: page2 }) => {
        await joinRoomViaAPI(page2, roomId);

        // Archive the room
        await archiveRoomViaAPI(page, roomId);

        // User B navigates to the server — room should not be visible
        await navigateToSpace(page2);
        const roomsAfterArchive = await waitForSidebarRooms(page2, 2);
        expect(roomsAfterArchive).not.toContain('comeback');

        // Unarchive the room
        await unarchiveRoomViaAPI(page, roomId);

        // User B's sidebar should update — room reappears
        await expect(async () => {
          const roomNames = await waitForSidebarRooms(page2, 3);
          expect(roomNames).toContain('comeback');
        }).toPass({ timeout: TIMEOUTS.REALTIME_EVENT, intervals: [500, 1000, 2000] });
      });
    });
  });

  test.describe('Admin Room Management', () => {
    test('admin can edit room name and description', async ({ page, serverAdminRoomsPage }) => {
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);
      await createRoomViaAPI(page, 'old-name');

      await serverAdminRoomsPage.goto(space.id);

      // Edit the room
      await serverAdminRoomsPage.editRoom('old-name', 'new-name', 'A shiny new description');

      // Should see updated name in the list
      await expect(async () => {
        await serverAdminRoomsPage.expectRoomVisible('new-name');
      }).toPass({ timeout: TIMEOUTS.UI_STANDARD, intervals: [100, 250, 500, 1000] });
    });

    test('admin can create a room from admin page', async ({ page, serverAdminRoomsPage }) => {
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);

      await serverAdminRoomsPage.goto(space.id);

      // Create a room from the seed "Lobby" group's header.
      await serverAdminRoomsPage.createRoom('Lobby', 'fresh-room');

      // Room should appear in admin page
      await serverAdminRoomsPage.expectRoomVisible('fresh-room', TIMEOUTS.UI_STANDARD);
    });

    test('admin can create a room in a non-seed set', async ({ page, serverAdminRoomsPage }) => {
      // Regression: previously, creating a room from a set other than the
      // seed "Lobby" group silently dropped the groupId or the room didn't
      // appear after refetch. Verify the room lands in the chosen set.
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);

      // Pre-create a second set via API so we don't race the autosave.
      // The per-key delta path generates real group IDs server-side, so
      // the assertions below look up groups by name instead of a
      // pre-allocated client-side ID.
      const seedSetId = await getSeedSetId(page);
      const { generalId, announcementsId } = await getDefaultRoomIds(page);
      await updateRoomLayoutViaAPI(page, [
        { id: seedSetId, name: 'Lobby', roomIds: [generalId, announcementsId] },
        { id: 'projects-placeholder', name: 'Projects', roomIds: [] }
      ]);

      await serverAdminRoomsPage.goto(space.id);
      await serverAdminRoomsPage.expectGroupVisible('Projects');

      // Create a room from the "Projects" set's header.
      await serverAdminRoomsPage.createRoom('Projects', 'project-room');

      // Room must show up in the admin layout, inside the Projects set.
      await serverAdminRoomsPage.expectRoomVisible('project-room', TIMEOUTS.UI_STANDARD);
      await expect(async () => {
        const layout = await getRoomLayoutViaAPI(page);
        expect(layout).not.toBeNull();
        const projects = layout!.groups.find((s) => s.name === 'Projects');
        expect(projects).toBeTruthy();
        expect(projects!.rooms.length).toBe(1);
        // And the seed "Lobby" group is unchanged.
        const rooms = layout!.groups.find((s) => s.id === seedSetId);
        expect(rooms!.rooms.length).toBe(2);
      }).toPass({ timeout: TIMEOUTS.UI_STANDARD, intervals: [100, 250, 500, 1000] });
    });

    test('delete button is disabled while a set still has rooms', async ({
      page,
      serverAdminRoomsPage
    }) => {
      await createAndLoginTestUser(page);
      const space = await usePrimaryServerViaAPI(page);

      const { generalId, announcementsId } = await getDefaultRoomIds(page);

      const seedSetId = await getSeedSetId(page);
      await updateRoomLayoutViaAPI(page, [
        {
          id: seedSetId,
          name: 'Has Rooms',
          roomIds: [generalId, announcementsId]
        }
      ]);

      await serverAdminRoomsPage.goto(space.id);
      await serverAdminRoomsPage.expectGroupVisible('Has Rooms');

      // With Unsorted gone, deletion of a non-empty set would orphan the
      // contents — so the Delete button is disabled until they're moved out.
      await serverAdminRoomsPage.menu('Has Rooms');
      const deleteBtn = page.getByRole('menuitem', { name: 'Delete group' });
      await expect(deleteBtn).toBeVisible();
      await expect(deleteBtn).toBeDisabled();
    });
  });

  test.describe('Rooms — Join all (group)', () => {
    test('one click joins every joinable room in the group', async ({
      page,
      browser,
      serverURL
    }) => {
      // Admin owns the server and creates three new rooms (which land in
      // the seed "Lobby" group alongside the bootstrap rooms).
      await createAndLoginTestUser(page);
      await usePrimaryServerViaAPI(page);
      await createRoomViaAPI(page, 'alpha');
      await createRoomViaAPI(page, 'bravo');
      await createRoomViaAPI(page, 'charlie');

      // User B shows up empty-handed — no auto-join, no rooms in their
      // sidebar yet.
      await withServerUser(
        browser!,
        serverURL,
        async ({ page: page2 }) => {
          await page2.goto(routes.serverRooms);
          await expect(page2.getByRole('heading', { name: 'Rooms', level: 1 })).toBeVisible({
            timeout: TIMEOUTS.UI_STANDARD
          });

          // Click the group's "Join all" button.
          const joinAll = page2.getByRole('button', { name: 'Join all' }).first();
          await expect(joinAll).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
          await joinAll.click();
          for (const name of ['alpha', 'bravo', 'charlie']) {
            await expect(page2.getByRole('button', { name: `Joined: leave ${name}` })).toBeVisible({
              timeout: TIMEOUTS.REALTIME_EVENT
            });
          }

          // And the rooms now appear in the sidebar (alongside the
          // bootstrap rooms, which "Join all" also joined since they
          // share the group). The seed "Lobby" group has 5 rooms total:
          // announcements, general, alpha, bravo, charlie.
          await navigateToSpace(page2);
          await expect(async () => {
            const roomNames = await waitForSidebarRooms(page2, 5);
            expect(roomNames).toEqual(expect.arrayContaining(['alpha', 'bravo', 'charlie']));
          }).toPass({
            timeout: TIMEOUTS.REALTIME_EVENT,
            intervals: [500, 1000, 2000]
          });
        },
        { userOptions: { skipDefaultRooms: true } }
      );
    });
  });
});
