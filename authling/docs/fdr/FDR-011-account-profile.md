# FDR-011: Account Profile

**Status:** Experimental
**Last reviewed:** 2026-12-02

## Overview

An Authling account has a small, user-editable profile containing a preferred
username and optional full name. These are non-unique identity hints for
authorized relying parties, not Authling login identifiers or application
profile data. An optional profile picture is planned; see
[Profile picture (planned)](#profile-picture-planned).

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

## Profile picture (planned)

**Not implemented.** This section records the accepted design from
[ADR-011](../adr/ADR-011-profile-pictures-in-nats-object-store.md). Authling
does not publish a `picture` claim yet.

- A signed-in person can upload one profile picture on the Profile page, or
  remove it. The upload form works without JavaScript.
- Authling accepts JPEG, PNG, and WebP files up to a configured size limit. It
  crops the picture to a centered square, scales it to at most 512 × 512
  pixels, and encodes it again without metadata.
- With the `profile` scope, ID tokens and UserInfo publish the picture URL as
  the standard `picture` claim. Without a picture, the claim is absent.
- The URL is `/pictures/<picture-id>`. The picture ID is random and changes
  with each upload. The URL needs no authentication: anyone who has it can see
  the picture. After a removal, a replacement, or account deletion, it returns
  404.
- Consent discloses the picture with the other profile values. This needs a
  new consent disclosure version ([FDR-010](FDR-010-oidc-authorization-grants.md)).
- Administrators can remove a picture. This must be available before the
  feature ships.
- Relying parties that copy the picture do not receive later changes.
- Pictures are encrypted in the `AUTHLING_PROFILE_PICTURES` object store.
  Account deletion makes them unreadable and removes them
  ([FDR-013](FDR-013-account-deletion.md)).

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
