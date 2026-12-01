---
name: chatto-whatto-review
description: Keep the Whatto Chatto website (apps/whatto-chatto) correct when Chatto changes. Use when a review stamp test fails, when a change affects behavior that the overview or a deep-dive chapter describes, and for a complete audit of the website before a stable release.
---

# Whatto Chatto Review

Whatto Chatto explains how Chatto works. Read
[its instructions](../../../apps/whatto-chatto/AGENTS.md) first. The record
pages and the glossary page come from `docs/` and need no review. This skill
is for the hand-written pages:

- the overview, in `apps/whatto-chatto/src/lib/tour.ts`
- the deep-dive chapters, in `apps/whatto-chatto/src/content/deep-dives/`

- the design-system tour, in `apps/whatto-chatto/src/lib/design/`

For a review, audit, or request for proposals, report findings without edits
unless the user also requests fixes. Report a defect in a record or in the
code separately. This skill does not authorize a change to them.

## When A Review Stamp Test Fails

The test names the page and the record, for example
`realtime: FDR-045 changed after its last review`.

1. Read the change to the record: `git log -p -- docs/fdr/FDR-045-*.md`.
2. Read each statement of the page that names the record.
3. Correct each statement that is no longer true. Keep the language rules of
   the page: Simplified Technical English, short sentences, one topic for each
   paragraph.
4. Stamp the page: `pnpm --filter whatto-chatto review:stamp <page>`. The page
   is `overview` or the slug of the chapter.

Do not stamp a page that you did not read. Do not stamp `all` to make a test
pass.

## When Behavior Changes

A change can make a page wrong without a change to a record. For a change to
one of these areas, read the chapter of the area and correct it in the same
pull request:

| Area                                                                       | Chapter                   |
| -------------------------------------------------------------------------- | ------------------------- |
| The executable, embedded NATS, the embedded web app, runtime units         | `one-program`             |
| The `EVT` stream, subjects, event encoding, optimistic concurrency control | `the-log-of-facts`        |
| Projections, read-your-writes, replay, projection snapshots                | `projections`             |
| The public API transport, the realtime WebSocket, resume                   | `realtime`                |
| Roles, permissions, scopes, the owner override, privileged mode            | `permissions`             |
| Encryption keys, crypto-shredding, account deletion                        | `encryption-and-deletion` |
| Background jobs, durable effects, webhooks, push delivery                  | `background-work`         |
| `@chatto/client` and its relation to the bundled frontend                  | `the-client`              |
| More than one replica, `RUNTIME_STATE`, `MEMORY_CACHE`, leases             | `more-than-one-process`   |
| Projection memory, the EVT read cache, realtime fan-out cost, scaling      | `how-chatto-scales`       |
| Public protobuf API, ConnectRPC conventions, stability tiers, Buf checks   | `the-public-api`          |

The design-system tour shows real components of the web app, so a changed
look needs no work. Correct `src/lib/design/tour.ts` when a rule in
`apps/frontend/DESIGN_SYSTEM.md` changes that the tour states. Correct a demo
when a component that it shows gets a different purpose. A changed property
fails the type check of the app.

A new record in one of these areas belongs in the chapter when it changes
what the chapter says. Name it there in the sentence that states its decision.

## Complete Audit

Do a complete audit only when requested, and before each stable release.

For each chapter and for the overview:

1. Read the page and each record that it names. Check the status of each
   record in the `INDEX.md` files.
2. For each mechanism that the page describes, find the code. The
   `## Read the code` section and `docs/architecture/` give the start points.
   A statement is confirmed only when the code or a current record supports
   it.
3. Find records that the page does not name but that decide something in its
   area. Search the titles in the `INDEX.md` files.
4. List each statement that is wrong, each statement that you could not
   confirm, and each record that is missing from the page.

Then correct the pages if the user requested fixes, and stamp each page that
you compared completely.

## Verification

Run `pnpm turbo run check test build --filter=whatto-chatto` and
`node --test tools/whatto-chatto-links.test.mjs`.
