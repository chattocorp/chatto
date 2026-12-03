// Exercise profile-picture upload, serving, the OIDC claim, and removal in a
// real browser, with and without JavaScript.
import { createHash, randomUUID } from 'node:crypto';
import { test as base, expect, type Page } from '@playwright/test';
import { startStack, stopStack, type TestStack } from './fixtures/stack';
import { completeSignup } from './fixtures/signup';

const test = base.extend<{ stack: TestStack }>({
  stack: async ({}, use, testInfo) => {
    const stack = await startStack(testInfo, {
      additionalConfig: '\n[administration]\nadmin_emails = ["picture-admin@example.invalid"]\n'
    });
    try {
      await use(stack);
    } finally {
      await stopStack(stack, testInfo);
    }
  },
  baseURL: async ({ stack }, use) => {
    await use(stack.baseURL);
  }
});

// A 60 × 30 PNG: red sides and a blue center square.
const landscapePNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAADwAAAAeCAIAAAD/+uoYAAAASElEQVR4nOzOoQ2AUAwA0YYwR8fqkJ2EsVDVIL5p8k6dfPeTGb+r6NnDddTsd9fMpqChoaGhoaGhoaGhoaGhoaGhoaF3oN8BABKEA0NyIhhuAAAAAElFTkSuQmCC',
  'base64'
);
const password = 'a deliberately uncommon password';

type Upload = { name: string; mimeType: string; buffer: Buffer };

// Chooses a file and saves the profile form. Choosing alone saves nothing.
async function savePicture(page: Page, file: Upload) {
  await page.getByLabel('Choose a picture').setInputFiles(file);
  await page.getByRole('button', { name: 'Save profile' }).click();
}

for (const javaScriptEnabled of [true, false]) {
  test.describe(`profile picture with JavaScript ${javaScriptEnabled ? 'enabled' : 'disabled'}`, () => {
    test.use({ javaScriptEnabled });

    test('uploads, publishes, replaces, and removes a picture', async ({
      page,
      request,
      stack
    }) => {
      const email = `picture-${randomUUID()}@example.invalid`;
      const accountID = await completeSignup(page, request, stack, email, password);
      await page.getByRole('link', { name: 'Edit profile' }).click();
      await expect(page.getByRole('img', { name: 'Your profile picture' })).toHaveCount(0);

      // A rejected picture saves nothing, also not the names.
      await page.getByLabel('Full name').fill('Rejected Name');
      await savePicture(page, {
        name: 'notes.txt',
        mimeType: 'image/png',
        buffer: Buffer.from('not an image')
      });
      await expect(page.getByText('Choose a JPEG, PNG, or WebP picture.')).toBeVisible();
      await page.goto(`${stack.baseURL}/account`);
      await expect(page.getByText('Rejected Name')).toHaveCount(0);

      // Save profile applies the picture and the names together.
      await page.goto(`${stack.baseURL}/account/profile`);
      await page.getByLabel('Full name').fill('Picture Person');
      await page.getByLabel('Preferred username').fill('picture-person');
      await savePicture(page, {
        name: 'landscape.png',
        mimeType: 'image/png',
        buffer: landscapePNG
      });
      await expect(page.getByText('Your profile was updated.')).toBeVisible();
      await expect(page.getByText('Picture Person').first()).toBeVisible();
      const picture = page.getByRole('img', { name: 'Your profile picture' });
      await expect(picture).toBeVisible();
      const firstPath = await picture.getAttribute('src');
      expect(firstPath).toMatch(/^\/pictures\/pic_[A-Za-z0-9_-]+$/);
      expect(await picture.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBe(30);

      // The site header shows the picture too.
      await expect(page.locator('.account-identity img')).toHaveAttribute('src', firstPath ?? '');

      await page.goto('/');
      await expect(page.getByRole('heading', { name: 'Picture Person' })).toBeVisible();
      await expect(page.getByText('picture-person', { exact: true })).toBeVisible();
      await expect(page.locator('main img')).toHaveAttribute('src', firstPath ?? '');
      await page.getByRole('link', { name: 'View account' }).click();

      const served = await request.get(`${stack.baseURL}${firstPath}`);
      expect(served.status()).toBe(200);
      expect(served.headers()['content-type']).toBe('image/jpeg');
      expect(served.headers()['x-content-type-options']).toBe('nosniff');
      expect(served.headers()['cache-control']).toContain('immutable');
      expect((await served.body()).subarray(0, 2)).toEqual(Buffer.from([0xff, 0xd8]));

      // The profile scope publishes the absolute picture URL.
      const verifier = 'playwright-verifier-with-at-least-forty-three-characters';
      const authorize = new URL('/oauth/authorize', stack.baseURL);
      authorize.search = new URLSearchParams({
        client_id: 'authling-e2e',
        redirect_uri: stack.callbackURL,
        response_type: 'code',
        scope: 'openid profile',
        state: 'picture-state',
        nonce: 'picture-nonce',
        code_challenge: createHash('sha256').update(verifier).digest('base64url'),
        code_challenge_method: 'S256'
      }).toString();
      await page.goto(authorize.toString());
      await expect(page.getByRole('img', { name: 'Your current profile picture' })).toBeVisible();
      const callbackRequest = page.waitForRequest((r) =>
        r.url().startsWith(`${stack.callbackURL}?`)
      );
      await page.getByRole('button', { name: 'Authorize' }).click();
      const code = new URL((await callbackRequest).url()).searchParams.get('code') ?? '';
      const tokenResponse = await request.post(`${stack.baseURL}/oauth/token`, {
        form: {
          grant_type: 'authorization_code',
          client_id: 'authling-e2e',
          redirect_uri: stack.callbackURL,
          code,
          code_verifier: verifier
        }
      });
      expect(tokenResponse.status()).toBe(200);
      const tokens = (await tokenResponse.json()) as { access_token: string; id_token: string };
      const claims = JSON.parse(
        Buffer.from(tokens.id_token.split('.')[1], 'base64url').toString()
      ) as Record<string, unknown>;
      expect(claims.picture).toBe(`${stack.baseURL}${firstPath}`);
      const userinfo = async () =>
        (await (
          await request.get(`${stack.baseURL}/oauth/userinfo`, {
            headers: { Authorization: `Bearer ${tokens.access_token}` }
          })
        ).json()) as Record<string, unknown>;
      expect((await userinfo()).picture).toBe(`${stack.baseURL}${firstPath}`);

      // A replacement gets a new URL; the old one returns 404.
      await page.goto(`${stack.baseURL}/account/profile`);
      await savePicture(page, {
        name: 'landscape.png',
        mimeType: 'image/png',
        buffer: landscapePNG
      });
      await expect(page.getByText('Your profile was updated.')).toBeVisible();
      const secondPath = await page
        .getByRole('img', { name: 'Your profile picture' })
        .getAttribute('src');
      expect(secondPath).not.toBe(firstPath);
      expect((await request.get(`${stack.baseURL}${firstPath}`)).status()).toBe(404);
      expect((await userinfo()).picture).toBe(`${stack.baseURL}${secondPath}`);

      await page.goto(`${stack.baseURL}/account/profile`);
      if (javaScriptEnabled) await page.getByRole('button', { name: 'Remove picture' }).click();
      else await page.getByLabel('Remove my picture').check();
      await page.getByRole('button', { name: 'Save profile' }).click();
      await expect(page.getByText('Your profile was updated.')).toBeVisible();
      await expect(page.getByRole('img', { name: 'Your profile picture' })).toHaveCount(0);
      await expect(page.locator('.account-identity img')).toHaveCount(0);
      expect((await request.get(`${stack.baseURL}${secondPath}`)).status()).toBe(404);
      expect(await userinfo()).not.toHaveProperty('picture');
      expect((await userinfo()).sub).toBe(accountID);

      for (const colorScheme of ['light', 'dark'] as const) {
        await page.emulateMedia({ colorScheme });
        await page.setViewportSize({ width: 375, height: 812 });
        expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
          true
        );
      }
    });
  });
}

test('administrators remove a reported picture', async ({ page, browser, request, stack }) => {
  const userEmail = `picture-user-${randomUUID()}@example.invalid`;
  const userID = await completeSignup(page, request, stack, userEmail, password);
  await page.getByRole('link', { name: 'Edit profile' }).click();
  await savePicture(page, { name: 'landscape.png', mimeType: 'image/png', buffer: landscapePNG });
  await expect(page.getByText('Your profile was updated.')).toBeVisible();
  const path = await page.getByRole('img', { name: 'Your profile picture' }).getAttribute('src');

  const adminContext = await browser.newContext({ baseURL: stack.baseURL });
  const adminPage = await adminContext.newPage();
  await completeSignup(adminPage, request, stack, 'picture-admin@example.invalid', password);
  await adminPage.getByRole('link', { name: 'Administration', exact: true }).click();
  const row = adminPage.locator(`#account-${userID}`);
  await expect(row.locator('img')).toHaveAttribute('src', path ?? '');
  await expect(adminPage.getByText(userEmail)).toHaveCount(0);
  await row.getByRole('link').click();
  await expect(adminPage.getByRole('img', { name: 'Profile picture' })).toHaveAttribute(
    'src',
    path ?? ''
  );
  await adminPage.getByRole('button', { name: 'Remove picture' }).click();
  await expect(adminPage).toHaveURL(new RegExp(`/admin/accounts/${userID}$`));
  await expect(adminPage.getByText('The profile picture was removed.')).toBeVisible();
  await expect(adminPage.getByRole('img', { name: 'Profile picture' })).toHaveCount(0);
  await expect(adminPage.getByRole('button', { name: 'Remove picture' })).toHaveCount(0);
  expect((await request.get(`${stack.baseURL}${path}`)).status()).toBe(404);
  await adminContext.close();
});

test('stages a dropped picture until Save profile, with undo and size checks', async ({
  page,
  request,
  stack
}) => {
  await completeSignup(
    page,
    request,
    stack,
    `picture-drop-${randomUUID()}@example.invalid`,
    password
  );
  await page.getByRole('link', { name: 'Edit profile' }).click();
  await expect(page.getByRole('button', { name: 'Choose picture' })).toBeVisible();
  await expect(page.getByLabel('Remove my picture')).toHaveCount(0);

  // Nothing is sent before Save profile.
  let saves = 0;
  page.on('request', (r) => {
    if (r.method() === 'POST' && r.url().endsWith('/account/profile')) saves += 1;
  });
  await page.getByLabel('Choose a picture').setInputFiles({
    name: 'huge.png',
    mimeType: 'image/png',
    buffer: Buffer.alloc(6 * 1024 * 1024)
  });
  await expect(page.getByText('Choose a picture of at most 5 MB.')).toBeVisible();

  const drop = () =>
    page.evaluate(async (base64) => {
      const bytes = Uint8Array.from(atob(base64), (c) => c.charCodeAt(0));
      const transfer = new DataTransfer();
      transfer.items.add(new File([bytes], 'dropped.png', { type: 'image/png' }));
      const target = document.querySelector('main')!;
      target.dispatchEvent(
        new DragEvent('dragenter', { dataTransfer: transfer, bubbles: true, cancelable: true })
      );
      target.dispatchEvent(
        new DragEvent('drop', { dataTransfer: transfer, bubbles: true, cancelable: true })
      );
    }, landscapePNG.toString('base64'));

  // A dropped picture shows a preview, and Undo returns to the saved state.
  await drop();
  await expect(page.getByRole('img', { name: 'New profile picture' })).toBeVisible();
  await expect(page.getByText('Not saved yet.')).toBeVisible();
  await page.getByRole('button', { name: 'Undo' }).click();
  await expect(page.getByRole('img', { name: 'New profile picture' })).toHaveCount(0);
  await expect(page.getByText('Not saved yet.')).toBeHidden();
  expect(saves).toBe(0);

  // A rejected file after a valid one returns to the saved state.
  await drop();
  await expect(page.getByRole('img', { name: 'New profile picture' })).toBeVisible();
  await page.getByLabel('Choose a picture').setInputFiles({
    name: 'notes.txt',
    mimeType: 'text/plain',
    buffer: Buffer.from('not an image')
  });
  await expect(page.getByText('Choose a JPEG, PNG, or WebP picture.')).toBeVisible();
  await expect(page.getByRole('img', { name: 'New profile picture' })).toHaveCount(0);
  await expect(page.getByText('Not saved yet.')).toBeHidden();

  // Save profile applies a dropped picture.
  await drop();
  await page.getByRole('button', { name: 'Save profile' }).click();
  await expect(page.getByText('Your profile was updated.')).toBeVisible();
  await expect(page.getByRole('img', { name: 'Your profile picture' })).toBeVisible();
  expect(saves).toBe(1);
});
