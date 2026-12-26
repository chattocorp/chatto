# FDR-071: Custom Emoji

**Status:** Experimental
**Last reviewed:** 2026-12-23

## Overview

Members can upload individual images, including animated GIFs, for use as emoji on one server. Browsing the server catalogue requires sign-in.

## Behavior

### Choose and display emoji

- Match the size of Unicode emoji in messages, including the larger size for emoji-only messages in FDR-032.
- Show Custom Emoji below Recently Used in the picker. Include custom names in search and autocomplete. Match without regard to case. Insert the registered spelling, for example `:PogChamp:`, in either editor. On hover, show the registered shortcode in a tooltip. Keep manually typed source unchanged.
- Apply the Markdown boundaries and code exclusions in FDR-032 to messages, replies and edits. Show images in reaction counts, details and notifications. Use the shortcode as accessible text and as a fallback if the image is unavailable.
- Use the same picker for personal status. Select either one Unicode emoji or one custom emoji by its stable ID. Deleting the emoji clears only the image. Keep the status text and expiry visible. To save an edited status, select a new emoji. Clearing the status still works.
- Mix custom and built-in emoji in each server's recent lists. Include custom emoji in recent quick reactions. Replacement updates the image. Deletion removes the item. Registering the name again does not restore a previous status or history entry.
- Render emoji in public server descriptions and welcome messages before sign-in or registration. The public profile response includes display data only for custom emoji used in these two texts. Repeated uses and different spellings of the same name share one entry. Image URLs remain public. Missing images fall back to the original shortcode. Cached Neighborhood descriptions keep literal shortcodes until the client gets the profile directly from that server. No extra upload notice or confirmation is required.

### Upload and manage

- Show an add button to users with upload permission, even in an empty picker section. Use the same upload dialog in Server Configuration → Emoji. Show this page to creators with existing emoji and to holders of either emoji permission.
- Show a searchable list with a preview, registered name, creator and permitted actions. Show changes on connected clients without a reload.
- Accept a file selection, drop or paste. Suggest a name from the filename. Preview the result in a sample message at actual display size. Show specific errors for invalid images, limits and name conflicts. Keep the selection while the user corrects a name.
- By default, fit the image inside a square and add transparent padding. Preserve proportions and avoid upscaling. Optionally let the user pan and zoom to crop a square. Apply the same crop to every frame.
- Allow image replacement and deletion. Replacement preserves the ID, name and owner. To change the name, delete the emoji and register a new one.

### Image limits

| Check       | Rule                                                                                                                                                            |
| ----------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Input       | PNG, JPEG, static WebP or GIF, up to 2 MiB and 2048 × 2048 pixels                                                                                               |
| Animation   | At most 100 frames and 16,000,000 pixels summed over full frame canvases                                                                                        |
| Output      | PNG or animated GIF, up to 256 × 256 pixels and 256 KiB                                                                                                         |
| Upload rate | 10 per minute per account, including bots. A burst of 10 refills by one upload every six seconds. Creation and replacement share the limit. Deletion is exempt. |

If the processed image or its still exceeds 256 KiB at a size above 128 pixels, retry both once at 128 × 128. Keep all frames. Reject images that still exceed the limits. Show the retry delay for a rate limit. These limits are fixed. There is no emoji count limit per account or server.

### Animation

Support animated GIFs even when video processing is off. In App Preferences → Accessibility, offer three choices. Follow the system by default, always animate or disable animation. Use a still preview when motion is disabled. When animation is enabled, play GIFs automatically in messages, threads, reactions and upload previews. Animate picker and management entries on hover or keyboard focus, and autocomplete entries on hover or selection.

## Design Decisions

### 1. Resolve names against the current catalogue

**Decision:** Accept 2–64 ASCII letters, digits, underscores or hyphens. Preserve spelling. Custom lookup and uniqueness ignore case. Reject all built-in names and aliases regardless of case. Built-in rendering retains its existing case rules. If a later built-in name conflicts, give it priority and hide the custom entry from selection. Flag the conflict in management so the owner or a manager can register the image under another name with upload permission.

**Why:** Members can type `:pogchamp:` for `:PogChamp:`. Registration also gives old shortcodes and imported reactions their images.

**Tradeoff:** Deletion frees the name immediately. Show the shortcode and keep existing reaction counts and removal available. Block new reactions under that name until registration. Reuse changes the image in old messages and reactions. Group active custom reactions under the registered spelling. Count each person once per group. Removing a reaction clears all of that person’s case variants in the group.

### 2. Separate ownership from upload permission

**Decision:** Creators can replace or delete their own emoji even after losing upload permission. A bot owns its uploads. Changing its human owner transfers no emoji rights. When a human or bot account is deleted, remove its ownership link, show a deleted creator and retain the emoji. Only managers can then change it.

**Why:** A community keeps its emoji when a contributor leaves.

**Tradeoff:** Revoking upload permission alone does not prevent replacement of earlier uploads.

## Gates

- Server permissions `emoji.create` and `emoji.manage` independently allow registration and management of all existing emoji, respectively. Follow FDR-038 for fresh defaults. Grant both to admin. The effective owner override applies. Existing servers receive no automatic grants on upgrade (ADR-113).
- Existing posting, reaction and status rules apply. Public image access grants no message access.
- Show creation, replacement and deletion by people and bots in the audit log under `admin.view-audit`. Include time, actor and emoji name.

## Scope

Exclude emoji aliases, packs, built-in overrides, stickers, configurable quick reactions and creation from the attachment menu.

## Related

- **ADRs:** ADR-113 (upgrade grants), ADR-131 (rate limits), [ADR-135](../adr/ADR-135-custom-emoji-catalogue.md) (proposed catalogue)
- **FDRs:** FDR-001 (permissions), FDR-005 (reactions), FDR-022 (custom status), FDR-032 (message formatting), FDR-038 (bot permissions)
- **Issue:** [#3032](https://github.com/chattocorp/chatto/issues/3032)
