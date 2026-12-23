function origin(value: string, setting: string) {
  const invalid = new Error(`${setting} must be an HTTPS origin or a local HTTP origin.`);
  let url: URL;
  try {
    url = new URL(value);
  } catch {
    throw invalid;
  }
  const local =
    ['127.0.0.1', 'localhost', '[::1]'].includes(url.hostname) ||
    url.hostname.endsWith('.localhost');
  if (
    url.href !== url.origin + '/' ||
    !(url.protocol === 'https:' || (local && url.protocol === 'http:'))
  )
    throw invalid;
  return url.origin;
}

/** One source for the public metadata and the browser's OAuth request. */
export function settings(app: string, server: string) {
  const appOrigin = origin(app, 'APP_ORIGIN');
  const serverUrl = origin(server, 'CHATTO_URL');
  if (appOrigin === serverUrl) throw new Error('Serve this app separately from Chatto.');
  const clientId = appOrigin + '/client.json';
  const redirectUri = appOrigin + '/callback.html';
  return {
    appOrigin,
    auth: { serverUrl, clientId, redirectUri },
    metadata: {
      client_id: clientId,
      client_name: 'Room Finder',
      client_uri: appOrigin + '/',
      redirect_uris: [redirectUri],
      application_type: 'web',
      token_endpoint_auth_method: 'none',
      grant_types: ['authorization_code', 'refresh_token'],
      response_types: ['code']
    }
  };
}
