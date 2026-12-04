# FDR-066: Delayed Crypto-Shredding

**Status:** Proposed
**Last reviewed:** 2026-12-02

## Overview

An operator can configure a delay between an account deletion and the destruction of the account's keys. The account and its content disappear for all members at once, as today. Only the crypto-shredding waits. During the delay, moderators can still secure evidence of abuse, so that an abuser cannot destroy it by deleting their account. It is a server safety tool of the moderation epic [#2275](https://github.com/chattocorp/chatto/issues/2275) and covers [#2276](https://github.com/chattocorp/chatto/issues/2276). Nothing in this record is implemented. When the decisions are made, this record changes to **Planned** and describes only the selected design. When it ships, its behavior moves into FDR-018.

## Current Behavior

- **Account deletion (FDR-018, decision 4; ADR-007).** A durable shredding request makes all projections fail closed at once: profile, authentication, search, and authored messages. Clients discard the profile and the content of the account when they get the deletion event. A durable job then destroys the keys at once.
- **Logical revocation (ADR-007, 2026-12-01 amendment).** After a process applies the shredding request, its key resolver returns no key for the user, also while the physical keys still exist.
- **Background jobs (ADR-123, FDR-056).** A job can wait for a start time, but a scheduled job cannot be cancelled.

## Proposed Behavior

- The operator sets **Crypto-shredding delay** in server configuration: 0 to 30 days. The default is 0, which is the current behavior.
- An account deletion behaves for members exactly as today: the account, its profile, and its messages disappear at once, and clients remove them at once.
- The key destruction runs at the end of the delay instead of at once. The deletion protocol of ADR-007 does not change otherwise.
- During the delay, the content of the account is readable only through the moderation evidence path: when a reviewer opens a report entry about the account, the server can copy the reported content into the evidence of that entry (FDR-068, FDR-069). No other read path can decrypt it.
- After the delay, the keys are destroyed. Evidence that a reviewer secured before stays, because it has its own key (FDR-068).
- The account-deletion dialog and the privacy information of the server state the delay: "Your account and messages are removed now. The server destroys the remaining encrypted data after N days."

## Open Decisions

### 1. Build it, and when

**Recommendation:** Yes, in 0.7.0 together with message reports (FDR-068). Without it, an abuser who deletes their account removes all evidence that nobody reported yet.

### 2. What the delay keeps readable

- **A: nothing.** Only the physical key destruction waits. The delay then gives no evidence and no undo; it only keeps keys longer.
- **B: the moderation evidence path only.** Members and normal reads see nothing, as today. A reviewer who handles a report about the account can still secure the content.
- **C: everything, as a deactivated account.** Messages stay visible until the deletion runs. This contradicts the rule that clients remove deleted content at once.

**Recommendation:** Option B. It keeps the promise to members, and it gives moderators the time that the feature is for.

### 3. Change to the logical revocation of ADR-007

Today the key resolver returns no key after the shredding request. Option B needs one narrow exception: the evidence capture of FDR-068 may get the key of a user whose shredding request exists while the physical keys exist. No other caller gets it.

**Recommendation:** Amend ADR-007 with this exception when the feature is planned. The exception must be in one place in the key resolver, with a test that every other caller still fails closed.

### 4. Undo

A delay could also let an administrator cancel a deletion, for example after an account takeover. This needs a reversible shredding request, which changes the privacy boundary of ADR-007 much more.

**Recommendation:** No undo in this feature. Record it as an open question.

### 5. Scheduling

The destruction job must wait until the end of the delay. A repeated or late job has no effect, because the deletion protocol is idempotent.

**Recommendation:** Use the "not before" time in `pkg/jobs` that account suspension (FDR-065, decision 3) proposes.

## Gates

- `server.manage` (exists) — set the crypto-shredding delay.

## Related

- **ADRs:** ADR-007, ADR-123
- **FDRs:** FDR-018, FDR-038, FDR-056, FDR-065, FDR-068, FDR-069

## Open Questions

- Should an administrator be able to cancel a deletion during the delay? See decision 4.
- Should an administrator be able to choose "Shred now" for one deletion, for example on request of the user?
