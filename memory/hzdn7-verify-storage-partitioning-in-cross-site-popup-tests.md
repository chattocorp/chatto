---
data:
  kind: gotcha
  tags:
    - frontend
    - playwright
    - oauth
id: hzdn7
title: Verify storage partitioning in cross-site popup tests
---

Playwright disables ThirdPartyStoragePartitioning in its Chromium launch arguments. Adding only --enable-features=ThirdPartyStoragePartitioning still let a cross-site iframe share local storage with a top-level page. Override the disable list for the affected test and verify isolation with a storage marker. Use a redirect from the remote page to return to the client. A Playwright page.goto navigation can break the popup handle. See [the embedded OAuth test](../apps/frontend/e2e/embedded-oauth.test.ts).
