import '../../../app.css';
import { beforeEach, describe, expect, it } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import PermissionHelpDialog from './PermissionHelpDialog.svelte';

const permissions = [
  'message.manage',
  'message.post',
  'message.post-in-thread',
  'message.read',
  'message.read-interactions'
];

beforeEach(async () => {
  await loadLocaleMessages('en-GB');
  setReactiveLocale('en-GB');
});

async function openHelp(permission: string) {
  await render(PermissionHelpDialog, { props: { visible: true, permission, permissions } });
  return page.getByTestId('permission-help');
}

describe('PermissionHelpDialog', () => {
  it('explains a permission with its summary, details, and scopes', async () => {
    const help = await openHelp('message.post');

    await expect.element(page.getByRole('dialog', { name: 'message.post' })).toBeVisible();
    await expect
      .element(help)
      .toMatchTextContent('Post messages and thread replies, and start DMs');
    await expect.element(help).toMatchTextContent('To stop all posting');
    await expect.element(help).toMatchTextContent('Can be set for Server, Group, Room, DM');
    await expect
      .element(help)
      .not.toMatchTextContent(
        'When granted directly to an account, this permission requires privileged mode.'
      );
  });

  it('lists only configurable related permissions and switches to them', async () => {
    const help = await openHelp('message.post');

    await expect.element(help).toMatchTextContent('Includes message.post-in-thread');
    // message.post-in-interactions is not in the configurable list.
    await expect
      .element(page.getByRole('button', { name: 'message.post-in-interactions' }))
      .not.toBeInTheDocument();

    await page.getByRole('button', { name: 'message.post-in-thread' }).click();

    await expect
      .element(page.getByRole('dialog', { name: 'message.post-in-thread' }))
      .toBeVisible();
    await expect.element(help).toMatchTextContent('Included in message.post');
  });

  it('shows no per-permission privileged mode requirement', async () => {
    const help = await openHelp('message.manage');

    await expect
      .element(help)
      .not.toMatchTextContent(
        'When granted directly to an account, this permission requires privileged mode.'
      );
  });

  it('shows only the category for a permission from a newer server', async () => {
    const help = await openHelp('future.permission');

    await expect.element(help).toMatchTextContent('Category Other');
    await expect.element(help).not.toMatchTextContent('Can be set for');
  });
});
