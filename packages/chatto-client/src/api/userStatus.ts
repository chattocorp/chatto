import { createChattoClient, type ConnectAPIConfig } from './connect.js';
import { Timestamp } from '@bufbuild/protobuf';
import { MyAccountService } from '@chatto/api-types/api/v1/account_connect';

import { mapCustomStatus, type CustomUserStatus } from './userSummary.js';

export type CustomUserStatusAPIConfig = ConnectAPIConfig & {
  serverId: string;
};

export async function setCustomStatus(
  config: CustomUserStatusAPIConfig,
  input: CustomUserStatus
): Promise<CustomUserStatus | null> {
  const client = createChattoClient(MyAccountService, config);
  const response = await client.setCustomStatus({
    emojiRef: {
      value:
        input.customEmojiId !== undefined
          ? { case: 'customEmojiId', value: input.customEmojiId }
          : { case: 'unicode', value: input.emoji }
    },
    text: input.text,
    expiresAt: input.expiresAt ? Timestamp.fromDate(new Date(input.expiresAt)) : undefined
  });
  return mapCustomStatus(response.status);
}

export async function deleteCustomStatus(
  config: CustomUserStatusAPIConfig
): Promise<CustomUserStatus | null> {
  const client = createChattoClient(MyAccountService, config);
  const response = await client.deleteCustomStatus({});
  return mapCustomStatus(response.status);
}
