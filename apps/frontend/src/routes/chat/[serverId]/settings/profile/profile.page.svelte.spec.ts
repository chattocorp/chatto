import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { flushSync } from 'svelte';
import ProfilePage from './+page.svelte';
import { q } from '$lib/test-utils';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';
import { userPreferences } from '$lib/state/userPreferences.svelte';
import {
  DisplayNameChangeAvailability,
  UsernameChangeState
} from '@chatto/client/api/actionAvailability';

const avatarDataUrl = 'data:image/gif;base64,R0lGODlhAQABAAAAACwAAAAAAQABAAA=';

const mocks = vi.hoisted(() => ({
  beforeNavigate: vi.fn(),
  toastSuccess: vi.fn(),
  updateProfile: vi.fn(),
  uploadAvatar: vi.fn(),
  deleteAvatar: vi.fn()
}));

vi.mock('$app/navigation', () => ({
  pushState: vi.fn(),
  goto: vi.fn(),
  beforeNavigate: mocks.beforeNavigate
}));

vi.mock('$lib/ui/toast', () => ({ toast: { success: mocks.toastSuccess, error: vi.fn() } }));

// Page titles are tested separately from this page's partial route/server fixtures.
vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Chatto' }));

vi.mock('$lib/state/activeServer.svelte', () => ({
  getActiveServer: () => 'origin'
}));

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

let server: TestServerScope;

vi.mock('@chatto/client/api/users', () => ({
  createUserAPI: () => ({
    updateUserProfile: (userId: string, input: unknown) => mocks.updateProfile(userId, input),
    uploadAvatar: mocks.uploadAvatar,
    deleteAvatar: mocks.deleteAvatar
  })
}));

function settle() {
  return Promise.resolve()
    .then(() => Promise.resolve())
    .then(() => flushSync());
}

function setInputValue(input: HTMLInputElement | HTMLTextAreaElement, value: string) {
  input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();
}

async function pasteBio(container: HTMLElement, text: string) {
  await expect.poll(() => q(container, '[data-testid="settings-bio"]')).not.toBeNull();
  const input = q(container, '[data-testid="settings-bio"]') as HTMLElement;
  const data = new DataTransfer();
  data.setData('text/plain', text);
  input.dispatchEvent(
    new ClipboardEvent('paste', { bubbles: true, cancelable: true, clipboardData: data })
  );
  flushSync();
  return input;
}

describe('Profile settings page', () => {
  beforeEach(() => {
    userPreferences.composerEditor = 'markdown';
    server = createTestServerScope({
      serverId: 'origin',
      viewer: {
        id: 'user-1',
        login: 'alice',
        displayName: 'Alice',
        avatarUrl: null,
        bio: null,
        viewerCanDeleteAccount: true,
        lastLoginChange: null
      }
    });
    mocks.toastSuccess.mockReset();
    mocks.updateProfile.mockReset();
    mocks.updateProfile.mockImplementation((_userId, input) =>
      Promise.resolve({
        id: 'user-1',
        displayName: input.displayName ?? server.currentUser.user!.displayName,
        login: input.login ?? server.currentUser.user!.login,
        avatarUrl: server.currentUser.user!.avatarUrl,
        bio: input.bio ?? server.currentUser.user!.bio
      })
    );
    mocks.uploadAvatar.mockReset();
    mocks.uploadAvatar.mockResolvedValue({
      id: 'user-1',
      displayName: 'Alice',
      login: 'alice',
      avatarUrl: avatarDataUrl
    });
    mocks.deleteAvatar.mockReset();
  });

  it('renders the current profile and keeps Save disabled until a field changes', async () => {
    const { container } = await render(ProfilePage);
    await settle();

    const displayNameInput = q(
      container,
      'input[placeholder="Enter your display name"]'
    ) as HTMLInputElement;
    const usernameInput = q(container, '[data-testid="settings-username"]') as HTMLInputElement;
    const saveButton = q(container, 'button[type="submit"]') as HTMLButtonElement;
    const uploadButton = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (button) => button.textContent?.includes('Upload avatar')
    );

    expect(container.querySelectorAll('.panel-shell')).toHaveLength(2);
    await expect.element(displayNameInput).toHaveValue('Alice');
    await expect.element(usernameInput).toHaveValue('alice');
    await expect.element(saveButton).toBeDisabled();
    expect(uploadButton).toHaveClass('btn-action');
  });

  it.each(['markdown', 'visual'] as const)(
    'submits a display name with the %s bio editor',
    async (editorKind) => {
      userPreferences.composerEditor = editorKind;
      const { container } = await render(ProfilePage);
      await settle();
      await expect.poll(() => q(container, '[data-testid="settings-bio"]')).not.toBeNull();

      const displayNameInput = q(
        container,
        'input[placeholder="Enter your display name"]'
      ) as HTMLInputElement;
      setInputValue(displayNameInput, '  [DEV] 🕹️ Ada  Lovelace  ');

      const saveButton = q(container, 'button[type="submit"]') as HTMLButtonElement;
      await expect.element(saveButton).toBeEnabled();
      saveButton.click();

      await vi.waitFor(() => {
        expect(mocks.updateProfile).toHaveBeenCalledWith('user-1', {
          displayName: '[DEV] 🕹️ Ada  Lovelace',
          login: undefined,
          bio: undefined
        });
      });
      await vi.waitFor(() =>
        expect(mocks.toastSuccess).toHaveBeenCalledWith('Profile updated successfully')
      );
      await expect.element(displayNameInput).toHaveValue('[DEV] 🕹️ Ada  Lovelace');
    }
  );

  it('sends a trimmed sparse bio update', async () => {
    const { container } = await render(ProfilePage);
    await settle();

    const bioInput = await pasteBio(container, '  I build analytical engines.  ');
    (q(container, 'button[type="submit"]') as HTMLButtonElement).click();

    await vi.waitFor(() => {
      expect(mocks.updateProfile).toHaveBeenCalledWith('user-1', {
        displayName: undefined,
        login: undefined,
        bio: 'I build analytical engines.'
      });
    });
    await expect.element(bioInput).toMatchTextContent('I build analytical engines.');
  });

  it('uses the preferred visual editor and saves Markdown', async () => {
    userPreferences.composerEditor = 'visual';
    const { container } = await render(ProfilePage);
    await settle();
    await expect.poll(() => q(container, '[data-testid="settings-bio"]')).not.toBeNull();
    const bold = q(container, 'button[aria-label="Bold"]') as HTMLButtonElement;
    // Editor DOM can mount before onReady enables its formatting controls.
    await expect.element(bold).toBeEnabled();
    bold.click();
    const input = await pasteBio(container, 'Visual bio');
    expect(input.classList.contains('tiptap')).toBe(true);
    (q(container, 'button[type="submit"]') as HTMLButtonElement).click();
    await vi.waitFor(() => {
      expect(mocks.updateProfile).toHaveBeenCalledWith('user-1', {
        displayName: undefined,
        login: undefined,
        bio: '**Visual bio**'
      });
    });
  });

  it('preserves an unsaved bio when the preferred editor changes', async () => {
    const { container } = await render(ProfilePage);
    await settle();
    await pasteBio(container, '**Keep this draft**');
    userPreferences.composerEditor = 'visual';
    await expect
      .poll(() => q(container, '[data-testid="settings-bio"].tiptap strong')?.textContent)
      .toBe('Keep this draft');
    userPreferences.composerEditor = 'markdown';
    await expect
      .poll(() => q(container, '[data-testid="settings-bio"].cm-content')?.textContent)
      .toBe('**Keep this draft**');
    (q(container, 'button[type="submit"]') as HTMLButtonElement).click();
    await vi.waitFor(() => {
      expect(mocks.updateProfile).toHaveBeenCalledWith('user-1', {
        displayName: undefined,
        login: undefined,
        bio: '**Keep this draft**'
      });
    });
  });

  it('rejects bio Markdown over the character limit without discarding the draft', async () => {
    const { container } = await render(ProfilePage);
    await settle();
    const input = await pasteBio(container, 'a'.repeat(1001));
    (q(container, 'button[type="submit"]') as HTMLButtonElement).click();
    await expect.element(input).toMatchTextContent('a'.repeat(1001));
    expect(mocks.updateProfile).not.toHaveBeenCalled();
  });

  it('keeps the bio draft when saving fails', async () => {
    mocks.updateProfile.mockRejectedValue(new Error('Profile changed; reload and try again.'));
    const { container } = await render(ProfilePage);
    await settle();

    const bioInput = await pasteBio(container, 'Unsaved profile draft');
    (q(container, 'button[type="submit"]') as HTMLButtonElement).click();

    await expect
      .element(q(container, 'form'))
      .toMatchTextContent('Profile changed; reload and try again.');
    await expect.element(bioInput).toMatchTextContent('Unsaved profile draft');
  });

  it('shows client validation errors without calling the profile mutation', async () => {
    const { container } = await render(ProfilePage);
    await settle();

    const displayNameInput = q(
      container,
      'input[placeholder="Enter your display name"]'
    ) as HTMLInputElement;
    setInputValue(displayNameInput, 'John\u200BDoe');

    (q(container, 'button[type="submit"]') as HTMLButtonElement).click();

    await expect.element(q(container, 'form')).toMatchTextContent('Invalid display name');
    expect(mocks.updateProfile).not.toHaveBeenCalled();
  });

  it('confirms a username change before updating the profile', async () => {
    const { container } = await render(ProfilePage);
    await settle();

    const usernameInput = q(container, '[data-testid="settings-username"]') as HTMLInputElement;
    setInputValue(usernameInput, 'alice2');
    setInputValue(
      q(container, 'input[placeholder="Enter your display name"]') as HTMLInputElement,
      '  Updated Alice  '
    );
    await pasteBio(container, 'Updated bio');
    (q(container, 'button[type="submit"]') as HTMLButtonElement).click();

    await vi.waitFor(() => {
      expect(container.textContent).toContain(
        'Are you sure you want to change your username to @alice2?'
      );
    });
    expect(mocks.updateProfile).not.toHaveBeenCalled();

    const confirmButton = Array.from(
      container.querySelectorAll<HTMLButtonElement>('dialog button')
    ).find((button) => button.textContent?.includes('Change username'));
    expect(confirmButton).toBeDefined();
    confirmButton?.click();

    await vi.waitFor(() => {
      expect(mocks.updateProfile).toHaveBeenCalledWith('user-1', {
        displayName: 'Updated Alice',
        login: 'alice2',
        bio: 'Updated bio'
      });
    });
  });

  it('rebuilds confirmation after cancellation and requires confirmation again after failure', async () => {
    const { container } = await render(ProfilePage);
    await settle();
    const username = q(container, '[data-testid="settings-username"]') as HTMLInputElement;
    const displayName = q(
      container,
      'input[placeholder="Enter your display name"]'
    ) as HTMLInputElement;
    const save = q(container, 'button[type="submit"]') as HTMLButtonElement;
    setInputValue(username, 'alice2');
    setInputValue(displayName, 'Canceled name');
    save.click();
    await settle();
    await expect.element(q(container, 'dialog')).toMatchTextContent('@alice2');
    [...container.querySelectorAll<HTMLButtonElement>('dialog button')]
      .find((button) => button.textContent?.trim() === 'Cancel')!
      .click();
    await expect.element(username).toHaveValue('alice2');
    expect(mocks.updateProfile).not.toHaveBeenCalled();

    setInputValue(username, 'alice3');
    setInputValue(displayName, 'Alice');
    mocks.updateProfile.mockRejectedValueOnce(new Error('Offline'));
    save.click();
    await settle();
    await expect.element(q(container, 'dialog')).toMatchTextContent('@alice3');
    (q(container, 'dialog button[type="submit"]') as HTMLButtonElement).click();
    await expect.element(q(container, 'form')).toMatchTextContent('Offline');
    expect(mocks.updateProfile).toHaveBeenCalledExactlyOnceWith('user-1', { login: 'alice3' });
    await expect.element(username).toHaveValue('alice3');

    save.click();
    await settle();
    await expect.element(q(container, 'dialog')).toMatchTextContent('@alice3');
    expect(mocks.updateProfile).toHaveBeenCalledOnce();
    (q(container, 'dialog button[type="submit"]') as HTMLButtonElement).click();
    await vi.waitFor(() => expect(mocks.updateProfile).toHaveBeenCalledTimes(2));
    await expect.element(save).toBeDisabled();
    expect(container.querySelector('dialog[open]')).toBeNull();
  });

  it('locks the username after a confirmed change starts the cooldown', async () => {
    const { container } = await render(ProfilePage);
    await settle();
    const username = q(container, '[data-testid="settings-username"]') as HTMLInputElement;
    setInputValue(username, 'alice2');
    (q(container, 'button[type="submit"]') as HTMLButtonElement).click();
    await vi.waitFor(() => expect(q(container, 'dialog')).not.toBeNull());
    await expect.element(q(container, 'dialog')).toMatchTextContent('@alice2');
    (q(container, 'dialog button[type="submit"]') as HTMLButtonElement).click();
    await expect
      .element(q(container, 'form'))
      .toMatchTextContent('You can change your username again in');
    await expect.element(username).toBeDisabled();
    await expect.element(username).toHaveValue('alice2');
  });

  it('discards edits and warns before leaving only while there are edits', async () => {
    const { container } = await render(ProfilePage);
    await settle();
    const displayName = q(container, '[data-testid="settings-display-name"]') as HTMLInputElement;
    const discard = [...container.querySelectorAll('button')].find(
      (button) => button.textContent?.trim() === 'Discard changes'
    )!;
    const navigate = mocks.beforeNavigate.mock.calls.at(-1)![0];
    const cancel = vi.fn();
    await expect.element(discard).toBeDisabled();
    setInputValue(displayName, 'Draft');
    navigate({ type: 'leave', cancel });
    expect(cancel).toHaveBeenCalledOnce();

    discard.click();
    flushSync();
    expect(displayName.value).toBe('Alice');
    navigate({ type: 'leave', cancel });
    expect(cancel).toHaveBeenCalledOnce();
    expect(mocks.updateProfile).not.toHaveBeenCalled();
  });

  it('keeps an edit and does not send back another field that changed elsewhere', async () => {
    const { container } = await render(ProfilePage);
    await settle();
    const displayName = q(container, '[data-testid="settings-display-name"]') as HTMLInputElement;
    setInputValue(displayName, 'Draft');
    server.currentUser.update('user-1', () => ({ login: 'alice9' }));
    flushSync();
    expect(displayName.value).toBe('Draft');
    await expect.element(q(container, '[data-testid="settings-username"]')).toHaveValue('alice9');
    (q(container, 'button[type="submit"]') as HTMLButtonElement).click();
    await vi.waitFor(() =>
      expect(mocks.updateProfile).toHaveBeenCalledExactlyOnceWith('user-1', {
        displayName: 'Draft'
      })
    );
  });

  it('keeps the username cooldown for a regular user', async () => {
    server.currentUser.user!.lastLoginChange = new Date().toISOString();
    const { container } = await render(ProfilePage);
    await settle();

    const usernameInput = q(container, '[data-testid="settings-username"]') as HTMLInputElement;
    await expect.element(usernameInput).toBeDisabled();
    await expect
      .element(q(container, 'form'))
      .toMatchTextContent('You can change your username again in');
  });

  it('enables an allowed username when its timestamp passes without refetching', async () => {
    const load = vi.spyOn(server.currentUser, 'load');
    server.currentUser.user!.actions = {
      changeUsername: {
        state: UsernameChangeState.ALLOWED,
        availableAt: new Date(Date.now() + 2000).toISOString()
      }
    };
    const { container } = await render(ProfilePage);
    await expect.element(q(container, '[data-testid="settings-username"]')).toBeDisabled();
    await expect.element(q(container, '[data-testid="settings-username"]')).toBeEnabled();
    expect(load).not.toHaveBeenCalled();
  });

  it.each([
    UsernameChangeState.PROVIDER_MANAGED,
    UsernameChangeState.UNSPECIFIED,
    99 as UsernameChangeState
  ])('does not enable policy state %s after its timestamp passes', async (state) => {
    server.currentUser.user!.actions = {
      changeUsername: { state, availableAt: '2020-01-01T00:00:00Z' }
    };
    const { container } = await render(ProfilePage);
    await expect.element(q(container, '[data-testid="settings-username"]')).toBeDisabled();
  });

  it('disables managed usernames even for account managers', async () => {
    server.currentUser.user!.actions = {
      changeUsername: { state: UsernameChangeState.PROVIDER_MANAGED }
    };
    server.permissions.canAdminManageAccounts = true;
    const { container } = await render(ProfilePage);
    await settle();
    await expect.element(q(container, '[data-testid="settings-username"]')).toBeDisabled();
    await expect
      .element(q(container, 'form'))
      .toMatchTextContent(
        'Your username is managed by your sign-in provider and cannot be edited here.'
      );
    expect(mocks.updateProfile).not.toHaveBeenCalled();
  });

  it('disables a provider-managed display name', async () => {
    server.currentUser.user!.actions = {
      changeDisplayName: DisplayNameChangeAvailability.PROVIDER_MANAGED
    };
    const { container } = await render(ProfilePage);
    await settle();
    await expect.element(q(container, '[data-testid="settings-display-name"]')).toBeDisabled();
    await expect.element(q(container, '[data-testid="settings-username"]')).toBeEnabled();
    await expect
      .element(q(container, 'form'))
      .toMatchTextContent(
        'Your display name is managed by your sign-in provider and cannot be edited here.'
      );
  });

  it('drops a display-name draft when the provider starts to manage the name', async () => {
    const { ConnectError, Code } = await import('@connectrpc/connect');
    mocks.updateProfile.mockRejectedValueOnce(
      new ConnectError('display name is managed by a sign-in provider', Code.FailedPrecondition)
    );
    vi.spyOn(server.currentUser, 'load').mockImplementation(async () => {
      server.currentUser.update('user-1', () => ({
        displayName: 'Provider Name',
        actions: { changeDisplayName: DisplayNameChangeAvailability.PROVIDER_MANAGED }
      }));
    });
    const { container } = await render(ProfilePage);
    await settle();

    const displayNameInput = q(
      container,
      '[data-testid="settings-display-name"]'
    ) as HTMLInputElement;
    setInputValue(displayNameInput, 'My draft');
    (q(container, 'button[type="submit"]') as HTMLButtonElement).click();

    await expect.element(displayNameInput).toBeDisabled();
    await expect.element(displayNameInput).toHaveValue('Provider Name');

    // Other fields still save, without the rejected display name.
    const usernameInput = q(container, '[data-testid="settings-username"]') as HTMLInputElement;
    setInputValue(usernameInput, 'alice2');
    (q(container, 'button[type="submit"]') as HTMLButtonElement).click();
    await vi.waitFor(() => {
      expect(container.textContent).toContain('Are you sure you want to change your username');
    });
  });

  it('allows display-name edits when an older server omits the decision', async () => {
    server.currentUser.user!.actions = {};
    const { container } = await render(ProfilePage);
    await settle();
    await expect.element(q(container, '[data-testid="settings-display-name"]')).toBeEnabled();
  });

  it('lets an account manager bypass their own username cooldown', async () => {
    const lastLoginChange = new Date().toISOString();
    server.currentUser.user!.lastLoginChange = lastLoginChange;
    server.permissions.canAdminManageAccounts = true;
    const { container } = await render(ProfilePage);
    await settle();

    const usernameInput = q(container, '[data-testid="settings-username"]') as HTMLInputElement;
    await expect.element(usernameInput).toBeEnabled();
    expect(container.textContent).not.toContain('You can change your username again in');

    setInputValue(usernameInput, 'alice2');
    (q(container, 'button[type="submit"]') as HTMLButtonElement).click();

    await vi.waitFor(() => {
      expect(container.textContent).toContain(
        'Are you sure you want to change your username to @alice2?'
      );
    });
    expect(container.textContent).not.toContain(
      'You can only change your username once every 30 days.'
    );

    const confirmButton = Array.from(
      container.querySelectorAll<HTMLButtonElement>('dialog button')
    ).find((button) => button.textContent?.includes('Change username'));
    expect(confirmButton).toBeDefined();
    confirmButton?.click();

    await vi.waitFor(() => {
      expect(mocks.updateProfile).toHaveBeenCalledWith('user-1', {
        displayName: undefined,
        login: 'alice2',
        bio: undefined
      });
    });
    expect(server.currentUser.user!.lastLoginChange).toBe(lastLoginChange);
  });

  it('uploads an avatar through the targeted user API', async () => {
    const { container } = await render(ProfilePage);
    await settle();

    const input = q(container, 'input[type="file"]') as HTMLInputElement;
    const file = new File([new Uint8Array([137, 80, 78, 71])], 'avatar.png', {
      type: 'image/png'
    });
    Object.defineProperty(input, 'files', {
      configurable: true,
      value: [file]
    });
    input.dispatchEvent(new Event('change', { bubbles: true }));

    await vi.waitFor(() => {
      expect(mocks.uploadAvatar).toHaveBeenCalledWith('user-1', file);
    });
    expect(server.currentUser.user?.avatarUrl).toBe(avatarDataUrl);
    await vi.waitFor(() => {
      const img = container.querySelector('img') as HTMLImageElement | null;
      expect(img?.src).toBe(avatarDataUrl);
    });
  });
});
