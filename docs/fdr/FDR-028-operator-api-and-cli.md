# FDR-028: Operator API and CLI

**Status:** Deprecated
**Last reviewed:** 2026-12-23

## Overview

The CLI uses public ConnectRPC per [ADR-139](../adr/ADR-139-public-api-principals.md).
Set `CHATTO_SERVER_URL` and supply `CHATTO_API_KEY` through the environment.
Only the local Operator API and `chatto operator …` commands are deprecated.
They keep their commands, prompts, output, socket configuration and import
journal format through 0.7.x. Remove both in 0.8.0. New top-level commands
use the public API, even when the socket is enabled.

## Behavior

- Configure a system key for provisioning, recovery and imports. The server checks its verifier, source address and procedure before dispatch. It records the configured name on writes. Mapped historical actors retain their identities.
- Use `chatto.admin.v1.AdminUserService` to create, list and look up users by ID, login or verified email.
- Operators can update login and display name, set passwords, delete users, add verified email addresses, assign and revoke roles, and clear a user's username-change cooldown.
- Operators can list, link, and unlink external sign-in identities for an
  existing human account. Lists include stale links, their issuer and subject,
  and whether a configured provider accepts their identity namespace. This
  indicator does not test provider reachability or account status. Historical
  hash-only links have no known namespace and are not counted as available.
- Linking requires an explicit account, configured provider, and exact subject.
  The operator must verify ownership. Chatto uses the provider's current
  namespace and refuses an identity owned by another account. Repeating a link
  to the same account succeeds without another identity change.
- Unlinking requires the stored identity hash. Another configured identity or
  an enabled password sign-in method must remain. A stored password does not
  count when password login is disabled. Existing sessions stay valid.
- These commands can recover an account after an issuer change while password
  login remains disabled. The operator links the verified current identity,
  checks SSO login, and then removes the old link. Account history is retained.
- The CLI groups account commands under `chatto user ...`, for example `chatto user create`, `chatto user get --email`, and `chatto user clear-username-cooldown`.
- `chatto room list` shows active and archived channel rooms without a user session or room membership. Operators can filter by the exact stored name. Each result includes the room ID, name, description, group ID, and archived state.
- Room pages use stable room ID order and include a total count and next-page status. Pages are live reads; room changes between requests can move results between offsets. A repeated read is safe.
- `chatto room create` creates a channel as the system actor with normal name and description checks. An omitted group selects the current default group.
- `chatto room member add` adds an existing user as an explicit member of a channel room. An existing membership succeeds without another join fact. Missing resources, DM rooms, archived rooms, universal rooms, and active suspensions prevent the add.
- `chatto asset upload` reads a local file, uploads it in bounded chunks, and returns a room-scoped asset ID owned by the mapped author. It uses normal attachment size, processing, storage, and pending-asset cleanup. The upload fact records the system actor. The CLI does not fetch source URLs.
- `chatto message import` creates one encrypted historical message in an active channel. The event records the system actor and the mapped author separately. It preserves source creation and optional edit times, a same-room reply reference, attachment IDs, and an exported preview. It does not fetch preview URLs or infer thread membership from a reply.
- `--create-thread` establishes an empty thread on the imported root. `--thread-id` takes the root message ID, places a reply in its thread, and establishes the thread if necessary. These options are mutually exclusive. A root must be a message in the same room, not a reply or channel echo. Imports preserve source placement independently of the room's interactive threading mode. They do not create channel echoes.
- `--deleted` imports a native tombstone atomically, without a stored body. Body, attachments, preview, and edit time must be absent. Source creation time and author are retained; the retraction records import time, not an unknown source deletion time. The retraction uses ordinary live delivery and reconnect replay. Historical replies may target deleted roots. Retries use the same bounded identity reservation, and deleted state is part of the request fingerprint. No temporary visible placeholder or later cleanup is required.
- `chatto message import-reaction` records an existing user as the reactor on a channel message or thread reply, including a deleted message. Reactions remain visible on native tombstones. Channel echoes resolve to their original reply. Repeating the same user/message/emoji succeeds without another reaction fact, including concurrent requests. The import bypasses membership and interactive reaction-count limits, but requires an active channel, existing user, valid message, and supported emoji. It does not notify users or send live reaction frames. The event time is the import time; the command does not invent a source reaction time.
- `import-reaction` also accepts individual room join and leave event IDs. The same retry and historical suppression rules apply. These reactions are stored for import fidelity; the public timeline API and bundled frontend do not expose them. CHIEF does not yet support these targets.
- Historical message facts do not create notifications, unread activity, thread follows, webhook deliveries, or live message-post frames. Projections retain this rule during replay. With `--idempotency-key UUID`, exact retries return the same message ID within a fixed 30-minute window. Changed arguments conflict; retries do not extend the window. Without a key, each success creates a new message. Import scripts own source mappings and must stop uncertain retries before expiry.
- Use an HTTPS origin or an HTTP loopback IP. The client refuses redirects and does not discover a socket or read server configuration.
- Use `--resume-operator-socket PATH` only to identify an existing import journal. Verify the destination before switching. The new binding excludes credentials so operators can rotate keys.
- Password-setting commands prompt on interactive terminals when a password flag is not supplied. Non-interactive use must pass the password explicitly with `--password-stdin`, `--password-file`, or `--password`.
- User deletion is irreversible and requires `--yes` in non-interactive use.
- Development and test builds provide `chatto seed` to add reproducible
  synthetic users, channels, messages, and thread replies. The development
  service requires a system key. The development task creates a private key
  in the data root for direct loopback requests unless keys are configured. Counts and a random
  seed select the dataset. Room membership varies. Joins and some leaves occur
  between messages; authors are current members. Each room keeps at least one
  member. The manifest lists final generated members. Activity is ordered
  without artificial waits or backdated timestamps by default. Optional
  notification fixtures add historical mentions, replies, and reactions for an
  existing login over 1–30 days. They include message targets, room membership,
  followed reply threads, and mixed read states. They use in-app delivery only.
  Accounts have no password or owner role. JSON output provides the created IDs
  and content for later operations and test assertions.
- `mise seed -- --avatar-dir PATH` optionally reads JPEG, PNG, and WebP files
  in filename order and cycles them across generated users. The image pool is
  limited to 50 files and 2 MiB in total after the CLI converts them to avatar
  size. Input files use the normal image upload limit. Images use normal Chatto avatar
  storage. This local-file mode makes no requests to external image providers.
  Image headers are checked before seeding; a later decode or storage failure
  can still leave a partial dataset.
- `--pravatar` is an alternative to `--avatar-dir`. Before seeding, the CLI
  downloads up to 20 portraits from `i.pravatar.cc`, with bounded response sizes,
  a request timeout, and HTTPS redirects restricted to that host. Keys contain
  only the seed and image index. The provider receives these keys and the CLI's
  source IP address; no account names or credentials are sent. Larger datasets
  cycle the pool. Downloads must succeed before writes start, without automatic
  retries. Images are stored in Chatto, so clients do not contact Pravatar.
  Seeding without either avatar option has no image-provider requests.
- A pinned data generator supplies natural names, room topics, and text. Visible
  resources contain no dataset labels or message markers. Tests use IDs and
  content from the manifest. Existing name collisions receive numeric suffixes.
- Seeding retains existing data and adds a dataset on each call. A failed
  run can leave partial data and must not be retried automatically. Release
  builds do not provide seeding. Tests can call a test-only HTTP wrapper and
  create cookie sessions for generated users without password setup.

## Design Decisions

### 1–5. Public transport and migration

**Decision:** Use the public listener and [system keys](FDR-073-system-api-keys.md)
for new automation. Until 0.8.0, `[operator_api]` can enable a separate Unix
socket at `/tmp/chatto/operator.sock` or the configured path. The default is off.
The server requires a private parent directory and socket mode `0600`.
Socket clients need filesystem access and receive no system key identity.

**Why:** Operators can test remote access before changing local recovery scripts.

**Tradeoff:** Both transports must honor the same import receipts. The public
CLI changes a legacy journal binding only after an authenticated check, before
any write. Validation leaves the binding unchanged. A migrated journal cannot
be resumed through the socket.

### 6. Development data uses ordinary domain operations

**Decision:** Synthetic data uses the existing account, membership, and message
operations, with normal encryption and message permission checks. Content and
relationships are reproducible; IDs and timestamps are not fixed.
**Why:** Test and demonstration data must behave like real conversations,
including thread state and live updates.
**Tradeoff:** This costs more than direct event injection. The fixed performance
fixture remains separate so its workload stays comparable.

### 7. Operator channel lookup

**Decision:** Channel lookup includes archived rooms and retains distinct results when names match. It uses room ID order for pages.
**Why:** A script must recover stable IDs after an interrupted operation. Archived rooms and names that match more than one room must not be hidden or guessed away.
**Tradeoff:** Offset pages can shift when rooms change during a scan. Scripts can repeat the read and compare IDs.

### 8. Channel creation and import scripts

**Decision:** Channel creation accepts room fields and returns the created room ID. Import scripts keep their own mapping from source IDs to Chatto IDs and use channel lookup to recover from an uncertain response.
**Why:** Source identity and retry policy belong to each import script. The CLI provides room creation and lookup without storing external source keys.
**Tradeoff:** A script must resolve name matches when recovering an ID after a lost response. A repeated create request with the same name returns a conflict.

### 9. Operator channel membership

**Decision:** The CLI adds explicit channel members through the existing membership operation as the system actor. A repeat for a current member returns the member without another join fact.
**Why:** Import scripts must make mapped users members before they can refer to them as historical room participants. Membership is already a set in Chatto, so no import source key is needed.
**Tradeoff:** The operation keeps normal room limits: it cannot add explicit members to archived, universal, or DM rooms, and it cannot bypass an active room suspension.

### 10. Attachment upload

**Decision:** The CLI uses the existing chunked asset lifecycle with a private upload-session marker. The operator can upload for an existing author in an active channel without a user session, room membership, or RBAC permission. The asset belongs to the author and the creation fact records the system actor. Account credentials cannot use private sessions.
**Why:** An import script needs an asset ID before it creates a historical message. Reusing the upload lifecycle preserves configured size limits, checksums, media processing, storage, and cleanup.
**Tradeoff:** An interrupted upload may leave temporary chunks until session cleanup. A lost completion response may leave an unattached asset until the pending-asset window expires. A new command run may create another asset; the script owns retry decisions.

### 11. Historical message import

**Decision:** Historical imports use normal message encryption and attachment storage. Each message keeps the mapped author and records the import as a system action. A reply reference alone stays in the channel timeline. Explicit thread placement creates a real thread reply; explicit thread creation can establish an empty thread. Neither follows the thread or creates new message activity, including after a server restart.
**Why:** Scripts need source-time messages that ordinary readers can use without causing new attention or read activity.
**Tradeoff:** Keyed imports share the bounded retry mechanism in [ADR-117](../adr/ADR-117-message-post-idempotency.md). After 30 minutes, the same key can create another message. The script must retain returned IDs and reconcile older uncertain requests. Completed keyed imports return their original ID after archival or retraction under operator authority. Message order follows import order. All replicas must support historical imports and import keys before retries can rely on them.

### 12. Operator external identities

**Decision:** Operators manage individual account identity links through
configured providers. They cannot transfer another account's identity or
infer ownership from email. New identity changes record the system actor.
**Why:** Recovery, provider migration, and account provisioning need the same
account operation. Operators can restore SSO access without adding a password
or enabling password login across the server.
**Tradeoff:** The operator verifies the provider subject. Namespace availability
comes from this replica's configuration, not a provider health check. A bulk
issuer migration still needs explicit subject mappings and a separate design.

### 13. Historical reaction membership

**Decision:** Reaction imports record the mapped reactor separately from the system actor. They preserve membership without requiring a source timestamp and bypass the interactive reaction-count limit. Repeating an existing reaction is a no-op. Ordinary reaction removal still works for the mapped user.
**Why:** Exports such as Slack's can list reactors without reaction times. Imported history must not create new attention or lose existing reactions because current posting limits differ.
**Tradeoff:** Reaction ordering uses import time. All replicas must understand historical reaction attribution and suppression before import starts. Earlier binaries must not serve imported reaction state; they would attribute it to the system actor.

## Permissions

The current CLI uses the authority of the supplied key. System keys follow
[FDR-073](FDR-073-system-api-keys.md). Account keys retain account permissions.
In Docker, pass both CLI variables only to the client process.

## Related

- **ADRs:** [ADR-139](../adr/ADR-139-public-api-principals.md), ADR-042 (protobuf-first public API), ADR-044 (ConnectRPC service conventions), ADR-085 (user-scoped MCP integration), [ADR-119](../adr/ADR-119-portable-history-interchange.md) (CHIEF)
- **FDRs:** FDR-018 (Account Lifecycle), FDR-021 (Admin Dashboard & System Monitoring), FDR-023 (Authentication & Sessions), FDR-043 (Model Context Protocol Integration), [FDR-053](FDR-053-history-import-export.md) (History Import and Export)
