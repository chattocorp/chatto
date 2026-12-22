# ADR-135: Project the Custom Emoji Catalogue from EVT

**Date:** 2026-12-22

## Status

Proposed.

## Context

A server needs a consistent answer when two members register the same name on different replicas. Messages contain shortcode text. Reactions use names and can include unknown names from imports. A separate writable catalogue would require coordination with event replay and asset deletion.

## Decision

Use one server-wide emoji aggregate. Store only durable catalogue facts in EVT. Creation records a stable ID, name, owner and immutable asset references with display metadata. Image replacement records new asset references and metadata for the same ID. Preserve name and ownership. Deletion identifies the emoji and releases its name. Derive audit entries for all three operations from the same facts, including the actor, time and registered name. Include bot actions. Use existing event metadata for identity and time. Do not write a separate KV catalogue, name reservation or upload progress record.

### Server projection

Make the catalogue a component of `ServerContentView` (ADR-089). Capture the metadata and sync cursor together under its apply barrier. Index active entries by stable ID and ASCII lowercase name. Preserve the registered spelling. Use the same folded key to reserve built-in names and aliases. Recompute conflicts on catalogue upgrades. Suppress conflicting custom resolution while retaining the entry for management. Keep built-in matching case-sensitive. Check registration against the built-in catalogue including aliases and the current aggregate projection. Append with the expected aggregate sequence. After a conflict, catch up and repeat validation. Wait for the local `ServerContentView` projector to apply the write before returning success.

Resolve ownership from the creator account, including a bot account directly. Derive loss of ownership from account deletion during live processing and replay. Drop the creator link in the current view and restrict further management to `emoji.manage`. Do not cascade deletion or transfer rights to a bot's human owner.

Validate new reactions against built-in or active custom names. Keep replay, imported reaction reads and reaction removal independent of the current catalogue. Store new custom reactions under the registered spelling. Resolve historical text and imported names against the current catalogue. Group case variants for display without counting an actor twice. For a resolved custom name, count the group once toward the per-user reaction limit. Adding is idempotent across variants. Remove all of that actor’s original keys in the group. Preserve exact-key operations for unresolved names. Never rewrite a message or reaction on catalogue deletion.

### Assets

Apply the shared limiter (ADR-131) before processing. Use one account bucket for creation and replacement across replicas, including bots. Keep rate accounting outside the catalogue. Enforce the fixed limits in FDR-071 without per-server or per-user count quotas.

Reuse the existing GIF inspection and decoding safeguards. Share improvements with attachments while keeping emoji limits and attachment video policies separate. Verify format and dimensions from the data. Bound frame count and full canvas width × height × frame count before decoding all frames. Composite frames before applying a common crop or fit. Preserve timing, transparency and looping without video processing. Strip extraneous metadata, generate a still from the first displayed frame and discard the original.

Write processed images and still previews to the currently configured asset backend (ADR-021). Record the storage pointer for each object. Read and delete through that object's recorded backend even after configuration changes. Do not migrate existing assets automatically.

Store the assets before committing creation or replacement. Publish only committed entries. Reconcile abandoned uploads against committed references after a grace period. Resolve uncertain writes before cleanup. After deletion or replacement, stop serving obsolete references and retry cleanup idempotently. Never remove the previous image before a replacement commits. Replay must rebuild metadata without downloading images or repeating storage side effects.

### Public catalogue

Project a public allowlist of names, image links and required display metadata for the entire active catalogue. Use bounded pages for public reads. Serve cacheable images and stills with versioned URLs. Never expose storage pointers, creator data, timestamps or management fields in this view. Use the same resolver for pre-registration content and signed-in messages. Cached copies can outlive deletion.

### Client projection

Sync active metadata in bounded batches at one consistent cursor. Apply subsequent semantic additions, replacements and removals in the shared client store for that server. Resume after reconnect or replace the catalogue from a fresh sync if the cursor expires. Clear it on account reset. Keep image bytes out of sync payloads and load them on demand.

Key custom status selections, recent emoji and recent quick reactions by server and stable ID. A replacement refreshes those images. A deletion invalidates the selections without clearing status text. Reusing the name cannot restore them.

Keep the status write requirement for both text and an emoji (FDR-022). Resolve the selected ID on reads. After deletion, updated clients display text without an image until the status expires, changes or is cleared. Preserve the required legacy emoji field. Propose a neutral Unicode marker (💬) for older clients for both active and deleted custom selections. Verify this fallback and the additive ID representation during protocol review.

The frontend derives picker results, autocomplete, management and rendering from this store. Refresh rendered messages when the catalogue changes. Preserve readable shortcode fallbacks. Advertise support through `ServerDiscoveryService.ListFeatures` with a localized name and description. Hide creation controls when support is absent. Verify old clients can consume the sync and realtime changes before choosing the wire representation.

## Consequences

Replay restores the catalogue from EVT. Recovery also needs the referenced assets. Serializing registration and deletion per server simplifies uniqueness checks. Reading and rendering emoji requires no catalogue writes.

Name reuse intentionally changes historical rendering. ID-based selections keep their original identity. Test concurrent mixed-case registration, replay after account deletion, historical reactions, storage changes during replacement, failed writes, deletion retries, public field isolation, reconnect gaps and server isolation.
