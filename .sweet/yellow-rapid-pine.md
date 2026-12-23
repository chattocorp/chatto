---
type: feature
---

The server API now supports custom emoji, including animated GIFs. The server stores images up to 256 × 256 pixels and 256 KiB. Use `emoji.create` to allow uploads and `emoji.manage` to allow management of all custom emoji. Existing servers receive no automatic grants.

Messages and the message of the day now show server emoji such as `:PartyCheck:`. The original shortcode stays visible if the image is unavailable. Server descriptions and welcome messages can also show these emoji before sign-in. Animated emoji follow your animation preference.

Choose server emoji in the picker or type the first two letters of a shortcode to search in either message editor. The picker also offers server emoji for reactions.

Use the plus button in the emoji picker or open Server Configuration → Custom emoji to upload an image. You can crop it and preview it at message size. Search the list to replace or delete your uploads. Managers can also change other members’ emoji.

Custom emoji appear in reactions, notifications and personal status. If someone deletes your status emoji, your text and expiry stay in place. Select another emoji to save a change.

Messages with one to nine emoji and no other text now show larger emoji. Unicode and custom emoji use the same size. Messages with text or ten or more emoji keep the inline size.

Hover over a custom emoji in a message to see its registered shortcode. Copying selected message text keeps custom emoji as shortcodes such as `:PartyCheck:`.
