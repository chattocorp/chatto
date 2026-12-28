# FDR-066: Delayed Crypto-Shredding

**Status:** Active
**Last reviewed:** 2026-12-22

## Overview

Account deletion revokes access immediately. The operator can give reviewers time to finish a review of a message that a member already reported. See [#2276](https://github.com/chattocorp/chatto/issues/2276).

## Behavior

- Set `core.deletion_grace_days` to an integer from 0 to 30. Zero is the default and starts cleanup immediately. Each day is 24 hours. The same setting applies to edits, retractions and message attachments (FDR-069).
- Show the configured delay in the account deletion dialog. Deletion is final. There is no restore operation.
- On a durable request, remove access to the account, profile and messages immediately. Invalidate ordinary key lookups and cached access as in ADR-007.
- During the delay, only a reviewer of an open case can read the specific version that a member shared (FDR-068). An earlier deadline for that version still applies. No report can extend a deadline.
- At expiry, deny that read even if cleanup has yet to run. The durable job destroys the wrapping keys and removes the key records. Retry failures until completion.

## Design Decisions

### 1. Record the deadline once

Store the absolute deadline in the shredding request. A restart, retry or configuration change cannot move it. An absent deadline means immediate cleanup, including for earlier records.

### 2. Keep the exception local

Only the private report reader may resolve a retained message key. Keep it out of ordinary caches. Do not retain a separate moderation key for the original content.

## Gates

Only the operator can change server configuration. Account deletion permissions stay as in FDR-018. Review permissions stay as in FDR-068.

## Related

- **ADRs:** ADR-007, ADR-123
- **FDRs:** FDR-018, FDR-038, FDR-056, FDR-065, FDR-068, FDR-069
