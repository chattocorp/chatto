---
type: upgrade
---

The Operator API, Unix socket and `chatto operator …` commands are deprecated in 0.7.0. They still work through 0.7.x. Migrate before their removal in **0.8.0**.

[Configure a system key](/guides/operations/security/#system-api-keys) for provisioning, recovery and imports. Set `CHATTO_SERVER_URL` and supply `CHATTO_API_KEY` through the process environment. Replace `chatto operator user list` with `chatto user list`. Remove `operator` and socket flags from other commands too. The new commands and the direct Slack importer use public ConnectRPC.

Before resuming an existing import, verify the destination. Add `--resume-operator-socket PATH` with the old socket path to retain the journal and operation keys. The CLI cannot detect every custom path. Omitting it can start a duplicate import. See the [CLI migration guide](/guides/operations/operator-cli/).
