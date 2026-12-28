import { Timestamp } from '@bufbuild/protobuf';
import { ApiKeyService } from '@chatto/api-types/api/v1/api_keys_connect';
import { CredentialLastUsedState } from '@chatto/api-types/api/v1/credentials_pb';
import { createChattoClient, type ConnectAPIConfig } from './connect.js';

type BotOwner = { botUserId: string };
type PersonalOwner = { expectedUserId: string };
export type ApiKeyOwner = BotOwner | PersonalOwner;
export type CreateApiKeyInput = { name: string } & (
  | BotOwner
  | (PersonalOwner & {
      expiresAt?: Date;
      protectedRoleNames?: string[];
      currentPassword?: string;
    })
);

function owner(input: ApiKeyOwner) {
  return 'botUserId' in input
    ? { case: 'botUserId' as const, value: input.botUserId }
    : { case: 'personal' as const, value: { expectedUserId: input.expectedUserId } };
}

/** Manage keys on servers advertising the apiKeys feature. */
export function createApiKeyAPI(config: ConnectAPIConfig) {
  const client = createChattoClient(ApiKeyService, config);
  return {
    async listApiKeys(account: ApiKeyOwner) {
      const result = await client.listApiKeys({ owner: owner(account) });
      return {
        roles: result.availableProtectedRoleNames,
        keys: result.keys.map((key) => ({
          id: key.id,
          name: key.name,
          roles: key.protectedRoleNames,
          createdAt: key.createdAt?.toDate(),
          expiresAt: key.expiresAt?.toDate(),
          lastUsedAt: key.lastUsedAt?.toDate(),
          noUseRecorded: key.lastUsedState === CredentialLastUsedState.NO_USE_RECORDED
        }))
      };
    },
    /** Returns the secret once. Never retry automatically or put it in a query cache. */
    async createApiKey(input: CreateApiKeyInput): Promise<string> {
      const response = await client.createApiKey({
        name: input.name,
        owner:
          'botUserId' in input
            ? { case: 'botUserId', value: input.botUserId }
            : {
                case: 'personal',
                value: {
                  expectedUserId: input.expectedUserId,
                  expiresAt: input.expiresAt ? Timestamp.fromDate(input.expiresAt) : undefined,
                  protectedRoleNames: input.protectedRoleNames,
                  currentPassword: input.currentPassword
                }
              }
      });
      return response.secret;
    },
    async revokeApiKey(account: ApiKeyOwner, keyId: string): Promise<void> {
      await client.revokeApiKey({ owner: owner(account), keyId });
    }
  };
}
