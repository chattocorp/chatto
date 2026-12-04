# FDR-009: Link Previews

**Status:** Active
**Last reviewed:** 2026-12-04

## Overview

When a message contains a URL, Chatto can attach a preview card with the page's title, description, site name, and image. Previews are fetched client-driven while the user is composing — the user sees the preview before sending and can dismiss it.

## Behavior

- Automatic URL detection requires `http://`, `https://`, or `www.`. The client uses HTTPS for `www.` URLs. Bare domains and filenames do not trigger preview requests. Explicit Markdown links to HTTP or HTTPS URLs can still trigger a preview.
- The composer fetches a link preview as soon as the user has typed a complete eligible URL.
- Only the first eligible URL in a message gets a preview. There is no multi-preview layout.
- Server, room, and user URLs recognised by the client's entity pills do not get a preview attachment. This includes other servers in the client catalogue. A later eligible web URL can get the preview instead. Unknown servers keep normal URL previews; the client does not contact them to discover whether they run Chatto.
- URLs inside code spans, code blocks, pre-formatted text, and blockquotes do not trigger link previews.
- An HTTP or HTTPS link that starts with an angle bracket, such as `<https://example.com>`, stays clickable and does not trigger a link preview. The closing angle bracket is optional. This behavior works in both message editors. A later eligible URL can get the preview instead.
- YouTube URLs get a specialized embed-ready card without scraping the page.
- Posted previews for supported Vimeo video URLs show the Vimeo player. This also applies to stored generic previews. Public video links, player links, channel links, group video links, and showcase video links are supported. Unlisted links keep their privacy hash. The player loads lazily with Vimeo's Do Not Track option and without automatic playback. Loading it connects the reader's browser to Vimeo and reveals the reader's IP address to Vimeo. Other Vimeo pages keep the normal link card.
- Supported public social-post URLs use a native Chatto card populated from provider data. The card can include the provider, author, post text, attached images, an embedded website card, and one quoted post with its own common media. Bluesky and Mastodon are supported providers. Mastodon content warnings and accepted quote posts use the same common fields; warned text and media stay concealed until the reader reveals them, and boosts show the original post without boost attribution. If structured post data is unavailable, the post falls back to a normal link preview.
- A URL that returns a PNG, JPEG, GIF, or WebP image gets a media preview instead of a card. A Giphy GIF or sticker page also gets a media preview: Chatto asks Giphy's oEmbed endpoint for the GIF and accepts only an HTTPS URL on a Giphy media host. Giphy media URLs are requested as images only, because Giphy sends its HTML page to requests that accept HTML.
- Other sites can advertise an oEmbed endpoint in the page head or the HTTP Link header. Chatto accepts JSON and XML. It recognizes the standard `alternate` relation and Flickr's `alternative` spelling. A photo in a supported image format appears inline in the message. Other responses can add a missing title, site name, or thumbnail to the standard card. If the endpoint is unavailable, the card uses Open Graph. If the endpoint declares the resource private, the message has only the link.
- A media preview shows the image inline in the posted message, in the frame size of a GIF attachment. Selecting it opens the stored media in Chatto's file viewer, which plays the MP4 of a converted GIF and downloads the stored original. The link in the message text and the preview's context menu still open the original site. An animated GIF plays as a muted, looping MP4 when its conversion has finished; until then the GIF plays. The server finds the MP4 when it reads a message, so a message sent before the conversion finishes also gets the MP4. A server process remembers a missing MP4 for 30 seconds, so a reader can see the GIF for that long after the conversion.
- Chatto stores the original image (at most 15 MB, or the upload limit when it is smaller) and a still WebP image of its first frame. Readers' browsers load the stored copies, never the original site. The still image fills `image_url`, so clients that do not know media previews show a normal card. An animated WebP has no still image: Chatto reads only its size and does not decode its frames. Browsers play the stored original, and older clients show the card without an image. The thumbnail of an animated GIF in the composer row also plays: the MP4 when the server has one, otherwise the stored GIF. The first preview of a new GIF therefore loads the GIF for its author.
- When video processing is enabled, the first preview of an animated GIF queues a `link_preview_media` job that converts it to MP4. Later previews of the same GIF use the stored MP4.
- For video and animated-GIF attachments on a social post, the card shows the static thumbnail from the provider as an image. Chatto does not download or play the video. The card does not show audio attachments or video attachments that have no thumbnail.
- A preview shows up in the composer with a dismiss button. The composer shows a compact preview of one row: a thumbnail, the site, and the title. It does not load video players or show the full social-post card while the user types. A social post with a content warning shows no image or post text in this row. A message-link preview in the composer shows about one line of the message body and shows its attachments as one line of text. Dismissing the preview prevents it from being attached to the sent message, and the dismissal is remembered for that URL during the composition session.
- When the server returns a preview to the composer, it also returns a short-lived opaque preview token.
- When the message is sent, the client sends only the preview token. The server resolves the token to cached, server-fetched metadata and stores that metadata as part of the message body.
- Stored preview metadata is size-limited before storage: URL 2,048 bytes, title 300 bytes, description 1,000 bytes, image asset ID 15 bytes, site name 200 bytes, embed type 64 bytes, and embed ID 256 bytes. Structured social-post fields use the corresponding text, URL, and asset limits, carry at most four images per post, and allow only one quoted-post level.
- After posting, the message author can delete the preview from the message without deleting the message. Every preview, including social posts, message previews, and YouTube and Vimeo players, puts the dismiss or delete action in the shared corner pill of preview frames, with a close icon. The pill can cover a corner of an image or a player, including the player's own top end controls. A preview keeps space for it so that it never covers text. With a mouse or trackpad, the pill shows only when the pointer is on the preview or the action has keyboard focus. With touch input, it is always visible.

## Design Decisions

### 1. Preview fetching is client-driven, not server post-process

**Decision:** The composer queries for the preview during typing; the user explicitly accepts or dismisses before sending.
**Why:** Server-side preview generation after post is a worse user experience: previews appear seconds after the message, can't be dismissed before sending, and silently inflate every message with a URL. Client-driven puts control in the user's hands.
**Tradeoff:** Each compose session may make a preview query even if the user ends up not sending. Cost is small and capped (one URL per message).

### 2. One preview per message, first URL only

**Decision:** Only the first eligible URL in a message gets a preview card. Subsequent URLs render as plain links.
**Why:** Multi-preview layouts (Slack-style) blow up the message height and are usually visual clutter. One preview captures the most-likely-relevant link.
**Tradeoff:** Messages that genuinely need to highlight several links can't. Authors can split into multiple messages.

### 3. 24-hour positive cache, 1-hour negative cache

**Decision:** Successful previews cache for 24 hours; failed fetches cache as failures for 1 hour.
**Why:** Web pages change, so unlimited positive caching would mean stale OpenGraph data. A 24-hour TTL is the usual balance. Negative caching is shorter because transient outages shouldn't lock us out for a day; but some caching is needed to avoid hammering unreachable sites.
**Tradeoff:** A site that updates its OpenGraph metadata sees stale previews for up to a day.

### 4. SSRF-safe fetcher with connection-time IP validation

**Decision:** Page and image fetches block private, loopback, shared-address, and
special-use destinations. The policy includes `100.64.0.0/10`, documentation,
benchmark, multicast, and reserved ranges. Standard NAT64 ranges
(`64:ff9b::/96` and `64:ff9b:1::/48`), Teredo, and 6to4 are blocked in full.
IPv4-mapped IPv6 addresses use the IPv4 policy. Each new connection checks all
DNS answers and rejects the destination if any answer is blocked. Connections
use the checked IP directly. Redirects use the same checks.

**Why:** A URL must not let a user make the server contact an internal service.
Connection-time checks and direct IP dialing prevent a second DNS lookup from
changing the destination. Translation ranges are blocked because an IPv6
address in those ranges can lead to a private IPv4 destination.

**Tradeoff:** Intranet previews and previews reached only through standard
NAT64 translation do not work. Deployment-specific translation routes still
need network egress controls. Existing cached previews and posted cards keep
their normal lifetimes; this policy controls new network connections.

### 5. Preview images are downloaded, resized, and stored as persisted assets

**Decision:** Preview images are fetched once, resized to 1200×630 max, converted to WebP, and stored through the configured persisted asset backend (S3 when configured, otherwise NATS `SERVER_ASSETS`). Sent message bodies carry the preview image as `LinkPreview.image_asset` (`AssetRecord`); `image_asset_id` remains as a compatibility field for older stored previews.
**Why:** Hot-linking preview images from third-party sites means broken previews when those sites change URLs, plus a privacy leak (the third party sees each preview fetch). Storing locally fixes both.
**Tradeoff:** Per-server storage cost. Acceptable given the small fixed size cap and the fact that posted message previews should not lose images just because a cache expired.

### 6. Message posting uses server-issued preview tokens

**Decision:** `MessageService.FetchLinkPreview` returns display metadata plus a short-lived opaque token by default. Display-only callers set `omit_preview_token` to avoid creating an unused composer token. `MessageService.CreateMessage` accepts only that token for link previews and never accepts client-provided title, description, image asset ID, site name, or embed metadata.
**Why:** The composer still needs preview metadata to let the author accept or dismiss the card, but trusting the same client to send final metadata would allow spoofed titles, descriptions, and image asset references.
**Tradeoff:** Posting a preview depends on the cached server preview and token still being valid. If either expires, the client must fetch the preview again before sending it.

### 7. Stored preview metadata is bounded

**Decision:** Preview metadata attached to a sent message is accepted only within generous per-field size limits.
**Why:** Even though metadata is server-fetched, it is persisted with the message body. Bounding it keeps a single message from carrying arbitrarily large URL metadata.
**Tradeoff:** A page with unusually large metadata requires the server fetch/cache layer to trim or omit the preview before sending.

### 8. Social posts use bounded, provider-neutral snapshots

**Decision:** Provider adapters resolve recognized public social posts into one bounded snapshot containing common presentation data. A snapshot may include one quoted post, but quotes within that post are omitted. Chatto persists the snapshot and its images, then renders it with native card components. Bluesky and Mastodon use the same snapshot and native card; the existing OpenGraph card remains the fallback. Mastodon normally uses origin-bound oEmbed discovery. Federated proxy permalinks that lack oEmbed metadata instead require origin-bound public instance metadata before Chatto trusts the server's status API.
**Why:** A provider-neutral snapshot keeps durable message data and the public API independent from any one social network. Native cards stay visually consistent with the timeline, avoid loading a full third-party website inside a message, and prevent client-side provider requests when reading history.
**Tradeoff:** Chatto deliberately implements only a common subset of social-post presentation. Provider-specific features require explicit additive support, changes made to the original post are not reflected after the snapshot is stored, the current snapshot does not identify who boosted or reposted a post, and a video thumbnail looks the same as a photo because the snapshot does not record the media type.

### 9. Image and GIF links become shared, deduplicated media previews

**Decision:** A URL that points at an image or resolves to one through oEmbed becomes a link preview with a `media` snapshot. Its stored images and the converted MP4 are public server assets, like other preview images. Their asset IDs come from the content with HMAC-SHA256 under the asset signing secret, and Chatto writes an object only when its ID is not stored yet. The MP4 ID comes from the source ID, so every replica and job attempt finds the same object, and a reader finds the MP4 of a message that was sent before the conversion finished. Browsers read the MP4 with byte ranges. The object stores give no seekable reader, so Chatto answers a range request from memory, for at most four videos at a time in each process; further range requests wait up to 10 seconds for a free buffer, then get the complete video. A buffered response may take at most one minute to send, so slow or stalled clients cannot hold the buffers. The conversion job stores no MP4 larger than 15 MB, so every stored MP4 can be served in ranges; a larger result fails the job, and the preview keeps the GIF.
**Why:** Teams post the same GIFs again and again. A message attachment belongs to exactly one message and is deleted with it (FDR-008), so each post would store a new copy and a new MP4. Preview images are already shared between messages and never deleted, so a content-derived ID stores each GIF once. The key keeps the IDs secret: public server asset URLs need no sign-in, and an unkeyed hash would let anyone who has an image find out whether this server stores it. Converting in a durable job keeps ffmpeg in the asset-processing runtime unit (ADR-066, ADR-123).
**Tradeoff:** Media previews do not appear in the Files panel, have no description, and are never deleted, like other preview images. Deleting a preview from a message removes only the reference. A new asset signing secret starts a new set of IDs, so equal content can be stored again once. Animated WebP is not converted to MP4 and has no still image: Go's WebP decoder cannot read animation frames, and ffmpeg can decode them only from version 9, which the Alpine packages of the server image do not have yet. Other formats get no media preview.

### 10. The composer shows a compact preview

**Decision:** The composer shows a compact link preview of one row. Posted messages show the full card.

**Rationale:** On a phone, the software keyboard leaves little height for the page. A full preview card with a large image can fill this height and push the text field out of view. The compact preview keeps the text field visible. It also prevents a connection to a third-party player while the user types.

### 11. Advertised oEmbed endpoints supply data for native previews

**Decision:** Specialized provider adapters take priority. For other pages, the server can request one endpoint that the page advertises. The server sends the advertised URL and query. Redirects stay on the origin of that endpoint. The endpoint and any image host receive the Chatto server's IP address and the requested URL. The reader's browser gets the image from Chatto.

**Why:** Discovery lets more sites supply preview data. Native previews keep provider HTML and scripts out of the message.

**Tradeoff:** An advertised endpoint adds a short network request while the user composes. Generic video and rich responses appear as standard cards.

## Permissions

- Any authenticated user can fetch a link preview.
- Only the message author can delete a preview from their message.

## Related

- **FDRs:** FDR-008 (File Attachments & Video Processing), FDR-056 (Background Jobs)
- **ADRs:** ADR-066 (Durable Asset Processing as a Runtime Unit), ADR-123 (Durable Background Jobs)
