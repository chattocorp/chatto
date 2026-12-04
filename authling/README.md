# Authling

Authling is a standalone, self-hostable OpenID Connect identity provider. Its
experimental runtime currently provides verified-email signup, encrypted local
credentials, password login and reset, verified email change, signed-in
password change, revocable browser sessions, durable OIDC authorization grants,
and a small Authorization Code OpenID Provider for conventional and CIMD
clients. It also stores only
identity-provider state; application data and synchronization are outside its
scope.

Contributors must read [`AGENTS.md`](AGENTS.md) before making Authling changes.
Authling's ADRs, FDRs, architecture inventory, and glossary live under
[`docs/`](docs/README.md).

## Container image

Build from the containing repository root:

```sh
docker build -f authling/Dockerfile -t authling:local .
docker run --rm --network none --read-only authling:local version
```

The image includes the web assets and runs as UID 1000. Its default command is
`run`; mount a configuration file and pass `run --config /config/authling.toml`,
or configure it through environment variables. The development configuration
is not loaded from the image's `/data` working directory.

Images are available for `linux/amd64` and `linux/arm64`. CI builds the image
for each change to Authling. It builds each platform on a runner of the same
architecture and runs `authling version` in each image. CI makes release tags
only after this build succeeds. Each push to `main` that changes Authling
publishes `ghcr.io/chattocorp/authling:<full-commit-sha>` and moves the `dev`
tag to it.

Merging Authling's Sweet release PR starts CI. Successful checks create its
independent `authling/v<version>` tag. The same CI run then builds and publishes `ghcr.io/chattocorp/authling:<version>`;
for example, `authling/v0.3.0` publishes `:0.3.0`. Only the highest stable
version also moves the `latest` tag. The workflow
rejects a release tag that differs from `version.go` or `.sweet.yml`, and checks the executable's version before publishing.
Release versions can include a prerelease suffix, but not `+` build metadata.
A published release image stays unchanged: a run that publishes its tag again
sets only `latest` again from it. To publish a release tag again, run CI
manually with the tag (see [`docs/RELEASING.md`](../docs/RELEASING.md)).

The workflow summary reports the published image digest. Deploy that digest to
staging and verify the release image, then promote the same digest to production
through a separate deployment PR. Flux applies the digest recorded in Git;
publishing a release does not select or deploy a production version. Use the
verified digest as the deployment identity.
Never rebuild an image as part of production promotion.

For an external NATS server with a private CA, mount its CA in a dedicated
directory and add that directory to `SSL_CERT_DIR` alongside `/etc/ssl/certs`.
This extends Go's process-wide trust store, including outbound HTTPS. Do not
disable TLS verification. Authling starts its HTTP listener only after startup
replay and issuer initialization finish. A TCP startup/readiness probe can
check that milestone, but does not prove continuing NATS or JetStream health.
Allow at least ten minutes for startup probes if the process must wait for
JetStream recovery. Authling retries transient stream and bucket provisioning
errors with bounded backoff; permanent configuration errors still fail startup.

When the external account uses tiered JetStream quotas, provide an R1 tier for
Authling's temporary ordered consumers and browser-session KV watcher, even
when `AUTHLING_NATS_REPLICAS=3` puts all three data streams in R3. An R3-only
account can reject those consumers with NATS error 10120 (no applicable tier).
Keep the R3 tier and its storage allowance when adding R1. Accounts with an
applicable default tier do not need separate R1/R3 tiers.

If a required background task fails during startup, Authling exits and reports
the underlying error. For error 10120, the message also identifies the account
tiers to check. Consumer-limit errors require sufficient consumer capacity;
restarting alone does not correct account quotas.

Authling is a separate product from Chatto:

- it is built from its own Go module;
- it runs as its own process with its own configuration and lifecycle;
- it connects through credentials for its own NATS account; and
- it has an independent version, changelog, and `authling/v*` release tags.

The repository-level `go.work` file supports local development across Authling
and Chatto. Authling must not import Chatto domain or `internal` packages.
Reusable event-sourcing mechanics live in the unstable shared
[`github.com/chattocorp/chatto/pkg/events`](../pkg/events/README.md) module,
while embedded NATS lifecycle mechanics live in
[`github.com/chattocorp/chatto/pkg/natsruntime`](../pkg/natsruntime/README.md).
Authling consumes shared modules only for concrete runtime needs.

Authling is incubated in this repository temporarily. Once the shared framework
can be consumed through a stable, versioned boundary, Authling is intended to
move to its own repository.

An embedding adapter may be added later, but the standalone runtime remains
the primary deployment model and an embedded Authling instance must still use
its own NATS account.

## Development

Run Authling's tasks from the Authling directory:

```sh
cd authling
mise setup
mise test
```

`mise setup` installs the Go and web dependencies, including Playwright's
Chromium build. You can then run the browser end-to-end suite with:

```sh
mise test-e2e
```

Each end-to-end test starts dedicated Authling and Mailpit processes with an
isolated temporary embedded-NATS directory and Mailpit database. The harness
removes that state after the test. Set `AUTHLING_E2E_KEEP_STATE=1` to preserve
it while diagnosing a failure.

### Official OIDC conformance tests

On macOS or Linux with Docker Compose running, use:

```sh
mise test-conformance
```

The task starts the pinned OpenID Foundation suite, an isolated Authling
instance, and Mailpit. It runs the discovery test, then prints a link to a
running S256 PKCE test. Open that link in Chrome and follow the test's browser
link. Create a synthetic account if needed, get its verification code from
Mailpit, and complete consent. The suite then checks the token exchange.
Accept the self-signed certificate only for this local test site. No system
certificate settings change.

Use the suite at `https://conformance.localhost:8443/` to inspect results and
run more tests. Run one test at a time because they share a callback alias.
The two confidential suite clients explicitly set `require_pkce = false`.
Public and CIMD clients retain mandatory PKCE. This task does not run the
complete Basic OP plan or prove certification. See the
[local conformance baseline](tools/conformance/README.md) for the full manual
run and its remaining warnings and review results.

For automated provider regression checks, run `mise test-conformance-ci`.
This task creates a synthetic account, drives login and consent, and checks
discovery, supported scopes, POST client authentication, and S256 PKCE. It
uses fresh state and removes the processes, containers, and database volume
when it finishes. `conformance-results.json` contains only module outcomes
and condition names. Unexpected warnings, failures, skips, review results,
and timeouts fail the task. See the [baseline](tools/conformance/README.md)
for the explicit warning policy and coverage limits.

The repository integration task `mise test-oidc-conformance`, run from the
repository root, also checks Chatto as a relying party. Authling's task does
not require Chatto. CI runs the combined task and uploads only its summary.

For the interactive task, press Ctrl-C to stop the processes and containers. Test accounts, suite results,
and generated client configuration remain in `.authling/conformance/`. This
directory is separate from normal development data. Do not publish it: the
suite stores test tokens and secrets. Only use synthetic accounts.

The task uses ports 8443, 9443, 19400, 19408, and 19409. It needs `curl`
and Docker Compose, OpenSSL, and Playwright Chromium. On Linux the isolated
Authling listener binds all host interfaces so the Docker proxy can reach it;
use a trusted development host or an isolated CI runner. Image downloads contact GitLab and Docker registries;
test traffic stays local. The suite runs in development mode without a hosted
login. The suite and TLS proxy bind only to loopback.

### Build and run

Build and inspect the executable:

```sh
mise build
./bin/authling version
```

Start Mailpit in one terminal, then run Authling with the checked-in development
configuration in another:

```sh
mise mailpit
```

```sh
mise authling run
```

For development with ready-to-use accounts, run both processes together:

```sh
mise dev
```

This builds `bin/authling-dev` with the Go `bootstrap` tag and enables account
bootstrap before HTTP starts. It creates these verified local accounts without
sending verification email:

| Account | Initial password | Development access |
| --- | --- | --- |
| `alice@alice.com` | `foobar123` | Administrator through the configured email override |
| `bob@bob.com` | `foobar123` | Regular user |

The repository's `mise dev-full` uses the same bootstrap. Existing accounts at
these addresses keep their IDs, passwords, profiles, and stored administrator
flags. A restart does not reset them. If a fixture account is deleted or its
email changes, the missing fixture address is created again on the next start.
Alice's administrator override is a development-task default; set
`AUTHLING_ADMIN_EMAILS` to choose a different list.

`mise build` and `mise authling run` use the untagged `bin/authling` and do not
seed users. A tagged binary also needs `bootstrap.enabled = true` in TOML or
`AUTHLING_BOOTSTRAP_ENABLED=true`; `mise dev` sets this automatically. Untagged
binaries reject attempts to enable bootstrap. Only the compiled fixture path
accepts the short initial password; signup and password changes retain the
configured password policy. Development bootstrap does not send email or make
other new external connections.

Use only disposable development storage with the bootstrap enabled. Clearing
that storage recreates the fixtures with new IDs and invalidates existing
Chatto links to those identities. Browser tests keep their isolated accounts
and use the untagged binary.

The development configuration serves Authling at <http://localhost:8080>, with
signup at <http://localhost:8080/signup>, login at
<http://localhost:8080/login>, and password reset at
<http://localhost:8080/password-reset>. Signed-in accounts can change their
verified email address or password, sign out, and manage authorized OIDC apps
from <http://localhost:8080/account>.
Authling also redirects `/.well-known/change-password` to the signed-in
password-change page for compatible password managers.
Mailpit receives SMTP on port 1025 and shows captured messages at
<http://127.0.0.1:8025>. Set
`AUTHLING_HTTP_BIND_ADDRESS` to override the Authling listener and
`AUTHLING_HTTP_PUBLIC_URL` to its externally visible origin. The checked-in
configuration declares a loopback HTTP origin for local development.

### Password policy and reverse proxies

Local passwords require ten Unicode characters by default. Configure
`authentication.password_minimum_length` (or
`AUTHLING_AUTHENTICATION_PASSWORD_MINIMUM_LENGTH`) to choose a minimum from
eight through 128; passwords remain limited to 1,024 UTF-8 bytes. Authling also
rejects exact, case-insensitive matches from its small built-in list of common
passwords. This baseline list is not yet a comprehensive compromised-password
corpus.

### Profile pictures

Authling stores profile pictures encrypted in the `AUTHLING_PROFILE_PICTURES`
NATS object store. It needs no other storage. Configure the limits in the
`[profile_pictures]` table:

- `max_upload_bytes` (or `AUTHLING_PROFILE_PICTURES_MAX_UPLOAD_BYTES`) limits
  one uploaded file. The default is 5 MB (5242880); the range is 1024 through
  20971520.
- `store_max_bytes` (or `AUTHLING_PROFILE_PICTURES_STORE_MAX_BYTES`) limits the
  total size of the object store. The default, 0, means no limit. When the
  store is full, uploads fail. A stored picture is usually smaller than 100 KB,
  multiplied by the replica count.

Pictures are public at `/pictures/<picture-id>`. Relying parties receive this
URL as the `picture` claim, so the public URL must be reachable from them and
from their users' browsers.

Authling's HTTP listener does not terminate TLS. Production deployments must
place it behind an HTTPS reverse proxy and configure an `https://` public URL.
Plain HTTP is supported only when both the public URL and listener are loopback.
When the proxy overwrites `X-Forwarded-Host` and `X-Forwarded-Proto`, set
`http.trust_proxy_headers = true` (or `AUTHLING_HTTP_TRUST_PROXY_HEADERS=true`)
so canonical-host and same-origin checks use that browser-facing origin. Never
enable this for a listener directly reachable by untrusted clients.
Requests through another hostname, port, or scheme redirect to `http.public_url`
with HTTP 307 before Authling processes them. The redirect preserves the path,
query, and request method. DNS, certificates, and proxy routes must still allow
the alias to reach Authling. OIDC clients must use the canonical issuer URL.

Configure the public site name separately from the Authling software name:

```toml
[site]
name = "chatto.id"
description = "Your account for Chatto."
introduction = "Welcome back. Sign in to continue."
```

`AUTHLING_SITE_NAME`, `AUTHLING_SITE_DESCRIPTION`, and
`AUTHLING_SITE_INTRODUCTION` override these TOML defaults.
The name appears in page headers, page titles, account messages, and transactional
email subjects and bodies. Shared links use the site name as their Open Graph
title and show it in a preview image. The optional description appears in page
metadata and link previews.
The root URL sends visitors to sign-in, or to their account if already signed in.
Values are plain text; HTML is escaped. Names allow up to 120
Unicode characters; descriptions and sign-in introductions allow up to 500
each, with no control characters or line breaks.
Leading and trailing spaces are removed.

When the name is empty, the site uses the hostname from `http.public_url` (or the
local listener default). An empty description is omitted. Request host headers
do not set the display name. A blank introduction uses the standard sign-in copy.
Restart Authling after changing these configuration defaults. Once an
administrator saves Appearance, saved values take precedence over these defaults.
Display settings do not change the issuer URL, account IDs, client names, SMTP
sender address, or authentication policy. Set `smtp.from` separately to use your
site's sender name and address.

Authling renders its user interface with templ. Vite compiles Tailwind CSS and
locally packaged fonts and icons into assets that are embedded in the Go
binary; Node.js is not needed to run the resulting executable.

## Administration

To give an existing or future account administrator access, configure its
verified email address:

```toml
[administration]
admin_emails = ["you@example.com"]
```

`AUTHLING_ADMIN_EMAILS` overrides this list with comma-separated addresses.
Restart every replica after changing the configuration. Matching uses the same
case-insensitive, whitespace-trimmed comparison as account login.

Sign in normally, then select **Administration** in the account-page header or open
`/admin`. The read-only directory shows up to 50 registered users per page,
including a masked email and name, account ID, registration time, and
administrator access source. Deleted accounts do not appear.

A current verified address on the configured list always grants administrator
access, independent of the account's stored administrator flag. The page marks
this access as coming from server configuration. Changing away from the
configured email removes this override; an account that later verifies that
address receives it. Removing the configuration also removes the override.
Neither action removes a separate stored administrator assignment. The override
does not bypass login or account deletion.

Select **Appearance** to edit the site name, description, and sign-in
introduction.
**Save changes** applies the text immediately and preserves it across restarts.
Each save records the administrator, time, and replacement settings in the event
history. A browser history viewer is not yet
available.
If another administrator has saved first, compare the saved settings before
starting a new edit. Only public text belongs in these fields.

Upgrade all replicas before using Appearance; older versions continue to use
configuration defaults. The interface cannot edit users or administrator flags.
Use the configured email list to enable access. Administration does not grant
roles or permissions in connected applications.

## OpenID Connect

Authling publishes discovery at `/.well-known/openid-configuration`. The
provider supports Authorization Code, requires `openid` and S256 PKCE
by default, and signs ID tokens with RS256. Request scopes for the information
your client needs:

| Scope | Claims in ID tokens and UserInfo |
| --- | --- |
| `openid` | Stable account ID as `sub`, plus authentication claims in ID tokens |
| `profile` | Non-empty `preferred_username` and optional `name` |
| `email` | Current verified `email` and `email_verified` |
| `offline_access` | Rotating refresh tokens after explicit consent |

For example, send `scope=openid profile email` to request all supported account
information. Unknown and duplicate scopes are rejected. Authling exposes no
application-data scopes.

Clients that previously requested only `openid` must add `profile` to keep
receiving names. Add `email` only when needed. Existing signed ID tokens remain
valid until expiry; UserInfo follows the token's stored scopes and the current
claim-release rules. Consent now uses disclosure version 3. Version-1 and version-2 grants
remain readable but require fresh consent before reuse. Upgrade all Authling
replicas together: older binaries cannot replay version-3 grants, so rollback
to those binaries is not supported after the first new grant is recorded.

Authling rotates its RS256 signing key automatically every 90 days. A new
public key is published before use, and the preceding public key remains in
JWKS until its ID and access tokens have expired. Configure a whole-day interval from one
through 3,650 days with:

```toml
[oidc]
signing_key_rotation_interval_days = 90
```

The equivalent environment variable is
`AUTHLING_OIDC_SIGNING_KEY_ROTATION_INTERVAL_DAYS`. Rotation runs inside the
Authling process and therefore works with private embedded NATS. Authling does
not yet expose a manual emergency-rotation command.

Explicit consent creates a durable authorization grant for the exact client
ID and exactly the approved scopes. Later covered requests skip repeated consent unless the
client sends `prompt=consent`. The account page lists and revokes these grants.
`prompt=none` checks the current session and grant without showing login or
consent. It returns a code when both permit access, or `login_required` or
`consent_required` when interaction is needed. New users can create an account
from the OIDC login page and then continue to consent.

New authorization requests have a shared limit of 1,000 admissions with a
ten-minute quiet window. Exhaustion returns HTTP 429; existing consent and
token exchanges can still finish. Password-reset requests have separate
non-refundable limits of ten per address and 1,000 globally with a 15-minute
quiet window. Each successful admission restarts its counter's window;
failed work does not refund it. Update all replicas to enforce these limits.

Revocation blocks further refreshes and makes future requests ask again; it does not end already issued
five-minute tokens or sessions held by the relying party.

Admission of unregistered clients is disabled by default. To allow it, set
`AUTHLING_OIDC_ALLOW_UNREGISTERED_CLIENTS=true` or add this to `authling.toml`:

```toml
[oidc]
allow_unregistered_clients = true
```

This setting admits CIMD clients and localhost development clients.

Restart Authling after changing the setting. Existing CIMD deployments must
explicitly enable it when upgrading. All replicas must use the same setting.
When disabled, discovery advertises `client_id_metadata_document_supported`
as false and unregistered URL clients are rejected without DNS or metadata
requests. Trusted-host exceptions do not allow unregistered clients on their own.

When enabled, CIMD public clients use their HTTPS metadata-document URL as
`client_id`; they need no per-client Authling registration. Authling contacts
the document host, which can observe the issuer server's outbound IP address
and requested document path. The user's browser does not fetch the document.
PKCE remains mandatory for these public clients.

For local development, use a client ID of `http://localhost` with an optional
query. Authling reads the query directly and does not fetch metadata. Discovery
advertises this feature as `localhost_client_id_supported: true` when
unregistered clients are enabled. Otherwise discovery omits the field.

Add a URL-encoded `redirect_uri` parameter for each callback. Use
`http://127.0.0.1` or `http://[::1]` with the app's callback path. If you omit
the parameter, Authling allows the root path on both addresses. The callback
can use any valid port. Its scheme, address, path, and query must match the
declared callback.

For example, use this client ID for a local callback at
`http://127.0.0.1:5173/auth/callback` and the scopes `openid profile`.

```text
http://localhost?redirect_uri=http%3A%2F%2F127.0.0.1%3A5173%2Fauth%2Fcallback&scope=openid%20profile
```

The `scope` parameter defaults to `openid`. Request only scopes listed in
the client ID. The issuer must also allow email for unregistered clients
before the app can request the `email` scope. Use Authorization Code with
S256 PKCE and token authentication method `none`. Authling asks for consent
each time and issues short-lived tokens for the current sign-in only. Use the
exact client ID, including its query, as the expected ID token audience.

Conventional consumers can be declared regardless of the CIMD setting:

```toml
[[oidc.clients]]
id = 'example-app'
name = 'Example App'
redirect_uris = ['https://app.example.com/oidc/callback']
# Omit secret for a public client, or configure at least 32 characters for
# client_secret_basic or client_secret_post authentication.
secret = 'replace-with-a-secret-from-your-secret-store'
# Optional compatibility exception for confidential clients only.
# Prefer true; clients that opt out need other code-injection defenses.
require_pkce = true
# Optional. Set true only for a client that is part of your own service, such
# as your website or console. Authling then records the grant without the
# consent screen. People can still revoke it under Connected apps. Removing
# the setting later does not remove grants that it already recorded.
first_party = false
```

A client can send `prompt=create` to start a signed-out person on signup
instead of login, and `login_hint` with an email address to fill in the email
field.

CIMD fetches reject private and other special-use destinations by default.
Controlled development environments may explicitly list exact hostnames with
`oidc.cimd_trusted_private_hosts` or `oidc.cimd_trusted_loopback_hosts`; the
equivalent environment variables are
`AUTHLING_OIDC_CIMD_TRUSTED_PRIVATE_HOSTS` and
`AUTHLING_OIDC_CIMD_TRUSTED_LOOPBACK_HOSTS`. Each exception permits only its
named address class. Link-local, multicast, and all other special-use
destinations remain blocked.

Redirect matching is exact, including the port. As RFC 8252 permits, a
registered plain-HTTP URI on a loopback IP literal, such as
`http://127.0.0.1/callback` or `http://[::1]/callback`, also matches the same
URI on any other port. URIs on `localhost` must match exactly. A configured client's
redirect URIs must use HTTPS, or plain HTTP on a loopback host (`localhost`,
`*.localhost`, `127.0.0.0/8`, or `[::1]`) on any issuer. This lets a local
development server sign in against a production issuer. A CIMD document may
also use loopback HTTP redirect URIs on any issuer. Any local application can
use such a client ID, so on an issuer that is not loopback, Authling shows the
redirect host and a warning on the consent page and always asks for consent
again. The
configured `http.public_url` becomes the deployment's immutable issuer after
first startup. Reusing its data directory with another public URL fails
readiness deliberately.

Embedded NATS is opt-in and has no TCP listener. For an external NATS
deployment, configure `nats.client.url` and `nats.client.credentials_file`
instead. Equivalent `AUTHLING_NATS_*` environment variables override TOML.

The runtime currently has no public account-management, application-data,
document, or synchronization API.

### API audiences and refresh tokens

New access tokens are five-minute RS256 JWTs with `typ: at+jwt`. An API can
validate them through discovery and JWKS. It must require the trusted issuer,
RS256, `at+jwt`, its exact audience, a valid expiry, and the expected subject.
The tokens include `client_id`, `iat`, `jti`, and `scope`. By default, they
contain no identity claims: identify users by `sub`, and get profile or email
data from UserInfo. APIs apply their own application permissions.

Declare allowed API audiences for each configured client:

```toml
[[oidc.clients]]
id = "cloud-website"
name = "Cloud Website"
redirect_uris = ["https://website.example/oidc/callback"]
secret = "replace-with-a-secret-from-your-secret-store"
resources = ["https://cloud.chatto.run"]
# Optional: identity claims in access tokens for this API.
access_token_claims = { "https://cloud.chatto.run" = ["email"] }
```

`access_token_claims` names, for each resource of the client, the identity
scopes whose claims its access tokens carry: `email` adds `email` and
`email_verified`, and `profile` adds `preferred_username` and `name`. A claim
is added only when the user granted that scope. The values describe issuance
time. The consent screen tells the user which data the API receives. Existing
grants do not record this list. If you add claims later, existing grants and
refresh tokens get them without new consent, provided that the user granted the
scope to the client. CIMD clients never receive identity claims in access tokens.

CIMD clients cannot request the `email` scope. To permit it, set
`cimd_allow_email = true` under `[oidc]` or `AUTHLING_OIDC_CIMD_ALLOW_EMAIL=true`.

A resource must not be the issuer URL or a URL below it, such as the UserInfo
endpoint.

Send `resource=https://cloud.chatto.run` in the authorization request. Repeat
it in the token request or omit it to retain the selected target. A token
request cannot introduce or change the target. Only one explicit resource is
supported per flow. Values match exactly and must be HTTPS URLs without
credentials, queries, or fragments; loopback HTTP is permitted in development.
Resource URLs are identifiers and are never fetched by Authling.

An access token for an explicit resource has that API as its only audience, so
it cannot be used at UserInfo. Without `resource`, UserInfo is the only
audience. Clients get identity data from the ID token. ID tokens retain the client ID as their audience. UserInfo keeps
working with JWTs and accepts previously issued opaque tokens until expiry.
New exchanges no longer issue opaque access tokens.

CIMD resource access requires separate operator opt-in:

```toml
[[oidc.resources]]
uri = "https://mcp.example"
allow_cimd = true
```

This does not enable unregistered clients by itself. Keep
`oidc.allow_unregistered_clients = true` when CIMD is required. CIMD metadata
cannot grant API access. A configured client's own allowlist still controls
its access, regardless of the CIMD setting.

Each grant stores its resources and scopes in encrypted metadata of at most
4080 bytes. Authling does not start when the resources that one client can
reach could exceed this limit. This applies to the `resources` of each
configured client, and to all `allow_cimd` resources together. About 3 KB of
resource URIs fit for CIMD clients.

Request `scope=openid email offline_access` for renewable access. Authling
requires explicit offline consent once. An existing covering grant permits
silent authorization. Public and CIMD clients must use S256 PKCE. Exchange a
refresh token at `/oauth/token` with `grant_type=refresh_token`, `client_id`,
and `refresh_token`; confidential clients must authenticate with their secret.
An optional scope subset limits this response; the replacement refresh token
retains the original scope, also when the subset omits `offline_access`. A
response includes an ID token only with `openid`. Store the new token before
the next use. For a reuse grace period after a rotation (default 10 seconds),
the previous token can repeat that refresh once: Authling returns a new access token and the
same current refresh token again. This covers a lost response and two
concurrent refreshes. A second repeat, use after this period, or use of an
older token is reuse and revokes the whole family. Configure the grace period
with `refresh_token_reuse_grace` under `[oidc]` or
`AUTHLING_OIDC_REFRESH_TOKEN_REUSE_GRACE`, as a duration from `0s` to `60s`.
`0s` disables repeats.

Defaults are 30 days total and seven days without use. Configure them under
`[oidc]` with `refresh_token_lifetime_days` and `refresh_token_idle_days`, or
`AUTHLING_OIDC_REFRESH_TOKEN_LIFETIME_DAYS` and
`AUTHLING_OIDC_REFRESH_TOKEN_IDLE_DAYS`. Values are one through 365 days, with
the idle limit no greater than the total limit. Zero selects the default.
Restart all replicas with the same settings. Total lifetime is fixed when the
family starts; the current idle setting applies at the next rotation, within
that total lifetime.

Revoking an app at `/account/apps` blocks every refresh family bound to that
grant. Account deletion also blocks refreshes. Already issued JWTs remain
locally verifiable until expiry. Browser logout does not revoke app grants or
relying-party sessions. Revocation and introspection endpoints and RP-initiated
logout are not provided.

Upgrade all replicas together. Consent disclosure version 3 requires fresh
approval for older grants; older binaries cannot replay newly recorded grants.
Do not roll back after recording a version-3 grant. Existing clients can keep
using Authorization Code and UserInfo without requesting a resource or offline
access. Clients must not depend on the previous opaque access-token format.

Configured clients permit refresh tokens by default; set
`allow_refresh_tokens = false` on a client to disable them. CIMD metadata must
explicitly include `refresh_token` in `grant_types`; its default permits only
`authorization_code`. All resource identifiers are reserved against use as CIMD
client IDs, including identifiers with paths. Configuration rejects resources
that equal the issuer or a configured client ID.

Password reset and signed-in password change invalidate every account refresh
family. Consent grants remain, so applications can authorize again silently.
Email change and browser logout preserve refresh families. Additional consent
adds scopes for the selected resource without removing other permissions.
