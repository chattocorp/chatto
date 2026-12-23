import { execFileSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { fileURLToPath } from 'node:url';
import { expect, type Page } from '@playwright/test';
import { preview } from 'vite';
import { test as base } from './setup';
import { serverBaseURLForTest } from './fixtures/server';
import { seedData } from './fixtures/seed';
import { AuthPage } from './pages/AuthPage';

// Each test builds its own static app with the exact origins used by OAuth.
const test = base.extend<{ finder: Page }>({
  finder: async ({ page, serverURL }, use, info) => {
    info.setTimeout(60_000);
    const root = fileURLToPath(new URL('../../../examples/web-app/', import.meta.url));
    const origin = serverBaseURLForTest(info, { hostname: '127.0.0.1', portOffset: 5 });
    const outDir = info.outputPath('room-finder');
    execFileSync('pnpm', ['exec', 'vite', 'build', '--outDir', outDir, '--emptyOutDir'], {
      cwd: root,
      env: { ...process.env, APP_ORIGIN: origin, CHATTO_URL: serverURL }
    });
    const server = await preview({
      configFile: false,
      root,
      build: { outDir },
      preview: { host: '127.0.0.1', port: Number(new URL(origin).port), strictPort: true }
    });
    try {
      await page.goto(origin);
      await use(page);
    } finally {
      await server.close();
    }
  }
});

async function popup(page: Page, name: string) {
  const opened = page.waitForEvent('popup');
  await page.getByRole('button', { name, exact: true }).click();
  return opened;
}

test('Room Finder signs up, follows live rooms and clears the directory on sign-out', async ({
  finder,
  request
}) => {
  const signup = await popup(finder, 'Create account');
  const form = new AuthPage(signup);
  const password = randomUUID();
  await form.verifyRegistrationEmail('finder@example.com');
  await form.fillRegistrationCompleteForm('finder', password, password);
  await form.createAccountButton.click();
  await signup.getByRole('button', { name: 'Allow access' }).click();
  await expect(finder.getByRole('listitem').first()).toBeVisible();

  const data = await seedData(request, { seed: 82, users: 3, rooms: 3, messages: 2 });
  const room = data.rooms[0].name;
  await expect(finder.getByText(room, { exact: true })).toBeVisible();
  const search = finder.getByRole('searchbox');
  await search.fill('no-such-room');
  await expect(finder.getByText('No matching rooms.')).toBeVisible();
  await search.fill(room);
  await expect(finder.getByText(room, { exact: true })).toBeVisible();
  await finder.reload();
  await expect(finder.getByText(room, { exact: true })).toBeVisible();
  await finder.getByRole('button', { name: 'Sign out' }).click();
  const login = finder.getByRole('button', { name: 'Sign in', exact: true });
  await expect(login).toBeVisible();
  await expect(finder.locator('li')).toHaveCount(0);
  await finder.reload();
  await expect(login).toBeVisible();
});

test('Room Finder can cancel a popup, decline consent and retry sign-in', async ({
  finder,
  request
}) => {
  const password = randomUUID();
  const created = await request.post('/auth/test/create-user', {
    data: { login: 'returning', displayName: 'Returning', password }
  });
  expect(created.ok()).toBe(true);
  await popup(finder, 'Sign in');
  await finder.getByRole('button', { name: 'Cancel' }).click();
  await expect(finder.getByRole('button', { name: 'Sign in', exact: true })).toBeVisible();
  await expect(finder.getByRole('alert')).toBeHidden();

  const login = await popup(finder, 'Sign in');
  const form = new AuthPage(login);
  await form.fillLoginForm('returning', password);
  await form.signInButton.click();
  await login.getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(finder.getByRole('alert')).toHaveText('Access was denied. Sign in again to retry.');
  await expect(finder.getByRole('searchbox')).toBeHidden();
  const retry = await popup(finder, 'Sign in');
  await retry.getByRole('button', { name: 'Allow access' }).click();
  await expect(finder.getByRole('searchbox')).toBeVisible();
});
