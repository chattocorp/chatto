import assert from 'node:assert/strict';
import test from 'node:test';
import { settings } from './config.ts';

test('metadata and browser use identical absolute URLs', () => {
  const { metadata, auth } = settings(
    'http://127.0.0.1:4173/',
    'http://chatto.local.localhost:4000'
  );
  assert.equal(metadata.client_id, 'http://127.0.0.1:4173/client.json');
  assert.equal(metadata.client_id, auth.clientId);
  assert.deepEqual(metadata.redirect_uris, [auth.redirectUri]);
  assert.equal(auth.redirectUri, 'http://127.0.0.1:4173/callback.html');
});

test('rejects shared origins, credentials, paths and non-local HTTP', () => {
  const app = 'https://app.example';
  assert.throws(() => settings(app, app + ':443'));
  for (const value of [
    'https://user@chat.example',
    'https://chat.example/path',
    'http://chat.example',
    'https://chat.example?query'
  ]) {
    assert.throws(() => settings(app, value));
    assert.throws(() => settings(value, app));
  }
});
