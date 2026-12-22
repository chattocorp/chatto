# Attachment URL authorization

- `/assets/server/*` is unauthenticated and may serve only positively
  classified public server assets: current/historical avatars, server branding,
  and server-fetched link-preview images. Classification must happen before
  transform-signature parsing, resize-cache lookup, object reads, or transforms.
- New NATS public objects and URLs use `public/{assetId}`. Keep canonical
  `{assetId}` aliases and the positive compatibility classifier for historical
  flat-key public objects; never migrate content during an unauthenticated read.
- `SERVER_ASSETS` is a mixed store. Never treat an opaque key, missing private
  metadata, or a valid transform signature as proof that an object is public.
  Deny room-asset declarations and tombstones, `Room-Id`/`Upload-Id` metadata,
  reserved namespaces, and unknown object classes with the same 404 response.
- Stable asset URLs use `/assets/files/{assetId}` and image transform variants.
- Browser-facing ConnectRPC attachment URL fields append a signed per-user
  `access` ticket and expose expiry in the API asset URL object.
- The ticket is the browser capability: it carries asset/user/expiry/transform
  claims and is accepted without cookies or bearer headers.
- Asset serving still checks that the signed user remains a member of the asset's
  room, so kick/leave revokes future fetches.
- URLs are per-user and intentionally not shared/CDN-cacheable. Treat leaked URLs
  as usable until expiry or membership loss.
- Chatto streams protected asset bytes by default. It may redirect heavy passive
  originals such as video, audio, and large passive files to short-lived
  presigned S3 URLs after the same authorization check.
- Original attachment responses use a CSP sandbox for every type outside a
  passive allowlist. Never classify them with a denylist of active types. Send
  only canonical content types, so that browsers and Go cannot read one type
  differently.
- The legacy `/assets/attachments/{signedLocator}` route has been removed; do
  not add new callers for signed locator URLs.
