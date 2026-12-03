# FDR-003: Local Login and Browser Sessions

**Status:** Experimental
**Last reviewed:** 2026-09-15

## Overview

Authling lets a person authenticate a local account with its verified email
address and password, continue through a short-lived first-party browser
session, and explicitly sign out. Successful account creation starts the same
kind of session so signup and later login lead to one consistent signed-in
experience.

## Behavior

- The login page accepts a verified email address and password. Email
  comparison uses the same trimming and lowercasing rules as signup.
- Missing accounts, wrong passwords, and throttled accounts receive the same
  browser error. Unknown accounts still perform password-verifier work so
  response timing does not provide a simple account-existence oracle.
- Ten failed attempts for one normalized address prevent further login for 15
  minutes after the tenth recorded failure. The limit is shared by Authling
  replicas. Password-verification concurrency is also bounded per process.
- Successful login creates a new browser session. Successful signup does the
  same. Each new session is bound to the credential generation that authorized
  login or signup.
  A concurrent password or email change cannot upgrade that proof to a newer
  generation. Login checks both account and email-registry projection boundaries
  after password verification and rejects a credential that changed during the
  check. Audit-only events do not invalidate an otherwise current proof.
- Encrypted session state stores authentication time separately from session
  creation and activity times. Login, signup, password reset, and signed-in
  password change record the start of the successful credential ceremony.
  Email-change session replacement preserves the previous authentication time.
  OIDC uses this value for authentication freshness and the `auth_time` claim.
- New sessions and their persistent cookies expire after 90 days. Inactivity
  does not expire a session sooner, and activity never extends the deadline.
  Existing sessions keep their stored expiry; signing in again creates a
  persistent cookie under the new policy. All replicas must run the new policy
  before inactive sessions can reliably remain valid beyond one hour.
- Signing out invalidates the current session on the server and removes its
  browser cookie. It does not sign out other browsers or relying-party
  sessions.
- A password sign-in is recorded as a `SignedInEvent` in the account's history
  before the session is created; if the record fails, sign-in fails. Signing
  out records a `SignedOutEvent` after the session is deleted
  ([FDR-015](FDR-015-administration.md)).
- Sessions are not listed anywhere. Password change signs out every other
  browser. Authling stores no browser name, IP address, or location.
- After local sign-in, signup, or password reset, the home page shows a profile
  card with the person’s picture, full name, and preferred username. The card
  shows the preferred username as the heading when the full name is empty.
  If both are empty, the heading reads “Signed in”.
  **View account** opens `/account`. **Sign out** ends the current browser
  session. The home page and the ordinary sign-in page show this card when
  the browser already has a valid session. OIDC and sign-in for a specific
  account task continue to their requested destination.
- Other signed-in Authling pages identify the active account by its current
  verified email address in the shared site header.
- Sessions remain valid across an Authling process restart when the browser
  still has its session cookie and runtime storage remains available.
- Sessions carry the account's durable authentication version. Password reset,
  signed-in password change, and verified email change advance that version
  and invalidate every older Authling browser session, including across
  process restarts; the completing browser receives a new session.
- Protected pages reject absent, expired, malformed, forged, and revoked
  sessions. Cross-origin login and logout submissions are rejected.
- The configured public origin is canonical: requests for another host, port, or
  scheme receive a temporary redirect (307) before any application handler.
  The destination uses the configured origin and preserves the path and query.
  Redirects preserve the method and are not cached. Unsafe browser requests
  at the canonical origin must still carry that exact origin.
- Deployments may explicitly trust sanitized `X-Forwarded-Host` and
  `X-Forwarded-Proto` from their sole reverse proxy. The listener must not be
  directly reachable by untrusted clients when that option is enabled.

## Design Decisions

### 1. Keep session authority on the server

**Decision:** The browser carries only an opaque random bearer; the account and
lifetime state remain in expiring Authling runtime storage.

**Why:** Server-side state makes logout, expiry, password-reset invalidation,
and email-change invalidation authoritative and reveals no account data in the
cookie.

**Tradeoff:** Every authenticated browser request depends on runtime-storage
availability.

### 2. Remember the browser for 90 days

**Decision:** The session cookie is host-only, `HttpOnly`, `SameSite=Lax`, and
scoped to `/`. HTTPS origins use the `__Host-authling_session` name and
`Secure`; loopback HTTP development uses an unprefixed cookie. Duplicate
session-cookie values are rejected. The cookie sets `Max-Age` to 90 days and
`Expires` to the server-side session deadline.

**Why:** These attributes reduce script access, cross-site presentation, and
cleartext transport risk while letting ordinary OIDC top-level navigation work
in the OIDC flow. Persistence lets people return without signing in every day.

**Tradeoff:** A retained browser session remains usable longer. Logout, remote
session revocation, account deletion, and credential-generation changes still
invalidate it. OIDC authentication-freshness requests still require a recent
authentication ceremony. Local HTTP development uses a separate cookie name.

### 3. Treat sessions as runtime state

**Decision:** Login and logout do not add durable domain events. Encrypted
session records expire in runtime state and use non-reversible lookup keys.

**Why:** The account and credential are durable facts; one browser's temporary
authenticated continuity is not. Replaying expired bearer state would be both
incorrect and unsafe under ADR-001.

**Tradeoff:** Authling does not yet provide a durable authentication audit
history. Any future audit feature needs its own data-minimising event policy.

### 4. Avoid account enumeration during password login

**Decision:** Public failures are generic, unknown accounts resolve and decrypt
a persistent synthetic credential before executing equivalent Argon2id work,
and attempt-limit keys are derived from normalized addresses with a deployment
key. Only actual credential mismatches consume the failure budget;
infrastructure errors do not.

**Why:** Error text, HTTP behavior, durable key names, and obvious timing gaps
must not reveal whether an address is registered.

**Tradeoff:** Generic failures are less helpful to legitimate users, and an
attacker can temporarily deny login to a known address by exhausting its
attempt budget.

## Compatibility

Session records must contain a valid authentication time. Older records without
that value fail closed; Authling does not infer it from session creation or
activity. Affected browsers must sign in again. Upgrade all replicas before
relying on authentication-freshness checks, because older replicas do not
enforce the same constraints. Current valid sessions retain their normal
expiry and restart behavior.

## Limitations

- There is no "remember me" or user-visible authentication history yet.
- Password-only login is a single-factor authentication ceremony. Authling
  does not yet implement MFA or phishing-resistant authenticators.
- Authling's listener does not terminate TLS. Production operators must expose
  login only through an HTTPS reverse proxy and configure its canonical
  `https://` public URL. Plain HTTP is a loopback development mode only.
  Loopback hosts include names beneath `.localhost`. Concurrent development
  stacks can use such names to get separate browser cookie scopes.

## Related

- **ADRs:** [ADR-001](../adr/ADR-001-event-sourced-nats-architecture.md),
  [ADR-002](../adr/ADR-002-hierarchical-keys-and-cryptographic-erasure.md),
  [ADR-003](../adr/ADR-003-server-rendered-templ-ui.md)
- **Features:** [FDR-001](FDR-001-standalone-account-runtime.md),
  [FDR-002](FDR-002-verified-email-signup.md),
  [FDR-006](FDR-006-password-reset.md),
  [FDR-007](FDR-007-verified-email-change.md),
  [FDR-008](FDR-008-signed-in-password-change.md),
  [FDR-009](FDR-009-browser-session-management.md)
- **Security baseline:** [NIST SP 800-63B](https://pages.nist.gov/800-63-4/sp800-63b.html),
  [OWASP Authentication](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html),
  and [OWASP Session Management](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html)
