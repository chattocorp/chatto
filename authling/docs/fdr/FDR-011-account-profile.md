# FDR-011: Account Profile

**Status:** Experimental
**Last reviewed:** 2026-12-02

## Overview

An Authling account has a small, user-editable profile containing a preferred
username, an optional full name, and an optional profile picture. These are
non-unique identity hints for authorized relying parties, not Authling login
identifiers or application profile data. See [Profile picture](#profile-picture).

## Behavior

- Verified signup derives the initial preferred username from the normalized
  email local part, limits it to 32 characters, and falls back to `user` when
  fewer than two suitable characters remain.
- A signed-in person can edit the profile at `/account/profile`. Preferred
  usernames contain 2 through 64 characters; full names are optional and
  contain at most 128 characters. Neither field is unique.
- Saving replaces both fields atomically. It does not change the account ID,
  email credential, password, browser sessions, authentication version, or
  stable OIDC `sub`.
- With the `profile` scope, ID tokens and UserInfo publish non-empty values as the standard
  `preferred_username` and `name` claims. Relying parties must not treat either
  value as a stable identifier.
- Consent lists the current identity values and discloses later profile changes,
  including a full name added later. Automatic consent requires a grant with
  the current disclosure version. See
  [FDR-010](FDR-010-oidc-authorization-grants.md).

## Security and storage

- Profile fields are separately authenticated-encrypted with the account's
  credential data key. Durable events contain only opaque key references,
  envelope metadata, nonces, and ciphertext.
- The projection retains encrypted fields and decrypts them only at the
  account-service read boundary.
- Profile updates use account-subject optimistic concurrency control. They do
  not create a uniqueness index or expose values in subjects, keys, URLs, or
  logs.
- Cross-origin form submissions are rejected and editing requires a valid
  Authling browser session.

## Profile picture

[ADR-011](../adr/ADR-011-profile-pictures-in-nats-object-store.md) records the
storage design.

### Upload and removal

- A signed-in person can choose one profile picture on the Profile page, or
  remove it. The picture is part of the profile form: nothing applies until
  Save profile. The form is a plain HTML form that works without JavaScript and
  rejects cross-origin submissions.
- Save profile commits the names and the picture change in one atomic event
  batch: either all of it applies or nothing does. A rejected picture saves
  nothing, also not the names. The browser cannot fill a file input again, so
  after a rejected save the person chooses the picture again.
- With JavaScript, the picture area is a drop zone. Choosing a file or dropping
  it anywhere on the page shows a local preview and a "Not saved yet" note.
  Remove picture shows the generic icon instead. Undo returns to the saved
  picture. A file with a wrong type or a size above the limit shows an error at
  once. The server checks every file again. Touch screens show instructions
  without the drop zone text.
- Without JavaScript, the form shows a native file input and a "Remove my
  picture" checkbox. A chosen file takes precedence over the checkbox.
- The home card shows the picture with the full name and preferred username.
  The account overview shows the picture with the name and email address.
  The site header shows a small picture next to the email address of the
  signed-in account. If the account has no picture, these views show a generic icon.
- Authling accepts JPEG, PNG, and WebP files. It identifies the format from
  the file content, not from the file name or the declared type.
- The operator sets the upload size limit with
  `profile_pictures.max_upload_bytes`. The default is 5 MB.
- Authling reads the image dimensions before it decodes the image. It rejects
  an image with more than 10,000 pixels on one side or more than 25 million
  pixels. This prevents decompression bombs.
- Authling crops the picture to a centered square and scales it to at most
  512 × 512 pixels. It flattens transparency onto white and encodes the result
  again as JPEG. The new file contains no metadata from the upload, such as
  EXIF location data.
- One account can make 10 upload attempts in one hour. Rejected files also
  count, because each attempt can cost a decode.
- An upload or a removal does not change the account ID, the credentials, the
  browser sessions, the authentication version, or the OIDC `sub`.

### Publication

- With the `profile` scope, ID tokens and UserInfo publish the picture URL as
  the standard `picture` claim. The URL is absolute and uses the issuer's
  public URL. Without a picture, the claim is absent. Discovery lists
  `picture` in `claims_supported`.
- The URL is `/pictures/<picture-id>`. The picture ID is random and changes
  with each upload. The URL needs no authentication: anyone who has it can see
  the picture.
- A found picture is immutable. The response permits long caching and
  cross-origin use, and has `X-Content-Type-Options: nosniff`. It has
  `Access-Control-Allow-Origin: *`, so scripts of other sites can read the
  picture, for example to draw it on a canvas. The response does not permit
  credentials.
- After a removal, a replacement, or account deletion, the URL returns 404.
  Caches can keep a copy that they received before.
- Consent shows the current picture with the other profile values (consent
  disclosure version 4, [FDR-010](FDR-010-oidc-authorization-grants.md)).
- Relying parties that copy the picture do not receive later changes.

### Administrator removal

An administrator can remove the picture of any account from the account
directory ([FDR-015](FDR-015-administration.md)). The directory shows whether
an account has a picture and links to its public URL. The removal event
records the administrator's account ID.

### Storage

- Each picture is encrypted with the account's credential data key. The
  associated data binds the event ID, the account ID, the picture ID, the key
  references, and the media type. The `AUTHLING_PROFILE_PICTURES` object store
  holds only ciphertext. The event holds the nonce.
- The object name is the picture ID. It contains no account ID and no
  personal data.
- An event on the account subject records each new or removed picture. It
  uses account-subject optimistic concurrency control and records the storage
  location. A new picture event also records the picture that it replaces.
  Replay rejects history in which an event does not name the current picture.
- Authling writes the object before it appends the event. If the append is
  rejected, Authling deletes the object. If the outcome is unknown, Authling
  keeps the object: the append can still commit later, and a committed event
  must never name a deleted object.
- After the event commits, a durable job on `AUTHLING_JOBS` deletes the
  replaced or removed object.
- An account deletion request records the current picture. A durable job then
  deletes its object. Key destruction also makes the object unreadable
  ([FDR-013](FDR-013-account-deletion.md)).
- The operator can limit the total size of the object store with
  `profile_pictures.store_max_bytes`. When the store is full, uploads fail.

## Product boundary

The profile is limited to portable identity-provider claims: a preferred
username, a full name, and one profile picture. A profile picture represents
the person in the same way as a name, so it is identity data
([ADR-011](../adr/ADR-011-profile-pictures-in-nats-object-store.md)).
Application biographies, application-specific avatars, presence, preferences,
and other generic profile data belong to relying parties rather than Authling.

## Related

- **Signup:** [FDR-002](FDR-002-verified-email-signup.md)
- **Sessions:** [FDR-003](FDR-003-local-login-and-browser-sessions.md)
- **OpenID Connect:** [FDR-004](FDR-004-openid-connect-provider.md)
- **Consent:** [FDR-010](FDR-010-oidc-authorization-grants.md)
- **Account deletion:** [FDR-013](FDR-013-account-deletion.md)
- **ADRs:** [ADR-002](../adr/ADR-002-hierarchical-keys-and-cryptographic-erasure.md), [ADR-007](../adr/ADR-007-limit-authling-to-identity-provider.md), [ADR-011](../adr/ADR-011-profile-pictures-in-nats-object-store.md)
