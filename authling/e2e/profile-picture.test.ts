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

// Chooses a file. With JavaScript, choosing uploads at once; without it, the
// Upload button submits the form.
async function choosePicture(page: Page, file: Upload, javaScriptEnabled: boolean) {
  await page.getByLabel('Choose a picture').setInputFiles(file);
  if (!javaScriptEnabled) await page.getByRole('button', { name: 'Upload picture' }).click();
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

      await choosePicture(
        page,
        { name: 'notes.txt', mimeType: 'image/png', buffer: Buffer.from('not an image') },
        javaScriptEnabled
      );
      await expect(page.getByText('Choose a JPEG, PNG, or WebP picture.')).toBeVisible();

      await choosePicture(
        page,
        { name: 'landscape.png', mimeType: 'image/png', buffer: landscapePNG },
        javaScriptEnabled
      );
      await expect(page.getByText('Your profile picture was updated.')).toBeVisible();
      const picture = page.getByRole('img', { name: 'Your profile picture' });
      await expect(picture).toBeVisible();
      const firstPath = await picture.getAttribute('src');
      expect(firstPath).toMatch(/^\/pictures\/pic_[A-Za-z0-9_-]+$/);
      expect(await picture.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBe(30);

      // The account overview and the site header show the picture.
      const headerPicture = page.locator('.account-link img');
      await expect(headerPicture).toHaveAttribute('src', firstPath ?? '');
      await page.goto(`${stack.baseURL}/account`);
      await expect(page.getByRole('img', { name: 'Your profile picture' })).toHaveAttribute(
        'src',
        firstPath ?? ''
      );
      await expect(headerPicture).toHaveAttribute('src', firstPath ?? '');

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
      await choosePicture(
        page,
        { name: 'landscape.png', mimeType: 'image/png', buffer: landscapePNG },
        javaScriptEnabled
      );
      await expect(page.getByText('Your profile picture was updated.')).toBeVisible();
      const secondPath = await page
        .getByRole('img', { name: 'Your profile picture' })
        .getAttribute('src');
      expect(secondPath).not.toBe(firstPath);
      expect((await request.get(`${stack.baseURL}${firstPath}`)).status()).toBe(404);
      expect((await userinfo()).picture).toBe(`${stack.baseURL}${secondPath}`);

      await page.getByRole('button', { name: 'Remove picture' }).click();
      await expect(page.getByText('Your profile picture was removed.')).toBeVisible();
      await expect(page.getByRole('img', { name: 'Your profile picture' })).toHaveCount(0);
      await expect(page.locator('.account-link img')).toHaveCount(0);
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
  await choosePicture(
    page,
    { name: 'landscape.png', mimeType: 'image/png', buffer: landscapePNG },
    true
  );
  await expect(page.getByText('Your profile picture was updated.')).toBeVisible();
  const path = await page.getByRole('img', { name: 'Your profile picture' }).getAttribute('src');

  const adminContext = await browser.newContext({ baseURL: stack.baseURL });
  const adminPage = await adminContext.newPage();
  await completeSignup(adminPage, request, stack, 'picture-admin@example.invalid', password);
  await adminPage.getByRole('link', { name: 'Administration', exact: true }).click();
  const row = adminPage.locator(`#account-${userID}`);
  await expect(row.getByRole('link', { name: 'View' })).toHaveAttribute('href', path ?? '');
  await expect(adminPage.getByText(userEmail)).toHaveCount(0);
  await row.getByRole('button', { name: 'Remove profile picture' }).click();
  await expect(adminPage.getByText('The profile picture was removed.')).toBeVisible();
  await expect(adminPage.locator(`#account-${userID}`).getByText('None')).toBeVisible();
  expect((await request.get(`${stack.baseURL}${path}`)).status()).toBe(404);
  await adminContext.close();
});

test('uploads a dropped picture and rejects oversized files before upload', async ({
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
  await expect(page.getByRole('button', { name: 'Upload picture' })).toBeHidden();

  // A file larger than the limit shows an error without a request.
  let uploads = 0;
  page.on('request', (r) => {
    if (r.method() === 'POST' && r.url().endsWith('/account/profile/picture')) uploads += 1;
  });
  await page.getByLabel('Choose a picture').setInputFiles({
    name: 'huge.png',
    mimeType: 'image/png',
    buffer: Buffer.alloc(6 * 1024 * 1024)
  });
  await expect(page.getByText('Choose a picture of at most 5 MB.')).toBeVisible();
  expect(uploads).toBe(0);

  // Dropping a picture anywhere on the page uploads it.
  await page.evaluate(async (base64) => {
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
  await expect(page.getByText('Your profile picture was updated.')).toBeVisible();
  await expect(page.getByRole('img', { name: 'Your profile picture' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Change picture' })).toBeVisible();
});
