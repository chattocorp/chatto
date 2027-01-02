import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { userEvent } from 'vitest/browser';
import { ConnectError, Code } from '@connectrpc/connect';
import { AdminServerService } from '@chatto/api-types/admin/v1/server_connect';
import { AccountCreationPolicy } from '@chatto/api-types/api/v1/server_pb';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';
import { mockService } from '$lib/test-utils';
import { queryClient } from '$lib/query/client';
import RegistrationPage from './+page.svelte';

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);
vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Registration' }));

const settings = mockService(AdminServerService);
const refreshProfile = vi.fn().mockResolvedValue(undefined);
let server: TestServerScope;
beforeAll(() => loadLocaleMessages('en-GB'));
beforeEach(() => {
  vi.clearAllMocks();
  queryClient.clear();
  settings.getServerConfig.mockReturnValue({
    config: { registration: { admission: AccountCreationPolicy.OPEN } }
  });
  settings.updateServerConfig.mockReturnValue({
    config: { registration: { admission: AccountCreationPolicy.INVITE_ONLY } }
  });
  server = createTestServerScope({
    permissions: { canManageServer: true, canManageInvites: true },
    serverInfo: {
      refreshProfile,
      directRegistrationEnabled: true,
      authProviders: [
        { id: 'company', label: 'Company SSO', autoProvision: true },
        { id: 'existing', label: 'Existing accounts only', autoProvision: false }
      ]
    },
    routes: (router) => router.service(AdminServerService, settings)
  });
});
afterEach(() => queryClient.clear());

describe('Registration settings', () => {
  it('saves admission changes only after submission, without embedding invitation controls', async () => {
    const view = await render(RegistrationPage);
    await expect.element(view.getByText('Email and password', { exact: true })).toBeVisible();
    await expect.element(view.getByText('Company SSO', { exact: true })).toBeVisible();
    await expect
      .element(view.getByText('Existing accounts only', { exact: true }))
      .not.toBeInTheDocument();
    await expect.element(view.getByRole('radio', { name: /^Open registration/ })).toBeChecked();
    await expect.element(view.getByRole('link', { name: 'Invites' })).not.toBeInTheDocument();
    await expect.element(view.getByRole('table')).not.toBeInTheDocument();
    await userEvent.click(view.getByRole('radio', { name: /^Invite code required/ }));
    await expect.element(view.getByRole('radio', { name: /^Invite code required/ })).toBeChecked();
    expect(settings.updateServerConfig).not.toHaveBeenCalled();
    await userEvent.click(view.getByRole('button', { name: 'Save changes' }));
    await vi.waitFor(() => expect(refreshProfile).toHaveBeenCalledOnce());
    await expect.element(view.getByRole('button', { name: 'Save changes' })).toBeDisabled();
    await expect.element(view.getByRole('radio', { name: /^Invite code required/ })).toBeChecked();
    await expect.element(view.getByRole('link', { name: 'Invites' })).not.toBeInTheDocument();
    expect(settings.updateServerConfig.mock.calls[0][0]).toMatchObject({
      registration: { admission: AccountCreationPolicy.INVITE_ONLY },
      updateMask: { paths: ['registration.admission'] }
    });
  });

  it('discards an unsaved choice', async () => {
    const view = await render(RegistrationPage);
    await userEvent.click(view.getByRole('radio', { name: /^Invite code required/ }));
    await userEvent.click(view.getByRole('button', { name: 'Discard changes' }));
    await expect.element(view.getByRole('radio', { name: /^Open registration/ })).toBeChecked();
    await expect.element(view.getByRole('button', { name: 'Discard changes' })).toBeDisabled();
    expect(settings.updateServerConfig).not.toHaveBeenCalled();
  });

  it('explains when neither mode has an enabled signup method', async () => {
    Object.assign(server.scope.store.serverInfo, {
      directRegistrationEnabled: false,
      authProviders: [{ id: 'existing', label: 'Existing accounts only', autoProvision: false }]
    });
    const view = await render(RegistrationPage);
    await expect
      .element(
        view.getByText(
          'No signup methods are enabled. Users cannot create accounts in either mode.'
        )
      )
      .toBeVisible();
    await expect
      .element(view.getByText('Email and password', { exact: true }))
      .not.toBeInTheDocument();
  });

  it('keeps the unsaved choice when saving fails', async () => {
    settings.updateServerConfig.mockRejectedValue(
      new ConnectError('Unavailable', Code.Unavailable)
    );
    const view = await render(RegistrationPage);
    await userEvent.click(view.getByRole('radio', { name: /^Invite code required/ }));
    await userEvent.click(view.getByRole('button', { name: 'Save changes' }));
    await vi.waitFor(() => expect(settings.updateServerConfig).toHaveBeenCalledOnce());
    await expect.element(view.getByRole('button', { name: 'Save changes' })).toBeEnabled();
    await expect.element(view.getByRole('radio', { name: /^Invite code required/ })).toBeChecked();
  });
});
