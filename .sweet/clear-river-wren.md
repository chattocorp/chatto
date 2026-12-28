---
type: upgrade
---

Before upgrading integrations that manage bot keys, regenerate clients. Replace `BotService.CreateBotApiKey` and `BotService.RevokeBotApiKey` with `ApiKeyService.CreateApiKey` and `ApiKeyService.RevokeApiKey`. Check for the `apiKeys` feature and send `botUserId`. Read `secret` and `key` on creation. Refresh with `ListApiKeys` after changes. TypeScript users can use `createApiKeyAPI` from `@chatto/client/api/api-keys`. Import `ApiKey` from `api_keys_pb` and `CredentialLastUsedState` from `credentials_pb`.
