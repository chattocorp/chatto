# Authling Runtime Architecture Inventory

This directory records Authling's current runtime components and operational
contracts. Keep planned architecture in ADRs until it is implemented.

## Process

The [`authling` command](../../cmd/authling/main.go) exposes `help`, `version`,
and `run`. `run` loads the standalone configuration, opens Authling's NATS
storage, starts every required projection and the browser-session inventory,
waits for startup replay, starts the HTTP listener, and then runs until its
process context is cancelled. A required task failure cancels startup readiness
waits and is returned to the CLI with its original error chain. A missing
JetStream tier error also includes an account-quota hint.

The HTTP surface contains server-rendered signup, login, password-reset,
signed-in password-change, verified email-change, account deletion, consent,
account, and logout pages plus embedded browser assets and public profile
pictures. It also exposes OpenID Connect discovery,
authorization, token, UserInfo, and JWKS endpoints. Authling exposes no public
account-management, application-data, document, or synchronization API.

`web.Handler` composes feature-specific route registration functions for login,
signup, recovery, consent, account management, profile, password change, email
change, and deletion. It retains the shared assets and home routes, OIDC
fallback, and outer security and origin middleware.

## Development bootstrap

The Go `bootstrap` build tag includes the fixed Alice and Bob account fixtures.
`bootstrap.enabled` or `AUTHLING_BOOTSTRAP_ENABLED` must also be true. Untagged
configuration validation rejects enabling this setting before storage opens.
The untagged startup hook also rejects it as a second check.

After replay and issuer initialization, the tagged startup hook creates missing
fixture emails through the account service before opening the HTTP listener.
It uses the existing encrypted account events and registry OCC. Existing email
claims are left unchanged, and concurrent claim conflicts do not overwrite an
account. A bootstrap failure cancels and joins the running tasks before exit.
Only a local copy of the account service uses a shorter password minimum for
the fixed fixture password. The running signup policy is unchanged. Bootstrap
does not send email, introduce resources, or add a persisted event variant.

`mise build-dev` writes `bin/authling-dev`; the normal build remains
`bin/authling`. Standalone `mise dev` and the repository's full development stack
enable bootstrap and default Alice's email into the administrator override.
The test and vet tasks check tagged and untagged builds, both standalone and in
the repository workspace.

## Administration

The shared `internal/web/ui` templ package supplies headings, labeled fields,
verification-code inputs, notices, native data tables, empty rows, status badges,
sortable column headers, and page navigation. Feature templates own data and validation. Semantic color
tokens and shared styles live in the Tailwind component layer; these
primitives add no browser scripts or external assets. The home route checks a
present session cookie and redirects active sessions to `/account`. Missing or
expired sessions redirect to `/login`; storage failures preserve the
cookie and return an unavailable response. The static `/dev/ui` component preview
is registered only in `bootstrap` builds and reads no account or workflow data.
See the [design system](../design-system.md) for component and layout rules.

`GET /admin` requires an active browser session and a current administrator
check before it reads the directory. The check crosses the durable account
tail and accepts the stored account flag or the current verified email claim
matching `administration.admin_emails`. `AUTHLING_ADMIN_EMAILS` overrides that
list. The check does not use privileges cached in a session. Missing storage
state denies access. Staged email changes cannot grant the email override.

The `sort`, `order`, and `page` query parameters select the directory order
and a page of at most 50 rows. Access, registration, and account ID orders use
projected state; only the rows of the selected page are decrypted. Directory
rows carry the email address, the profile name, and the picture ID. The
directory HTML shows no email address; the account page does. The last row of a page that has more rows
links to the next page. The browser script loads that page when the row
scrolls into view and appends its rows in place of the link. Each protected read checks the account's durable
boundary. Erased accounts are omitted; other read errors fail the page. The
handler checks administrator access again before rendering.
`GET /admin/accounts/{id}` shows one account's row and its active browser
sessions from the process-wide session inventory: lifecycle timestamps only.
Its Activity panel reads the account's subject in `AUTHLING_EVT` on each
request through an ephemeral consumer, `evtstream.Publisher.AccountEvents`.
It decrypts the email addresses in account creation and email change events
and, through `authorizations.Service.AppName`, the app names in app
authorizations.

Password sign-in and password-reset completion append a `SignedInEvent` at
the account tail, with account OCC, before they create the browser session. A
failed append fails the sign-in. Logout appends a `SignedOutEvent` after it
deletes the session; a failed append is logged and does not block the
sign-out. These are new event variants: older binaries reject them during
replay. Upgrade all replicas together, and do not roll back after the upgrade. Its only action is
picture removal. These pages do not add external connections. Existing NATS connections supply account state; the
browser loads assets from Authling's own origin.

`AdministratorChangedEvent` records a replacement administrator flag on the
existing account subject in `AUTHLING_EVT`. The account projection rejects a
change for an absent or deleted account. The internal command uses account OCC
and waits for both account and registry boundaries before retrying. This PoC
exposes no HTTP or CLI flag mutation. Operator overrides do not append events.

Historical accounts replay with the flag false. The new event variant requires
all replicas to run a supporting binary before a stored flag is changed. Older
binaries reject the unknown variant during replay; do not roll back after such
an event has been written. Merely configuring or using the email override does
not introduce this event. No stream, bucket, or subject family is added.

## Configuration

The runtime reads `authling.toml` by default. `AUTHLING_*` environment variables
override TOML values. Unknown TOML fields fail decoding.

`http.bind_address` selects the public HTTP listener and defaults to
`127.0.0.1:8080`. `AUTHLING_HTTP_BIND_ADDRESS` overrides it.

`http.public_url` declares Authling's externally visible origin and controls
browser cookie transport policy. An `http://` origin is valid only when both
the origin and listener are loopback; every other deployment must configure an
`https://` origin. For this rule and for plain-HTTP redirect URIs, a loopback
host is a loopback IP address, `localhost`, or a name beneath `.localhost`, such
as `authling.feature.localhost`. RFC 6761 reserves these names for loopback.
`AUTHLING_HTTP_PUBLIC_URL` provides the equivalent override.
Requests at another host, port, or scheme receive a temporary redirect (307)
to the configured public origin, with their path and query preserved. Redirects
run before application handlers and are not cached. Unsafe browser requests must
carry a matching `Origin`; Fetch Metadata is an additional cross-site signal.
The listener itself is plain HTTP, so production deployments terminate HTTPS
at a reverse proxy. An explicit configuration switch lets canonical-origin
checks consume proxy-overwritten `X-Forwarded-Host` and `X-Forwarded-Proto`;
the direct listener must remain trusted-only in that mode. HTTPS deployments
use a host-bound `__Host-` session cookie; the unprefixed cookie name exists
only for loopback development.

`profile_pictures.max_upload_bytes` limits one uploaded picture file and
defaults to 5 MB. `profile_pictures.store_max_bytes` sets the maximum size of
the `AUTHLING_PROFILE_PICTURES` object store; zero means no limit. Equivalent
`AUTHLING_PROFILE_PICTURES_*` environment variables override both.

`authentication.password_minimum_length` sets the local signup password
minimum and defaults to ten Unicode characters. Values from eight through 128
are accepted. `AUTHLING_AUTHENTICATION_PASSWORD_MINIMUM_LENGTH` provides the
equivalent environment override; the 1,024-byte maximum remains fixed.

The `smtp` section configures transactional email. When enabled, `host`,
`port`, and `from` are required. TLS defaults to mandatory STARTTLS (or
implicit TLS on port 465); `opportunistic` is an explicit local-development
fallback. The runtime logs a startup warning when SMTP is enabled with
`opportunistic` TLS or `tls_skip_verify`. Mailer errors do not contain email
addresses or SMTP server replies. Fields have corresponding `AUTHLING_SMTP_*`
environment overrides.

Each `[[oidc.clients]]` table declares a conventional OIDC client with `id`,
`name`, and one or more exact `redirect_uris`. An omitted `secret` creates a
public client; a secret of at least 32 characters enables
`client_secret_basic` or `client_secret_post`. The optional `require_pkce` field defaults to true;
only clients with a secret may set it to false. URL client IDs are reserved for
CIMD. Admission of unregistered clients requires `oidc.allow_unregistered_clients = true` or
`AUTHLING_OIDC_ALLOW_UNREGISTERED_CLIENTS=true`; the default is false. The runtime constructs
no CIMD resolver when disabled, rejects unregistered URL clients without DNS
or metadata requests, and advertises the capability as false in discovery.
Configured clients are independent of this setting. HTTPS redirects are mandatory outside loopback development.
`oidc.cimd_trusted_private_hosts` and `oidc.cimd_trusted_loopback_hosts` are
separate, exact-host development exceptions. They permit named CIMD hosts to
resolve only to private or loopback addresses respectively; neither permits
other special-use destinations. An issuer with a loopback hostname also permits
loopback CIMD destinations without an explicit trusted-host entry. A CIMD URL must use HTTPS, or plain HTTP on a loopback host for local development. A plain-HTTP fetch must resolve only to loopback addresses.

Operators must select exactly one NATS mode:

- `nats.embedded.enabled = true` starts a private in-process NATS server with
  JetStream and no TCP listener. Its file-backed state lives in
  `nats.embedded.data_dir`, which defaults to `.authling/nats`.
- `nats.client` connects to an external URL using a NATS credentials file.
  Credentials are mandatory so Authling uses its own NATS account.

JetStream resources use one replica by default. Explicit replica counts may be
one, three, or five.

The application-neutral embedded server lifecycle comes from
`github.com/chattocorp/chatto/pkg/natsruntime`; Authling retains its
private-listener, storage-path, logging, and deployment policy.

## NATS and JetStream

| Resource | Kind | Storage | Subjects | Purpose |
|----------|------|---------|----------|---------|
| `AUTHLING_EVT` | Stream | File, S2-compressed | `authling.evt.>` | Authoritative Authling event history |
| `AUTHLING_RUNTIME_STATE` | KV bucket | File, history 1 | Opaque HMAC-derived keys | Encrypted signup, password-reset, email-change, session, OIDC request, code, access-token, and refresh-family state, plus bounded delivery and login-attempt counters |
| `AUTHLING_KEYS` | KV bucket | File, history 1 | Opaque key references | Workflow, OIDC signing, user, and wrapped credential data keys |
| `AUTHLING_JOBS` | Stream | File, no maximum age, per-message TTLs | `authling.jobs.>` | Background job facts for the shared `pkg/jobs` queue. Succeeded facts and failed mail facts expire after three days; failed erasure facts and unfinished jobs stay |
| `AUTHLING_PROFILE_PICTURES` | Object store | File, no compression, optional `profile_pictures.store_max_bytes` limit | Object names are random `pic_...` IDs | Encrypted profile pictures; see [Profile pictures](#profile-pictures) |

`AUTHLING_EVT` enables JetStream atomic publication for multi-event
commands. The key bucket is a separate, exceptionally sensitive backup and
restore boundary.

The KV buckets allow direct gets, so any replica can answer a plain `Get`. A
follower can lag behind a committed write and return an older revision or no
entry. `storage.OpenStores` binds all buckets through
`github.com/chattocorp/chatto/pkg/jetstreamutil`, so `Get` reads through the
stream leader and observes every committed write. Watchers and key listings
still read from any replica. The bucket's `Create` also checks for a delete
marker on any replica. Revision-checked counter updates treat both JetStream
conflict codes as a conflict and read the counter again: a replicated stream
reports a conflict with a write in progress as a different code. Startup tries
stream and bucket provisioning with bounded exponential backoff and jitter
when JetStream reports a transient error, for example while a cluster elects
a leader. Each request has its own timeout. Cancellation stops retries, and
permanent configuration or authentication errors fail startup. The HTTP
listener starts only after initialization and replay complete.

Credential provisioning writes an opaque operation record before creating its
user and data keys, then removes the marker after the referencing event
is acknowledged. Failures before publication and definite OCC rejections permit
immediate cleanup. An unknown publication outcome retains both keys and the
operation marker, even if the request reports failure. Crash orphans remain
discoverable by their durable marker; Authling does not use time alone as
authority to delete keys that an in-flight replica could still reference.

## Persisted events and subjects

Persisted records use the `authling.core.v1.Event` protobuf envelope:

New envelope IDs are opaque random `evt_...` values. Encoding and replay
accept historical single-token identifiers but reject whitespace, subject
separators, and email-address punctuation; correlation fields use the same
token-safe vocabulary.

| Event | Subject | Aggregate | Contents |
|-------|---------|-----------|----------|
| `AccountCreatedEvent` | `authling.evt.account.{accountId}` | Account | Opaque account ID, envelope creation time, and encrypted local credential fields including the preferred username |
| `PasswordResetRequestedEvent` | `authling.evt.account.{accountId}` | Account | Opaque account and credential-event IDs; the envelope ID identifies the audit request |
| `SiteSettingsChangedEvent` | `authling.evt.site-settings` | Site settings | Actor account ID, prior revision, public replacement name, description, and introduction; envelope records time and event ID |
| `PasswordChangedEvent` | `authling.evt.account.{accountId}` | Account | Opaque account, credential-key, prior-credential, ceremony, and optional reset-request references plus the replacement encrypted password verifier |
| `EmailChangeRequestedEvent` | `authling.evt.account.{accountId}` | Account | Opaque account and reauthenticated credential-event IDs |
| `EmailChangedEvent` | `authling.evt.account.{accountId}` | Account | Opaque account, credential-key, request, and prior-credential references plus the replacement encrypted email |
| `ProfileUpdatedEvent` | `authling.evt.account.{accountId}` | Account | Opaque account and credential-key references plus replacement encrypted preferred-username and full-name fields |
| `EmailClaimedEvent` | `authling.evt.account-registry` | Account registry | Opaque account and optional staged credential-event IDs |
| `OIDCGrantAuthorizedEvent` | `authling.evt.account.{accountId}` | Account | Opaque account, grant, and prior-authorization IDs; keyed exact-client digest; encrypted client display snapshot and account key references; granted scopes; consent disclosure version |
| `OIDCGrantRevokedEvent` | `authling.evt.account.{accountId}` | Account | Opaque account, grant, and active authorization-event IDs |
| `ProfilePictureSetEvent` | `authling.evt.account.{accountId}` | Account | Opaque account, picture, and key references; NATS object location; media type; nonce; replaced picture and its location |
| `ProfilePictureRemovedEvent` | `authling.evt.account.{accountId}` | Account | Opaque account and picture IDs, NATS object location, and the acting administrator's account ID when not self-service |
| `AccountErasureRequestedEvent` | `authling.evt.account.{accountId}` | Account | Current credential and key references, and the current picture and its location; permanent access denial |
| `EmailReleasedEvent` | `authling.evt.account-registry` | Account registry | Opaque account and erasure-request correlation; atomic email release |
| `AccountErasedEvent` | `authling.evt.account.{accountId}` | Account | Opaque account and request correlation; live key purge completion |
| `SignedInEvent` | `authling.evt.account.{accountId}` | Account | Opaque account ID and sign-in method; audit-only, written before the browser session |
| `SignedOutEvent` | `authling.evt.account.{accountId}` | Account | Opaque account ID; audit-only, written after the owner signs out one browser |
| `IssuerEstablishedEvent` | `authling.evt.issuer` | Issuer singleton | Immutable issuer URL and opaque signing-key reference and ID |
| `OIDCSigningKeyRotationRequestedEvent` | `authling.evt.issuer` | Issuer singleton | Opaque future signing-key reference |
| `OIDCSigningKeyPreparedEvent` | `authling.evt.issuer` | Issuer singleton | Opaque signing-key reference, public fingerprint ID, and activation time |
| `OIDCSigningKeyActivatedEvent` | `authling.evt.issuer` | Issuer singleton | New and preceding key identities plus predecessor retirement time |
| `OIDCSigningKeyRetirementRequestedEvent` | `authling.evt.issuer` | Issuer singleton | Opaque identity of the predecessor removed from JWKS before destruction |
| `OIDCSigningKeyRetiredEvent` | `authling.evt.issuer` | Issuer singleton | Opaque identity whose private material was destroyed |

The account ID is restricted to one NATS-safe token. Structural account
creation uses per-account OCC. Verified local account creation atomically
publishes `AccountCreatedEvent` to the per-account subject and
`EmailClaimedEvent` to the PII-free registry subject. OCC guards both the new
account aggregate and current registry tail, serializing email claims across
replicas without a durable email-derived index.

## Models

The account model consumes `authling.evt.account.*` and
`authling.evt.account-registry`. It maps opaque account IDs to creation times.
During replay it resolves and decrypts active local credentials and rebuilds a
keyed digest index of normalized emails. It retains encrypted verifier fields and
opaque key references, but neither plaintext email nor plaintext password
verifiers. It retains encrypted profile fields and decrypts them only at the
account-service read boundary. The model retains bounded password-reset request correlations so
replay can validate recovery-produced password changes. Password changes
validate their declared recovery or signed-in ceremony, replace the current
encrypted verifier, and advance a durable account authentication version. The
model retains a bounded set of email-change requests per account
so replay can require the exact reauthentication audit chain without retaining
abandoned request IDs without bound. An email-change account event stages its
encrypted replacement; the adjacent correlated registry event swaps the active
digest and credential and advances the authentication version. Before a
credential-generation-bound password or request-audit command evaluates its
precondition, the account service captures and waits for both the account and
registry tails and rejects a staged replacement that is not active yet. Local
authentication, signed-in password change, and email-change reauthentication
share distributed attempt limits and bounded Argon2 capacity. They resolve and
decrypt a verifier only for one bounded Argon2id comparison; absent login
accounts resolve a persistent synthetic key hierarchy and encrypted dummy
verifier through the same storage path.
After a successful password check, login waits for both account and registry
projection boundaries and reads the generation only if the exact verified
credential remains active. Audit events do not change that credential proof.

The runtime does not become ready until the projections have replayed their
captured startup history. A decode or apply failure fails the projection and
runtime.
After account creation commits, the account service waits for the committed
stream position before returning the projected account.

The account projection is currently cold-replay-only. It has no snapshot or
local-checkpoint persistence.

The authorization-grant projection consumes `authling.evt.account.*` and
materializes active grants by account, exact client ID, and opaque grant ID. It
validates account existence and the correlation chain for explicit renewal and
revocation, retains ended grant IDs to prevent generation reuse, and serves
only after startup replay. Grant commands synchronize to the account tail,
publish with account-subject OCC, retry from refreshed state after conflicts,
and wait for their committed position. The projection is cold-replay-only and
retains scopes and encrypted client display metadata. The service decrypts
metadata for display and authenticates it before consent reuse. Metadata keys
must match the account creation event. Only encrypted grant records are
supported. See [FDR-010](../fdr/FDR-010-oidc-authorization-grants.md) for the
encryption and disclosure-version rules.

The browser-session inventory is a process-wide in-memory model over one
filtered `session.*` watcher on `AUTHLING_RUNTIME_STATE`. It decrypts the latest
session value for each key and maintains account-to-session and reverse-key
maps. The KV bucket remains authoritative, and the inventory has no snapshot,
checkpoint, or second persisted index. Startup replays all live session keys;
delete markers remove them. Malformed records are omitted because they cannot
authenticate. A watcher startup failure prevents readiness, and a later
watcher failure stops the runtime. Session writes wait for their observed KV
revision when this model is running.

The issuer projection consumes the singleton `authling.evt.issuer` subject.
On first initialization, its service creates or resolves the RS256 signing key
and establishes the issuer with subject-level OCC. It then materializes one
active key and at most one pre-published successor or unexpired predecessor.
A new rotation waits for the preceding retirement to complete. The in-process
reconciler automatically requests rotation when the active key reaches its
configured age, creates event-owned key material,
activates it after ten minutes of JWKS publication, and retires the predecessor
after a 15-minute overlap. Every transition uses issuer-subject OCC and waits
for its projected position. Restart resumes incomplete creation or destruction
outcomes. Every later startup requires the configured public URL and all
published signing-key identities to match their protected key records. Issuer
or key drift prevents readiness.

## HTTP interface

The HTTP handler renders HTML with templ. Vite compiles Tailwind CSS, IBM Plex
Sans, and Iconify glyphs during the build; the resulting assets are embedded
in the Go executable and served below `/assets/`. The runtime has no Node.js or
third-party asset-host dependency.

The server computes one content hash from the embedded asset names and bytes.
Pages use `/assets/<hash>/` URLs, which have a one-year immutable public cache
lifetime. Relative font URLs in CSS use the same version. The shared page layout
preloads the Latin IBM Plex Sans font so the browser can reuse it on each page.
Unversioned asset URLs require cache revalidation with an ETag. Missing files and
unknown versions are not cached. HTML and authentication responses retain
`Cache-Control: no-store`.

The `site` configuration supplies default public name, description, and sign-in
introduction through TOML or environment variables. The name defaults to the
configured public hostname, never a request header. `internal/sitesettings`
captures the settings subject tail and waits for its required in-memory
projection before returning current values. Browser handlers attach these
values to request context; email workflows resolve them before composition.
Configuration defaults apply only before the first settings event.

`GET /admin/appearance` and `POST /admin/appearance` require current administrator
access. POST also requires a matching origin and a bounded form body. Save checks
administrator access again, then appends a `SiteSettingsChangedEvent` with
subject-level OCC. The event records actor ID, time, previous revision, and
public replacement values in plaintext. Conflicts synchronize the projection again and
preserve input without retrying the edit. Successful saves wait for local
application. The projection validates the predecessor
chain, envelope, and text constraints during live processing and cold replay.
Settings history has no encryption-key dependency and remains after account
erasure. No new storage resource or external connection is added.
See [ADR-009](../adr/ADR-009-live-presentation-settings.md) for rollout rules.

Display text does not change issuer or
client identity. Forms use a compact layout; account settings use a wider layout
with separate profile, security, connected-app, session, and deletion sections.
See [FDR-014](../fdr/FDR-014-site-identity.md).

The Content Security Policy permits local scripts and prohibits third-party
content, inline scripts, and eval. A locally bundled htmx module enhances ordinary
links and ordinary sign-in by replacing the page body. Other forms and OAuth
navigation remain native.
History restores fetch fresh HTML without caching account pages in browser
storage. All essential authentication interactions also work through ordinary
server-rendered links and forms with JavaScript disabled. See ADR-003.

`GET /signup` renders the email form. Three POST endpoints start a flow, verify
its code, and complete account creation with a password. Unsafe requests reject
cross-origin browser submissions. Signup from an OIDC login carries the
validated pending request ID through its forms and resumes consent after
session creation. A silent OIDC request returns
an authorization code or a protocol error without rendering login or consent;
its encrypted `silent` flag survives restart.
The browser carries a random opaque flow token in hidden fields; raw email addresses, OTPs, and passwords never enter
URLs.

`GET /login` renders local credential login. `POST /login` applies a shared,
keyed attempt limit before checking the encrypted credential and creates a
fresh browser session on success. `GET /account` requires that session, and
same-origin `POST /logout` revokes it. Successful signup also starts a session.
The host-only browser cookie carries only a random opaque bearer and is
`HttpOnly`, `SameSite=Lax`, scoped to `/`, persistent for 90 days, and secure outside
the explicit loopback development mode.

The `internal/runtimejson` codec encodes version-1 encrypted JSON envelopes
for signup, password reset, email change, sessions, and OIDC runtime state.
It preserves the capitalized workflow fields and lowercase session/OIDC fields.
Callers supply the existing key and associated data, including the storage key.
They retain expiry, revision checks, storage access, and domain validation.
The codec clears temporary plaintext buffers before returning. Existing records
remain readable, and old readers can read new records without migration.

Session records are authenticated-encrypted in runtime state beneath
HMAC-derived keys. New sessions have a 90-day absolute lifetime and no separate
inactivity limit. Existing records keep their stored expiry. Activity updates use OCC and never extend the absolute
deadline. Each session records the account authentication version current at
issuance. Password reset, signed-in password change, and verified email change
advance that durable version, invalidating every older session across replicas
and restarts. Login, signup, and recovery bind session creation to the exact
authentication generation that authorized the operation. A later mutation
cannot upgrade an earlier proof to the new generation. The event and session
storage formats are unchanged; all replicas must run the fix to close the old
session-creation path. Logout deletes the server record before clearing the
cookie.

`GET /account` renders the profile summary, connected apps, and the password,
sign-out, and deletion actions. `GET /account/security`, `GET /account/sessions`,
and `GET /account/apps` redirect to `/account`. The page requires an active
session.

`GET /password-reset` starts verified-email recovery. Three POST endpoints
create an expiring flow, verify its six-digit code, and commit a new password.
Claimed and unclaimed valid addresses follow the same email-delivery and
browser path. After non-refundable admission and delivery limits accept an
existing account's request, a PII-free `PasswordResetRequestedEvent` must commit
before flow creation or SMTP
delivery; absent accounts have no aggregate on which to record one. Encrypted
flow state is bound to that audit event and the credential event current at
start. Account-subject OCC prevents concurrent stale flows from overwriting a
newer password while tolerating intervening request-audit appends. Successful
completion links `PasswordChangedEvent` to the request event, preserves the
account ID and email claim, creates a new browser session, and can resume an
interrupted OIDC consent request.

`GET /account/email` requires a valid browser session and renders signed-in
email change. Three POST endpoints reauthenticate the current password, verify
a six-digit code delivered to the requested address, and confirm completion.
`EmailChangeRequestedEvent` commits before flow creation or delivery and stores
no address. The encrypted flow binds both addresses and the requested change to
the reauthenticated credential. Multiple flows can coexist, but the first
credential mutation makes the others stale. Completion atomically appends an
encrypted `EmailChangedEvent` and PII-free correlated `EmailClaimedEvent` under
account and registry OCC. The old address remains authoritative until that
batch commits; afterward Authling advances the durable authentication version,
creates a fresh completing session, and queues a security notice
to the old address. A retry after an ambiguous process failure recognizes the
committed request from the projected credential; notification recovery is
at-least-once and can duplicate the notice. A 45-second OCC-backed completion
lease encloses explicitly bounded lease acquisition, identity mutation,
notification, and cleanup phases so concurrent recovery cannot overlap active
completion. The replacement session is bound to the email change's exact
authentication generation, and a later credential generation invalidates both
recovery and session establishment. The completion POST redirects to the
account page with a refresh-safe success result and, when needed, the
old-address delivery warning.

`GET /account/password` requires a valid browser session and renders signed-in
password change. Its POST requires the current password, a distinct replacement
that satisfies the configured password policy, and matching confirmation. The
current-password check uses an OCC-backed distributed attempt limit and bounded
Argon2 capacity. Completion waits through captured account and email-registry
projection boundaries, then appends a `PasswordChangedEvent` bound to the exact
reauthenticated credential. It advances the authentication version, invalidates
older browser sessions, and creates a replacement session at that exact
generation. The account ID, verified email, and OIDC `sub` remain unchanged.
Both password commands use one private replacement method in `accounts` for
password hashing, verifier encryption, event publication, and projection waits.
Each command retains its input checks and ceremony kind. Recovery also retains
its request event reference. A confirmed conflict triggers a fresh credential
check; retries reuse the same event and encrypted verifier. Other publication
errors return without retry because the commit outcome can be unknown.

`GET` and `HEAD /.well-known/change-password` return a temporary, non-cacheable
redirect to this page. A signed-out request carries only this fixed internal
return target through login. Other submitted return targets are ignored.

OpenID Connect mounts discovery at `/.well-known/openid-configuration` and its
protocol endpoints below `/oauth/`. Authorization accepts only code flow,
requires `openid`, and accepts optional `profile` and `email` scopes. S256 PKCE is mandatory except for
configured confidential clients with `require_pkce = false`. Supplied PKCE
challenges always require matching verifiers; unexpected verifiers are rejected.
Signed-out requests resume through an opaque server-side request ID after
login. Encrypted session state carries a separate authentication timestamp;
email-change session replacement preserves it. Encrypted OIDC request state
stores `max_age` and forced-login constraints. Both grant reuse and approval
check these constraints, return stale sessions to login, and copy the actual
authentication time into the ID token's `auth_time` claim.
`GET /oidc/consent` reuses a durable exact-client authorization grant
when it covers the requested scopes and current disclosure version, except
when `prompt=consent` requires an explicit decision. For a configured
`first_party` client, it records an uncovered grant without the page.
A signed-out browser goes to signup for `prompt=create`, otherwise to login. The page lists the account
ID plus names and verified email only for the requested scopes, and discloses
later changes. Same-origin `POST /oidc/consent`
requires the current form disclosure version to record explicit approval
before authorizing the expiring request or returns a denial to the validated
client redirect.

Disclosure version 3 is required for approval and reuse. The event decoder and
metadata decryption retain version-1 and version-2 support, but older binaries cannot replay
new grants. Upgrade all replicas together; do not roll back after writing a
version-3 grant. Explicit approval adds scopes for the selected resource. Subset reuse does not
expand permissions. The encrypted metadata keeps each resource scope set separate.

The provider's account dependencies check active status for every claim
response and hydrate profile or current verified email only for authorized
scopes. ID tokens retain authorized UserInfo claims. UserInfo uses the scopes
stored in encrypted access-token state, never scopes from the HTTP request.
Plaintext email is not added to events, projections, or token records.

`GET /account` lists active OIDC grants in its Connected apps panel, separately
from Authling browser sessions. Same-origin `POST /account/authorizations/revoke` authorizes the
opaque grant ID under the current account and commits revocation. Revocation
forces future authorization to ask again but does not terminate already issued
five-minute tokens or relying-party sessions.

Conventional clients resolve from configuration. With CIMD explicitly enabled,
unconfigured HTTPS URL client IDs resolve through the bounded CIMD fetcher, which disables redirects and
proxies, validates DNS destinations before fetch and dial, and caps fetch time,
body size, concurrency, and cache lifetime. Each process admits at most eight
cache-miss lookups without a waiting queue, before DNS work starts. One
five-second lookup deadline includes DNS and body reads. Its cache holds at
most 256 clients, removes expired entries on access, and evicts the entry with
the earliest expiry when full. Pending requests, code mappings,
access-token records, and refresh families are encrypted and expire in runtime state.
New authorization requests first consume a shared OCC admission counter in
`AUTHLING_RUNTIME_STATE`. It permits 1,000 admissions and expires ten minutes
after the last admission. Failed work does not refund it. Recovery uses separate
global and keyed per-address admission counters with a 15-minute quiet window,
so failed SMTP delivery cannot bypass the bound on permanent recovery events.
These counters contain no identifiers or secrets and share no event subjects.
Authorization-code claim uses KV OCC so concurrent exchange has at most one
winner. ID tokens use the active RS256 key; JWKS publishes its public key plus
any prepared successor and unexpired predecessor. JWKS responses have a
five-minute public cache lifetime. New access tokens are RS256 JWTs with `typ: at+jwt`. Their five-minute lifetime
fits the existing signing-key retirement overlap. A stable symmetric key
remains available to read legacy opaque tokens until expiry. ID tokens and UserInfo return the account ID as `sub` and non-empty,
encrypted-at-rest profile hints as `preferred_username` and `name`.

The HTTP server bounds header, body-read, response-write, and idle time. Signup,
password reset, signed-in password change, and email change also cap request
bodies. OTP flows globally limit accepted mail and bound completion work per
process. The mail job pool bounds concurrent SMTP attempts.

Signup, password reset, and email change use `storage.DeliveryBudget` for
refundable delivery counters. Each workflow keeps its existing global key,
HMAC-derived recipient keys, limits, and 15-minute quiet window. The budget
reserves global capacity before recipient capacity. Failed queue acceptance refunds
confirmed reservations on a best-effort basis. Counter mutations retry only
confirmed revision conflicts. An uncertain write acknowledgement stops the
operation and can leave capacity consumed until expiry. Rollback attempts both
counters even if one fails. Non-refundable request admission remains separate.

## Queued email

`email.QueueSender` stores messages in encrypted, expiring runtime records at
`email-delivery.{opaqueId}`. It uses the workflow key and associated data bound
to the record key. The existing runtime JSON envelope contains the recipient,
subject, body, and absolute expiry. After SMTP acceptance, content removal has
its own five-second timeout and continues through worker cancellation.
Job facts contain only an opaque ID and policy, never content or SMTP error text.

The `authling-jobs-email-v1` consumer filters email jobs on `AUTHLING_JOBS`.
It has explicit acknowledgement, a one-minute acknowledgement wait, unlimited
deliveries, no pending-acknowledgement limit, and eight workers. It runs beside
the erasure consumer under the runtime lifecycle. Attempts have a thirty-second
timeout, capped by mail expiry. Retry starts at five seconds and uses queue
backoff. Codes expire with their 15-minute flow; security notices expire after
24 hours. Failed mail facts expire after three days; erasure retention is unchanged.

Accepted mail survives restart. SMTP acceptance is not atomic with content
removal, so duplicates remain possible. A replay after content removal completes
without another send. Older replicas send inline and do not consume email jobs.
A full rollback leaves accepted jobs waiting for a capable replica, within their
original deadline. No existing consumer or event contract changes.

## Resource and refresh-token state

The OIDC boundary keeps library code, PKCE, and client authentication checks,
and owns JWT access-token and refresh-token issuance. ID tokens keep client
audiences. An access token names the approved API as its only audience, or
UserInfo when the request has no resource. Every JWT
UserInfo request verifies type, algorithm, signature, issuer, audience, expiry,
and its live encrypted token record before reading current account claims.

`oidc.refresh-family.*` keys use the existing deployment-keyed digest helper.
One encrypted JSON record stores the bound authorization, current generation,
last rotation time, repeat flag, absolute and idle deadlines, and revocation flag. The JSON representation is a
persisted runtime contract, consistent with other OIDC workflow records.
Credentials contain an opaque random family ID, generation, and domain-separated
HMAC. Raw credentials are not stored. The record lives until absolute expiry;
rotation and reuse revocation use revision-checked TTL writes through the bound
leader-reading store. The one repeat of the previous credential within the
reuse grace period sets the repeat flag and returns the current credential.
After a definite OCC conflict, rotation reads the family again; a third
conflict triggers family revocation. Unknown write outcomes fail closed. No new bucket, stream, event variant, or worker is
introduced.

The grant service synchronizes to the account tail before returning a current
grant. Refreshes require its generation, offline permission, scopes, resource,
and current client policy. Local API validation cannot observe revocation until
the JWT expires. See [ADR-010](../adr/ADR-010-resource-access-and-refresh-tokens.md).

## Account deletion and erasure

`GET /account/delete` renders the effects and limits from
[FDR-013](../fdr/FDR-013-account-deletion.md). Its same-origin, body-limited POST
requires an active session, explicit confirmation, and a fresh throttled password
proof at the current authentication version. Account and registry OCC commit
`AccountErasureRequestedEvent` and `EmailReleasedEvent` as one atomic batch.
Commands wait through both relevant subject boundaries and reject staged email
changes. The request removes the account, email index, credentials, profile,
recovery requests, and grants from active projections. Session checks cross the
durable account tail; storage errors deny access without deleting valid sessions.
Protected profile reads also cross that boundary, which denies code exchange and
UserInfo after deletion. In-flight operations must pass their account boundary;
OCC prevents an identity mutation from committing after the request.

A separate key-free erasure projection starts before the account projector. It
records account key ownership, request and release positions, and completion.
Its account index uses `events/intern.Table[accountIDKind]` and dense state
records. Only accepted account creation allocates a handle. Reads and rejected
events do not allocate IDs. Handles remain process-local; public state and
persisted events keep string account IDs. The projection lock guards both the
table and its records, and erasure tombstones retain their slots.
It retains ownership history to reject key reuse and substitution. Account replay
skips protected email decryption only with durable erasure evidence; it still
validates structural account history. A failed key read repeats the erasure
barrier to cover another replica's concurrent purge. Missing active keys remain
a fatal replay error. No active email index entry is built from erased history.

The named durable consumer `authling-account-erasure` filters
`authling.evt.account.*`, uses explicit acknowledgements, a one-minute ack wait,
and one pending message. It acknowledges other account events without work.
For each `AccountErasureRequestedEvent` it stores an `account_erasure` job in the
shared [`pkg/jobs`](../../../pkg/jobs/README.md) queue before acknowledgement.
The job holds only the source subject, sequence, and message digest. The
`authling-jobs` consumer of `AUTHLING_JOBS` runs one job at a time. The first
retry waits one second; delays double up to thirty minutes. The attempt budget
is effectively unlimited, because Authling has no manual retry. Each attempt
reads the request again, waits for account and grant projections to validate
the decision, purges the user key then its wrapped data key from
`AUTHLING_KEYS`, and appends `AccountErasedEvent` with account OCC. Repeated
purges and repeated completion attempts are safe. The request remains the retry
authority if a reply is lost or the process stops. Processes on multiple
replicas share both consumers. The two-minute acknowledgement wait of the
`authling-jobs` consumer is the claim on a job, and a progress heartbeat
renews it. Authling does not run the job view. Errors do not include protected
data.

The account key vault does not cache unwrapped keys. Historical ciphertext and
PII-free structure remain in the event stream. Workflow-key-encrypted email
change records can retain both addresses until their original 15-minute expiry;
other verification flows have the same independent maximum lifetime. Session
and OIDC records retain their existing expiry policies but cannot authorize the
deleted account. Key erasure does not retract SMTP already in progress or data
already returned to a relying party.

A completion event proves purges from the live key API, not secure removal of
filesystem remnants, snapshots, backups, external key exports, or other apps'
data. An operator must retire key backups under a separate retention policy.
Restoring a snapshot from before deletion can restore the identity and keys;
do not serve that restore as current state without reconciling later deletions.
New event variants require all replicas to use this release before deletion.
There is no migration or mixed-version fallback for this undeployed product.

## Profile pictures

[FDR-011](../fdr/FDR-011-account-profile.md) and
[ADR-011](../adr/ADR-011-profile-pictures-in-nats-object-store.md) define the
behavior.

| Part | Location | Role |
|------|----------|------|
| Upload processing | [`internal/pictures/process.go`](../../internal/pictures/process.go) | Format sniffing, decoder limits, square crop, scale, JPEG re-encoding |
| Upload rate limit | [`internal/pictures/service.go`](../../internal/pictures/service.go) | `picture-upload-limit.` counter in `AUTHLING_RUNTIME_STATE`, 10 attempts per hour per account |
| Object access | [`internal/pictures/objects.go`](../../internal/pictures/objects.go) | Reads, writes, and idempotent deletes in `AUTHLING_PROFILE_PICTURES` |
| Commands and projection | [`internal/accounts/profile_change.go`](../../internal/accounts/profile_change.go), [`internal/accounts/pictures.go`](../../internal/accounts/pictures.go) | One atomic name-and-picture batch per save, encryption, account-subject OCC, current picture per account, decryption for serving |
| Cleanup job | [`internal/pictures/cleanup.go`](../../internal/pictures/cleanup.go) | Durable consumer `authling-profile-picture-cleanup` hands `profile_picture_cleanup` jobs to the `authling-jobs` consumer |
| `GET /pictures/{id}` | [`internal/web/profile.go`](../../internal/web/profile.go) | Public, immutable picture response; 404 for unknown, replaced, removed, and erased pictures |
| `POST /account/profile` | [`internal/web/profile.go`](../../internal/web/profile.go) | Same-origin multipart Save profile: names, a new picture, or a removal |
| `POST /admin/accounts/{id}/picture/remove` | [`internal/web/administration.go`](../../internal/web/administration.go) | Same-origin administrator removal |

The cleanup job deletes the object that a `ProfilePictureSetEvent` replaces,
that a `ProfilePictureRemovedEvent` removes, or that an
`AccountErasureRequestedEvent` names. It reads the location from the source
event and needs no projection. Picture IDs are never reused, so a deleted
object never becomes current again.

The picture events are new variants. Older binaries reject them during replay,
and they also reject consent disclosure version 4. Upgrade all replicas
together, and do not roll back after the upgrade.

An object that Authling wrote but whose event did not commit stays in the
store when the process stops before it deletes the object, when the
deletion fails, or when the append outcome is unknown. No event records it, so no cleanup job deletes it. Upload
rate limits bound this growth. Reconciliation of such orphans is open work.

## Deliberately absent

The runtime does not yet contain MFA recovery, browser-device
or location tracking, emergency
manual signing-key rotation, diagnostic endpoints, or backup tooling.
Application data, documents, and generic synchronization are deliberately
outside Authling's identity-provider boundary.
