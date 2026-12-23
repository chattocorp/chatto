# FDR-004: OpenID Connect Provider

**Status:** Experimental
**Last reviewed:** 2026-12-04

## Overview

Authling acts as an OpenID Provider for conventional configured clients and
CIMD public clients when registration-less discovery is explicitly enabled. A person authenticates with
their Authling browser session, authorizes the client when consent is required,
and returns to the relying party with an Authorization Code.

## Behavior

- Discovery is available at `/.well-known/openid-configuration`; public keys
  are published at the advertised JWKS endpoint.
- Authling supports Authorization Code and rotating refresh tokens. Every authorization request
  requires `openid` and accepts optional `profile`, `email`, and `offline_access` scopes. Unknown
  and duplicate scopes are rejected. S256 PKCE is required by default. Operators may
  set `require_pkce = false` only for configured confidential clients.
- Redirect URI matching is exact, including the port, with one exception from
  RFC 8252 sections 7.3 and 8.3: when a registered URI is plain HTTP on a
  loopback IP literal, such as `http://127.0.0.1/callback` or
  `http://[::1]/callback`, a requested URI that differs only in the port
  matches. A local application or development server can then use any free
  port. The scheme, host, path, and query must be identical. Loopback host
  names, such as `localhost`, must match exactly, because a name can resolve
  to an interface that is not loopback. RFC 9700 sections 2.1 and 4.1.3 name
  `localhost` for the port exception, but they refer to RFC 8252 section 7.3
  for the rule, and that section applies only to loopback IP literals. RFC
  8252 section 8.3 and OAuth 2.1 section 8.4.2 do not recommend `localhost`.
  CIMD draft-03 section 4.2 refers to RFC 9700. Authling applies the rule only
  to IP literals: this meets each requirement and is the safer interpretation.
  Port relaxation for `localhost` can be added later without a breaking change.
  It cannot be removed later without one. The token request must repeat the
  exact redirect URI of the authorization request. Authorization errors are
  sent to a client only after that client and redirect have been validated.
- A configured client may register HTTPS redirect URIs, or plain-HTTP
  redirect URIs on a loopback host (`localhost`, `*.localhost`, `127.0.0.0/8`,
  or `::1`), on any issuer. Plain HTTP on any other host is a configuration
  error. RFC 8252 section 7.3 permits loopback HTTP because the response does
  not leave the user's computer. This lets a relying party's local development
  server sign in against a production issuer without local TLS. The operator
  registers each such URI explicitly. A CIMD document may also use loopback
  HTTP redirect URIs on any issuer, as native and command-line clients do.
- A CIMD client is self-asserted. When its redirect URI is on a loopback host
  and the issuer is not loopback, any local application can use the same
  client ID, and the client ID does not prove which application receives the
  code. For such a request, the consent screen shows the redirect host and a
  warning, and a stored grant never skips the consent screen. `prompt=none`
  then returns `consent_required`. A loopback issuer is exempt because the
  issuer, the client, and the account are all on the developer's computer.
- A signed-out person is sent through local login and then resumes the pending
  consent decision. With `prompt=create`, the person starts on signup
  instead. See [Signup Entry and Login Hints](#signup-entry-and-login-hints). When consent is required, the screen identifies the
  signed-in account and client and lists only the requested information. For a
  CIMD client, it also shows the redirect host when that host differs from the
  client ID host. It explains that profile and email access include future
  changes.
- Allowing creates or renews a durable exact-client authorization grant and
  binds the request to the current account. A first-party client gets this
  grant without the consent screen; see [Conventional Clients](#conventional-clients). Later requests covered by that
  grant skip the consent screen only when its disclosure version is current,
  the request does not use `prompt=consent`, and the request is not a CIMD
  request with a loopback redirect URI on an issuer that is not loopback. Denying
  returns `access_denied` and the original state to the validated redirect URI.
- The authorization code expires with its ten-minute request, is bound to the
  client, redirect, and PKCE verifier, and succeeds in at most one concurrent
  exchange.
- Successful exchange returns a five-minute RS256 ID token and RFC 9068 JWT bearer
  access token. The issuer is Authling's immutable public URL, `sub` is the
  Authling account ID. The `profile` scope permits non-empty `preferred_username`
  and `name` hints. The `email` scope permits the current verified `email` and
  `email_verified`. ID tokens and UserInfo omit these account claims when their
  scopes are absent. ID tokens also include a `client_id` claim.
  UserInfo uses stored access-token scopes; request parameters cannot add access.
  Each response checks that the account is active. Account and decryption
  failures fail closed. Email is read through the account service only when
  requested, with no plaintext projection or protocol-state cache.
- Protocol state and token records are encrypted at rest and stored under
  non-reversible runtime keys. Raw codes and tokens are not durable keys and
  are never logged.
- Browser-capable discovery, JWKS, token, and UserInfo endpoints allow
  credential-free CORS. Authorization and consent do not.

## Resource Access and Renewal

Access tokens use RS256 and `typ: at+jwt`. They contain `iss`, `sub`, `aud`,
`client_id`, `exp`, `iat`, `jti`, and `scope`. ID tokens continue to identify
the client as their audience. An access token for an explicit resource has
only the selected API as its audience and cannot be used at UserInfo. Without
a resource, UserInfo is the only audience. Resource servers must check their own audience.

Authorization accepts one optional `resource`. Configured clients may select
only an exact entry in their `resources` allowlist. CIMD clients may select
only a registered resource with `allow_cimd = true`. Unknown, empty, disallowed,
and multiple resource values fail with `invalid_target`. Resource identifiers
use HTTPS, with loopback HTTP available for local development. Credentials,
queries, and fragments are not permitted. Authling does not fetch resources.

Access tokens contain no identity claims by default. An operator can set
`access_token_claims` for a configured client and resource. Its access tokens
then carry the claims of the listed scopes (`email`, `profile`) that the user
granted. The consent screen names the selected API and the data it receives.
Grants do not record the configured claims. Claims that the operator adds later
apply to existing grants and refresh families without new consent, but only for
scopes that the user granted to the client.
CIMD clients never receive identity claims in access tokens. They cannot
request the `email` scope unless the operator sets `cimd_allow_email = true`;
otherwise authorization and refresh fail with `invalid_scope`.

Changing the selected API requires new consent.
A code or refresh exchange may omit `resource` to retain the authorized target,
or repeat the exact target. It cannot introduce or change a target. Without
an authorization resource, tokens are for UserInfo only.

`offline_access` requires explicit consent before its first grant. A covering
grant permits silent consent reuse. Public and
CIMD clients retain mandatory PKCE. Refresh families rotate on each use and
expire after 30 days total or seven days without use by default. See
[FDR-010](FDR-010-oidc-authorization-grants.md) for revocation and reuse behavior.

New exchanges issue only JWT access tokens. UserInfo accepts both new JWTs and
existing opaque tokens until their original expiry. It rejects ID tokens used
as access tokens. Clients must continue to treat access tokens as credentials
and must not depend on their previous opaque format. Existing signed tokens
are not rewritten. Upgrade all replicas together before using the new flow.

## Conventional Clients

Clients that used `openid` alone must add `profile` to receive names. Existing
signed ID tokens retain their claims until expiry. Live UserInfo responses use
the stored scopes and the current release rules. See the disclosure-version
rollout and rollback limits in [FDR-010](FDR-010-oidc-authorization-grants.md).

An operator declares conventional clients with `[[oidc.clients]]`. An empty
secret creates a public client using token endpoint authentication method
`none`; a secret of at least 32 characters creates a confidential client that
accepts `client_secret_basic` or `client_secret_post`. Both public and confidential
clients require PKCE by default. Only a client with a configured secret may set `require_pkce = false`. Public and CIMD clients cannot opt out.
If either PKCE parameter is present, the request must contain a valid S256
challenge and method. Token exchange must then contain the matching verifier.
A verifier without an original challenge is rejected.

An operator may set `first_party = true` on a configured client that is part
of the same service, such as the operator's own website or console. When no
grant covers the request, Authling records the grant from the requested scopes
and resource without the consent screen. The grant is the same durable grant
as after explicit consent (FDR-010): the account can list and revoke it. A
revoked first-party grant is recorded again at the next authorization.
`prompt=consent` still shows the consent screen, and `prompt=none` can
complete silently. The grant does not record that it came from a first-party
client, and its disclosure version does not prove that the consent page was
shown. Authling reads the setting at startup. After an operator removes it and
restarts, new grants require consent, but grants already recorded stay valid
until the account revokes them. CIMD clients are never first-party: their
metadata is self-asserted.

This exception supports confidential OIDC clients that use other code-injection
defenses, such as a transaction-bound nonce with ID Token validation. A client
secret alone does not provide all PKCE protections. Prefer PKCE for new clients.
The exception must not be used to authenticate a browser or native app with
a distributed secret.

The default preserves existing behavior. No event or runtime-state schema
changes are required. During mixed-version deployment, old replicas reject
non-PKCE requests and exchanges. Enable the exception only after all replicas
have been upgraded. Existing short-lived codes retain the challenge recorded
when authorization started.

Token endpoint discovery advertises both secret authentication methods. Clients
must use exactly one method per request, with POST credentials in the form body.
Credentials in query parameters and ambiguous authentication are rejected with
a JSON `invalid_request` error and `Cache-Control: no-store`. Basic
clients need no configuration change. POST clients must connect to upgraded
replicas; there is no persisted-data change.

A missing or empty authorization `response_type` returns `invalid_request`.
An unsupported value returns `unsupported_response_type`. These errors redirect
only after validation of the client and its redirect URI.

## CIMD Clients

Admission of unregistered clients is disabled by default. Operators must set
`oidc.allow_unregistered_clients = true` or `AUTHLING_OIDC_ALLOW_UNREGISTERED_CLIENTS=true` to allow it.
This is an admission policy, independent of client authentication and metadata
format. Authling admits CIMD clients and localhost development clients.
When disabled, discovery advertises the capability as false and Authling
rejects URL clients without resolving DNS or fetching metadata. Configured
clients remain available. Trusted-host exceptions do not enable this feature.
This makes outbound metadata discovery and admission of unregistered clients
an explicit operator decision. Enabling it reveals the issuer server's outbound
IP address and requested path to each metadata host; it does not make the
user's browser fetch that document.

Existing CIMD deployments must opt in on upgrade. Restart all replicas with
the same policy; the setting does not migrate or delete accounts or grants.
It is not a general token or relying-party session revocation mechanism.

When enabled, an unconfigured URL client ID is resolved as a Client ID
Metadata Document. It must describe that exact client ID, public token authentication,
one or more safe redirect URIs, and Authorization Code with optional refresh-token support. Fetches
use HTTPS except for loopback development, do not follow redirects, reject special-use destinations except
for the development cases below, ignore proxy configuration, and have strict
concurrency, response-size, timeout, and cache bounds. Invalid responses are
never cached.

Each resolver permits eight active cache-miss lookups. Admission happens before
DNS validation and does not queue: a saturated resolver rejects another cache
miss immediately. Valid cache hits still work. One five-second deadline covers
DNS validation, the HTTP request, and body reading; an earlier caller deadline
or cancellation takes precedence. The dial-time destination check retains the
lookup context even when the HTTP transport detaches its dial context.

The cache holds at most 256 clients. Each lookup and insertion removes expired
entries. At capacity, insertion evicts the entry that expires first. Cache
lifetimes retain the existing one-minute default and five-minute maximum;
`no-store` and `no-cache` responses are not retained. Idle expired entries can
remain allocated until the next lookup, within the same entry cap. Each parsed
document is limited to 5 KiB. Returned clients do not expose mutable cache data.

These limits are per process and use no durable state or background worker.
A later request can retry after a slot is released; failures are not cached.
Ingress rate limits remain a separate control for aggregate request traffic.

Special-use destinations are rejected by default. An issuer with a loopback
hostname permits loopback CIMD destinations for local development. Other
issuers require explicit trust for exact loopback hostnames. Operators may also
trust exact private hostnames in controlled development environments. A CIMD URL must use HTTPS, or plain HTTP on a loopback host for local development. A plain-HTTP fetch must resolve only to loopback addresses. Private-host and loopback-host trust are
separate exceptions, and each admits only its named address class. Neither
permits link-local, multicast, or other special-use destinations.

### Localhost development clients

- When unregistered clients are enabled, discovery advertises
  `localhost_client_id_supported`. A developer can use `http://localhost`
  with an optional query as a client ID. Authling reads the metadata from
  the identifier without DNS or HTTP requests.
- The query can list one or more HTTP callback URIs on `127.0.0.1` or `[::1]`.
  The default is the root path on both addresses. Authling accepts a different
  port at authorization. The scheme, address, path, and query must match.
  At code exchange the client must repeat the exact callback URI used at
  authorization, including its port.
- The query can declare one scope set. The default is `openid`. A request
  may use only the declared scopes that the issuer allows. The existing
  CIMD email setting also applies. These clients use Authorization Code
  with S256 PKCE and public-client authentication. Access is limited to
  UserInfo. Offline access is unavailable.
- Authling identifies the client as **Local development app** on the
  consent page. Each sign-in requires a new decision. Authling keeps the
  decision only for the current request. A signed-in user who requests
  `prompt=none` receives `consent_required`. The ID token audience is the
  exact client ID, including its query.

During a rolling upgrade, older replicas reject localhost requests that an
upgraded replica starts. They cannot record a grant for those requests.
Wait for all replicas to finish upgrading before you use localhost sign-in.
The feature requires no migration of persisted account or grant data.

## Request Admission

Before client lookup, a syntactically valid authorization request consumes one
of 1,000 shared admissions. Each admission restarts a ten-minute quiet window;
the exhausted counter expires ten minutes after the last admission. Rejected
requests do not extend it. This bounds new pending state without evicting
sessions or recovery records. It also bounds admissions for configured and
cached CIMD clients. The counter uses OCC in `AUTHLING_RUNTIME_STATE` and survives
process restart. Failed lookup or state creation does not refund admission.

Exhaustion returns HTTP 429 with `Retry-After: 600`; unavailable or malformed
admission state returns HTTP 503. Neither response logs request metadata or
redirects to an unvalidated client. Ingress limits remain necessary for total
HTTP traffic. Admission does not apply to consent, code exchange, or UserInfo,
so existing flows can finish while new requests are limited.

Browser preflight at the token endpoint returns CORS headers before POST
validation. Actual token requests still require the supported form encoding,
parameters, and PKCE proof.

## Signup Entry and Login Hints

Authorization accepts `prompt=create` from [OpenID Connect Prompt Create 1.0](https://openid.net/specs/openid-connect-prompt-create-1_0.html).
Discovery advertises `prompt_values_supported` with `none`, `login`,
`consent`, and `create`. `create` must be the only prompt value; a combination
returns `invalid_request`, as the specification recommends.

`create` changes only the first page of a browser without a session: it goes
to signup instead of login. A browser with a session that `max_age` or
`prompt=login` rejects goes to login. The signup page links to login for the same
pending request. `create` does not force a new authentication. A browser with
an active session continues as without `create`, and `max_age` still applies.
A relying party must not assume that the person created a new account: the
person can sign in to an existing account instead.

Authorization accepts one `login_hint`. If the hint is an email address of at
most 254 characters without spaces or control characters, the login and signup
pages for that request fill in the email field. Authling ignores other hints.
The hint does not select an account, skip a step, or change any response, so
it does not reveal whether an account exists. The hint is personal data. It is
kept only in the encrypted, ten-minute authorization request record. It is not
put in a URL that Authling makes, a log, or a durable event.

## Authentication Freshness

Authorization accepts `prompt=login`, `prompt=consent`, and their combination.
`prompt=login` and `max_age=0` require a successful authentication ceremony
that starts after the authorization request was created. A positive `max_age`
sets the maximum elapsed seconds since authentication. Invalid, duplicate,
negative, and overflowing values are rejected.

`prompt=none` permits no interactive page. An active session and a current
covering grant can authorize silently. An absent or stale session returns
`login_required`; a missing or revoked grant returns `consent_required` to the
validated redirect URI with the original state. Combining `none` with another
prompt is invalid. The encrypted request stores this constraint across restart.

Both automatic grant reuse and explicit approval check freshness. If the
session is too old, an interactive request returns to login with the same
pending request. A silent request returns `login_required`.
A failed login does not change authentication time. The checks use full timestamp
precision so a session from earlier in the same second cannot satisfy forced
login. Positive age limits are checked again when consent is submitted.

ID tokens include `auth_time`, in Unix seconds, from the authenticated browser
session. Consent, profile updates, and session activity do not advance this
value. Email-change session replacement preserves it. Successful login, signup,
password reset, and signed-in password change record the start of their
successful credential ceremony as a conservative authentication time.

Authentication time and request constraints are encrypted runtime state and
survive a restart. They do not add durable domain events. This implements the
freshness parameters in [OpenID Connect Core](https://openid.net/specs/openid-connect-core-1_0.html#AuthRequest).

## Security and Failure Behavior

- An issuer mismatch or signing-key mismatch prevents readiness.
- Duplicate security-sensitive authorization parameters, missing required PKCE,
  malformed or weak PKCE, unsupported scopes and response modes, and request objects fail closed.
- Consent and login POSTs require Authling's exact browser origin. Pending IDs
  are resolved server-side and cannot carry an arbitrary return URL. Login and
  recovery forms permit only the validated client redirect origin in addition
  to Authling in their Content Security Policy `form-action` directive, so
  automatic consent reuse can complete the browser redirect chain.
- Approval replaces the pending request ID with a new ID, for explicit,
  automatic and localhost approvals. Only the browser that approved receives
  the new ID. The browser that started the request knows the first ID and can
  belong to another person, so that ID cannot collect the authorization code.
- A storage conflict during approval or code claim fails the operation instead
  of creating two grants.
- Grant creation and revocation use account-subject OCC and wait for the grant
  projection. Revocation controls future consent reuse, not already issued
  short-lived tokens or relying-party sessions.
- Failure responses do not reveal client secrets, codes, tokens, account IDs,
  email addresses, or complete request URLs.

## Limitations

- Only local password authentication and the `pwd` authentication-method
  reference exist.
- Token revocation, RP-initiated logout, further identity
  scopes and claims beyond `preferred_username` and `name`, relying-party
  grouping, and official conformance-suite automation are not implemented.
- CIMD remains an Internet-Draft. Authling implements the reviewed draft-02
  profile and may need an explicit migration as the document evolves.

## Related

- **Resource and refresh design:** [ADR-010](../adr/ADR-010-resource-access-and-refresh-tokens.md)
- **ADR:** [ADR-004](../adr/ADR-004-cimd-native-openid-provider.md)
- **Product boundary:** [ADR-007](../adr/ADR-007-limit-authling-to-identity-provider.md)
- **Features:** [FDR-003](FDR-003-local-login-and-browser-sessions.md)
- **Authorization grants:** [FDR-010](FDR-010-oidc-authorization-grants.md)
- **Profiles:** [FDR-011](FDR-011-account-profile.md)
- **Signing-key rotation:** [FDR-012](FDR-012-automatic-oidc-signing-key-rotation.md)

## Upgrade Behavior

`prompt=create`, `login_hint`, and `first_party` add no durable event
variants. Historical pending requests omit the new fields and start on login
without a prefilled email. During a rolling upgrade, an older replica rejects
`prompt=create` with `invalid_request` and shows consent to first-party
clients. Upgrade all replicas before relying on these features.

Request admission and silent-request handling add no durable event variants.
Historical pending requests omit `silent` and retain their interactive
behavior. New runtime counters expire on
their own; no data migration is required. Update all replicas before relying on
the shared limits or silent-request behavior: older replicas do not enforce
these controls. Authentication-freshness checks also reject historical browser
sessions without an authentication time; see the compatibility requirements in
[FDR-003](FDR-003-local-login-and-browser-sessions.md#compatibility).
