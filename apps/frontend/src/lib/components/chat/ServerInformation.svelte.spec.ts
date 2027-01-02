import '../../../app.css';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import {
  evaluateServerCompatibility,
  limitedServerFeatures
} from '@chatto/client/server/compatibility';
import categories from '$lib/featureCategories.json';
import ServerFeatureCatalog from './ServerFeatureCatalog.svelte';
import ServerInformation from './ServerInformation.svelte';
import { toast } from '$lib/ui/toast';

describe('ServerInformation', () => {
  afterEach(() => vi.restoreAllMocks());
  beforeEach(async () => {
    await loadLocaleMessages('en-GB');
    setReactiveLocale('en-GB');
  });
  function show(version: string) {
    return render(ServerInformation, {
      name: 'Example community',
      host: 'chat.example.test:8443',
      version,
      compatibility: evaluateServerCompatibility({ serverVersion: version }),
      features: limitedServerFeatures(version)
    });
  }
  it('copies the hostname with its non-default port', async () => {
    const writeText = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue();
    const success = vi.spyOn(toast, 'success').mockReturnValue('toast-id');
    const screen = await show('0.5.0-beta.16');
    await screen.getByRole('button', { name: 'Copy server hostname' }).click();
    expect(writeText).toHaveBeenCalledWith('chat.example.test:8443');
    expect(success).toHaveBeenCalled();
  });
  it('shows the server profile and renders welcome text as Markdown', async () => {
    const screen = await render(ServerInformation, {
      name: 'Makers community',
      host: 'chat.example.test',
      version: '0.5.0-beta.16',
      compatibility: { status: 'supported', reason: 'version-confirmed' },
      features: [],
      iconUrl: '/icons/icon-192.png',
      bannerUrl: '/icons/icon-512.png',
      description: 'Share your projects.',
      welcomeMessage: 'Welcome, **makers**!'
    });
    await expect
      .element(screen.getByRole('heading', { name: 'Makers community', level: 2 }))
      .toBeVisible();
    await expect.element(screen.getByText('Share your projects.')).toBeVisible();
    await vi.waitFor(() => {
      expect(screen.container.querySelector('strong')?.textContent).toBe('makers');
    });
    expect(screen.container.querySelectorAll('img')).toHaveLength(2);
  });
  it('explains clipboard failures', async () => {
    vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(new Error('denied'));
    const error = vi.spyOn(toast, 'error').mockReturnValue('toast-id');
    const screen = await show('0.5.0-beta.16');
    await screen.getByRole('button', { name: 'Copy server hostname' }).click();
    expect(error).toHaveBeenCalled();
  });
  it('shows one upgrade recommendation and a linkable feature explanation', async () => {
    const screen = await show('0.5.0-beta.11');
    await expect.element(screen.getByText('Version 0.5.0-beta.11')).toBeVisible();
    await expect.element(screen.getByText('Requires 0.5.0-beta.16 or newer')).toBeVisible();
    expect(screen.container.querySelector('#threadViews')).not.toBeNull();
    expect(screen.container.querySelector('#independentSlowMode')).not.toBeNull();
    await expect.element(screen.getByText('Requires 0.5.0-beta.18 or newer')).toBeVisible();
    await expect.element(screen.getByText('Background jobs are unavailable')).toBeVisible();
    expect(screen.container.querySelector('#backgroundJobs')).not.toBeNull();
    // Background jobs and privileged mode need the same release, so they share one heading.
    const heading = screen.getByRole('heading', { name: 'Requires 0.6.0-beta.0 or newer' });
    await expect.element(heading).toBeVisible();
    const group = heading.element().closest('section');
    expect(group?.querySelector('#shieldRoleSelection')).not.toBeNull();
    expect(group?.querySelector('#backgroundJobs')).not.toBeNull();
    expect(group?.querySelectorAll('li')).toHaveLength(2);
    expect(screen.container.textContent?.match(/ask the server administrator/g)).toHaveLength(1);
  });
  it('explains the personal status limitation on a 0.6 server', async () => {
    const screen = await show('0.6.1');
    await expect.element(screen.getByRole('heading', { name: 'Personal status' })).toBeVisible();
    expect(
      screen.container.querySelector('#customStatus')?.closest('section')?.textContent
    ).toContain('Requires 0.7.0-beta.0 or newer');
    await expect
      .element(
        screen.getByText('This app cannot display or save personal statuses on this server.')
      )
      .toBeVisible();
  });
  it('shows a supported state without upgrade advice', async () => {
    const screen = await show('0.7.0-beta.0');
    await expect.element(screen.getByText('No known compatibility issues')).toBeVisible();
    expect(screen.container.querySelector('#threadViews')).toBeNull();
  });
  it('does not treat an unknown version as supported', async () => {
    const screen = await show('dev');
    await expect
      .element(screen.getByText('This app cannot determine compatibility from the server version.'))
      .toBeVisible();
    expect(screen.container.textContent).not.toContain('No known compatibility issues');
  });

  it('withholds the success notice when the catalog fails and offers retry', async () => {
    const retry = vi.fn();
    const screen = await render(ServerInformation, {
      name: 'Example',
      host: 'chat.example.test',
      version: '0.7.0',
      compatibility: evaluateServerCompatibility({ serverVersion: '0.7.0' }),
      features: [],
      frontendFeaturesError: 'Catalog unavailable',
      onRetryFrontendFeatures: retry
    });
    await expect.element(screen.getByText('Catalog unavailable')).toBeVisible();
    expect(screen.container.textContent).not.toContain('No known compatibility issues');
    await screen.getByRole('button', { name: 'Try again' }).click();
    expect(retry).toHaveBeenCalledOnce();
  });

  it('shows unknown future features as plain text and clears guidance after an app update', async () => {
    const props = {
      name: 'Example community',
      host: 'chat.example.test',
      version: '0.7.0',
      compatibility: evaluateServerCompatibility({ serverVersion: '0.7.0' }),
      features: [],
      frontendVersion: '0.5.0',
      frontendFeatures: [
        {
          id: 'future-feature',
          name: '<img src=x onerror=alert(1)>',
          description: '<script>alert(1)</script>',
          introducedVersion: '0.6.0'
        }
      ]
    };
    const screen = await render(ServerInformation, props);
    await expect
      .element(screen.getByText('Your app does not support all features on this server'))
      .toBeVisible();
    await expect.element(screen.getByText('Requires app version 0.6.0 or newer')).toBeVisible();
    const report = screen.container.querySelector('[data-testid="feature-limitations"]');
    await expect
      .element(screen.getByRole('heading', { name: 'Affected features (1)' }))
      .toBeVisible();
    expect(report?.textContent).toContain('<img src=x onerror=alert(1)>');
    expect(report?.textContent).toContain('<script>alert(1)</script>');
    expect(report?.querySelector('img, script')).toBeNull();
    expect(screen.container.textContent).not.toContain('No known compatibility issues');
    await screen.rerender({ ...props, frontendVersion: '0.6.0', frontendFeatures: [] });
    await expect.element(screen.getByText('No known compatibility issues')).toBeVisible();
    expect(screen.container.querySelector('[data-testid="feature-limitations"]')).toBeNull();
  });

  it('uses one feature list for both directions and hides it while loading or unreachable', async () => {
    const props = {
      name: 'Example',
      host: 'chat.example.test',
      version: '0.5.0-beta.11',
      compatibility: evaluateServerCompatibility({ serverVersion: '0.5.0-beta.11' }),
      features: limitedServerFeatures('0.5.0-beta.11'),
      frontendVersion: '0.5.0',
      frontendFeatures: [
        {
          id: 'future',
          name: 'Future feature',
          description: 'New functionality.',
          introducedVersion: '0.6.0'
        }
      ]
    };
    const screen = await render(ServerInformation, props);
    await expect
      .element(screen.getByRole('heading', { name: 'Affected features (6)' }))
      .toBeVisible();
    const report = screen.container.querySelector('[data-testid="feature-limitations"]');
    expect(report?.querySelectorAll('li')).toHaveLength(6);
    expect(report?.querySelector('#threadViews')).not.toBeNull();
    expect(report?.querySelector('#frontend-future')).not.toBeNull();
    await screen.rerender({ ...props, loading: true });
    expect(screen.container.querySelector('[data-testid="feature-limitations"]')).toBeNull();
    await screen.rerender({
      ...props,
      loading: false,
      compatibility: { status: 'unreachable', reason: 'unreachable' }
    });
    expect(screen.container.querySelector('[data-testid="feature-limitations"]')).toBeNull();
    expect(screen.container.textContent).not.toContain('Your app does not support');
  });
  it('groups capabilities with their product and searches the whole group', async () => {
    const screen = await render(ServerInformation, {
      name: 'Example',
      host: 'chat.example.test',
      version: '1.0.0',
      compatibility: { status: 'supported', reason: 'version-confirmed' },
      features: [],
      catalog: [
        {
          id: 'private',
          productId: 'rooms',
          name: 'Private rooms',
          description: 'Invite only',
          introducedVersion: '1.0.0',
          maturity: 'stable'
        },
        { id: 'legacy', name: 'Legacy entry', description: 'No maturity', introducedVersion: '' },
        {
          id: 'rooms',
          clientOnly: false,
          productId: 'rooms',
          name: 'Rooms',
          description: 'Create rooms',
          introducedVersion: '',
          maturity: 'stable'
        },
        {
          id: 'quickSwitcher',
          productId: 'quickSwitcher',
          name: 'Quick switcher',
          description: 'Jump to a room, conversation or server.',
          introducedVersion: '',
          clientOnly: true,
          maturity: 'stable'
        },
        {
          id: 'customEmoji',
          productId: 'customEmoji',
          name: 'Emoji',
          description: 'Upload icons',
          introducedVersion: '0.7.0-beta.0',
          maturity: 'beta'
        }
      ]
    });
    const room = screen
      .getByRole('heading', { name: 'Rooms', exact: true })
      .element()
      .closest('li');
    const clientOnly = screen.getByText('Client only', { exact: true });
    await expect.element(clientOnly).toBeVisible();
    const marked = clientOnly.element().closest('li');
    expect(marked?.textContent).toContain('Quick switcher');
    expect(marked?.textContent).toContain('Apps');
    expect(marked?.textContent).toContain('Stable');
    const disclosure = screen.getByText('1 capability', { exact: true });
    await expect.element(screen.getByText('Private rooms')).not.toBeVisible();
    await disclosure.click();
    await expect.element(screen.getByText('Private rooms')).toBeVisible();
    const child = screen.getByText('Private rooms').element().closest('li');
    expect(child?.textContent).toContain('Since version 1.0.0');
    expect(room?.textContent?.match(/Since version/g)).toHaveLength(1);
    expect(marked?.textContent).not.toContain('Since version');
    expect(screen.getByText('Upload icons').element().closest('li')?.textContent).toContain(
      'Since version 0.7.0-beta.0'
    );
    await disclosure.click();
    await expect.element(screen.getByText('Private rooms')).not.toBeVisible();
    expect(room?.textContent).toContain('Administration');
    expect(room?.textContent?.match(/Stable/g)).toHaveLength(1);
    expect(screen.getByText('Upload icons').element().closest('li')?.textContent).toContain('Beta');
    expect(screen.getByText('Legacy entry').element().closest('li')?.textContent?.trim()).toMatch(
      /^Legacy entry\s+No maturity$/
    );
    const input = screen.getByRole('textbox', { name: 'Search features' });
    const maturity = screen.getByRole('combobox', { name: 'Maturity' });
    const beta = screen.getByRole('listitem').getByRole('button', { name: 'Beta' });
    await beta.click();
    await expect.element(maturity).toHaveValue('beta');
    await expect.element(beta).toHaveAttribute('aria-pressed', 'true');
    await expect.element(clientOnly).not.toBeInTheDocument();
    await expect.element(screen.getByText('Legacy entry')).not.toBeInTheDocument();
    await beta.click();
    await expect.element(maturity).toHaveValue('all');
    await expect.element(beta).toHaveAttribute('aria-pressed', 'false');
    await maturity.selectOptions('stable');
    await expect.element(clientOnly).toBeVisible();
    await expect.element(screen.getByText('Legacy entry')).not.toBeInTheDocument();
    await expect.element(screen.getByText('Upload icons')).not.toBeInTheDocument();
    const hide = screen.getByText('Hide client-only features');
    await hide.click();
    await expect.element(screen.getByText('Quick switcher')).not.toBeInTheDocument();
    const category = screen.getByRole('combobox', { name: 'Category' });
    const options = (category.element() as HTMLSelectElement).options;
    expect(new Set(Array.from(options, (option) => option.value))).toEqual(
      new Set(['all', ...Object.values(categories)])
    );
    const administration = screen
      .getByRole('listitem')
      .getByRole('button', { name: 'Administration' });
    await administration.click();
    await expect.element(category).toHaveValue('Administration');
    await expect.element(administration).toHaveAttribute('aria-pressed', 'true');
    await expect.element(maturity).toHaveValue('stable');
    await expect.element(clientOnly).not.toBeInTheDocument();
    await input.fill('INVITE');
    await administration.click();
    await expect.element(category).toHaveValue('all');
    await expect.element(input).toHaveValue('INVITE');
    await category.selectOptions('Administration');
    await expect.element(administration).toHaveAttribute('aria-pressed', 'true');
    await expect.element(screen.getByText('Private rooms')).toBeVisible();
    await expect.element(screen.getByText('Create rooms')).toBeVisible();
    await expect.element(screen.getByText('Quick switcher')).not.toBeInTheDocument();
    await category.selectOptions('Messaging');
    await expect.element(screen.getByText('No results')).toBeVisible();
    await category.selectOptions('Administration');
    await expect.element(screen.getByText('Private rooms')).toBeVisible();
    await maturity.selectOptions('beta');
    await expect.element(screen.getByText('No results')).toBeVisible();
    await input.fill('');
    await expect.element(screen.getByText('No results')).toBeVisible();
    await category.selectOptions('Messaging');
    await expect.element(screen.getByText('Upload icons')).toBeVisible();
    await expect.element(beta).toHaveAttribute('aria-pressed', 'true');
    await beta.click();
    await expect.element(category).toHaveValue('Messaging');
    await expect.element(screen.getByText('Legacy entry')).not.toBeInTheDocument();
    await category.selectOptions('all');
    await expect.element(screen.getByText('Legacy entry')).toBeVisible();
    await expect.element(clientOnly).not.toBeInTheDocument();
    await hide.click();
    await expect.element(clientOnly).toBeVisible();
    await input.fill('nothing matches');
    await expect.element(screen.getByText('No results')).toBeVisible();
  });
  it('keeps the focused category visible when taller cards return', async () => {
    const entries = ['authentication', 'rooms', 'calls', 'customEmoji', 'quickSwitcher'].map(
      (id, index) => ({
        id,
        productId: id,
        name: String(index),
        description: 'Some details about the feature. '.repeat(index + 1),
        introducedVersion: ''
      })
    );
    const screen = await render(ServerFeatureCatalog, { entries });
    const pane = screen.container;
    pane.style.cssText = 'height: 20rem; width: 20rem; overflow: auto; overflow-anchor: none';
    await screen.getByRole('combobox', { name: 'Category' }).selectOptions('Apps');
    const button = screen.getByRole('listitem').getByRole('button', { name: 'Apps' });
    await button.click();
    await vi.waitFor(() => {
      const cards = pane.querySelectorAll('li:has(> h3)[style*="span"]');
      expect(cards).toHaveLength(entries.length);
      const bounds = button.element().getBoundingClientRect();
      expect(bounds.top).toBeGreaterThanOrEqual(pane.getBoundingClientRect().top);
      expect(bounds.bottom).toBeLessThanOrEqual(pane.getBoundingClientRect().bottom);
    });
  });
  it('packs cards below the shorter neighbour when details open and close', async () => {
    const entries = ['Alpha', 'Bravo', 'Charlie'].map((name) => ({
      id: name,
      productId: name,
      name,
      description: 'Short description',
      introducedVersion: ''
    }));
    const screen = await render(ServerFeatureCatalog, {
      entries: [
        ...entries,
        {
          id: 'extra',
          productId: 'Alpha',
          name: 'Extra',
          description: 'More details',
          introducedVersion: ''
        }
      ]
    });
    const [first, second, third] = Array.from(screen.container.querySelectorAll('li:has(> h3)'));
    const grid = first.parentElement!;
    grid.style.width = '38rem';
    const bounds = (el: Element) => el.getBoundingClientRect();
    const toggle = screen.getByText('1 capability', { exact: true });
    await toggle.click();
    await vi.waitFor(() => {
      expect(bounds(third).left).toBe(bounds(second).left);
      expect(bounds(third).top).toBeGreaterThan(bounds(second).bottom);
      expect(bounds(third).top).toBeLessThan(bounds(first).bottom);
    });
    grid.style.width = '18rem';
    await vi.waitFor(() => expect(bounds(second).top).toBeGreaterThan(bounds(first).bottom));
    const previous = bounds(second).top;
    await toggle.click();
    await vi.waitFor(() => {
      expect(bounds(second).top).toBeLessThan(previous);
      expect(bounds(second).top).toBeGreaterThan(bounds(first).bottom);
    });
  });
  it('keeps legacy upgrade advice without presenting it as a product catalog', async () => {
    const catalog = [
      {
        id: 'legacy',
        name: 'Older discovery',
        description: 'Upgrade required',
        introducedVersion: '1.0.0'
      }
    ];
    const screen = await render(ServerInformation, {
      name: 'Example',
      host: 'chat.example.test',
      version: '1.0.0',
      compatibility: { status: 'supported', reason: 'version-confirmed' },
      features: [],
      catalog,
      frontendFeatures: catalog,
      frontendVersion: '0.7.0'
    });
    expect(screen.container.querySelector('#frontend-legacy')).not.toBeNull();
    expect(screen.container.querySelector('input')).toBeNull();
  });
});
