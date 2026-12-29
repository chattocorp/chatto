# Feature Decision Records

This directory contains Feature Decision Records (FDRs) for Chatto. Each FDR documents one feature: what it does behaviorally, what design decisions shaped it, and the rationale behind those decisions.

FDRs are siblings of the [Architecture Decision Records](../adr/INDEX.md). ADRs cover cross-cutting architectural choices; FDRs cover individual features and the design decisions specific to them.

See [`.agents/skills/fdr/SKILL.md`](../../.agents/skills/fdr/SKILL.md) for the FDR template, writing style, and maintenance workflow.

## Feature maturity

Edit [features.json](../../features.json) and run `mise codegen-features`.
The generator sets the status in each record and this index. Stable features
use the FDR status **Active**. Keep the review date in the record and index.
Give each record one permanent product ID. Published products appear in
`ListFeatures` automatically. Set `introducedVersion` for new products and
omit it for unknown historical releases. Set `clientOnly` to true for app
features that need no dedicated server support. Keep the existing
`discovery` IDs and versions in display order. Add an entry there only for
a separate capability. A product already listed under its own ID in
`discovery` keeps its version there.

Add a name and description in each complete server translation catalog.
Run `mise sync-server-messages` after updating those texts.

## Features

| #                                                           | Feature                               | Status       | Last reviewed |
| ----------------------------------------------------------- | ------------------------------------- | ------------ | ------------- |
| [FDR-001](FDR-001-roles-and-permissions.md)                 | Roles & Permissions (RBAC)            | Active       | 2026-12-22    |
| [FDR-002](FDR-002-replies-and-threads.md)                   | Replies & Threads                     | Active       | 2026-12-27    |
| [FDR-003](FDR-003-thread-reply-echo.md)                     | Thread Reply Echo                     | Active       | 2026-09-18    |
| [FDR-004](FDR-004-message-editing-and-deletion.md)          | Message Editing & Deletion            | Active       | 2026-12-22    |
| [FDR-005](FDR-005-reactions.md)                             | Reactions                             | Active       | 2026-12-28    |
| [FDR-006](FDR-006-mentions.md)                              | @Mentions                             | Active       | 2026-11-02    |
| [FDR-007](FDR-007-direct-messages.md)                       | Direct Messages                       | Active       | 2026-12-26    |
| [FDR-008](FDR-008-file-attachments-and-video.md)            | File Attachments & Video Processing   | Active       | 2026-12-25    |
| [FDR-009](FDR-009-link-previews.md)                         | Link Previews                         | Active       | 2026-12-04    |
| [FDR-010](FDR-010-typing-indicators.md)                     | Typing Indicators                     | Active       | 2026-10-15    |
| [FDR-011](FDR-011-user-presence.md)                         | User Presence                         | Active       | 2026-09-19    |
| [FDR-012](FDR-012-notifications.md)                         | Notifications                         | Experimental | 2026-12-22    |
| [FDR-013](FDR-013-web-push-notifications.md)                | Web Push Notifications                | Active       | 2026-12-25    |
| [FDR-014](FDR-014-jump-to-present.md)                       | Jump to Present                       | Active       | 2026-12-26    |
| [FDR-015](FDR-015-quick-switcher.md)                        | Quick Switcher (Cmd-K)                | Active       | 2026-12-22    |
| [FDR-016](FDR-016-voice-calls.md)                           | Voice Calls                           | Active       | 2026-12-22    |
| [FDR-017](FDR-017-room-groups-and-sidebar-layout.md)        | Room Groups & Sidebar Layout          | Active       | 2026-12-27    |
| [FDR-018](FDR-018-account-lifecycle.md)                     | Account Lifecycle                     | Active       | 2026-12-26    |
| [FDR-019](FDR-019-room-lifecycle.md)                        | Room Lifecycle                        | Active       | 2026-12-25    |
| [FDR-020](FDR-020-server-branding-and-configuration.md)     | Server Branding & Configuration       | Active       | 2026-09-18    |
| [FDR-021](FDR-021-admin-dashboard.md)                       | Admin Dashboard & System Monitoring   | Active       | 2026-12-20    |
| [FDR-022](FDR-022-user-profile.md)                          | User Profile                          | Active       | 2026-12-28    |
| [FDR-023](FDR-023-authentication-and-sessions.md)           | Authentication & Sessions             | Active       | 2026-12-26    |
| [FDR-024](FDR-024-permission-inspection-tool.md)            | Permission Inspection Tool            | Active       | 2026-08-27    |
| [FDR-025](FDR-025-user-search-and-member-directory.md)      | User Search & Member Directory        | Active       | 2026-09-27    |
| [FDR-026](FDR-026-last-room-memory.md)                      | Last-Room Memory                      | Active       | 2026-06-16    |
| [FDR-027](FDR-027-pwa-and-service-worker.md)                | PWA & Service Worker                  | Active       | 2026-10-26    |
| [FDR-028](FDR-028-operator-api-and-cli.md)                  | Operator API & CLI                    | Active       | 2026-10-26    |
| [FDR-029](FDR-029-chatto-shields.md)                        | Chatto Shields                        | Active       | 2026-08-23    |
| [FDR-030](FDR-030-inline-message-timestamps.md)             | Inline Message Timestamps             | Active       | 2026-10-15    |
| [FDR-031](FDR-031-client-server-compatibility-discovery.md) | Client–Server Compatibility Discovery | Experimental | 2026-12-26    |
| [FDR-032](FDR-032-message-formatting.md)                    | Message Formatting                    | Active       | 2026-12-28    |
| [FDR-033](FDR-033-message-search.md)                        | Message Search                        | Experimental | 2026-12-22    |
| [FDR-034](FDR-034-chatto-desktop.md)                        | Chatto Desktop                        | Experimental | 2026-12-12    |
| [FDR-035](FDR-035-slow-mode.md)                             | Slow Mode                             | Active       | 2026-10-15    |
| [FDR-036](FDR-036-invite-links.md)                          | Invitation Codes                      | Active       | 2026-10-30    |
| [FDR-037](FDR-037-pinned-messages.md)                       | Pinned Messages                       | Active       | 2026-10-12    |
| [FDR-038](FDR-038-bot-accounts.md)                          | Bot Accounts                          | Experimental | 2026-12-25    |
| [FDR-039](FDR-039-message-access-and-interactions.md)       | Message Access & Interactions         | Experimental | 2026-12-19    |
| [FDR-040](FDR-040-backup-and-restore.md)                    | Backup and Restore                    | Active       | 2026-12-26    |
| [FDR-041](FDR-041-transactional-email-delivery.md)          | Transactional Email Delivery          | Active       | 2026-11-17    |
| [FDR-042](FDR-042-chatto-neighbors.md)                      | Chatto Neighbors                      | Experimental | 2026-10-27    |
| [FDR-043](FDR-043-model-context-protocol-integration.md)    | Model Context Protocol Integration    | Experimental | 2026-10-08    |
| [FDR-044](FDR-044-my-threads.md)                            | Threads                               | Active       | 2026-12-22    |
| [FDR-045](FDR-045-realtime-event-stream.md)                 | Realtime Event Stream                 | Experimental | 2026-09-25    |
| [FDR-046](FDR-046-privileged-mode.md)                       | Privileged Mode                       | Active       | 2026-12-23    |
| [FDR-047](FDR-047-first-run-setup.md)                       | First-Run Setup                       | Active       | 2026-10-10    |
| [FDR-048](FDR-048-chatto-mobile.md)                         | Chatto Mobile                         | Experimental | 2026-12-22    |
| [FDR-049](FDR-049-server-gutter.md)                         | Server Gutter                         | Active       | 2026-10-09    |
| [FDR-050](FDR-050-provider-group-roles.md)                  | Provider Group Roles                  | Active       | 2026-10-14    |
| [FDR-051](FDR-051-room-invitations.md)                      | Room Invitations                      | Experimental | 2026-12-22    |
| [FDR-052](FDR-052-message-send-retries.md)                  | Message Send Retries                  | Experimental | 2026-10-08    |
| [FDR-053](FDR-053-history-import-export.md)                 | History Import and Export             | Experimental | 2026-10-26    |
| [FDR-054](FDR-054-room-notices.md)                          | Room Notices                          | Experimental | 2026-10-25    |
| [FDR-055](FDR-055-keyboard-shortcut-help.md)                | Keyboard Shortcut Help                | Active       | 2026-10-28    |
| [FDR-056](FDR-056-background-jobs.md)                       | Background Jobs                       | Experimental | 2026-12-22    |
| [FDR-057](FDR-057-search-during-index-rebuild.md)           | Search During Index Rebuild           | Planned      | 2026-11-17    |
| [FDR-058](FDR-058-atproto-sign-in.md)                       | AT Protocol Sign-In                   | Experimental | 2026-11-12    |
| [FDR-059](FDR-059-client-experimental-features.md)          | Client Experimental Features          | Active       | 2026-11-19    |
| [FDR-060](FDR-060-release-highlights.md)                    | Release Highlights and Changelog      | Active       | 2026-11-22    |
| [FDR-061](FDR-061-server-overview.md)                       | Server Overview                       | Active       | 2026-12-22    |
| [FDR-062](FDR-062-hidden-messages-and-threads.md)           | Hidden Messages and Threads           | Proposed     | 2026-12-02    |
| [FDR-063](FDR-063-user-muting.md)                           | User Muting                           | Proposed     | 2026-12-02    |
| [FDR-064](FDR-064-user-blocking.md)                         | User Blocking                         | Proposed     | 2026-12-02    |
| [FDR-065](FDR-065-account-suspension.md)                    | Account Suspension                    | Proposed     | 2026-12-22    |
| [FDR-066](FDR-066-delayed-crypto-shredding.md)              | Delayed Crypto-Shredding              | Active       | 2026-12-22    |
| [FDR-067](FDR-067-emergency-lockdown.md)                    | Emergency Lockdown                    | Proposed     | 2026-12-02    |
| [FDR-068](FDR-068-message-reports.md)                       | Message Reports                       | Active       | 2026-12-22    |
| [FDR-069](FDR-069-delayed-message-erasure.md)               | Delayed Message Erasure               | Active       | 2026-12-22    |
| [FDR-070](FDR-070-forum-rooms.md)                           | Forum Rooms                           | Active       | 2026-12-28    |
| [FDR-071](FDR-071-custom-emoji.md)                          | Custom Emoji                          | Beta         | 2026-12-23    |
| [FDR-072](FDR-072-feature-catalog.md)                       | Feature Catalog                       | Active       | 2026-12-26    |
| [FDR-075](FDR-075-message-attached-genui.md)                | Message-Attached GenUI                | Experimental | 2026-12-28    |
