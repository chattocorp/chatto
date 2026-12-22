# ADR-135: Project the Custom Emoji Catalogue from EVT

**Date:** 2026-12-22

## Status

Proposed.

## Context

A server needs a consistent answer when two members register the same name on different replicas. Messages contain shortcode text. Reactions use names and can include unknown names from imports. A separate writable catalogue would require coordination with event replay and asset deletion.

## Decision

Use one server-wide emoji aggregate. Store only durable catalogue facts in EVT. Creation records a stable ID, name, owner and immutable asset references with display metadata. Deletion identifies the emoji and actor. Use existing event metadata for identity and time. Do not write a separate KV catalogue, name reservation or upload progress record.

### Server projection

Make the catalogue a component of `ServerContentView` (ADR-089). Capture the metadata and sync cursor together under its apply barrier. Derive active entries by ID and name, ownership and any required deletion history from EVT. Check registration against the built-in catalogue including aliases and the current aggregate projection. Append with the expected aggregate sequence. After a conflict, catch up and repeat validation. Wait for the local `ServerContentView` projector to apply the write before returning success.

Validate new reactions against built-in or active custom names. Keep replay, imported reaction reads and reaction removal independent of the current catalogue. Never rewrite a message or reaction on catalogue deletion.

### Assets

Use existing asset storage (ADR-021) for processed images and still previews. Validate actual format, dimensions, frame count and cumulative decoded pixels before expensive processing. Preserve GIF timing, transparency and loop behavior independently of attachment video processing.

Store the assets before committing creation. Publish only committed entries. Reconcile abandoned uploads against committed references after a grace period. Resolve uncertain writes before cleanup. On deletion, revoke access through the catalogue and retry physical removal idempotently. Replay must rebuild metadata without downloading images or repeating storage side effects.

### Client projection

Include active metadata in the server sync at a consistent cursor. Apply subsequent semantic additions and removals in the shared client store for that server. Resume after reconnect or replace the catalogue from a fresh sync if the cursor expires. Clear it on account reset. Keep image bytes out of sync payloads and load them on demand.

The frontend derives picker results, autocomplete, management and rendering from this store. Refresh rendered messages when the catalogue changes. Preserve readable shortcode fallbacks. Advertise support through `ServerDiscoveryService.ListFeatures` with a localized name and description. Hide creation controls when support is absent. Verify old clients can consume the sync and realtime changes before choosing the wire representation.

## Consequences

Replay restores the catalogue from EVT. Recovery also needs the referenced assets. Serializing registration and deletion per server simplifies uniqueness checks. Reading and rendering emoji requires no catalogue writes.

A stable catalogue ID alone cannot distinguish occurrences of a reused name in stored text. Resolve account deletion, bot ownership, catalogue size bounds, historical names and future built-in collisions before freezing the contract. Test concurrent registration, restart, interrupted storage writes, deletion retries, reconnect gaps and server isolation.
