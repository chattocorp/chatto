import '../app.css';
import { beforeAll } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';

// Standalone management components do not run the route catalog loader.
beforeAll(() => loadLocaleMessages('en-GB'));

import { beforeEach, describe, expect, it, vi } from 'vitest';
import { flushSync } from 'svelte';
import { render } from 'vitest-browser-svelte';
import { adminQueryKeys } from '$lib/query/admin';
import { removeRegisteredAdminQueries } from '$lib/query/cacheRegistry';
import { queryClient } from '$lib/query/client';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';
import ServerSettings from './ServerSettings.svelte';

const { mocks } = vi.hoisted(() => ({
  mocks: {
    getAuthenticatedServerState: vi.fn(),
    updateServerConfig: vi.fn(),
    uploadServerLogo: vi.fn(),
    deleteServerLogo: vi.fn(),
    uploadServerBanner: vi.fn(),
    deleteServerBanner: vi.fn(),
    goto: vi.fn(),
    beforeNavigate: vi.fn()
  }
}));

vi.mock('$app/navigation', async (importOriginal) => ({
  ...(await importOriginal<typeof import('$app/navigation')>()),
  goto: mocks.goto,
  beforeNavigate: mocks.beforeNavigate
}));

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

vi.mock('@chatto/client/api/serverState', () => mocks);

let server: TestServerScope;

beforeEach(() => {
  queryClient.clear();
  vi.clearAllMocks();
  server = createTestServerScope({ serverId: 'origin' });
  mocks.getAuthenticatedServerState.mockResolvedValue({
    name: 'Example server',
    description: 'Original description',
    motd: '',
    welcomeMessage: '',
    logoUrl: null,
    bannerUrl: null,
    viewerCanManageServer: true
  });
  mocks.updateServerConfig.mockResolvedValue({
    name: 'Example server',
    description: 'Saved description',
    motd: '',
    welcomeMessage: ''
  });
  mocks.uploadServerLogo.mockResolvedValue({
    logoUrl: 'https://cdn.example.test/logo.webp'
  });
  mocks.deleteServerLogo.mockResolvedValue({ logoUrl: null });
  mocks.uploadServerBanner.mockResolvedValue({
    bannerUrl: 'https://cdn.example.test/banner.webp'
  });
  mocks.deleteServerBanner.mockResolvedValue({ bannerUrl: null });
});

async function renderSettings() {
  const result = render(ServerSettings);
  await vi.waitFor(() => {
    expect(result.container.querySelector('#description')).not.toBeNull();
  });
  return result;
}

function inputDescription(textarea: HTMLTextAreaElement, value: string) {
  textarea.select();
  textarea.setRangeText(value, textarea.selectionStart, textarea.selectionEnd, 'end');
  textarea.dispatchEvent(new Event('input', { bubbles: true }));
}

describe('ServerSettings', () => {
  it('passes query cancellation through to the snapshot API', async () => {
    await renderSettings();

    expect(mocks.getAuthenticatedServerState).toHaveBeenCalledWith(
      server.scope.connection.apiConfig,
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    );
  });

  it('revalidates a cached settings snapshot when the screen remounts', async () => {
    const first = await renderSettings();
    first.unmount();
    await renderSettings();

    expect(mocks.getAuthenticatedServerState).toHaveBeenCalledTimes(2);
  });

  it('limits the description to the server length limit', async () => {
    const { container } = await renderSettings();
    const maxLength = (selector: string) =>
      container.querySelector<HTMLInputElement | HTMLTextAreaElement>(selector)!.maxLength;

    expect(maxLength('#description')).toBe(500);
  });

  it('keeps the draft visible when the server rejects a save', async () => {
    mocks.updateServerConfig.mockRejectedValue(new Error('Server rejected the update'));
    const { container } = await renderSettings();
    const textarea = container.querySelector<HTMLTextAreaElement>('#description')!;

    inputDescription(textarea, 'Unsaved draft');
    container.querySelector<HTMLFormElement>('form')!.requestSubmit();

    await vi.waitFor(() => {
      expect(container.textContent).toContain('Server rejected the update');
    });
    expect(container.querySelector<HTMLTextAreaElement>('#description')?.value).toBe(
      'Unsaved draft'
    );
    expect(container.querySelector('form')).not.toBeNull();
  });

  it('discards edits and warns before leaving only while there are edits', async () => {
    const { container } = await renderSettings();
    const textarea = container.querySelector<HTMLTextAreaElement>('#description')!;
    const discard = [...container.querySelectorAll('button')].find(
      (button) => button.textContent?.trim() === 'Discard changes'
    )!;
    const navigate = mocks.beforeNavigate.mock.calls.at(-1)![0];
    const cancel = vi.fn();
    expect(discard.disabled).toBe(true);
    inputDescription(textarea, 'Unsaved draft');
    flushSync();
    navigate({ type: 'leave', cancel });
    expect(cancel).toHaveBeenCalledOnce();

    discard.click();
    flushSync();
    expect(textarea.value).toBe('Original description');
    expect(discard.disabled).toBe(true);
    navigate({ type: 'leave', cancel });
    expect(cancel).toHaveBeenCalledOnce();
    expect(mocks.updateServerConfig).not.toHaveBeenCalled();
  });

  it('replaces the exact cached snapshot after a successful save', async () => {
    const queryKey = adminQueryKeys.serverSettings(server.scope);
    const { container } = await renderSettings();
    inputDescription(
      container.querySelector<HTMLTextAreaElement>('#description')!,
      'Saved description'
    );
    container.querySelector<HTMLFormElement>('form')!.requestSubmit();

    await vi.waitFor(() =>
      expect(queryClient.getQueryData<{ description: string }>(queryKey)?.description).toBe(
        'Saved description'
      )
    );
    expect(queryClient.getQueryData<{ logoUrl: string | null }>(queryKey)?.logoUrl).toBeNull();
    expect(container.querySelector<HTMLButtonElement>('button[type="submit"]')?.disabled).toBe(
      true
    );
  });

  it('uses the recommended and destructive action tones within each panel', async () => {
    mocks.getAuthenticatedServerState.mockResolvedValue({
      name: 'Example server',
      description: 'Original description',
      motd: '',
      welcomeMessage: '',
      logoUrl: 'https://cdn.example.test/logo.webp',
      bannerUrl: 'https://cdn.example.test/banner.webp',
      viewerCanManageServer: true
    });
    const { container } = await renderSettings();
    const buttons = [...container.querySelectorAll<HTMLButtonElement>('button')];

    for (const label of ['Save changes', 'Change logo', 'Change banner']) {
      expect(buttons.find((button) => button.textContent?.includes(label))).toHaveClass(
        'btn-action'
      );
    }
    const removeButtons = buttons.filter((candidate) => candidate.textContent?.includes('Remove'));
    expect(removeButtons).toHaveLength(2);
    for (const button of removeButtons) {
      expect(button).toHaveClass('btn-danger-secondary');
    }
  });

  it('keeps the logo and banner controls inside a phone-width page', async () => {
    mocks.getAuthenticatedServerState.mockResolvedValue({
      name: 'Example server',
      description: '',
      motd: '',
      welcomeMessage: '',
      logoUrl: 'data:image/gif;base64,R0lGODlhAQABAAAAACwAAAAAAQABAAA=',
      bannerUrl: 'data:image/gif;base64,R0lGODlhAQABAAAAACwAAAAAAQABAAA=',
      viewerCanManageServer: true
    });
    const { container } = await renderSettings();
    container.style.width = '334px';

    // Without room for all controls, the preview must not shrink away.
    const logo = container.querySelector('img[src^="data:"]')!;
    expect(logo.getBoundingClientRect().width).toBe(96);
    for (const zone of ['logo', 'banner']) {
      const area = container.querySelector(`[data-testid="${zone}-drop-zone"]`)!;
      const buttons = area.querySelectorAll('button');
      expect(buttons).toHaveLength(2);
      for (const button of buttons) {
        expect(button.getBoundingClientRect().right).toBeLessThanOrEqual(
          area.getBoundingClientRect().right
        );
      }
    }
  });

  it('adopts a trimmed canonical description after saving', async () => {
    const { container } = await renderSettings();
    const textarea = container.querySelector<HTMLTextAreaElement>('#description')!;
    inputDescription(textarea, '  Saved description  ');
    container.querySelector<HTMLFormElement>('form')!.requestSubmit();

    await vi.waitFor(() => expect(textarea.value).toBe('Saved description'));
    expect(container.querySelector<HTMLButtonElement>('button[type="submit"]')?.disabled).toBe(
      true
    );
  });

  it.each(['logo', 'banner'] as const)('updates the cached %s after an upload', async (asset) => {
    const queryKey = adminQueryKeys.serverSettings(server.scope);
    const { container } = await renderSettings();
    const fileInput = container.querySelector<HTMLInputElement>(
      `[data-testid="${asset}-drop-zone"] input[type="file"]`
    )!;
    const transfer = new DataTransfer();
    const file = new File(['image'], `${asset}.png`, { type: 'image/png' });
    transfer.items.add(file);
    fileInput.files = transfer.files;
    fileInput.dispatchEvent(new Event('change', { bubbles: true }));

    const upload = asset === 'logo' ? mocks.uploadServerLogo : mocks.uploadServerBanner;
    await vi.waitFor(() =>
      expect(upload).toHaveBeenCalledExactlyOnceWith(server.scope.connection.apiConfig, file)
    );
    await vi.waitFor(() =>
      expect(queryClient.getQueryData(queryKey)).toMatchObject({
        [`${asset}Url`]: `https://cdn.example.test/${asset}.webp`
      })
    );
    await expect.element(fileInput).toHaveValue('');
  });

  it.each(['logo', 'banner'] as const)(
    'rejects invalid and oversized %s uploads',
    async (asset) => {
      const { container } = await renderSettings();
      const input = container.querySelector<HTMLInputElement>(
        `[data-testid="${asset}-drop-zone"] input[type="file"]`
      )!;
      for (const file of [
        new File(['text'], 'file.txt', { type: 'text/plain' }),
        new File([new Uint8Array(10 * 1024 * 1024 + 1)], 'large.png', { type: 'image/png' })
      ]) {
        const transfer = new DataTransfer();
        transfer.items.add(file);
        input.files = transfer.files;
        input.dispatchEvent(new Event('change', { bubbles: true }));
        flushSync();
      }
      expect(mocks.uploadServerLogo).not.toHaveBeenCalled();
      expect(mocks.uploadServerBanner).not.toHaveBeenCalled();
    }
  );

  it('adopts refreshed pristine fields without replacing a dirty draft', async () => {
    const { container } = await renderSettings();
    const textarea = container.querySelector<HTMLTextAreaElement>('#description')!;
    inputDescription(textarea, 'Unsaved draft');

    queryClient.setQueryData(adminQueryKeys.serverSettings(server.scope), {
      name: 'Renamed elsewhere',
      description: 'Remote description',
      motd: '',
      welcomeMessage: '',
      logoUrl: null,
      bannerUrl: null,
      viewerCanManageServer: true
    });
    flushSync();

    expect(container.querySelector<HTMLInputElement>('#name')?.value).toBe('Renamed elsewhere');
    expect(textarea.value).toBe('Unsaved draft');
  });

  it('follows refreshed settings again after an edit is reverted', async () => {
    const { container } = await renderSettings();
    const textarea = container.querySelector<HTMLTextAreaElement>('#description')!;
    inputDescription(textarea, 'Temporary edit');
    inputDescription(textarea, 'Original description');

    const queryKey = adminQueryKeys.serverSettings(server.scope);
    queryClient.setQueryData(queryKey, {
      ...queryClient.getQueryData<object>(queryKey),
      description: 'Remote description'
    });
    await expect.element(textarea).toHaveValue('Remote description');
    await expect
      .element(container.querySelector<HTMLButtonElement>('button[type="submit"]')!)
      .toBeDisabled();
  });

  it.each(['Newer draft', 'Original description'])(
    'keeps newer input "%s" when a pending save returns canonical values',
    async (newerDescription) => {
      const saved = {
        name: 'Canonical server name',
        description: 'Saved description',
        motd: '',
        welcomeMessage: ''
      };
      let resolveSave!: (profile: typeof saved) => void;
      mocks.updateServerConfig.mockReturnValue(new Promise((resolve) => (resolveSave = resolve)));
      const { container } = await renderSettings();
      const textarea = container.querySelector<HTMLTextAreaElement>('#description')!;
      inputDescription(textarea, 'Saved description');
      const saveButton = container.querySelector<HTMLButtonElement>('button[type="submit"]')!;
      container.querySelector<HTMLFormElement>('form')!.requestSubmit();
      await vi.waitFor(() => expect(mocks.updateServerConfig).toHaveBeenCalledOnce());
      // Simulate an input event already in flight when the form becomes disabled.
      inputDescription(textarea, newerDescription);
      resolveSave(saved);

      await expect
        .element(container.querySelector<HTMLInputElement>('#name')!)
        .toHaveValue(saved.name);
      await expect.element(textarea).toHaveValue(newerDescription);
      await expect.element(saveButton).toBeEnabled();
      mocks.updateServerConfig.mockResolvedValue({ ...saved, description: newerDescription });
      container.querySelector<HTMLFormElement>('form')!.requestSubmit();
      await vi.waitFor(() => expect(mocks.updateServerConfig).toHaveBeenCalledTimes(2));
      const queryKey = adminQueryKeys.serverSettings(server.scope);
      await vi.waitFor(() =>
        expect(queryClient.getQueryData<{ description: string }>(queryKey)?.description).toBe(
          newerDescription
        )
      );
      queryClient.setQueryData(queryKey, { ...saved, viewerCanManageServer: true });
      await expect.element(textarea).toHaveValue('Saved description');
      await expect.element(saveButton).toBeDisabled();
    }
  );

  it('does not restore settings after the admin cache is purged', async () => {
    let resolveSave!: (profile: {
      name: string;
      description: string;
      motd: string;
      welcomeMessage: string;
    }) => void;
    mocks.updateServerConfig.mockReturnValue(
      new Promise((resolve) => {
        resolveSave = resolve;
      })
    );
    const view = await renderSettings();
    const textarea = view.container.querySelector<HTMLTextAreaElement>('#description')!;
    inputDescription(textarea, 'Private draft');
    view.container.querySelector<HTMLFormElement>('form')!.requestSubmit();
    await vi.waitFor(() => expect(mocks.updateServerConfig).toHaveBeenCalledOnce());

    removeRegisteredAdminQueries('origin');
    view.unmount();
    resolveSave({
      name: 'Example server',
      description: 'Private draft',
      motd: '',
      welcomeMessage: ''
    });
    await Promise.resolve();

    expect(queryClient.getQueryData(adminQueryKeys.serverSettings(server.scope))).toBeUndefined();
  });

  it('does not allow an overlapping save after an admin cache reset', async () => {
    let resolveSave!: (profile: {
      name: string;
      description: string;
      motd: string;
      welcomeMessage: string;
    }) => void;
    mocks.updateServerConfig.mockReturnValue(
      new Promise((resolve) => {
        resolveSave = resolve;
      })
    );
    const view = await renderSettings();
    const textarea = view.container.querySelector<HTMLTextAreaElement>('#description')!;
    inputDescription(textarea, 'First save');
    view.container.querySelector<HTMLFormElement>('form')!.requestSubmit();
    await vi.waitFor(() => expect(mocks.updateServerConfig).toHaveBeenCalledOnce());

    removeRegisteredAdminQueries('origin');
    await vi.waitFor(() => expect(mocks.getAuthenticatedServerState).toHaveBeenCalledTimes(2));
    await vi.waitFor(() => expect(view.container.querySelector('form')).not.toBeNull());
    inputDescription(
      view.container.querySelector<HTMLTextAreaElement>('#description')!,
      'Second save'
    );
    view.container.querySelector<HTMLFormElement>('form')!.requestSubmit();

    expect(mocks.updateServerConfig).toHaveBeenCalledOnce();
    expect(view.container.querySelector<HTMLButtonElement>('button[type="submit"]')?.disabled).toBe(
      true
    );
    resolveSave({
      name: 'Example server',
      description: 'First save',
      motd: '',
      welcomeMessage: ''
    });
    await Promise.resolve();
    view.unmount();
  });

  it('ignores a denied response after its server scope is replaced', async () => {
    let resolveState!: (state: { viewerCanManageServer: boolean; name: string }) => void;
    mocks.getAuthenticatedServerState.mockReturnValue(
      new Promise((resolve) => {
        resolveState = resolve;
      })
    );

    render(ServerSettings);
    await vi.waitFor(() => expect(mocks.getAuthenticatedServerState).toHaveBeenCalledOnce());

    server.current = false;
    resolveState({ viewerCanManageServer: false, name: 'Old server' });
    await new Promise((resolve) => setTimeout(resolve, 0));

    expect(mocks.goto).not.toHaveBeenCalled();
  });
});
