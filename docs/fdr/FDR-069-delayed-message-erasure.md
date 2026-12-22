# FDR-069: Delayed Message Erasure

**Status:** Active
**Last reviewed:** 2026-12-22

## Overview

An edit or deletion removes the old version from ordinary views immediately. The shared delay in FDR-066 controls when the server erases obsolete message bodies and message-owned files. See [#2277](https://github.com/chattocorp/chatto/issues/2277).

## Behavior

- The operator sets `core.deletion_grace_days` once for both account and message deletion. Zero starts erasure immediately. The maximum is 30 days.
- Show a nonzero delay when members report or delete content. There is no undo.
- An edit starts the delay for the replaced body. A deletion starts it for the last visible version. Removed attachments follow the same policy. An attachment still in use stays with its message.
- Only an open report can give a reviewer access to an obsolete version. The first applicable deadline ends access. For example, with seven days of retention, an edit on Monday and account deletion on Wednesday leave the earlier version available only until the following Monday at the time of the edit.

## Design Decisions

### 1. Keep a deadline per version

Store the obsolete body ID and deadline on the edit or retraction. Store the file deadline on its deletion fact. Missing deadlines mean immediate cleanup. A cleanup job or startup sweep must respect the deadlines of other versions even when the configuration changes.

### 2. Separate access from cleanup

Search, timelines and normal downloads follow the logical change. The moderation reader checks availability on each read and download. A delayed cleanup job cannot extend access. A report creates no second copy and cannot defer cleanup.

## Gates

The operator controls the delay. Message permissions stay as in FDR-004. Review permissions stay as in FDR-068.

## Related

- **ADRs:** ADR-007, ADR-123
- **FDRs:** FDR-004, FDR-021, FDR-033, FDR-056, FDR-065, FDR-066, FDR-068
