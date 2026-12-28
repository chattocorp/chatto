import { Timestamp } from '@bufbuild/protobuf';
import { beforeEach, expect, it, vi } from 'vitest';
import { ApiKeyService } from '@chatto/api-types/api/v1/api_keys_connect';
import { createApiKeyAPI } from '../api-keys.js';
import { fakeServer, mockService, receivedRequest } from '../../testing/fakeServer.js';

const mocks = mockService(ApiKeyService);
beforeEach(() => {
  vi.resetAllMocks();
});
for (const account of [{ expectedUserId: 'U1' }, { botUserId: 'B1' }] as const) {
  const personal = 'expectedUserId' in account;
  it('binds key operations to the ' + (personal ? 'signed-in person' : 'managed bot'), async () => {
    const api = createApiKeyAPI(fakeServer((router) => router.service(ApiKeyService, mocks)));
    const owner = personal
      ? { case: 'personal', value: account }
      : { case: 'botUserId', value: account.botUserId };
    const expiresAt = new Date('2031-02-01T10:00:00Z');
    mocks.createApiKey.mockReturnValue({ secret: 'show-once' });
    mocks.listApiKeys.mockReturnValue({
      keys: [
        { id: 'K1', name: 'CI', expiresAt: personal ? Timestamp.fromDate(expiresAt) : undefined }
      ]
    });
    mocks.revokeApiKey.mockReturnValue({});
    await expect(
      api.createApiKey(
        personal
          ? { ...account, name: 'CI', expiresAt, protectedRoleNames: ['owner'] }
          : { ...account, name: 'CI' }
      )
    ).resolves.toBe('show-once');
    expect(receivedRequest(mocks.createApiKey)).toMatchObject({ name: 'CI', owner });
    if (personal)
      expect(receivedRequest(mocks.createApiKey)).toMatchObject({
        owner: {
          value: { protectedRoleNames: ['owner'], expiresAt: Timestamp.fromDate(expiresAt) }
        }
      });
    const result = await api.listApiKeys(account);
    expect(result.keys[0]).toMatchObject({
      id: 'K1',
      name: 'CI',
      expiresAt: personal ? expiresAt : undefined
    });
    expect(receivedRequest(mocks.listApiKeys)).toMatchObject({ owner });
    await api.revokeApiKey(account, 'K1');
    expect(receivedRequest(mocks.revokeApiKey)).toMatchObject({ owner, keyId: 'K1' });
  });
}
