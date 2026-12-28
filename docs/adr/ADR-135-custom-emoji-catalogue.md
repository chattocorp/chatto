# ADR-135: Project the Custom Emoji Catalogue from EVT

**Date:** 2026-12-22

## Status

Proposed.

## Context

A server needs a consistent answer when two members register the same name on different replicas. Messages contain shortcode text. Reactions use names and can include unknown names from imports. A separate writable catalogue would require coordination with event replay and asset deletion.

## Decision

Use the server configuration aggregate for the whole catalogue. The subjects are `evt.config.server.custom_emoji_created`, `evt.config.server.custom_emoji_image_replaced` and `evt.config.server.custom_emoji_deleted`. Emoji writes share the expected sequence with server settings. A scan for previous branding also passes these facts. Store only durable catalogue facts in EVT. Creation records a stable ID, name, owner and immutable asset references with display metadata. Image replacement records new asset references and metadata for the same ID. Preserve name and ownership. Deletion identifies the emoji and releases its name. Derive audit entries for all three operations from the same facts, including the actor, time and registered name. Include bot actions. Use existing event metadata for identity and time. Do not write a separate KV catalogue, name reservation or upload progress record.

### Server projection

Make the catalogue a component of `ServerContentView` (ADR-089). Capture each page under its apply barrier after satisfying the requested minimum cursor. Index active entries by stable ID and ASCII lowercase name. Preserve the registered spelling. Use the same folded key to reserve built-in names and aliases. Recompute conflicts on catalogue upgrades. Suppress conflicting custom resolution while retaining the entry for management. Keep built-in matching case-sensitive. Enforce name syntax on writes. During replay, require a nonempty name and unique keys at creation. Apply replacement and deletion by ID. Their names are audit data. Check registration against the built-in catalogue including aliases and the current aggregate projection. Append with the expected aggregate sequence. After a conflict, catch up and repeat validation. Wait for the local `ServerContentView` projector to apply the write before returning success.

Resolve ownership from the creator account, including a bot account directly. Derive loss of ownership from account deletion during live processing and replay. Detach the account at `UserKeyShreddingRequestedEvent` even if erasure is delayed (FDR-066). Also handle `UserAccountDeletedEvent` for older streams. Drop the creator link in the current view and restrict further management to `emoji.manage`. Do not cascade deletion or transfer rights to a bot's human owner.

Validate new reactions against built-in or active custom names. Keep replay, imported reaction reads and reaction removal independent of the current catalogue. Store new custom reactions under the registered spelling. Resolve historical text and imported names against the current catalogue. Group case variants for display without counting an actor twice. For a resolved custom name, count the group once toward the per-user reaction limit. Adding is idempotent across variants. Remove all of that actor’s original keys in the group. Preserve exact-key operations for unresolved names. Never rewrite a message or reaction on catalogue deletion.

### Assets

Apply the shared limiter (ADR-131) before processing. Use one account bucket for creation and replacement across replicas, including bots. Keep rate accounting outside the catalogue. Enforce the fixed limits in FDR-071 without per-server or per-user count quotas.

Reuse the existing GIF inspection and decoding safeguards. Share improvements with attachments while keeping emoji limits and attachment video policies separate. Verify format and dimensions from the data. Bound frame count and full canvas width × height × frame count before decoding all frames. Composite frames before applying a common crop or fit. Preserve timing, transparency and looping without video processing. Strip extraneous metadata, generate a still from the first displayed frame and discard the original.

Write processed images and still previews to the currently configured asset backend (ADR-021). Record the storage pointer for each object, including the actual S3 bucket. Resolve public image requests through the current catalogue entry and its version. Probing storage by object ID alone can serve an obsolete image or use the wrong bucket. Read and delete through that object's recorded backend even after configuration changes. Keep the S3 endpoint, credentials with access to previous buckets and path prefix configured when switching to NATS. Keys are relative to that prefix. Do not migrate existing assets automatically.

Store the assets before committing creation or replacement. Publish only committed entries. Enqueue an `emoji_upload_check` job before the first upload. After an hour, catch up with the server configuration sequence and remove only unreferenced uploads. The command deadline is two minutes. This covers a crash or a lost append acknowledgement. On replacement or deletion, the fact includes the previous image pair for the retryable `emoji_cleanup` job. Resolve uncertain writes before cleanup. After deletion or replacement, stop serving obsolete references and retry cleanup idempotently. Never remove the previous image before a replacement commits. Replay must rebuild metadata without downloading images or repeating storage side effects.

### Rendering before sign-in

Resolve only shortcodes used in the returned server description and welcome message. Scan the description as plain text. For the welcome message, respect the Markdown boundaries and exclusions in FDR-032, including code and link destinations. Look up distinct ASCII-folded names in the local index. Omit built-ins, unknown names, deleted entries and conflicts. The work and response size depend on the bounded profile text rather than the size of the catalogue.

Keep both source strings unchanged. Use the existing client resolver with this subset for the current server only. Fall back to literal shortcodes when display data is missing, including on older servers. Never resolve another server's description against this subset. Public image and still URLs remain cacheable and versioned. Cached copies can outlive deletion.

### Protobuf contracts

- In the stored EVT union, use tags 960–962 for `CustomEmojiCreatedEvent`, `CustomEmojiImageReplacedEvent` and `CustomEmojiDeletedEvent`. Record the owner in `creator_id` and the acting account in the event envelope. Each fact carries the stable ID and immutable name for audit. Creation and replacement embed a processed `AssetRecord` and, for animation, a still. Omit the original filename.
- Add `repeated chatto.api.v1.CustomEmojiDisplay custom_emojis = 4` to `chatto.discovery.v1.GetServerResponse`. Return one entry per used emoji across both texts, with registered name, image URL and optional still URL. Keep IDs, storage pointers, creator data, timestamps and management fields out of this type. Discovery provides no catalogue listing or arbitrary name lookup.
- Authenticated `CustomEmojiService` offers List, Get, BatchGet, Create, ReplaceImage and Delete operations. The canonical resource adds ID, optional creator ID, creation time, selection availability and viewer-specific replacement and deletion availability. Commands recheck authority. Reuse `ImageUpload` with an optional square in oriented source pixels. Use stable IDs for mutations of existing entries.
- Realtime protocol 4 uses three independent public payloads (tags 77–79), each with the affected ID. Deletion also carries the registered name. Older clients can skip these variants and retain their cursor. Do not send storage records, viewer-specific resources or the full catalogue in realtime frames.

### Client projection

Subscribe first. Buffer changes after the caught-up cursor. List up to 500 entries per page in stable ID order with an exclusive `after_id`. Send the same `Chatto-Realtime-Minimum-Cursor` on each page. This is a lower bound. Pages can include later changes. Stage the results, reconcile buffered changes in order and prevent late reads from restoring deleted IDs. Resume after reconnect or restart the list if recovery fails. Clear the store on account reset.

Hydrate additions and replacements with BatchGet (up to 100 IDs) at the event's minimum cursor. Use the name in the deletion event even if the client has not loaded the ID yet. Registration and deletion can merge or split groups. Refetch affected loaded reactions because preview user IDs cannot establish distinct counts. Refresh action availability on permission changes and clear creator links on account deletion. Load images on demand.

Key custom status selections, recent emoji and recent quick reactions by server and stable ID. A replacement refreshes those images. A deletion invalidates the selections without clearing status text. Reusing the name cannot restore them.

Use a required `EmojiRef emoji_ref = 4` in both public status messages. Its required `value` oneof selects a Unicode emoji or a custom emoji ID. Reserve the former field number 1 and name `emoji`. This is an intentional pre-1.0 API break under ADR-045. Update clients and servers together for status reads and writes. Other features keep the existing connection floor.

Keep the persisted Unicode field at tag 1. Custom status events store only the stable ID at tag 4 for a custom selection. Map the ID first when reading a development event that contains both fields. No placeholder or migration is required.

Only `ALLOWED` in `CustomEmoji.selection_availability` permits new selections and name matching. Keep returning the ID after catalogue deletion. Once the catalogue is loaded, hide the missing image and retain text and expiry. A built-in name conflict blocks new selections but leaves existing ID-based statuses unambiguous.

Keep `ListFeatures` advisory. Gate the bundled client by the server release that introduces support and handle `UNIMPLEMENTED` with literal shortcodes and unavailable controls. Preserve the existing connection floor.

## Consequences

Replay restores the catalogue from EVT. Recovery also needs the referenced assets. Serializing registration and deletion per server simplifies uniqueness checks. Reading and rendering emoji requires no catalogue writes.

Name reuse intentionally changes historical rendering. ID-based selections keep their original identity. Test concurrent mixed-case registration, replay after account deletion, historical reactions, storage changes during replacement, failed writes, deletion retries, public field isolation, reconnect gaps and server isolation.
