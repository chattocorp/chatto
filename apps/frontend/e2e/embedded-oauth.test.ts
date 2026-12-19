import { expect, test } from './setup';

// Chromium gives disabled features precedence over enabled ones. Replace
// Playwright's disable list for this test and verify isolation below.
test.use({
  launchOptions: {
    args: ['--disable-features=', '--enable-features=ThirdPartyStoragePartitioning']
  }
});

test('a sandboxed cross-site client signs in through its own popup', async ({
  page,
  context,
  serverURL
}) => {
  const parent = 'https://embed.example';
  const remote = 'https://community.example';
  const client = serverURL + '/chat/community.example';
  await page.route(parent + '/', (route) =>
    route.fulfill({
      contentType: 'text/html',
      body: `<script>window.messages = 0; onmessage = () => window.messages++;</script>
      <iframe width="1000" height="700" sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox" src="${client}"></iframe>`
    })
  );
  // Model a separately hosted frontend that permits embedding. The bundled
  // Go server deliberately forbids framing its own HTML.
  await page.route(client, async (route) => {
    const response = await route.fetch();
    const headers = response.headers();
    delete headers['content-security-policy'];
    delete headers['x-frame-options'];
    await route.fulfill({ response, headers });
  });
  await context.route(remote + '/**', (route) => {
    const url = new URL(route.request().url());
    if (url.pathname.endsWith('.ServerDiscoveryService/GetServer')) {
      return route.fulfill({
        json: {
          profile: { name: 'Community', version: '0.6.0' },
          login: { authorizeUrl: '/oauth/authorize' }
        }
      });
    }
    if (url.pathname === '/oauth/authorize') {
      return route.fulfill({ contentType: 'text/html', body: '<p>Authorize</p>' });
    }
    if (url.pathname === '/oauth/token') {
      return route.fulfill({
        json: {
          access_token: 'cht_ATtest',
          refresh_token: 'cht_RTtest',
          expires_in: 900,
          refresh_token_expires_in: 7776000,
          user: { id: 'test' }
        }
      });
    }
    return route.fulfill({ status: 404 });
  });
  const errors: string[] = [];
  context.on('weberror', (event) => errors.push(event.error().name));
  await page.goto(parent);
  const frame = page.frameLocator('iframe');
  await frame.getByRole('button', { name: 'Add Server', exact: true }).click();
  const login = frame
    .getByTestId('server-signed-out')
    .getByRole('button', { name: 'Continue on server' });
  await expect(login).toBeVisible();
  await login.evaluate(() => localStorage.setItem('in-frame', 'yes'));
  const probe = await context.newPage();
  await probe.goto(serverURL);
  expect(await probe.evaluate(() => localStorage.getItem('in-frame'))).toBeNull();
  await probe.close();

  const opened = context.waitForEvent('page');
  await login.click();
  const popup = await opened;
  await expect(popup.getByText('Authorize', { exact: true })).toBeVisible();
  expect(await popup.evaluate(() => window.opener === null)).toBe(true);
  const params = new URL(popup.url()).searchParams;
  const callback = new URL(params.get('redirect_uri')!);
  callback.searchParams.set('state', params.get('state')!);
  callback.searchParams.set('iss', remote);
  callback.searchParams.set('code', 'test-code');
  const exchange = page.waitForRequest(remote + '/oauth/token');
  // Redirect from inside the remote page as the server does. A browser-initiated
  // navigation can move the popup to a different browsing context group.
  const closed = popup.waitForEvent('close');
  await popup.evaluate((href) => location.replace(href), callback.href);
  const [request] = await Promise.all([exchange, closed]);
  expect(request.frame().parentFrame()).toBe(page.mainFrame());
  expect(request.postDataJSON()).toMatchObject({
    code: 'test-code',
    grant_type: 'authorization_code',
    redirect_uri: serverURL + '/servers/callback?mode=popup'
  });
  await expect(frame.getByTestId('server-signed-out')).toHaveCount(0);
  expect(await page.evaluate(() => Reflect.get(window, 'messages'))).toBe(0);
  expect(errors).toEqual([]);
});
