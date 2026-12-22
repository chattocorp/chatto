import { createChattoClient, type ConnectAPIConfig } from './connect.js';
import { Timestamp } from '@bufbuild/protobuf';
import { MyAccountService } from '@chatto/api-types/api/v1/account_connect';

export type CustomUserStatusAPIConfig = ConnectAPIConfig & {
  serverId: string;
};

import type { CustomUserStatus } from './userSummary.js';

export async function setCustomStatus(
  config: CustomUserStatusAPIConfig,
  input: {
    emoji: string;
    customEmojiId?: string;
    text: string;
    expiresAt?: string | null;
  }
): Promise<CustomUserStatus | null> {
  const client = createChattoClient(MyAccountService, config);
  const response = await client.setCustomStatus({
    customEmojiId: input.customEmojiId,
    emoji: input.customEmojiId ? '' : input.emoji,
    text: input.text,
    expiresAt: input.expiresAt ? Timestamp.fromDate(new Date(input.expiresAt)) : undefined
  });
  return apiStatus(response.status);
}

export async function deleteCustomStatus(
  config: CustomUserStatusAPIConfig
): Promise<CustomUserStatus | null> {
  const client = createChattoClient(MyAccountService, config);
  const response = await client.deleteCustomStatus({});
  return apiStatus(response.status);
}

function apiStatus(
  status:
    | {
        emoji: string;
        customEmojiId?: string;
        text: string;
        expiresAt?: { toDate(): Date };
      }
    | undefined
): CustomUserStatus | null {
  if (!status) return null;
  return {
    customEmojiId: status.customEmojiId,
    emoji: status.emoji,
    text: status.text,
    expiresAt: status.expiresAt ? status.expiresAt.toDate().toISOString() : null
  };
}
