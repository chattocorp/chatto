---
data:
  kind: gotcha
  tags:
    - frontend
    - i18n
    - testing
id: j3y7x
title: A browser spec can inherit the locale from an earlier spec
---

In a shared Chromium session, [setLocale](../apps/frontend/src/lib/i18n/runtime.ts) writes `chatto:locale` to local storage. A later spec can [read that preference](../apps/frontend/src/lib/i18n/state.svelte.ts) when it starts. Loading a message catalog alone does not select the locale for date formatting. With the login spec first, the old event log test saw `Friday 2 January` instead of `Friday, January 2` even in UTC.

To test translated text, use `switchLocaleMessages` as in the [login spec](../apps/frontend/src/routes/login/login.page.svelte.spec.ts). When a test checks persistence, remove the stored locale after resetting the app language, as in the [language preferences spec](../apps/frontend/src/routes/chat/preferences/language/language.page.svelte.spec.ts). For dates, set and restore the reactive locale as in the [event log spec](../apps/frontend/src/routes/chat/[serverId]/manage/server/event-log/event-log.page.svelte.spec.ts). To check for leaks, run the language and login specs before the event log spec with `--browser.fileParallelism=false`.
