# FDR-071: Custom Emoji

**Status:** Proposed
**Last reviewed:** 2026-12-22

## Overview

Members can add images to their server and use them by name in messages and reactions. This proposal covers individual emoji, including animated GIFs.

## Behavior

- Choose an image and a name from the emoji picker. Preview the result before uploading. Show a specific error for an invalid image, an excessive size or a reserved name. Keep the selection so the user can correct a name.
- Show a server section in the picker. Let a user with upload permission add the first emoji from the empty section. Include the same names in autocomplete.
- Insert the shortcode, for example `:hmans:`, in either editor. Apply the existing Markdown boundaries and code exclusions in FDR-032 to messages, replies and edits.
- Show the image in messages, reaction counts and reaction details. Use the shortcode as accessible text and as a fallback while the image is unavailable. Keep existing reactions countable and removable after deletion.
- Play animated GIFs even when server video processing is off. Show a still image when the user requests reduced motion. Keep picker previews still until hover or keyboard focus.
- List emoji in server settings. Show the name, preview, creator and permitted actions. A deletion removes the image from use across the server. Connected clients update without a reload.
- Exclude packs, built-in overrides, stickers, user status, larger emoji-only messages and quick reaction settings.

## Design Decisions

### 1. Reserve built-in names

**Decision:** Each server has its own names. Proposed syntax is 2–64 lowercase ASCII letters, digits, underscores or hyphens. Match exactly. Reserve built-in names and aliases also in lowercase. Reject duplicates and every built-in name and alias, including `heart` and `+1`. Offer creation and deletion only in the first version.

**Why:** Members can rely on built-in shortcodes across servers. Another server can use the same custom name for a different image.

**Tradeoff:** A member must choose another name when a name is taken.

### 2. Separate creation from moderation

**Decision:** Use only the distinction between creation and management from FDR-038. Bot account deletion and ownership transfer rules do not apply by analogy. Creators can delete their own emoji even after they lose permission to upload. Managers can delete any emoji.

**Why:** Operators can delegate moderation independently of uploads.

**Tradeoff:** Revoking upload permission leaves control of earlier uploads with their creator.

## Gates

- Proposed server permission `emoji.create` allows registration.
- Proposed server permission `emoji.manage` allows management of all existing emoji. Neither permission grants the other.
- Follow the bot defaults on fresh servers. Grant both to admin. The owner override applies. Other members need an explicit grant. Existing servers receive no automatic grants on upgrade (ADR-113).
- Use existing posting and reaction permissions for use. Reading an emoji gives no access to messages.

## Open Questions

- What happens when the creator deletes their account? The proposal is to keep the emoji, show a deleted creator and require `emoji.manage` for deletion. If bots can upload, should the bot or its human owner own the emoji?
- What per-server count or sync size limit keeps the initial catalogue bounded?
- Can a deleted name be reused? Reserving it prevents a replacement from changing old messages but consumes names permanently. Decide how to treat earlier literal shortcodes, imported reactions and future additions to the built-in catalogue.
- Test these candidate limits with real GIFs before adoption. Accept PNG, JPEG, static WebP and GIF up to 2 MiB and 2048 × 2048 pixels. Fit inside 128 × 128 pixels without stretching or enlarging. Target PNG or animated GIF up to 256 KiB and at most 100 frames. Reject output above either limit. Set a separate decoded pixel budget.

## Related

- **ADRs:** ADR-113 (upgrade grants), [ADR-135](../adr/ADR-135-custom-emoji-catalogue.md) (proposed catalogue)
- **FDRs:** FDR-001 (permissions), FDR-005 (reactions), FDR-032 (message formatting), FDR-038 (bot ownership)
- **Issue:** [#3032](https://github.com/chattocorp/chatto/issues/3032)
