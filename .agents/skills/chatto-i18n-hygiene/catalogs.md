# Chatto catalog conventions

Paths are relative to `apps/frontend/`.

- New or changed user-visible strings go through the British English (`en-GB`)
  source and every complete translated JSON catalog. Preserve message
  structure and placeholders. Add a sparse US English (`en-US`) override when
  spelling or terminology differs; do not duplicate identical base messages.
  Locale identifiers use BCP 47 tags such as `en-GB`. Follow ADR-065.
- German translations, including regional overlays, must address users with
  the informal `du`/`dein` forms rather than the formal `Sie`/`Ihr` forms.
- Use the form of address that each complete locale already uses:
  - Informal: Spanish (`tú`), Italian (`tu`), Polish (`ty`), Dutch (`je`),
    Swedish and Norwegian (`du`), Brazilian Portuguese (`você`), and Chinese
    (`你`).
  - Formal: French (`vous`), Czech (`vy`), Russian (`вы`), Ukrainian (`ви`),
    Estonian (`teie`), Latvian (`jūs`), Turkish (`-in` imperatives), and
    European Portuguese (third person without `você`).
  - Japanese uses polite `です`/`ます` forms. Arabic and Hebrew use the
    masculine singular imperative. Esperanto uses `vi`.
- `catalogs.spec.ts` fails when a complete locale copies British English text
  with two or more words. Translate the message. If the identical text is
  correct in that locale, add the key and locale to
  `src/lib/i18n/identicalTranslations.ts`.
- Server texts, such as transactional email, use the same catalogs in a
  `server/` subdirectory of each locale (ADR-129). The web app does not load
  them. Translate them for every complete locale with the same form of
  address, then run `mise sync-server-messages`. Requests that cause server
  text send the app locale as `Accept-Language`.
- Import product messages from `$lib/i18n/messages`; keep the framework-neutral
  JSON runtime in `packages/translatto` free of Chatto-specific catalogs and policy.
- Catalogs are ordinary nested JSON and require no compilation. The British
  English source for shared sections is bundled as the synchronous fallback.
  Management-only sections (`admin`, `rbac`, and `server_settings`) load on
  entry to `/chat/[serverId]/manage/...`, including their English fallback.
  Keep messages used by chat in shared sections; permission descriptions used
  by bot profiles belong in `permissions`, not `rbac`.
  SvelteKit layout loads own the public, chat, and management catalog groups.
  Each layout loads its own group; do not track child routes in the chat load.
  The completed-navigation handler deactivates management catalogs on exit.
  Catalog loading must not block a global navigation hook. Production builds
  keep each locale's management payload separate from public and chat payloads.
  Keep the groups in `catalogSections.js` aligned with the literal Vite globs.
  Keys ending in
  `_count` or `.count` contain CLDR plural objects and receive `{ count }`. Keys
  ending in `_html` or `.html` are only rendered through the reviewed sanitizing
  HTML boundary.
- Use nested keys grouped by feature/surface; do not use English sentences as
  keys.
- Keep user-generated values untranslated.
- Prefer logical Tailwind layout utilities (`start`/`end`, `s`/`e`, `ps`/`pe`,
  `ms`/`me`, and `text-start`/`text-end`) when an edge follows reading
  direction. Keep physical left/right positioning only for coordinates,
  centring, media controls, and other deliberately physical behavior.
- Mirror directional icons and horizontal gestures in RTL. Arrows, chevrons,
  door arrows such as sign-in and sign-out, and undo and redo are directional:
  add `rtl:-scale-x-100`, or set `mirrorIconInRtl` on `MenuItem`. Isolate
  user-authored names and message content with `bdi`, `dir="auto"`, or an
  equivalent bidi boundary; keep code, identifiers, and URLs deliberately LTR
  where their syntax requires it.
- Do not product-qualify end-user accounts, users, members, or usernames in UI
  copy. Use "account", "user", "member", or "username"; in German, use forms
  such as "Konto", "Mitglied", and "Benutzername" without the product name as
  a prefix.
