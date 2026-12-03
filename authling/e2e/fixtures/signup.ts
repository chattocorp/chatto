import type { APIRequestContext, Page } from '@playwright/test';
import { expect } from '@playwright/test';
import { messageCount, waitForVerificationCode } from './mailpit';
import type { TestStack } from './stack';

export async function completeSignup(
  page: Page,
  request: APIRequestContext,
  stack: TestStack,
  email: string,
  password: string
): Promise<string> {
  await page.goto('/signup');
  await page.getByLabel('Email address').fill(email);
  // A second signup in the same test can leave the previous code in Mailpit.
  const previousCount = await messageCount(request, stack.mailpitURL);
  await page.getByRole('button', { name: 'Email me a code' }).click();
  await expect
    .poll(() => messageCount(request, stack.mailpitURL), { timeout: 10_000 })
    .toBeGreaterThan(previousCount);
  const code = await waitForVerificationCode(request, stack.mailpitURL);
  await page.getByLabel('Verification code').fill(code);
  await page.getByRole('button', { name: 'Verify email' }).click();
  await page.getByLabel('Password', { exact: true }).fill(password);
  await page.getByLabel('Confirm password').fill(password);
  await page.getByRole('button', { name: 'Create account' }).click();
  await page.getByRole('link', { name: 'View account' }).click();
  await expect(page.getByRole('heading', { name: 'Your account' })).toBeVisible();
  await expect(page.getByRole('banner')).toContainText(`Signed in as ${email}`);
  const accountID = await page.locator('code').textContent();
  expect(accountID).toMatch(/^acc_[a-z0-9]+$/);
  return accountID ?? '';
}
