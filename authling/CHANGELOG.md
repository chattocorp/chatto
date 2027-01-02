# Changelog

## 0.7.1

### Fixes

- Authling sends fewer requests to JetStream while idle. Each projector can wait up to two minutes on one request. JetStream still delivers new events as they arrive. ([#4429](https://github.com/chattocorp/chatto/pull/4429))
- Authling no longer stops when NATS does not answer for a short time while it reads the key of a new account or a changed email address. It logs a warning and tries again for up to one minute. If NATS still does not answer, Authling stops as before. ([#4297](https://github.com/chattocorp/chatto/pull/4297))
- Fixed event history reads that could return only a part of the history when NATS did not deliver all of it. Such a read now fails with an error. ([#4282](https://github.com/chattocorp/chatto/pull/4282))
- Fixed Authling stopping when NATS did not answer during the regular signing-key check. Authling now logs a warning, keeps running, and tries again after one minute. ([#4234](https://github.com/chattocorp/chatto/pull/4234))

## 0.7.0

### Features

- When Authling allows unregistered clients, a local development app can sign in with a client ID of `http://localhost` and optional callback and scope parameters. Authling reads the metadata from the client ID, accepts an HTTP loopback IP callback, and asks for consent each time. Discovery reports the feature as `localhost_client_id_supported`.

  During a rolling upgrade, wait for all Authling replicas to finish upgrading before using localhost sign-in. Older replicas reject these requests. ([#4005](https://github.com/chattocorp/chatto/pull/4005))

### Fixes

- Fixed a security problem where a person who sent you a sign-in link could sign in to an app as you. Only the browser that approves a sign-in can now complete it.

  Update all Authling replicas. Older replicas do not have this protection. ([#4188](https://github.com/chattocorp/chatto/pull/4188))

## 0.6.0

### Features

- CIMD clients can use plain-HTTP redirect URIs on loopback hosts, such as `http://127.0.0.1/callback`, on any issuer. Native apps, command-line tools, and local development servers can now sign in against a production issuer with a Client ID Metadata Document. Any local application can use the same client ID, so the consent page shows the redirect host and a warning for these requests, and Authling asks for consent each time instead of reusing a stored grant. ([#4000](https://github.com/chattocorp/chatto/pull/4000))
- Profile pictures now send `Access-Control-Allow-Origin: *`, so relying parties can read them from scripts, for example to draw them on a canvas or to load them with `fetch()`. ([#4003](https://github.com/chattocorp/chatto/pull/4003))

## 0.5.0

### Features

- A configured client with a plain-HTTP redirect URI on a loopback IP address, such as `http://127.0.0.1/callback` or `http://[::1]/callback`, can now use that URI on any port, as RFC 8252 permits for native applications. A local application or development server no longer needs a fixed port. Redirect URIs on `localhost` and all other redirect URIs still must match exactly, including the port. ([#3990](https://github.com/chattocorp/chatto/pull/3990))
- Shared Authling links show the site name, optional description, and a preview image with the site name. ([#3986](https://github.com/chattocorp/chatto/pull/3986))
- Authling now opens a profile card after sign-in, with quick access to account settings and sign-out. ([#3985](https://github.com/chattocorp/chatto/pull/3985))

### Fixes

- Administrators can no longer delete their own Authling accounts. ([#3983](https://github.com/chattocorp/chatto/pull/3983))
- All Authling pages use the same site header. The consent form uses the same gray card as sign-in, centered between the header and footer on desktop and mobile screens. ([#3993](https://github.com/chattocorp/chatto/pull/3993))

## 0.4.0

### Features

- The administration page of each user has an Activity panel. It lists the account's history, newest first: sign-ins and sign-outs, account creation, profile, email, and password changes, app authorizations and revocations, administrator access changes, and deletion requests. Account creation and email changes show the email address, and app entries show the app name. An entry that an administrator caused links to that administrator.

  Authling now records password sign-ins, sign-ins after a password reset, and sign-outs as events, with their time and method only: no IP address, browser name, or location. If Authling cannot record a sign-in, the sign-in fails. These are new event types: upgrade all replicas together, and do not roll back to an earlier version after the upgrade. ([#3981](https://github.com/chattocorp/chatto/pull/3981))
- Your own website or console can now send people straight to Authling signup and skip the consent screen. Clients can send `prompt=create` to start a signed-out person on signup instead of login, and `login_hint` with an email address to fill in the email field. Discovery lists the supported values in `prompt_values_supported`. Set `first_party = true` on a configured `[[oidc.clients]]` entry that belongs to your own service: Authling then records the authorization without asking, and people can still revoke it under Connected apps. CIMD clients cannot be first-party. ([#3975](https://github.com/chattocorp/chatto/pull/3975))
- Accounts can have a profile picture. On the Profile page, a person can drop or choose a JPEG, PNG, or WebP file, or remove the picture, and Save profile applies it together with the names. Authling crops the picture to a square, scales it to at most 512 × 512 pixels, and removes metadata such as EXIF location data. The form works without JavaScript.

  With the `profile` scope, ID tokens and UserInfo publish the picture as the standard `picture` claim. The URL is public and changes with each upload. Consent now shows the picture, so existing grants need one new approval (consent disclosure version 4).

  Administrators can remove a user's picture from the account directory.

  Authling stores pictures encrypted in the new `AUTHLING_PROFILE_PICTURES` NATS object store. Set `profile_pictures.max_upload_bytes` (default 5 MB) to limit one upload and `profile_pictures.store_max_bytes` (default: no limit) to limit the store. Upgrade all replicas together. Older versions cannot replay picture events or grants with consent disclosure version 4, so do not roll back after the upgrade. ([#3973](https://github.com/chattocorp/chatto/pull/3973))
- The Administration directory shows each user's profile picture and name (the full name, or the username if there is none) instead of a masked email and a masked name. Select a name to open the user's page: it shows the picture, name, email address, access, registration time, and account ID. Remove picture is now on this page. ([#3977](https://github.com/chattocorp/chatto/pull/3977))

### Fixes

- The main page area no longer shows a focus outline after you sign in or move between pages. ([#3965](https://github.com/chattocorp/chatto/pull/3965))

### Polish

- Every page except the consent screen ends with a footer: a copyright line for ChattoCorp GmbH and links to ChattoCorp's legal notice and privacy policy on www.chatto.run. The footer is not configurable yet, so self-hosted servers show it too. ([#3977](https://github.com/chattocorp/chatto/pull/3977))
- Authling has a fresher, calmer look in light and dark mode: clearer headings, softer cards without title bars, filled buttons, segmented account tabs, and an indigo accent color. Sign-in and signup now adapt to small screens: on phones, in short windows, and in small sign-in popups, the form card uses compact spacing, so it fits without scrolling. On larger screens, the card is centered above the footer. The sign-in heading shows the shield and site name. The site header appears only when you are signed in. ([#3967](https://github.com/chattocorp/chatto/pull/3967))
- The account page is simpler. It is now one page without tabs or a page heading: your profile, Connected apps, Change password, Sign out, and Delete account. The Sessions tab is removed: to sign out every other browser, change your password. Links to the old Security, Sessions, and Connected apps pages open the account page. ([#3977](https://github.com/chattocorp/chatto/pull/3977))

## 0.3.0

### Features

- Account erasure now runs on the shared durable job queue. Authling creates the `AUTHLING_JOBS` stream and the `authling-jobs` consumer at startup. Account deletion behavior is unchanged, except for retry timing: a failed erasure attempt now waits one second before the next attempt, and the delay doubles up to 30 minutes. Before, every retry waited one second. ([#3598](https://github.com/chattocorp/chatto/pull/3598))
- The authorization page now shows the requesting app and each item of shared information in a clearer list with icons. ([#3647](https://github.com/chattocorp/chatto/pull/3647))
- Publish the Authling container image for `linux/amd64` and `linux/arm64`. ([#3820](https://github.com/chattocorp/chatto/pull/3820))

### Fixes

- Update the NATS Go client to v1.56.0. ([#3790](https://github.com/chattocorp/chatto/pull/3790))
- Queue signup, password-reset, email-change codes, and old-address security notices for delivery in the background. Accepted mail survives restarts and retries SMTP failures without blocking the request. Code delivery stops at the original expiry; security notices retry for up to 24 hours. ([#3656](https://github.com/chattocorp/chatto/pull/3656))

## 0.2.0

### Breaking changes

- Add five-minute JWT access tokens for independently validated API access, exact resource allowlists, and rotating refresh tokens with explicit offline consent. Configured clients use `resources`; CIMD access requires `allow_cimd` on each registered resource. Refresh families default to 30 days total and seven days idle, and are invalidated by reuse, grant revocation, password reset, or password change. Email change preserves families. CIMD metadata must explicitly declare the `refresh_token` grant; configured clients can disable refresh with `allow_refresh_tokens = false`. An access token for an API has only that API as its audience and cannot be used at UserInfo. Access tokens carry no identity claims by default; configure `access_token_claims` per client and resource to add `email` or `profile` claims. CIMD clients cannot request the `email` scope unless `cimd_allow_email = true`.

  Upgrade all Authling replicas together. All users must consent once after upgrading to consent disclosure version 3; older binaries cannot replay new grants, so rollback is unsupported after the first version-3 grant. New exchanges issue JWT access tokens; existing opaque tokens remain usable at UserInfo until expiry. Clients must store each replacement token. The previous token can repeat a refresh once within a grace period after a rotation (`refresh_token_reuse_grace`, default `10s`, `0s` disables); any other reuse revokes the family. A narrowed refresh `scope` affects only that response; the replacement refresh token keeps the original scope. ([#3618](https://github.com/chattocorp/chatto/pull/3618))

### Features

- Configured OIDC clients can register plain-HTTP redirect URIs on loopback hosts (`localhost`, `*.localhost`, `127.0.0.0/8`, and `[::1]`), such as `http://localhost:5173/auth/callback`, on any issuer. Before, Authling accepted these only when its own public URL was a loopback address. A local development server can now sign in against a production issuer without local TLS. Redirect URI matching stays exact, including the port. CIMD redirect rules do not change. ([#3646](https://github.com/chattocorp/chatto/pull/3646))
- The administrator user directory shows masked emails and names, such as `a•••@e•••.com`, instead of verbatim personal data. Administrators can sort it by access, registration time, and account ID. It shows the newest registrations first by default and loads more users when you scroll to the end of the table. ([#3637](https://github.com/chattocorp/chatto/pull/3637))
- Accept plain-HTTP CIMD client IDs on loopback hosts, such as `http://localhost:4000/client.json`, for local development. Authling fetches such a document only when the destination resolves to loopback addresses and loopback CIMD is permitted. ([#3645](https://github.com/chattocorp/chatto/pull/3645))

### Fixes

- Accept CIMD client IDs whose host is a public IPv4 address. Authling rejected these URLs before, because it classified the address in its IPv4-mapped IPv6 form. ([#3645](https://github.com/chattocorp/chatto/pull/3645))

## [0.1.0-alpha.3](https://github.com/chattocorp/chatto/compare/authling/v0.1.0-alpha.2...authling/v0.1.0-alpha.3) (2026-11-02)


### ⚠ BREAKING CHANGES

* **events:** move JetStream client helpers into pkg/jetstreamutil ([#2832](https://github.com/chattocorp/chatto/issues/2832))
* **events:** stop guarding writes that do not depend on state ([#2826](https://github.com/chattocorp/chatto/issues/2826))
* **events:** one OCC guard type for every write ([#2825](https://github.com/chattocorp/chatto/issues/2825))
* **events:** slog logging, projector options at construction, one constructor rule ([#2824](https://github.com/chattocorp/chatto/issues/2824))

### Features

* **authling:** add administration and modernize the browser UI ([#3320](https://github.com/chattocorp/chatto/issues/3320)) ([c2c4ad3](https://github.com/chattocorp/chatto/commit/c2c4ad3acb41bbc33d404740958484a8828638ff))
* **authling:** add audited appearance settings and improve account UI ([#3347](https://github.com/chattocorp/chatto/issues/3347)) ([4fcce8a](https://github.com/chattocorp/chatto/commit/4fcce8af7191b766ffd0e083265cf36b33853d03))
* **authling:** refine account UI and remember browser sessions ([#3326](https://github.com/chattocorp/chatto/issues/3326)) ([ac61e7a](https://github.com/chattocorp/chatto/commit/ac61e7a88972a21ad37acbf4401940a48655e088))
* **dev:** expose Paseo workspaces through stable HTTPS routes ([#2903](https://github.com/chattocorp/chatto/issues/2903)) ([fd7a3dd](https://github.com/chattocorp/chatto/commit/fd7a3dd5676c6b69b285212f23abf93decb86286))
* **events:** extract typed ID interning for projections ([#2864](https://github.com/chattocorp/chatto/issues/2864)) ([8bd9dbf](https://github.com/chattocorp/chatto/commit/8bd9dbf68954754e640b800658239714b9ec2651))


### Bug Fixes

* **authling:** classify storage conflicts consistently and share counter and key helpers ([#2861](https://github.com/chattocorp/chatto/issues/2861)) ([8d24b32](https://github.com/chattocorp/chatto/commit/8d24b32ac9069486654e45dbf7f03120a217eb2b))
* **authling:** read key-value state through the stream leader ([#2836](https://github.com/chattocorp/chatto/issues/2836)) ([4840de3](https://github.com/chattocorp/chatto/commit/4840de36452a0e0de754050bd4d06de893e0987a))
* classify JetStream conflicts consistently and drop Authling's raw KV writes ([#2837](https://github.com/chattocorp/chatto/issues/2837)) ([df07391](https://github.com/chattocorp/chatto/commit/df07391f4e3e3aa7140d070ba821c6402b39ee99))
* **codegen:** build protobuf generators before running Buf ([#3108](https://github.com/chattocorp/chatto/issues/3108)) ([e03c379](https://github.com/chattocorp/chatto/commit/e03c3795723e84e6d565d4a4de749e19cdcfbf02))
* **test:** remove leftover stream directories in the shared NATS reset ([#2863](https://github.com/chattocorp/chatto/issues/2863)) ([09d01aa](https://github.com/chattocorp/chatto/commit/09d01aa2eaadf4a5b8474460575d23597c2c6332))


### Performance Improvements

* **events:** stop guarding writes that do not depend on state ([#2826](https://github.com/chattocorp/chatto/issues/2826)) ([11acb9c](https://github.com/chattocorp/chatto/commit/11acb9c4967180c74a4df48654972e362269a595))


### Code Refactoring

* **events:** move JetStream client helpers into pkg/jetstreamutil ([#2832](https://github.com/chattocorp/chatto/issues/2832)) ([8bed0d5](https://github.com/chattocorp/chatto/commit/8bed0d59145ebb30d592446f4ccb0dc1c854b10b))
* **events:** one OCC guard type for every write ([#2825](https://github.com/chattocorp/chatto/issues/2825)) ([6a64332](https://github.com/chattocorp/chatto/commit/6a6433258fc7e2a23f3c7251213eda6b7d5033cd))
* **events:** slog logging, projector options at construction, one constructor rule ([#2824](https://github.com/chattocorp/chatto/issues/2824)) ([bf065a9](https://github.com/chattocorp/chatto/commit/bf065a9ff8c8f3493021b2e03672f1549f5d193d))

## [0.1.0-alpha.2](https://github.com/chattocorp/chatto/compare/authling/v0.1.0-alpha.1...authling/v0.1.0-alpha.2) (2026-09-25)


### ⚠ BREAKING CHANGES

* **oidc:** enforce scopes and verify provider interoperability ([#2485](https://github.com/chattocorp/chatto/issues/2485))

### Features

* **authling:** add conformance tooling and explicit client policies ([#2403](https://github.com/chattocorp/chatto/issues/2403)) ([90654ea](https://github.com/chattocorp/chatto/commit/90654ea27c8a2fdcc57b5647a0eba3ffabc5ee3e))
* **authling:** add site branding and refresh account UI ([#2401](https://github.com/chattocorp/chatto/issues/2401)) ([4f1008b](https://github.com/chattocorp/chatto/commit/4f1008b8ffcc4e9db866180c141901753aca078a))


### Bug Fixes

* **authling:** prevent font flash on repeat navigation ([#2398](https://github.com/chattocorp/chatto/issues/2398)) ([9d36c80](https://github.com/chattocorp/chatto/commit/9d36c80d682943f8680aef77954f9ac7c06b9cac))
* **authling:** refresh OIDC conformance image pins ([#2585](https://github.com/chattocorp/chatto/issues/2585)) ([e2b3189](https://github.com/chattocorp/chatto/commit/e2b3189a3b968169a439a977ffd9a8418a43859b))
* **authling:** resolve Basic OP conformance failures ([#2406](https://github.com/chattocorp/chatto/issues/2406)) ([fb63ee1](https://github.com/chattocorp/chatto/commit/fb63ee1f01c1f39dda60d137809274925f1440ab))
* **oidc:** enforce scopes and verify provider interoperability ([#2485](https://github.com/chattocorp/chatto/issues/2485)) ([49af31a](https://github.com/chattocorp/chatto/commit/49af31aa17a9b02a68466174ce620ce9a35cb26c))

## 0.1.0-alpha.1 (2026-09-16)


### ⚠ BREAKING CHANGES

* **authling:** limit Authling to identity provider ([#2044](https://github.com/chattocorp/chatto/issues/2044))

### Features

* **appconfig:** extract shared configuration loading ([#1856](https://github.com/chattocorp/chatto/issues/1856)) ([732d7b2](https://github.com/chattocorp/chatto/commit/732d7b22aab7dff63cb4345a5a3e8893d41b57bf))
* **auth:** add CIMD-enabled development stack ([#1881](https://github.com/chattocorp/chatto/issues/1881)) ([5e0f471](https://github.com/chattocorp/chatto/commit/5e0f471459141152ff2130757b120c597a31119b))
* **auth:** add password-manager discovery ([#2365](https://github.com/chattocorp/chatto/issues/2365)) ([cec4a0f](https://github.com/chattocorp/chatto/commit/cec4a0f4d3a26d9141af243c449fddd5adf49b77))
* **authling:** add auditable password reset recovery ([#2056](https://github.com/chattocorp/chatto/issues/2056)) ([5d1936f](https://github.com/chattocorp/chatto/commit/5d1936fc93a152d072606613e0077538f7e49b77))
* **authling:** add browser session management ([#2072](https://github.com/chattocorp/chatto/issues/2072)) ([cbf69db](https://github.com/chattocorp/chatto/commit/cbf69db0b1abfdbe17e611161637fc1170d802af))
* **authling:** add CIMD-native OIDC provider ([#1875](https://github.com/chattocorp/chatto/issues/1875)) ([a026593](https://github.com/chattocorp/chatto/commit/a0265939916537d34026964271bd24a6dd6cf51d))
* **authling:** add durable account deletion and key erasure ([#2382](https://github.com/chattocorp/chatto/issues/2382)) ([d5f395d](https://github.com/chattocorp/chatto/commit/d5f395dc6dfedee589e661f5568df89eae04e284))
* **authling:** add durable OIDC authorization grants ([#2074](https://github.com/chattocorp/chatto/issues/2074)) ([1e5a016](https://github.com/chattocorp/chatto/commit/1e5a016acf9c3a60f4d9ba7a16c61827e89b7dcd))
* **authling:** add local login and browser sessions ([#1872](https://github.com/chattocorp/chatto/issues/1872)) ([65cf095](https://github.com/chattocorp/chatto/commit/65cf09557d7faac4a211446c77984cd366be2cf1))
* **authling:** add OIDC-authorized account data sync ([#1886](https://github.com/chattocorp/chatto/issues/1886)) ([4953bf1](https://github.com/chattocorp/chatto/commit/4953bf1a2dd5452b273e85684ecbb3ebd35c00ea))
* **authling:** add server-rendered web foundation ([#1861](https://github.com/chattocorp/chatto/issues/1861)) ([12c8957](https://github.com/chattocorp/chatto/commit/12c89579e7b4c18d16e389454f720d8ea1c33e32))
* **authling:** add signed-in password change ([#2059](https://github.com/chattocorp/chatto/issues/2059)) ([dab6594](https://github.com/chattocorp/chatto/commit/dab65944659f06937358f2070cfb3cfa3f7aab97))
* **authling:** add standalone account runtime ([#1842](https://github.com/chattocorp/chatto/issues/1842)) ([e563d68](https://github.com/chattocorp/chatto/commit/e563d681e9a6452c2529e070bd65056a3f6c3a25))
* **authling:** add verified email changes ([#2058](https://github.com/chattocorp/chatto/issues/2058)) ([216a1f8](https://github.com/chattocorp/chatto/commit/216a1f81a920c7ccaee2792ff8ff11c0c7a5f2f2))
* **authling:** add verified email signup ([#1866](https://github.com/chattocorp/chatto/issues/1866)) ([30fef96](https://github.com/chattocorp/chatto/commit/30fef964fe94151f597d7457aef1e5f8d57488c3))
* **authling:** incubate standalone identity provider ([#1828](https://github.com/chattocorp/chatto/issues/1828)) ([93b4637](https://github.com/chattocorp/chatto/commit/93b4637ee498bb45c19399a9b28360b4851aece4))
* **authling:** redirect aliases to the canonical origin ([#2362](https://github.com/chattocorp/chatto/issues/2362)) ([9a51f87](https://github.com/chattocorp/chatto/commit/9a51f87774330ce158f2012f50a7c3d6d65a2554))
* **authling:** rotate OIDC signing keys automatically ([#2079](https://github.com/chattocorp/chatto/issues/2079)) ([8d305cd](https://github.com/chattocorp/chatto/commit/8d305cd639694c52a69ea79ddd38d81d9579e3ea))
* **authling:** show signed-in account in site header ([#2071](https://github.com/chattocorp/chatto/issues/2071)) ([aa87c47](https://github.com/chattocorp/chatto/commit/aa87c47489ee16ffb4815a04183bc457e6bc180d))
* **authling:** split verification codes into boxes ([#2062](https://github.com/chattocorp/chatto/issues/2062)) ([0847b2f](https://github.com/chattocorp/chatto/commit/0847b2f9f6857a30bcd65a23b16ef9c0c917223f))
* **auth:** transfer Authling profiles to Chatto ([#2076](https://github.com/chattocorp/chatto/issues/2076)) ([c91cac7](https://github.com/chattocorp/chatto/commit/c91cac7ecb880669f14a24a261c38f0bfcf035d5))
* **datacrypto:** extract shared encryption primitives ([#1853](https://github.com/chattocorp/chatto/issues/1853)) ([4235d7c](https://github.com/chattocorp/chatto/commit/4235d7c0b2fc68ca4393db9cc03d0b88d23c404f))
* **dev:** replace Compose stack with Pitchfork ([#2047](https://github.com/chattocorp/chatto/issues/2047)) ([41f4424](https://github.com/chattocorp/chatto/commit/41f4424fa08a884d0637c90f6c840fef5c9b1900))
* **events:** extract shared framework module ([#1833](https://github.com/chattocorp/chatto/issues/1833)) ([3195ffd](https://github.com/chattocorp/chatto/commit/3195ffd57336dc95196c6d539e0f13aeee087376))
* **natsruntime:** extract embedded NATS lifecycle ([#1845](https://github.com/chattocorp/chatto/issues/1845)) ([cb24279](https://github.com/chattocorp/chatto/commit/cb2427958ec1621d7307a43f72f72f98e7332ebd))


### Bug Fixes

* **authling:** avoid caching failed JWKS responses ([#2080](https://github.com/chattocorp/chatto/issues/2080)) ([fe1d6ca](https://github.com/chattocorp/chatto/commit/fe1d6ca9c3d960f570e594dd3b3ed21afc5c9c2e))
* **authling:** bound CIMD cache and lookup resources ([#2378](https://github.com/chattocorp/chatto/issues/2378)) ([b9ac343](https://github.com/chattocorp/chatto/commit/b9ac343d85416f3c5e71bcafac8ff6fcd98cf0c2))
* **authling:** bound request admission and complete OIDC browser flows ([#2383](https://github.com/chattocorp/chatto/issues/2383)) ([562ba03](https://github.com/chattocorp/chatto/commit/562ba03acb95b266547370ba140ba8ec6aaa9258))
* **authling:** disable 1Password for code inputs ([#2077](https://github.com/chattocorp/chatto/issues/2077)) ([fff3e44](https://github.com/chattocorp/chatto/commit/fff3e445e4f5b3e5188c1625666f795a6dee40e0))
* **authling:** disclose identity claims and encrypt grant metadata ([#2376](https://github.com/chattocorp/chatto/issues/2376)) ([9d90430](https://github.com/chattocorp/chatto/commit/9d90430f787ecaca667be39bb1c45a5751dba3e5))
* **authling:** enforce OIDC authentication freshness ([#2379](https://github.com/chattocorp/chatto/issues/2379)) ([5d279a8](https://github.com/chattocorp/chatto/commit/5d279a867ed2d893fe4fce49b56792abd9ceee30))
* **authling:** fence credential audit events ([#2083](https://github.com/chattocorp/chatto/issues/2083)) ([19e7edc](https://github.com/chattocorp/chatto/commit/19e7edcbfa9c12db6b5f80e0d7b48ff07d72ef8a))
* **authling:** harden provider edge cases ([#2082](https://github.com/chattocorp/chatto/issues/2082)) ([3ec6073](https://github.com/chattocorp/chatto/commit/3ec6073135a67a6d28a69901bd91125620873407))
* **authling:** preserve signup keys and bind session authority ([#2373](https://github.com/chattocorp/chatto/issues/2373)) ([fc8b21e](https://github.com/chattocorp/chatto/commit/fc8b21e12fcadc8f3f0c36a9df9b90fd40777611))
* **authling:** report runtime failures during startup ([#2366](https://github.com/chattocorp/chatto/issues/2366)) ([b762bbe](https://github.com/chattocorp/chatto/commit/b762bbe3e6feb8ee5b2e5279fe8e7af83e064385))
* **authling:** require password confirmation during signup ([#2075](https://github.com/chattocorp/chatto/issues/2075)) ([7ac09c3](https://github.com/chattocorp/chatto/commit/7ac09c34b74f1044012fcd890c1eddf6d01c6174))
* **email:** omit unnecessary SMTPUTF8 ([#2273](https://github.com/chattocorp/chatto/issues/2273)) ([0595d00](https://github.com/chattocorp/chatto/commit/0595d0064dc51b0555ac5cfae1cbe7297929678c))


### Code Refactoring

* **authling:** limit Authling to identity provider ([#2044](https://github.com/chattocorp/chatto/issues/2044)) ([ec00d62](https://github.com/chattocorp/chatto/commit/ec00d629f467d1d87c342b929a398db3af26c148))

## Changelog

All notable changes to Authling. Maintained by release-please from the
conventional-commit messages on `main` — do not edit by hand.
