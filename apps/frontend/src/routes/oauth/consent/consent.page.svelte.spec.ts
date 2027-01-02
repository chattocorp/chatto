import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import ConsentPage from './+page.svelte';

const mocks = vi.hoisted(() => ({
  csrfFetch: vi.fn()
}));

// Page titles are tested separately from this page's partial route/server fixtures.
vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Chatto' }));

vi.mock('@chatto/client/auth/csrf', () => ({ csrfFetch: mocks.csrfFetch }));

function consentResponse(overrides: Record<string, unknown> = {}) {
  return {
    requestId: 'shown-request',
    redirectUri: 'https://callback.example/oauth/callback',
    redirectOrigin: 'https://callback.example',
    clientId: 'https://client.example/oauth/metadata.json',
    clientName: 'Example Client',
    clientUri: 'https://client.example',
    resource: '',
    scopes: [],
    ...overrides
  };
}

describe('OAuth consent client identity', () => {
  beforeEach(() => {
    mocks.csrfFetch.mockReset();
  });

  it('shows the exact MCP room scope instead of broad message access', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(
        async () =>
          new Response(
            JSON.stringify(
              consentResponse({
                resource: 'https://chat.example/mcp',
                scopes: ['chatto:rooms:read']
              })
            ),
            { status: 200 }
          )
      )
    );

    const { getByText } = await render(ConsentPage);

    await expect
      .element(getByText('It can list the rooms that are available to you.'))
      .toBeVisible();
    await expect.element(getByText('It can join and leave rooms as you.')).not.toBeInTheDocument();
    await expect
      .element(getByText('It can read and send messages as you.'))
      .not.toBeInTheDocument();
    await expect
      .element(getByText('It can read messages in rooms you have joined.'))
      .not.toBeInTheDocument();
    await expect
      .element(
        getByText(
          'It can send messages, including direct messages, and edit or delete messages within your permissions. It can add and remove reactions as you.'
        )
      )
      .not.toBeInTheDocument();
    await expect.element(getByText('It can identify this server and your account.')).toBeVisible();
    await expect.element(getByText('It can read public user profiles.')).not.toBeInTheDocument();
  });

  it('shows every capability in the complete MCP grant', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(
        async () =>
          new Response(
            JSON.stringify(
              consentResponse({
                resource: 'https://chat.example/mcp',
                scopes: [
                  'chatto:messages:read',
                  'chatto:messages:write',
                  'chatto:rooms:read',
                  'chatto:rooms:write',
                  'chatto:profile:read'
                ]
              })
            ),
            { status: 200 }
          )
      )
    );

    const { getByText } = await render(ConsentPage);

    await expect
      .element(getByText('It can list the rooms that are available to you.'))
      .toBeVisible();
    await expect.element(getByText('It can join and leave rooms as you.')).toBeVisible();
    await expect.element(getByText('It can read messages in rooms you have joined.')).toBeVisible();
    await expect
      .element(
        getByText(
          'It can send messages, including direct messages, and edit or delete messages within your permissions. It can add and remove reactions as you.'
        )
      )
      .toBeVisible();
    await expect.element(getByText('It can identify this server and your account.')).toBeVisible();
    await expect.element(getByText('It can read public user profiles.')).toBeVisible();
  });

  it.each([
    [
      'chatto:messages:read',
      'It can read messages in rooms you have joined.',
      'It can send messages, including direct messages, and edit or delete messages within your permissions. It can add and remove reactions as you.'
    ],
    [
      'chatto:messages:write',
      'It can send messages, including direct messages, and edit or delete messages within your permissions. It can add and remove reactions as you.',
      'It can read messages in rooms you have joined.'
    ],
    [
      'chatto:profile:read',
      'It can read public user profiles.',
      'It can read messages in rooms you have joined.'
    ]
  ])('shows only the capability granted by %s', async (scope, allowed, absent) => {
    vi.stubGlobal(
      'fetch',
      vi.fn(
        async () =>
          new Response(
            JSON.stringify(
              consentResponse({
                resource: 'https://chat.example/mcp',
                scopes: [scope]
              })
            ),
            { status: 200 }
          )
      )
    );
    const { getByText } = await render(ConsentPage);
    await expect.element(getByText(allowed)).toBeVisible();
    await expect.element(getByText(absent)).not.toBeInTheDocument();
    if (scope !== 'chatto:profile:read') {
      await expect.element(getByText('It can read public user profiles.')).not.toBeInTheDocument();
    } else {
      await expect
        .element(
          getByText(
            'It can send messages, including direct messages, and edit or delete messages within your permissions. It can add and remove reactions as you.'
          )
        )
        .not.toBeInTheDocument();
    }
    await expect
      .element(getByText('It can read and send messages as you.'))
      .not.toBeInTheDocument();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('shows the validated client identity instead of the callback host', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response(JSON.stringify(consentResponse()), { status: 200 }))
    );

    const { getByText } = await render(ConsentPage);

    await expect.element(getByText('Example Client')).toBeVisible();
    await expect.element(getByText('client.example')).toBeVisible();
    await expect.element(getByText('callback.example')).not.toBeInTheDocument();
  });

  it('allows the official mobile client with an opaque ID to request approval', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(
        async () =>
          new Response(
            JSON.stringify(
              consentResponse({
                redirectUri: 'eu.chattocorp.chatto.mobile:/oauth/callback',
                redirectOrigin: 'eu.chattocorp.chatto.mobile:',
                clientId: 'eu.chattocorp.chatto.mobile',
                clientName: 'Chatto Mobile',
                clientUri: 'https://chatto.run'
              })
            ),
            { status: 200 }
          )
      )
    );
    mocks.csrfFetch.mockResolvedValue(
      new Response(JSON.stringify({ error: 'expected test response' }), { status: 400 })
    );
    const { getByText, getByRole } = await render(ConsentPage);
    await expect.element(getByText('Chatto Mobile')).toBeVisible();
    await expect.element(getByText('eu.chattocorp.chatto.mobile', { exact: true })).toBeVisible();
    await getByRole('button', { name: 'Allow access', exact: true }).click();
    expect(mocks.csrfFetch).toHaveBeenCalledWith(
      '/oauth/consent/approve',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ requestId: 'shown-request' })
      })
    );
  });

  it('rejects a mismatched callback origin even for the official mobile client', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(
        async () =>
          new Response(
            JSON.stringify(
              consentResponse({
                redirectUri: 'eu.chattocorp.chatto.mobile:/oauth/callback',
                redirectOrigin: 'different.app:',
                clientId: 'eu.chattocorp.chatto.mobile',
                clientName: 'Chatto Mobile'
              })
            ),
            { status: 200 }
          )
      )
    );
    const { getByText, getByRole } = await render(ConsentPage);
    await expect
      .element(getByText('This authorisation request could not be verified.'))
      .toBeVisible();
    await expect
      .element(getByRole('button', { name: 'Allow access', exact: true }))
      .not.toBeInTheDocument();
  });

  it('allows a native private-scheme authorization request to be denied', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(
        async () =>
          new Response(
            JSON.stringify(
              consentResponse({
                redirectUri: 'com.example.chatto:/oauth/callback',
                redirectOrigin: 'com.example.chatto:',
                clientId: 'https://mobile.example/oauth/metadata.json',
                clientName: 'Example Mobile'
              })
            ),
            { status: 200 }
          )
      )
    );
    mocks.csrfFetch.mockResolvedValue(
      new Response(JSON.stringify({ error: 'expected test response' }), { status: 400 })
    );

    const { getByText, getByRole } = await render(ConsentPage);

    await expect.element(getByText('Example Mobile')).toBeVisible();
    const deny = getByRole('button', { name: 'Cancel' });
    await expect.element(deny).toBeVisible();
    await deny.click();
    expect(mocks.csrfFetch).toHaveBeenCalledWith(
      '/oauth/consent/deny',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ requestId: 'shown-request' })
      })
    );
  });

  it.each(['Allow access', 'Cancel'])(
    'removes the actions when another request replaced the shown one (%s)',
    async (action) => {
      vi.stubGlobal(
        'fetch',
        vi.fn(async () => new Response(JSON.stringify(consentResponse()), { status: 200 }))
      );
      mocks.csrfFetch.mockResolvedValue(
        new Response(JSON.stringify({ error: 'server text' }), { status: 409 })
      );

      const { getByText, getByRole } = await render(ConsentPage);
      await getByRole('button', { name: action, exact: true }).click();

      await expect
        .element(
          getByText(
            'A newer authorisation request replaced this one. Go back to the app and start again.'
          )
        )
        .toBeVisible();
      await expect
        .element(getByRole('button', { name: 'Allow access', exact: true }))
        .not.toBeInTheDocument();
      await expect
        .element(getByRole('button', { name: 'Cancel', exact: true }))
        .not.toBeInTheDocument();
    }
  );

  it('warns about a local callback and does not promise remembered consent', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(
        async () =>
          new Response(
            JSON.stringify(
              consentResponse({
                redirectUri: 'http://tool.feature.localhost:6276/oauth/callback',
                redirectOrigin: 'http://tool.feature.localhost:6276'
              })
            ),
            { status: 200 }
          )
      )
    );

    const { getByText } = await render(ConsentPage);

    await expect
      .element(
        getByText(
          'This app will receive access through a local address on this device. Continue only if you started this request. Callback: http://tool.feature.localhost:6276'
        )
      )
      .toBeVisible();
    await expect
      .element(getByText('Chatto will remember this approval for this address.'))
      .not.toBeInTheDocument();
  });

  it('labels the built-in loopback client as unverified and shows its local origin', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(
        async () =>
          new Response(
            JSON.stringify(
              consentResponse({
                redirectUri: 'http://chatto.dev.localhost:4000/servers/callback?mode=popup',
                redirectOrigin: 'http://chatto.dev.localhost:4000',
                clientId: 'chatto://loopback',
                clientName: 'Unverified local app',
                clientUri: ''
              })
            ),
            { status: 200 }
          )
      )
    );

    const { getByText } = await render(ConsentPage);

    await expect.element(getByText('Unverified app on this device')).toBeVisible();
    await expect
      .element(getByText('http://chatto.dev.localhost:4000', { exact: true }))
      .toBeVisible();
    await expect.element(getByText('loopback', { exact: true })).not.toBeInTheDocument();
  });
});
