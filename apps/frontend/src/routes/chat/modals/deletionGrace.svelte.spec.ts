import { beforeAll, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { loadLocaleMessages } from '$lib/i18n/messages';
import DeleteAccountSection from '../[serverId]/settings/account/DeleteAccountSection.svelte';
import DeleteMessageContentModal from './DeleteMessageContentModal.svelte';
import ReportMessageModal from './ReportMessageModal.svelte';

vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    tryGetStore: (serverId: string) => ({
      currentUser: { user: { deletionGraceDays: serverId === 'delayed' ? 7 : 0 } }
    })
  }
}));

beforeAll(() => loadLocaleMessages('en-GB'));

const target = { roomId: 'room', eventId: 'message', contentVersion: 'one', serverId: 'delayed' };
const delay = 'Retention in days: 7.';

it('explains the configured review period before reporting', async () => {
  const view = await render(ReportMessageModal, {
    modal: { ...target, type: 'reportMessage' },
    onclose: vi.fn()
  });
  await expect.element(view.getByText(delay)).toBeVisible();
});

it('does not advertise a review period when cleanup starts immediately', async () => {
  const view = await render(ReportMessageModal, {
    modal: { ...target, type: 'reportMessage', serverId: 'immediate' },
    onclose: vi.fn()
  });
  await expect.element(view.getByText('Moderators can see your name')).toBeVisible();
  expect(view.container.textContent).not.toContain('Retention in days');
});

it('shows the same period before deleting a message', async () => {
  const view = await render(DeleteMessageContentModal, {
    modal: { ...target, type: 'deleteMessage' },
    onclose: vi.fn()
  });
  await expect.element(view.getByText(delay)).toBeVisible();
});

it('shows the same period before deleting an account', async () => {
  const view = await render(DeleteAccountSection, {
    days: 7,
    canDeleteAccount: true,
    getAccountAPI: vi.fn()
  });
  await view.getByRole('button', { name: 'Delete account' }).click();
  await expect.element(view.getByText(delay)).toBeVisible();
});
