---
data:
  kind: gotcha
  tags:
    - i18n
    - server
id: m4q7h
title: Sync server messages replaces the embedded catalogs
---

Edit server feature texts in `apps/frontend/messages/<locale>/server/features.json` and run `mise sync-server-messages`. The [sync script](../tools/sync-server-messages.mjs) deletes and rebuilds `cli/internal/i18n/messages/` from the frontend server catalogs. It ignores arguments, so even `--check` replaces the files. Changes made only to the embedded copies will be lost.

To compare the trees without writing them, run `mise x -- go test -trimpath ./internal/i18n -run TestEmbeddedMessagesMatchFrontendSource` from `cli/`. The [test](../cli/internal/i18n/i18n_test.go) checks the files byte for byte.
