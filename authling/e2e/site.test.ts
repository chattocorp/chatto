import { completeSignup } from './fixtures/signup';
import { expect, test } from './setup';

test('centers focused cards and keeps tall forms reachable on short screens', async ({ page }) => {
  await page.setViewportSize({ width: 1200, height: 900 });
  for (const path of ['/login', '/signup']) {
    await page.goto(path);
    const card = await page.locator('.focus-card').boundingBox();
    expect(card).not.toBeNull();
    const header = page.getByRole('banner');
    await expect(header.getByRole('link', { name: 'Test Accounts', exact: true })).toBeVisible();
    const headerBox = await header.boundingBox();
    expect(Math.abs(card!.x + card!.width / 2 - 600)).toBeLessThan(1);
    const footer = page.getByRole('contentinfo');
    await expect(footer).toBeInViewport({ ratio: 1 });
    const footerBox = await footer.boundingBox();
    const availableCenter = (headerBox!.y + headerBox!.height + footerBox!.y) / 2;
    expect(Math.abs(card!.y + card!.height / 2 - availableCenter)).toBeLessThan(1);
  }
  await page.setViewportSize({ width: 320, height: 300 });
  await page.goto('/login');
  await page.evaluate(() => scrollTo(0, 0));
  const card = await page.locator('.focus-card').boundingBox();
  expect(card!.y).toBeGreaterThanOrEqual(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.getByRole('button', { name: 'Sign in', exact: true }).scrollIntoViewIfNeeded();
  await expect(page.getByRole('button', { name: 'Sign in', exact: true })).toBeInViewport();
});

test('shows sign-in and signup forms in a compact card on phones', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  for (const path of ['/login', '/signup']) {
    await page.goto(path);
    const card = page.locator('.focus-card');
    await expect(card).toHaveCSS('border-top-width', '1px');
    await expect(card).toHaveCSS('padding-top', '24px');
    const box = await card.boundingBox();
    // The card uses the width of the screen and centers between the header and footer.
    expect(box!.width).toBeGreaterThanOrEqual(390 - 2 * 16);
    const footer = page.getByRole('contentinfo');
    await expect(footer).toBeInViewport({ ratio: 1 });
    const footerBox = await footer.boundingBox();
    const headerBox = await page.getByRole('banner').boundingBox();
    const above = box!.y - (headerBox!.y + headerBox!.height);
    const below = footerBox!.y - (box!.y + box!.height);
    expect(Math.abs(above - below)).toBeLessThan(2);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true
    );
  }
});

test('fits sign-in on short screens', async ({ page }) => {
  // A small laptop window keeps the card and fits the whole form.
  await page.setViewportSize({ width: 1280, height: 640 });
  await page.goto('/login');
  await expect(page.locator('.focus-card')).toHaveCSS('border-top-width', '1px');
  expect(await page.evaluate(() => document.documentElement.scrollHeight <= innerHeight)).toBe(
    true
  );

  // Below 36rem tall, the card is compact and the form still fits.
  await page.setViewportSize({ width: 1280, height: 540 });
  await page.goto('/login');
  await expect(page.locator('.focus-card')).toHaveCSS('padding-top', '20px');
  expect(await page.evaluate(() => document.documentElement.scrollHeight <= innerHeight)).toBe(
    true
  );

  // A small sign-in popup fits the whole form. The footer follows below it.
  await page.setViewportSize({ width: 500, height: 445 });
  await page.goto('/login');
  const headerEdges = await page.locator('.site-header-row').evaluate((row) => {
    const { left, right } = row.getBoundingClientRect();
    const { paddingLeft, paddingRight } = getComputedStyle(row);
    return [left + parseFloat(paddingLeft), right - parseFloat(paddingRight)];
  });
  const card = await page.locator('.focus-card').boundingBox();
  expect(headerEdges).toEqual([card!.x, card!.x + card!.width]);
  await expect(page.getByRole('link', { name: 'Create account', exact: true })).toBeInViewport({
    ratio: 1
  });
  await expect(page.getByRole('contentinfo')).toContainText('ChattoCorp GmbH');

  // A phone in landscape shows the primary action without scrolling.
  await page.setViewportSize({ width: 844, height: 390 });
  await page.goto('/login');
  await expect(page.getByRole('button', { name: 'Sign in', exact: true })).toBeInViewport({
    ratio: 1
  });
});

for (const javaScriptEnabled of [true, false]) {
  test.describe(`account page (JavaScript ${javaScriptEnabled ? 'on' : 'off'})`, () => {
    test.use({ javaScriptEnabled });
    test('shows every account section on one page and keeps tasks full width', async ({
      page,
      request,
      stack
    }) => {
      await completeSignup(
        page,
        request,
        stack,
        'account-sections@example.invalid',
        'correct horse battery staple'
      );
      // The account page has no section navigation. Its panels follow one another.
      await expect(page.getByRole('navigation', { name: 'Account sections' })).toHaveCount(0);
      await expect(page.getByRole('heading', { level: 2 })).toHaveText([
        'Sign out',
        'Delete account'
      ]);
      // Connected apps shows only when the account has authorized an app.
      await expect(page.getByRole('heading', { name: 'Connected apps' })).toHaveCount(0);
      await expect(page.locator('.focus-card')).toHaveCount(0);
      for (const path of [
        '/account/profile',
        '/account/email',
        '/account/password',
        '/account/delete'
      ]) {
        await page.goto(path);
        await expect(page.locator('.focus-card')).toHaveCount(0);
        await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1);
        const main = await page.locator('.account-section').boundingBox();
        // A task page can have more than one panel; each uses the full width.
        for (const panel of await page.locator('.panel').all()) {
          expect((await panel.boundingBox())!.width).toBeCloseTo(main!.width, 0);
        }
      }
      // The former Security, Sessions, and Connected apps sections redirect to
      // the account page.
      for (const path of ['/account/security', '/account/sessions', '/account/apps']) {
        await page.goto(path);
        await expect(page).toHaveURL(`${stack.baseURL}/account`);
      }
      await page.goto('/password-reset');
      await expect(page.locator('.focus-card')).toHaveCount(0);
      await expect(page.locator('.panel')).toBeVisible();
    });
  });
}

test('uses the site identity and keeps account settings usable on small screens', async ({
  page,
  request,
  stack
}) => {
  await page.goto('/');
  await expect(page).toHaveURL(/\/login$/);
  await expect(page).toHaveTitle('Sign in · Test Accounts');
  await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible();
  await expect(
    page.getByRole('banner').getByRole('link', { name: 'Test Accounts', exact: true })
  ).toBeVisible();
  await expect(page.locator('meta[name="description"]')).toHaveAttribute(
    'content',
    'Your test account.'
  );
  await page.getByRole('link', { name: 'Skip to content' }).focus();
  await expect(page.getByRole('link', { name: 'Skip to content' })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.locator('main')).toBeFocused();
  // Keyboard focus on <main> is a reading position, not a control.
  await expect(page.locator('main')).toHaveCSS('outline-style', 'none');

  await completeSignup(
    page,
    request,
    stack,
    'site-test@example.invalid',
    'correct horse battery staple'
  );
  await expect(page).toHaveTitle('Your account · Test Accounts');
  const container = await page.locator('.account-section').boundingBox();
  for (const panel of await page.locator('.panel').all()) {
    expect((await panel.boundingBox())!.width).toBeCloseTo(container!.width, 0);
  }
  await expect(page.getByRole('region', { name: 'Profile', exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Security', exact: true })).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Change password', exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Delete account', exact: true })).toBeVisible();
  for (const colorScheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' });
    await page.setViewportSize({ width: 320, height: 740 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true
    );
    await expect(page.getByRole('banner')).toContainText('Signed in as site-test@example.invalid');
    await expect(page.getByRole('banner').getByRole('link', { name: /Signed in/ })).toHaveCount(0);
  }
  await page.getByRole('link', { name: 'Edit profile', exact: true }).click();
  await expect(
    page.getByRole('textbox', { name: 'Preferred username', exact: true })
  ).toBeFocused();
  await expect(
    page.getByRole('textbox', { name: 'Preferred username', exact: true })
  ).toHaveAccessibleDescription('This does not have to be unique.');
  await page.getByRole('link', { name: 'Return to your account', exact: true }).click();
  await page.getByRole('link', { name: 'Delete account', exact: true }).click();
  await expect(page.getByRole('checkbox')).toHaveAccessibleName(
    'I understand that this permanently deletes my account on Test Accounts.'
  );
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});
