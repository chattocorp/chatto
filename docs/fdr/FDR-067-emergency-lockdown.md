# FDR-067: Emergency Lockdown

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

An operator can put the server into emergency lockdown: no new accounts and no new content until the operator lifts it. During a spam wave, a compromised account, or a vulnerability, this is the safest first step. It is a server safety tool of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275) and covers [#258](https://github.com/chattocorp/chatto/issues/258). Nothing in this record is implemented. When the decisions are made, this record changes to **Planned** and describes only the selected design.

## Current Behavior

- **Registration admission (FDR-036, FDR-020).** `server.manage` selects open or invitation-only account creation. The setting applies to email registration and SSO provisioning.
- **Account deactivation (FDR-018).** A fixed check at the start of each human permission resolution denies every permission of a deactivated account. Thus one check covers every transport.
- **Authorization during writes (FDR-004).** A write rechecks authorization, but a change of a cross-aggregate input after the stable decision can overlap the command.

## Proposed Behavior

- A holder of `server.lockdown` starts the lockdown from server administration, with a confirmation, a required internal reason, and an optional public message. Only a holder of the same permission ends it.
- During the lockdown:
  - **Blocked for all members and bots:** new accounts (registration and SSO provisioning), root messages, thread replies, edits, attachments, reactions, echoes, pins, room creation, room and server invitations, new DMs, starting calls, profile changes, and incoming webhooks.
  - **Allowed:** reads, leaving rooms, deleting own messages, account settings, account deletion, joining existing calls, and all moderation actions for holders of their permissions.
  - **Exempt:** holders of `server.lockdown` can still post, so that they can inform the members.
- Every member sees a banner with the public message, or "This server is in lockdown" when there is none. The composer shows that posting is not available.
- Start and end are durable facts with the operator and the time. The audit log shows them. The lockdown stays in force after a restart and on every replica.

## Open Decisions

### 1. Build it, and when

**Recommendation:** Yes, in 0.7.0. High value for a server under attack, and contained work.

### 2. Where the block runs

- **A: in each command.** Each write checks the lockdown state.
- **B: one fixed pre-check at the start of permission resolution, as for deactivation,** for the permission-gated writes, plus separate checks for writes that permissions do not gate: edits by the author, profile changes, registration, and incoming webhooks.

**Recommendation:** Option B. Most writes are permission-gated, so one check covers the API, bots, MCP, and webhooks. Each permission needs one entry in a fixed list of blocked permissions, and a test fails when a new permission is not classified.

### 3. A write that races with the start

A write that finished its authorization just before the lockdown fact can still commit. This is the same rule as for a permission change during a write (FDR-004).

**Recommendation:** Accept this short window. A stream-wide guard for every write would slow all writes for a rare case.

### 4. Permission

- **A: a new `server.lockdown` permission** at server scope. Fresh servers grant it to `admin`, a protected role, so it needs privileged mode. Upgraded servers get the same grant once (ADR-113).
- **B: `server.manage`.** Then on-call staff need full server configuration to stop an attack.

**Recommendation:** Option A.

### 5. Automatic end

**Recommendation:** No. An operator ends the lockdown on purpose.

## Gates

- `server.lockdown` (proposed) — start and end an emergency lockdown, and post during it.

## Related

- **ADRs:** ADR-052, ADR-105, ADR-113
- **FDRs:** FDR-004, FDR-018, FDR-020, FDR-021, FDR-036, FDR-038, FDR-046

## Open Questions

- Should a lockdown be possible for one room group only?
