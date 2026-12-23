---
type: breaking
---

The CLI and direct Slack importer now use public ConnectRPC. Set `CHATTO_SERVER_URL` and supply `CHATTO_API_KEY` through the process environment. Replace `chatto operator user list` with `chatto user list`. Remove `operator` from room, message, asset, import and development seed commands too. Remove socket and configuration flags from scripts. Use a configured system key for recovery and imports. The server still supports older socket clients during migration.

Before resuming an existing import, verify the destination. Add `--resume-operator-socket PATH` with the old socket path to retain the journal and operation keys. The CLI cannot detect every custom path. Omitting it can start a duplicate import. See the [CLI migration guide](/guides/operations/operator-cli/).
