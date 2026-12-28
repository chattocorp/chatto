# Operator API migration inventory

Baseline `63fab2268a`. [ADR-139](../adr/ADR-139-public-api-principals.md) defines the target.
The public contracts now cover all production rows. New commands and first-party tools use public ConnectRPC. The optional socket and legacy commands remain available through 0.7.x. The table classifies each change
against the baseline. The [system key guide](../../apps/docs-website/src/content/docs/guides/operations/security.mdx#system-api-keys)
lists the enabled procedures.
The socket implementation has 29 production operations, one development operation and one retired declaration. Each row below is a separate acceptance test.

Targets use `chatto.admin.v1` unless marked **API** (`chatto.api.v1`).
Reuse means an existing contract now accepts the system principal.
Extend means an additive contract change. New means no equivalent public command.
All production rows must work with a system key. Preserve existing user and bot
access on reused methods. Initially allow only system keys for new administrative
commands, sensitive selectors and historical inputs. A user with the owner role
cannot supply those inputs. Reject them before lookup or mutation.

[System key coverage](../fdr/FDR-073-system-api-keys.md) expands per procedure.
Before adding moderation methods, preserve the configured key name in the
redacted moderation audit view. Keep the action and payload redaction rules.

## OperatorUserService (16)

[Source](https://github.com/chattocorp/chatto/blob/63fab2268a/proto/chatto/operator/v1/users.proto) ·
[AdminUserService](../../proto/chatto/admin/v1/members.proto) ·
[UserService](../../proto/chatto/api/v1/user_service.proto).
Targets without a service name use AdminUserService. CLI paths omit the `chatto` prefix.

| RPC                        | CLI caller                   | Target and parity check                                                                                                                                                                                                                                                                                                                                                                                                         |
| -------------------------- | ---------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| CreateUser                 | user create, import          | New CreateUser. Accept login, display name, optional password, verified email and initial roles. Return AdminMember. Route keyed historical creation to AdminImportService.ImportUser. Reject password or roles with an operation key.                                                                                                                                                                                          |
| ImportUser                 | import                       | New AdminImportService.ImportUser. Preserve operation identity, trusted email matching, optional bot owner and deactivated status. Return the mapped member on retry.                                                                                                                                                                                                                                                           |
| ImportUserAvatar           | import                       | New AdminImportService.ImportUserAvatar. Apply a keyed image to the mapped user. Enforce the 5 MiB input bound and verify retry without a duplicate write.                                                                                                                                                                                                                                                                      |
| ListUsers                  | user list, import            | Reuse ListMembers plus BatchGetMembers for login and display name. Route trimmed searches containing @ to extended GetMember by verified email. Test no match (empty page), hit at offset zero and later offsets (empty page, total one). Preserve order and pagination. Hydrate at most 100 IDs per call, merge roles once and handle disappeared IDs without shifting rows. Check empty pages still include the role catalog. |
| GetUser                    | user get, import             | Extend GetMember. ID and login already exist. Add exact verified email to the target choice. Require exactly one selector. Return member, roles and available permissions. Test absent and conflicting targets.                                                                                                                                                                                                                 |
| AssignRole                 | user role add                | Reuse AssignRole with user ID and role name. Check returned member and assignment on a repeated call.                                                                                                                                                                                                                                                                                                                           |
| RevokeRole                 | user role remove             | Reuse RevokeRole. Check returned member, absent role and owner safeguards.                                                                                                                                                                                                                                                                                                                                                      |
| UpdateUser                 | user update                  | Reuse **API** UserService.UpdateUserProfile with explicit mask for login and display name. Preserve unselected fields. Fetch GetMember for administrative output. Test cooldown, duplicate login and system edits of provider-managed names.                                                                                                                                                                                    |
| SetUserPassword            | user set-password            | Reuse ChangeUserPassword. Return updated member. Operator schema permits 1–128 characters, public schema 8–128. Keep the public minimum. Both use core password validation in bytes. Test multibyte input and exempt only system from fresh authentication. Test session invalidation.                                                                                                                                          |
| DeleteUser                 | user delete                  | Reuse DeleteUser. Preserve confirmation and human target checks. Derive CLI deleted=true from success. Never retry an uncertain deletion automatically.                                                                                                                                                                                                                                                                         |
| AddVerifiedEmail           | user add-email, import       | New AddVerifiedEmail. Add to an explicit human account without a verification challenge. Check uniqueness and return updated member.                                                                                                                                                                                                                                                                                            |
| ClearUsernameCooldown      | user clear-username-cooldown | Reuse ClearUsernameCooldown. Convert empty success to cleared=true in the CLI. Check the next login change.                                                                                                                                                                                                                                                                                                                     |
| ListUserExternalIdentities | user identity list           | New AdminExternalIdentityService.ListUserExternalIdentities. Include stale and hash-only links, issuer, subject, hash, provider ID and type, and current namespace availability.                                                                                                                                                                                                                                                |
| LinkUserExternalIdentity   | user identity link           | New AdminExternalIdentityService.LinkUserExternalIdentity. Require verified ownership by the operator, configured provider and exact subject. Return the link. Same account succeeds on retry, another owner conflicts.                                                                                                                                                                                                         |
| UnlinkUserExternalIdentity | user identity unlink         | New AdminExternalIdentityService.UnlinkUserExternalIdentity by stored hash. Refuse loss of the last enabled sign-in method. Preserve sessions.                                                                                                                                                                                                                                                                                  |
| GetLoginPolicy             | import                       | New GetLoginPolicy. Return the effective maximum login length before mapping names, including validation-only runs. Test nondefault limits.                                                                                                                                                                                                                                                                                     |

## OperatorRoomService (4)

[Source](https://github.com/chattocorp/chatto/blob/63fab2268a/proto/chatto/operator/v1/rooms.proto) ·
[RoomDirectoryService](../../proto/chatto/api/v1/room_directory.proto) ·
[RoomService](../../proto/chatto/api/v1/rooms.proto).
The directory returns viewer state. System listings have no viewer.

| RPC             | CLI caller          | Target and parity check                                                                                                                                                                                                         |
| --------------- | ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| ListRooms       | room list, import   | New AdminRoomService.ListRooms. Return channel Room records including archived channels, exact stored name filter, stable ID order, offset, total and next page. Include private conversations and exclude DMs.                 |
| CreateRoom      | room create, import | Reuse **API** RoomService.CreateRoom for ordinary creation. Resolve omitted group to the default for the system caller. Do not join a synthetic member. New AdminImportService.ImportRoom for keyed creation. Both return Room. |
| AddMember       | room member add     | Reuse **API** RoomService.AddMember. Combine request room ID and returned DirectoryMember. Match existing history visibility. Repeated adds create no join. Reject DMs, archived or universal rooms and suspended targets.      |
| ImportRoomEvent | import              | New AdminImportService.ImportRoomEvent. Preserve operation key, source time, actor and hidden flag for join, leave, name, topic, purpose and archive changes. Return stable event ID.                                           |

## OperatorAssetService (4)

[Source](https://github.com/chattocorp/chatto/blob/63fab2268a/proto/chatto/operator/v1/assets.proto) ·
[AssetUploadService](../../proto/chatto/api/v1/asset_uploads.proto).
`asset upload` uses all four **API** AssetUploadService operations. CHIEF uses create, chunk and complete.
Bind the room, mapped owner, system upload context and historical mode at creation.
GetUpload allows another system key to resume the session. Ordinary callers
cannot continue a system upload by ID, even as the mapped author.

| RPC            | Target and parity check                                                                                                                                                                          |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| CreateUpload   | Extend CreateUpload with system-only import_context for the mapped author and historical mode. Check filename, type, size and digest. Return AssetUpload and record the system actor separately. |
| UploadChunk    | Reuse UploadChunk. Preserve offset, chunk bound, digest check and committed offset on retry.                                                                                                     |
| CompleteUpload | Reuse CompleteUpload. Extract the asset ID from the returned asset. Verify processing and attachment ownership in the destination room.                                                          |
| CancelUpload   | Reuse CancelUpload. Return upload state. Check cleanup after cancellation and abandonment.                                                                                                       |

## OperatorMessageService (5)

[Source](https://github.com/chattocorp/chatto/blob/63fab2268a/proto/chatto/operator/v1/messages.proto). All five are new
AdminImportService methods of the same name. Interactive posting and reaction
commands have different delivery and attribution rules.

| RPC                   | CLI caller              | Parity check                                                                                                                                                                                                                                                         |
| --------------------- | ----------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| ImportMessage         | message import, import  | Return message ID. Preserve mapped author, source actor, creation, edit and deletion times, body, assets, preview without fetching, same-room reply, thread root or thread creation, and atomic tombstone. Test conflicting placement and invalid tombstone content. |
| ImportMessages        | import                  | Resolve reply and thread references by operation key within a batch. Preserve embedded reactions, input order and one result ID per message. Retry after interrupted processing.                                                                                     |
| ImportMessageChange   | import                  | Apply exactly one keyed edit with attachments, deletion, reaction change or thread creation. Preserve actor and event time. Verify resulting history after replay.                                                                                                   |
| ImportReaction        | message import-reaction | Return added flag. Deduplicate concurrent user, target and emoji tuples. Check deleted messages, thread replies, echo resolution and supported join or leave event IDs.                                                                                              |
| ImportReactionChanges | import                  | Apply keyed additions and removals in a room with message, reactor, source actor and timestamp per operation. Retry a partially applied batch without duplicate facts.                                                                                               |

## Other declarations (2)

| Service                                                                                                              | RPC           | Disposition                                                                                                                                                                                                                      |
| -------------------------------------------------------------------------------------------------------------------- | ------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [OperatorSeedService](https://github.com/chattocorp/chatto/blob/63fab2268a/proto/chatto/operator/v1/seed.proto)      | SeedData      | Use `chatto.development.v1.DevelopmentSeedService`. Require system authentication for CLI access. Preserve deterministic fixtures, avatar and notification options, manifest and test harness. Assert absence in release builds. |
| [OperatorImportService](https://github.com/chattocorp/chatto/blob/63fab2268a/proto/chatto/operator/v1/imports.proto) | ImportArchive | Retire the deprecated declaration. No handler exists. Keep archive reading, validation, omission consent and recovery in the CLI.                                                                                                |

## Consumer checklist

- Replaced socket discovery in `cli/cmd/operator.go`, the sample `cli/chatto.toml`
  and `mise.toml`. The CLI uses public clients and environment credentials.
- Migrated `tools/slack/slack-import.py`, interchange instructions,
  `examples/dockercompose` and operator, security, API and environment guides.
- Exercise `tools/dev-seed-smoke.mjs` and both `server.ts` and
  `productionServer.ts` under `apps/frontend/e2e/fixtures` without a socket.
- Retain request size bounds and the system actor claim scope across key rotation.

## Cutover tests

1. Compare public behavior with the pre-cutover fixtures. Compare status codes, CLI JSON,
   target IDs through mappings, actor, resulting facts and read models. Include
   missing targets, invalid input and denied access. Verify search and page
   boundaries with deactivated users, bots and archived channels.
2. Run CHIEF validation without writes. Resume interrupted imports using existing
   progress files and durable operation keys. Preserve the separate 30-minute
   single-message idempotency window, conflict on changed input and no automatic
   deduplication without a key. Test replay without new notifications, unread
   activity, follows, webhooks or live posts. Preserve native retraction delivery.
3. Exercise bootstrap before any human exists, password-disabled identity recovery,
   remote CLI access and credential denial. Keep password prompts, stdin/file input
   and destructive confirmation. Verify secrets stay out of output and logs.
4. Keep the migration guide current for scripts, containers, development tasks, end-to-end
   fixtures and generated clients. Publish the command and configuration mapping.
   Test a supported upgrade with existing bot keys, data and an interrupted import.
   Verify legacy commands against the private socket and reject Operator routes on TCP.

## Removal in 0.8.0

Tracked in [#4394](https://github.com/chattocorp/chatto/issues/4394).

Remove `cli/internal/legacyoperator`, its command registration, the socket listener,
Operator handlers, configuration and schemas. Update the catalog, CI checks,
license coverage and guides. Keep public CLI tests, receipt and upload format
tests, and the legacy journal locator. Check that no socket or Operator route remains.
