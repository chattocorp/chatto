import { roomHeaderAction } from './pages/RoomPage';
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { test, expect } from './setup';
import { connectPost, getDefaultRoomGroupIdViaConnect } from './fixtures/connectHelpers';
import { createAndLoginTestUser, loginAsAdmin, verifyAdminEmail } from './fixtures/testUser';
import * as routes from './routes';

const wcagTags = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'];

/**
 * Scans the page, or only `include` for overlays whose page is scanned
 * elsewhere. An overlay can cover page controls while it is open, which is
 * expected and would otherwise report obscured targets.
 */
async function expectNoAccessibilityViolations(
  page: Page,
  state: string,
  include?: string
): Promise<void> {
  // Wait for a quiet period with no finite animation running. Entrance
  // animations can start after data arrives, so a single check is not enough.
  await page.evaluate(async () => {
    const deadline = performance.now() + 10_000;
    let quietSince = performance.now();
    while (performance.now() < deadline) {
      const animating = document.getAnimations().some((animation) => {
        const endTime = animation.effect?.getComputedTiming().endTime;
        return (
          animation.playState === 'running' &&
          typeof endTime === 'number' &&
          Number.isFinite(endTime)
        );
      });
      if (animating) quietSince = performance.now();
      else if (performance.now() - quietSince >= 500) return;
      await new Promise((resolve) => requestAnimationFrame(resolve));
    }
  });

  // Approved zoom policy for #3088: the app limits page zoom to prevent iOS
  // focus zoom. Exempt only this viewport rule; keep all other WCAG checks.
  const builder = new AxeBuilder({ page }).withTags(wcagTags).disableRules(['meta-viewport']);
  if (include) builder.include(include);
  const { violations } = await builder.analyze();

  expect(
    violations,
    `${state} has accessibility violations:\n${violations
      .map(
        ({ id, impact, help, nodes }) =>
          `- ${impact ?? 'unknown'} ${id}: ${help}\n${nodes
            .map((node) => `  ${node.target.join(' ')}: ${node.failureSummary ?? node.html}`)
            .join('\n')}`
      )
      .join('\n')}`
  ).toEqual([]);
}

/** Waits until no region reports aria-busy, so scans see loaded content. */
async function settle(page: Page): Promise<void> {
  await page.waitForLoadState('load');
  await expect(page.locator('[aria-busy="true"]')).toHaveCount(0, { timeout: 10_000 });
}

async function scanRoute(page: Page, state: string, route: string): Promise<void> {
  await page.goto(route);
  await settle(page);
  await expectNoAccessibilityViolations(page, state);
}

test.describe('Route accessibility', () => {
  test('the server handoff meets WCAG A and AA rules', async ({ page }) => {
    await scanRoute(page, 'server handoff', '/chat/book-club.example.com');
  });

  for (const locale of ['en-GB', 'ar']) {
    test(`help pages meet WCAG A and AA rules (${locale})`, async ({ page }) => {
      test.setTimeout(90_000);
      await page.addInitScript((locale) => localStorage.setItem('chatto:locale', locale), locale);
      await page.setViewportSize({ width: locale === 'ar' ? 390 : 1440, height: 900 });
      await scanRoute(page, `help overview (${locale})`, '/help');
      for (const topic of ['conversations', 'formatting', 'bots', 'phone']) {
        await page.goto(`/help/${topic}`);
        await expect(page.locator('article')).toBeVisible();
        await settle(page);
        await expectNoAccessibilityViolations(page, `help ${topic} (${locale})`);
      }
    });
  }

  test('touch link preview sheet meets WCAG A and AA rules', async ({
    page,
    chatPage,
    serverURL
  }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const roomPage = await chatPage.enterRoom('general');
    await roomPage.sendMessage(`[Preview destination](${serverURL})`, 'Preview destination');
    await page.setViewportSize({ width: 390, height: 600 });
    const link = roomPage
      .getMessage('Preview destination')
      .locator.getByRole('link', { name: 'Preview destination', exact: true });
    const touch = await page.context().newCDPSession(page);
    await touch.send('Emulation.setTouchEmulationEnabled', { enabled: true });
    await link.click({ trial: true });
    const bounds = await link.boundingBox();
    expect(bounds).not.toBeNull();
    await touch.send('Input.dispatchTouchEvent', {
      type: 'touchStart',
      touchPoints: [{ x: bounds!.x + bounds!.width / 2, y: bounds!.y + bounds!.height / 2 }]
    });
    // Hold through both link and message timers. Pointer-only synthetic events
    // miss the browser's touch events and compatibility mouse events.
    await page.waitForTimeout(750);
    // Chrome's device emulation can retarget the long-press context menu
    // into the sheet that has just opened, rather than the original link.
    await page.getByTestId('link-touch-preview').dispatchEvent('contextmenu', {
      bubbles: true,
      cancelable: true,
      clientX: 180,
      clientY: 300
    });
    await expect(page.locator('dialog[open]')).toHaveCount(1);
    await touch.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
    const sheet = page.getByRole('dialog', { name: 'Open link', exact: true });
    await expect(sheet).toBeVisible();
    await expect(page.locator('dialog[open]')).toHaveCount(1);
    await expectNoAccessibilityViolations(page, 'touch link preview', 'dialog[open]');
    await expect(sheet.getByRole('button', { name: 'Open link', exact: true })).toBeVisible();
    await expect(sheet.getByRole('button', { name: 'Copy link', exact: true })).toBeVisible();
    await sheet.getByRole('button', { name: 'Close', exact: true }).click();
    await expect(sheet).toBeHidden();
    await expect(link).toBeVisible();
  });

  test('Invites and Registration pages meet WCAG A and AA rules', async ({ page }) => {
    await loginAsAdmin(page);
    await connectPost(page, 'chatto.admin.v1.AdminServerService/UpdateServerConfig', {
      registration: { admission: 'ACCOUNT_CREATION_POLICY_INVITE_ONLY' },
      updateMask: 'registration.admission'
    });
    try {
      await page.goto(routes.serverAdmin('registration'));
      await settle(page);
      await expectNoAccessibilityViolations(page, 'registration settings');
      await page
        .getByRole('navigation')
        .getByRole('link', { name: 'Invites', exact: true })
        .click();
      await expect(page.getByRole('heading', { name: 'Invites', exact: true })).toBeVisible();
      await page.getByRole('button', { name: 'Create code', exact: true }).click();
      const dialog = page.getByRole('dialog', { name: 'Create code', exact: true });
      await expect(dialog).toBeVisible();
      await expectNoAccessibilityViolations(page, 'invitation creation', 'dialog[open]');
      await dialog.getByRole('button', { name: 'Create code', exact: true }).click();
      await expect(dialog).toBeHidden();
      await expect(page.locator('table code').first()).toBeVisible();
      await expectNoAccessibilityViolations(page, 'invitation management');
      await page.goBack();
      await expect(page.getByRole('heading', { name: 'Registration', exact: true })).toBeVisible();
      await page.goForward();
      await expect(page.getByRole('heading', { name: 'Invites', exact: true })).toBeVisible();
    } finally {
      await connectPost(page, 'chatto.admin.v1.AdminServerService/UpdateServerConfig', {
        registration: { admission: 'ACCOUNT_CREATION_POLICY_OPEN' },
        updateMask: 'registration.admission'
      });
    }
  });

  test('server address dialog meets WCAG A and AA rules', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.goto('/chat/servers');
    const connect = page.getByRole('button', { name: 'Connect by address', exact: true });
    const grid = page.getByTestId('server-directory-grid');
    const before = await grid.boundingBox();
    await connect.click();
    const dialog = page.getByRole('dialog', { name: 'Connect by address' });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByLabel('Server URL')).toBeFocused();
    expect(await grid.boundingBox()).toEqual(before);
    await expectNoAccessibilityViolations(page, 'server address dialog', 'dialog[open]');
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
    await expect(connect).toBeFocused();
    await connect.click();
    await page.goBack();
    await expect(dialog).toBeHidden();
  });

  test('server recommendation info meets WCAG A and AA rules', async ({ page }) => {
    await page.route(
      '**/chatto.discovery.v1.ServerDiscoveryService/ListNeighborhoodServers?*',
      (route) =>
        route.fulfill({
          json: {
            servers: [
              {
                origin: 'https://community.example',
                directNeighbor: true,
                profile: {
                  name: 'Community',
                  version: '0.5.0',
                  description: 'A place for conversations.\n'.repeat(20)
                }
              }
            ]
          }
        })
    );
    await page.goto('/chat/servers');
    const info = page.getByTestId('server-recommendation-source');
    await info.click();
    await expect(page.getByRole('dialog', { name: 'About Community' })).toBeVisible();
    await expectNoAccessibilityViolations(page, 'server recommendation info', 'dialog[open]');
    await page.getByRole('button', { name: 'Close', exact: true }).last().click();
    await expect(page.getByRole('dialog')).toBeHidden();
    await expect(info).toBeFocused();
    await info.click();
    await page.goBack();
    await expect(page.getByRole('dialog')).toBeHidden();
  });

  test('public authentication routes meet WCAG A and AA rules', async ({ page, authPage }) => {
    for (const [state, route, heading] of [
      ['login', routes.login, /sign in/i],
      ['password login', routes.passwordLogin, /sign in/i],
      ['registration', routes.register, /create.*account|register/i],
      ['forgot password', routes.forgotPassword, /forgot.*password|reset.*password/i]
    ] as const) {
      await page.goto(route);
      await expect(page.getByRole('heading', { name: heading })).toBeVisible();
      await expectNoAccessibilityViolations(page, state);
    }

    await authPage.gotoRegister();
    await authPage.verifyRegistrationEmail(`registration-a11y-${Date.now()}@example.com`);
    await expectNoAccessibilityViolations(page, 'registration account details');
  });

  test('desktop chat and account settings meet WCAG A and AA rules', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const roomPage = await chatPage.enterRoom('general');
    await expect(roomPage.messageInput).toBeVisible();
    await expectNoAccessibilityViolations(page, 'desktop room');

    await page.goto(routes.settingsAccount);
    await expect(page.getByRole('heading', { name: 'Account', exact: true })).toBeVisible();
    await expectNoAccessibilityViolations(page, 'account settings');

    await page.goto(routes.settingsNotifications);
    await expect(page.getByRole('heading', { name: 'Notifications', exact: true })).toBeVisible();
    await expectNoAccessibilityViolations(page, 'notification settings');
  });

  test('mobile chat navigation meets WCAG A and AA rules', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const roomPage = await chatPage.enterRoom('general');
    await expect(roomPage.messageInput).toBeVisible();
    await page.setViewportSize({ width: 375, height: 667 });
    await expect(page.getByRole('button', { name: /toggle sidebar/i })).toBeVisible();
    await expectNoAccessibilityViolations(page, 'mobile room');

    await page.getByRole('button', { name: /toggle sidebar/i }).click();
    await expect(chatPage.roomList).toBeVisible();
    await expectNoAccessibilityViolations(page, 'mobile room with navigation open');
  });

  test('server administration and its room dialog meet WCAG A and AA rules', async ({
    page,
    chatPage
  }) => {
    const admin = await loginAsAdmin(page);
    await verifyAdminEmail(page, admin.id!);
    await page.goto(routes.serverAdminGeneral);
    await expect(
      page.getByRole('heading', { level: 1, name: 'General', exact: true })
    ).toBeVisible();
    await expectNoAccessibilityViolations(page, 'server administration');

    await chatPage.openCreateRoomModal();
    await expect(page.getByRole('dialog')).toBeVisible();
    await expectNoAccessibilityViolations(page, 'create room dialog');
  });

  test('public token, callback, and error pages meet WCAG A and AA rules', async ({ page }) => {
    // /setup redirects to login once a server is configured; the login scan
    // above covers that destination.
    for (const [state, route] of [
      ['reset password', routes.resetPassword('invalid-token')],
      ['SSO confirmation', '/sso/confirm'],
      ['server callback', '/servers/callback'],
      ['error page', '/this-page-does-not-exist']
    ] as const) {
      await scanRoute(page, state, route);
    }
  });

  test('chat surfaces meet WCAG A and AA rules', async ({ page, chatPage, dmPage }) => {
    test.setTimeout(120_000);
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const roomPage = await chatPage.enterRoom('general');
    await roomPage.sendMessage('Accessibility scan thread root');
    const message = roomPage.getMessage('Accessibility scan thread root');
    await message.openThread();
    await roomPage.expectThreadPaneVisible();
    await settle(page);
    await expectNoAccessibilityViolations(page, 'thread pane');

    for (const [state, route] of [
      ['threads list', routes.threads],
      ['notifications', routes.notifications],
      ['server overview', routes.serverOverview],
      ['room directory', routes.serverRooms],
      ['server information', '/chat/-/info'],
      ['server directory', '/chat/servers'],
      ['search', '/chat/-/search?q=scan'],
      ['OAuth consent', '/oauth/consent']
    ] as const) {
      await scanRoute(page, state, route);
    }

    await dmPage.startConversation('e2eadmin');
    await settle(page);
    await expectNoAccessibilityViolations(page, 'direct message');
  });

  test('settings pages meet WCAG A and AA rules', async ({ page }) => {
    test.setTimeout(90_000);
    await createAndLoginTestUser(page);
    for (const [state, route] of [
      ['profile settings', routes.settingsProfile],
      ['appearance settings', routes.settingsAppearance],
      ['language settings', routes.settingsLanguage],
      ['time settings', routes.settingsTime],
      ['voice settings', '/chat/-/settings/voice'],
      ['composer settings', routes.settingsComposer]
    ] as const) {
      await scanRoute(page, state, route);
    }
  });

  test('server administration pages meet WCAG A and AA rules', async ({ page, chatPage }) => {
    test.setTimeout(150_000);
    const admin = await loginAsAdmin(page);
    await verifyAdminEmail(page, admin.id!);
    await chatPage.goto();
    await chatPage.enterRoom('general');
    const roomId = page.url().split('/').pop()!;
    const { bot } = await connectPost<{ bot: { user: { id: string } } }>(
      page,
      'chatto.api.v1.BotService/CreateBot',
      { login: 'accessibility_bot', displayName: 'Accessibility Bot' }
    );
    const botRoute = `${routes.serverAdminBots}/${bot.user.id}`;

    for (const [state, route] of [
      ['members', routes.serverAdminMembers],
      ['member detail', routes.serverAdminMember(admin.id!)],
      ['member account', `${routes.serverAdminMember(admin.id!)}/account`],
      ['member roles', `${routes.serverAdminMember(admin.id!)}/roles`],
      ['member permissions', routes.serverAdminMemberPermissions(admin.id!)],
      ['roles', routes.serverAdminRoles],
      ['server permissions', routes.serverAdminPermissions],
      ['role details', routes.serverAdminRole('admin')],
      ['role members', `${routes.serverAdminRole('admin')}/members`],
      ['role permission matrix', `${routes.serverAdminRole('admin')}/permissions`],
      ['bots', routes.serverAdminBots],
      ['bot overview', botRoute],
      ['bot integrations', `${botRoute}/integrations`],
      ['bot permissions', `${botRoute}/permissions`],
      ['event log', routes.serverAdmin('event-log')],
      ['jobs', routes.serverAdmin('jobs')],
      ['registration settings', routes.serverAdmin('registration')],
      ['moderation', routes.serverAdmin('moderation')],
      ['neighbours', routes.serverAdmin('neighbors')],
      ['security', routes.serverAdminSecurity],
      ['system', routes.serverAdminSystem],
      ['room groups', routes.serverAdminRooms],
      [
        'room layout editor',
        routes.serverAdmin(
          'room-groups/' + (await getDefaultRoomGroupIdViaConnect(page)) + '/layout'
        )
      ],
      ['room management', `${routes.serverAdminRooms}/${roomId}`],
      ['room members', `${routes.serverAdminRooms}/${roomId}/members`],
      ['room permissions', `${routes.serverAdminRooms}/${roomId}/permissions`]
    ] as const) {
      await scanRoute(page, state, route);
      if (route === routes.serverAdminSystem) {
        const diagnostics = page.locator('#system-diagnostics');
        await expect(diagnostics).toBeVisible();
        for (const toggle of await diagnostics.getByTestId('pane-section-header').all()) {
          if ((await toggle.getAttribute('aria-expanded')) === 'false') await toggle.click();
        }
        await settle(page);
        await expectNoAccessibilityViolations(page, 'expanded System diagnostics');
      }
    }
  });

  test('overlays meet WCAG A and AA rules', async ({ page, chatPage }) => {
    test.setTimeout(120_000);
    const user = await createAndLoginTestUser(page);
    await chatPage.goto();
    const roomPage = await chatPage.enterRoom('general');
    await roomPage.sendMessage('Accessibility scan overlay message');
    const message = roomPage.getMessage('Accessibility scan overlay message');
    await expect(message.locator).toBeVisible();

    await page.keyboard.press('ControlOrMeta+k');
    await expect(page.getByRole('dialog')).toBeVisible();
    await expectNoAccessibilityViolations(page, 'quick switcher', 'dialog[open]');
    await page.keyboard.press('Escape');

    await page.keyboard.press('ControlOrMeta+Shift+K');
    await expect(page.getByRole('dialog', { name: 'Keyboard shortcuts' })).toBeVisible();
    await expectNoAccessibilityViolations(page, 'keyboard shortcut help', 'dialog[open]');
    await page.keyboard.press('Escape');

    await message.locator.hover({ position: { x: 4, y: 4 } });
    await message.locator.locator('.message-content-stack').click({ button: 'right' });
    const actionMenu = page.locator('[popover][role="menu"]');
    await expect(actionMenu).toBeVisible();
    // Scan the lazy-loaded menu content, not its loading indicator.
    await expect(actionMenu.getByRole('menuitem', { name: 'Copy message link' })).toBeVisible();
    await expect(actionMenu.getByRole('menuitem', { name: 'View reactions' })).toBeDisabled();
    await expectNoAccessibilityViolations(page, 'message action menu', '[popover]');

    await actionMenu.getByLabel('More reactions').first().click();
    const emojiPicker = page.getByRole('dialog', { name: 'Add reaction' });
    await expect(emojiPicker.getByPlaceholder('Search emojis...')).toBeVisible();
    await expectNoAccessibilityViolations(page, 'emoji picker', '[popover]');
    await page.keyboard.press('Escape');
    await expect(emojiPicker).toBeHidden();

    await message.locator.getByRole('button', { name: user.displayName }).first().click();
    await expect(page.locator('[popover]').first()).toBeVisible();
    await expectNoAccessibilityViolations(page, 'user profile card', '[popover]');
    await page.keyboard.press('Escape');

    await roomPage.sendAttachment('e2e/fixtures/brighton.jpg');
    await page
      .getByRole('button', { name: /View brighton\.jpg/ })
      .first()
      .click();
    await expect(page.getByRole('dialog')).toBeVisible();
    await expectNoAccessibilityViolations(page, 'attachment viewer', 'dialog[open]');
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toBeHidden();

    await page.getByRole('button', { name: 'Formatting options' }).click();
    await page.getByRole('button', { name: 'Insert timestamp' }).click();
    await expect(page.getByRole('dialog')).toBeVisible();
    await expectNoAccessibilityViolations(page, 'timestamp picker', '[popover]');
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toBeHidden();

    await page.getByTitle('Add server').click();
    await expect(page.getByRole('heading', { name: 'Server Directory' })).toBeVisible();
    await expectNoAccessibilityViolations(page, 'server directory');
    await page.goBack();

    await page.locator('[data-testid="server-icon"][href$="/chat/-"]').click({ button: 'right' });
    await expect(page.getByRole('menuitem', { name: 'Sign out of server' })).toBeVisible();
    await expectNoAccessibilityViolations(page, 'server sign-out menu', '[role="menu"]');
  });

  test('right-to-left layouts meet WCAG A and AA rules', async ({ page, chatPage }) => {
    await page.addInitScript(() => localStorage.setItem('chatto:locale', 'ar'));
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');
    await expect(page.locator('html')).toHaveAttribute('dir', 'rtl');
    await settle(page);
    await expectNoAccessibilityViolations(page, 'right-to-left room');

    // The navigation sidebar starts at the inline start, which is the right.
    const sidebar = await chatPage.roomList.boundingBox();
    const composer = await page.getByTestId('composer-input-surface').boundingBox();
    expect(sidebar!.x).toBeGreaterThan(composer!.x);

    await scanRoute(page, 'right-to-left profile settings', routes.settingsProfile);
  });
});

test.describe('Call accessibility', () => {
  test.use({
    serverOptions: {
      env: {
        CHATTO_LIVEKIT_ENABLED: 'true',
        CHATTO_LIVEKIT_URL: 'ws://localhost:7880',
        CHATTO_LIVEKIT_API_KEY: 'devkey',
        CHATTO_LIVEKIT_API_SECRET: 'secret'
      }
    }
  });

  test('the call panel meets WCAG A and AA rules', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');
    await (await roomHeaderAction(page, 'Call')).click();
    await expect(page.getByTestId('call-join-button')).toBeVisible();
    await settle(page);
    await expectNoAccessibilityViolations(page, 'call panel');
  });
});
