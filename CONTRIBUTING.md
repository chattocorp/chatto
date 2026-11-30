# Contributing

Chatto is not accepting outside contributions at this time. Report bugs in the
`#bug-reports` channel on the [Chatto HQ community
server](https://chat.chatto.run/); maintainers will create GitHub issues for
actionable reports. Other feedback and ideas are welcome there or by
[email](mailto:hendrik.mans@chattocorp.eu).

## Agentic Engineering

Chatto is intentionally developed with coding agents, and the tracked agent
workflow files in `.agents/`, `.claude/`, and `.conductor/` are part of how we
document and operate the project. They are public on purpose: they show the
coding conventions, review habits, maintenance workflows, and local workspace
setup we expect agents to follow.

If you explore the codebase, report an issue, or prepare a patch, we encourage
you to work agentically: give your agent the repository instructions, ask it to
read the relevant FDRs/ADRs/docs before changing behavior, and have it run the
narrowest meaningful checks for its change. Keep personal credentials,
machine-specific settings, and private prompts out of tracked files; use local
settings such as `.conductor/settings.local.toml` or your tool's user-level
configuration for those.

## Server Compatibility Threshold Changes

CI requires PR labels for any value change to the client's server compatibility
thresholds, including decreases:

| Constant                             | Required label                          |
| ------------------------------------ | --------------------------------------- |
| `MINIMUM_SUPPORTED_SERVER_VERSION`   | `server-compatibility:full-support`     |
| `MINIMUM_CONNECTABLE_SERVER_VERSION` | `server-compatibility:connection-floor` |

Changes to both thresholds require both labels. Explain the reason for each
change in the PR. Adding or removing a label runs CI again. Comments and
formatting changes do not require labels.

Labels do not waive compatibility tests. Raise the connection threshold only
as a last resort. Document the exact incompatibility, why reasonable alternatives
are insufficient, the oldest server release that meets the requirement, and
the required upgrade action. See
[FDR-031](docs/fdr/FDR-031-client-server-compatibility-discovery.md).

## MCP Tool Proposals

Chatto's MCP catalog serves demonstrated agent workflows. ConnectRPC API
completeness and CRUD symmetry are not goals for this catalog. Use the
[FDR-043 tool-admission checklist](docs/fdr/FDR-043-model-context-protocol-integration.md#tool-admission-policy)
before adding or expanding a tool. Keep tool registration explicit; do not
generate tools from protobuf services.

In the PR, provide the workflow and the gap in the current catalog, cost and
output limits, human effects, canonical application operations, authorization
and privacy checks, retry/outcome rules, primitive choice, and compatibility
review. Link repeatable real-host tester evidence and automated boundary
checks. A new tool class requires host evidence before admission. Use only
synthetic accounts and content; do not attach credentials or private data.

Update FDR-043 and the
[complete catalog review](docs/MCP-INTEROPERABILITY.md#catalog-admission-review).
The MCP maintainer reviews each tool's disposition with every catalog change
and before a stable Chatto release that includes MCP. Record limits and
exceptions; do not present an unmeasured case as a passed check. A recorded tester
exception does not waive the admission checklist for another tool.

## Local Development Stack

The root pnpm workspace contains the JavaScript apps, examples, and libraries.
[`@chatto/client`](packages/chatto-client/README.md) is the Chatto client:
connections, the realtime projection, the server and room stores, and the
request helpers and message loop for bots. The bundled frontend and ChattoBot
use it.
The independent [Runling](packages/runling/README.md) workflow and agent
orchestrator lives in `packages/runling/` and is published to npm as `runling`.
It keeps its own version and MIT license. The Chatto bot uses this local package.
Use `mise check-runling`, `mise test-runling`, and `mise test-runling-package`
to verify it without running the complete Chatto test suite.

[ChattoBot](packages/chattobot/README.md) is a separate private workspace
package. Run `mise dev-chattobot` to start its realtime bot and Runling console.
Use `mise check-chattobot` and `mise test-chattobot` to verify it.

Root pnpm scripts use Turborepo to build workspace dependencies before their
consumers. Prefer `mise` tasks or root scripts such as `mise x -- pnpm run
check:frontend`; a command inside a package only runs that package's script.
Turbo caches library, frontend, and Runling builds, and check results. All
Git worktrees share the cache in the main checkout's `.turbo/cache`, so a new
worktree restores unchanged builds. Lint and test tasks run without Turbo
caching. Local runs use only the local cache, and the root script disables
telemetry. CI also uses the GitHub Actions cache as a Turbo remote cache. See
[ADR-102](docs/adr/ADR-102-turborepo-workspace-tasks.md) for the task and
cache boundaries.

Run Chatto:

```sh
mise dev
```

`mise dev` installs missing tools and the Chatto dependencies. Then it builds
the frontend and a Chatto binary that includes it, and runs Chatto. Turbo
restores unchanged frontend builds from a cache that all worktrees share.
Restart `mise dev` to see a change in Chatto or its frontend.

To also run Authling, the Runling bot, Mailpit, and LiveKit:

```sh
mise dev-full
```

Use `mise dev-full` for features that need email, voice calls, the Authling
login, or replies from TestBot. It first runs `mise setup`, then runs the services as
parallel mise tasks. Restart it to see a change in Chatto, its frontend, or
Authling. Both commands use the same Chatto configuration and data.

In Geordi, the **Full stack** tasks of `.geordi.yml` run the services of
`mise dev-full` as separate tasks. Start **Chatto (Full)** to start
Mailpit, LiveKit, Authling, and Chatto. Start **Full stack / Runling bot** to
also start the Runling bot. You can stop or restart each service alone. The
tasks use the named ports of the workspace, not the port offsets below.

`mise setup` installs the tools, the Chatto and Authling dependencies, and the
LiveKit server. It does not build anything. Run it alone to prepare a checkout
without starting the stack. These tasks trust the repository's `mise.toml`
files automatically. They need mise 2026.8.9 or later.

By default, all services use plain HTTP. In Conductor, the base port is `$CONDUCTOR_PORT`
and `<workspace>` is `ws` followed by this port, for example `ws55060`. Outside
Conductor, `<workspace>` is `local` and the base port is `4000`. Set
`CHATTO_DEV_WORKSPACE` to use a different `<workspace>`:

| Service                    | URL                                                |
| -------------------------- | -------------------------------------------------- |
| Chatto                     | `http://chatto.<workspace>.localhost:<base>`       |
| Authling (`mise dev-full`) | `http://authling.<workspace>.localhost:<base + 2>` |
| Runling (`mise dev-full`)  | `http://localhost:<base + 3>`                      |
| Mailpit (`mise dev-full`)  | `http://localhost:<base + 9>`                      |

Browsers resolve names beneath `.localhost` to your computer. You do not need
to change DNS or `/etc/hosts`. Each workspace has its own hostnames, so the
workspaces do not share browser cookies. The `[env]` section of `mise.toml`
lists all ports.

For hot module replacement during frontend work, run this command in another
terminal:

```sh
mise dev-frontend
```

Vite then serves the frontend at `http://chatto.<workspace>.localhost:<base + 1>`
and sends API requests to the Chatto server of `mise dev` or `mise dev-full`.
To use a different Chatto server, set `CHATTO_BACKEND_URL`, for example
`CHATTO_BACKEND_URL=https://dev.chatto.run mise dev-frontend`.

Both commands create Chatto owner `alice` and member `bob`; both use the
development-only password `foobar123`. With `mise dev-full`, you can also create
an Authling account, read its verification code in Mailpit, then choose
**Authling** on the Chatto login screen. Chatto asks for a username at first
login.

`mise dev-full` starts the [Runling bot example](examples/runling-bot/README.md)
on loopback at the base port plus three (`http://localhost:4003` outside
Conductor). It uses the bootstrap TestBot account and receives the backend URL
and API key path automatically. On an empty server, bootstrap also creates
TestBot’s outbound webhook. Existing servers keep their saved configuration.

In `mise dev-full`, Chatto uses Authling as its development OIDC provider.
Chatto stores embedded NATS data in `cli/data/nats/` and search data in
`cli/data/search/`. Authling identity data is in `.context/dev/<workspace>/authling/port-<port>/`.

These credentials and accounts are for local development only. Stop
`mise dev` or `mise dev-full` to stop the services. When they start, both
commands check that their ports are free. If a port is in use, they list the
process and stop with an error. They do not stop the other process. Stop the
stack, then run `mise reset` to remove the Chatto data and the Authling data of
all ports. To reset only one of them, remove `cli/data/` or the Authling
identity directory. The Authling issuer URL includes `<workspace>` and the port, and Authling cannot
change its issuer. Thus, a new `<workspace>` or port starts an empty
Authling in a new state directory. Chatto users that you linked to the previous
Authling accounts cannot sign in through the new Authling. If the previous port
returns, Authling uses its previous state again.

If a worktree has NATS data in the former `cli/data/jetstream/` location, use
the migration steps in [Local Chatto Data](#local-chatto-data).

### Curated Seed Data

`mise dev` adds a curated dataset on its first start: a server logo and banner,
profiles for `alice` and `bob`, 24 fictional people with photos, bios, shared
time zones, and some custom statuses, plus five channels
with conversations from the last five days. The conversations include threads,
reactions, Markdown, and mentions. The dataset is in
`tools/fixtures/dev-seed/seed.yaml`, and `[bootstrap].fixture` in
`cli/chatto.toml` selects it. Chatto applies it once, also to existing
development data, and skips it when its first login already exists. To apply
it again, stop the stack and run `mise reset`. Seeded people have no password.
Sign in as `alice` to browse.

To change the dataset, edit `seed.yaml` and see
`tools/fixtures/dev-seed/README.md`. Seeding happens before the server accepts
requests, so the first start takes a few seconds longer.

`tools/fixtures/profile-photos/` holds 26 AI-generated portraits of fictional
people (13 female, 13 male) under CC0. Use them for all seed data and tests
that need faces; do not download portraits again.

### Generate Test Data

With `mise dev` running, run this command in another terminal:

```sh
mise seed -- --seed 42 --users 20 --rooms 5 --messages 200 --thread-replies 40
```

This adds 20 users with generated names and 200 messages across five rooms.
The message total includes 40 thread replies. Users join different rooms, with
joins and some leaves interleaved with messages. Sign in as `alice` to browse
them; generated users have no password.

The same seed and counts reproduce content with the same generator version;
IDs and timestamps change. Each run adds data. A failed run can leave partial
data. Add `--json` to get the generated IDs and text, or `--help` for options.
Seeding is available only in development and test builds.

To download face avatars automatically, opt in to Pravatar:

```sh
mise seed -- --seed 42 --users 20 --rooms 1 --messages 100 --thread-replies 99 --pravatar
```

The CLI downloads up to 20 portraits from `https://i.pravatar.cc`, then stores
them as normal Chatto avatars. Larger datasets cycle through this pool. Requests
use stable keys based on the seed and image index; the provider can change its
images. Pravatar receives your IP address and these synthetic keys, but no
account names, credentials, or Chatto server data. Viewing the avatars contacts
only your Chatto server. Downloads are bounded and must succeed before any seed
data is created. The command does not retry failed downloads automatically.

For an offline source, use a directory of the photo library, or place JPEG, PNG,
or WebP portraits in a local directory, and add `--avatar-dir`:

```sh
mise seed -- --seed 42 --users 20 --rooms 1 --messages 100 --thread-replies 99 --avatar-dir "$PWD/tools/fixtures/profile-photos/female" --json
```

The CLI converts images to avatar size, reads them in filename order, and cycles
through them across users. Use up to 50 files, each within the normal 25 MiB image
upload limit. The converted pool must fit within 2 MiB. Images are stored by
Chatto; neither seeding nor viewing the avatars contacts an external image
provider. Obtain images separately from a source you can use. The example above
creates one root message with 99 replies for a populated thread preview.
`--avatar-dir` and `--pravatar` cannot be combined. Without either option,
seeding creates no avatars and makes no requests to an image provider.

To populate an existing account's notification page across several days:

```sh
mise seed -- --seed 42 --users 6 --rooms 3 --messages 0 \
  --notification-recipient alice --notifications 40 --notification-days 5
```

This adds mentions, replies, and reactions with historical message targets.
One quarter start as read. The recipient joins the generated rooms and follows
the generated reply threads. These additional messages are separate from the
`--messages` count. Notification fixtures use in-app delivery, without Web Push.
The recipient login must exist. Restart `mise dev` after changes to the seeder.

## Local Development with Conductor

[Conductor](https://conductor.build) runs the root `mise` tasks as native
processes. The default **dev** run mode runs `mise dev` and starts Chatto. The
**dev_full** run mode runs `mise dev-full` and also starts Authling, the
Runling bot, Mailpit, and LiveKit. Both use the workspace's ten allocated
ports. Chatto is at `http://chatto.<workspace>.localhost:<port>`. The Open
button lists this URL and the other service URLs. The
[Local Development Stack](#local-development-stack) section describes
the complete layout. Restart the stack after you change Chatto, its frontend,
or Authling. For hot module replacement, also start the **Vite frontend** run
mode.

The repository-level Conductor settings are shared in
`.conductor/settings.toml`, while the root `mise.toml` defines the native
development stack. Workspace-named `.localhost` hostnames and Conductor's
allocated ports isolate concurrent workspaces. Put
machine-specific Conductor overrides in `.conductor/settings.local.toml`; that
file is gitignored and wins over shared settings on your machine. Conductor
reads `.worktreeinclude` to copy gitignored local environment files, such as
`.env` and `.env.*`, into new workspaces. Stopping the run command stops all
child processes.

## Local Development with Paseo

Start the **dev** service in Paseo, or run `paseo script start dev` in a
workspace. Open the service URL that Paseo shows, or the `Workspace URL` printed
by the stable-hostname launcher described below. Stop it with Paseo's stop
control or `paseo script stop dev`. Each worktree keeps its own data in
`cli/data/`. Restart the service after source changes to rebuild Chatto.

The launcher uses `PASEO_PORT` for Chatto's loopback listener and `PASEO_URL`
for its public URL. It sets `CHATTO_WEBSERVER_BIND_ADDRESS=127.0.0.1`.
Embedded NATS uses an in-process connection with no TCP
listener. Paseo allocates one port per service, not a block of adjacent ports.
The launcher requires Paseo's environment; use `mise dev` for a normal terminal
start.

Start **dev-full** in Paseo for Chatto with Mailpit and LiveKit. This service
starts the **mailpit** and **livekit** services and shows their separate URLs
in Paseo. Start and stop the stack through **dev-full**. If a support service
stops, the stack stops too. Stop **dev** before starting **dev-full**: both use
the same worktree data. Paseo's **dev-full** does not yet start Authling or
Runling. The terminal command `mise dev-full` keeps the complete local stack.

**storybook**, **docs-website**, and **authling** are separate, on-demand
services. Start and stop each through Paseo, for example
`paseo script start storybook`. They have their own HTTPS URLs and allocated
loopback ports. They do not start with **dev-full**, and stopping **dev-full**
does not stop them. Storybook and the docs website support live reload through
the proxy. Authling keeps its own issuer-specific state and has email disabled
unless you configure SMTP. See [Authling's development instructions](authling/README.md#paseo).

Each workspace has its own Mailpit inbox and LiveKit process. Mailpit keeps
messages only for the current run. Chatto submits email to Mailpit on a free
loopback SMTP port. Mailpit does not send that email to external recipients.
Its HTTPS inbox has no login; peers that can reach the proxy can read it.

LiveKit signaling uses the **livekit** HTTPS URL over secure WebSocket. Media
uses UDP directly to the local IPv4 address that the service hostname resolves
to. For split DNS, set `CHATTO_DEV_LIVEKIT_NODE_IP` to a reachable local IPv4
address in the machine's environment. The address must exist on this machine.
The launcher binds HTTP and SMTP to loopback and media to that selected address.
It uses new LiveKit credentials for each run.

LiveKit's UDP media port has the same number as its allocated HTTP port. Its
built-in TURN/STUN UDP port has the same number as Mailpit's loopback SMTP
port. TCP and UDP have separate port spaces. If another process already owns
one of these UDP ports, startup fails and the stack stops. TURN can allocate
relay UDP ports in `49152–65535` on the selected address. Allow this traffic
between development peers in the host firewall and VPN policy. This setup has
no TCP media fallback. Clients must be able to reach the selected address over
UDP. The local TURN/STUN service prevents LiveKit from giving browsers Google's
default public STUN servers. Call signaling and media stay within the selected
network.

### Stable workspace HTTPS through Traefik

The optional launcher uses
`<service>--<worktree-directory>.<base-domain>`, for example
`authling--calm-otter.dev.example.com`. Branch and port changes do not change
these URLs. Renaming the worktree directory does change them. Concurrent
worktrees must have different directory names; duplicate hostnames fail startup.

Configure the daemon machine once:

1. Point wildcard DNS at its VPN address. Run Traefik with an HTTPS entry point
   bound to that address. Configure a wildcard certificate through DNS
   validation. Keep the domain, DNS token, and machine configuration outside
   this repository. DNS and certificate providers receive validation requests;
   application traffic stays on the VPN.
2. Enable Traefik's file provider with `directory` and `watch: true`. Use a
   directory that the Paseo user can write and Traefik can read. Keep it outside
   the repository. On Linux, use a directory under `/run` with a tmpfiles rule
   to create it after each boot. Enable TLS on the entry point, so each route
   uses the same wildcard certificate. Do not enable a catch-all route to the
   Paseo daemon or its API.
3. Keep Paseo's service proxy on loopback, for example `127.0.0.1:6768`. Set its
   `publicBaseUrl` to the HTTPS base URL. Restart Paseo only if these settings
   change. Paseo 0.11.1 also needs a daemon restart after adding services to a
   workspace with a cached port plan.
4. Create `~/.config/chatto/paseo-proxy.json` (`XDG_CONFIG_HOME` is respected):

```json
{
  "routeDir": "/run/chatto-dev/routes",
  "baseUrl": "https://dev.example.com"
}
```

Set `CHATTO_PASEO_PROXY_CONFIG` to use a different configuration file.
Without this machine file, services keep Paseo's original URLs. An explicitly
selected missing file, an invalid configuration, or a route-file error stops
startup. The launcher does not check whether Traefik is running.

Each Paseo service writes one route file, sets `PASEO_URL` and all peer URLs,
and prints `Workspace URL: https://...`. Paseo still displays its branch-based
URL; the launcher adds a temporary redirect from that URL to the stable URL.
The redirect preserves the request path and query. Traefik forwards requests directly to the service's
allocated loopback port and preserves the hostname. No per-workspace DNS or
machine-configuration edit is needed. Authling keeps its issuer-specific store
through branch and port changes.

The launcher publishes complete files atomically and refuses to replace an
existing file. When its child exits, it removes its own file, including the redirect. mise manages
child processes and receives stop signals through the launcher. Traefik watches
for changes; its default update interval is two seconds. Proxy restarts read
the existing files, so services do not need to register again. Active network
connections still disconnect when the proxy process restarts.

After a forced kill, stop the affected service before removing its stale file
from `routeDir`. A stale route must not remain when another process can reuse
its port. A reboot clears the route directory under `/run`. Paseo can still
reject duplicate service/branch/project names through its own route registry,
even when the stable hostnames differ.

Run `mise test-dev-tooling` to check environment defaults, disabled NATS
listeners, cleanup after failure, route ownership, and real Traefik routing.
The routing test checks that changes to another route preserve a WebSocket,
that proxy restarts restore routes, and that unknown or removed hosts return 404. The lifecycle test runs the real mise task graph with test listeners. It
checks that one stop closes all listeners and removes routes and runtime state
within Paseo's shutdown deadline. These tests also run through
`mise test-repo-tooling` in CI and as part of `mise test`.

Private configuration is in `.context/paseo-stack/<dev-full-port>/` and is
removed on normal stop. Each service receives its own current port from Paseo;
Chatto uses LiveKit's stable public URL. After a forced kill such as `SIGKILL`,
stop all three services in Paseo and remove `.context/paseo-stack/` before
starting again. No program can run its cleanup after `SIGKILL`.
See [Paseo's service documentation](https://paseo.sh/docs/worktrees.md)
for port allocation and [its configuration guide](https://paseo.sh/docs/configuration.md)
for machine settings.

## Local Development with Codex

The Codex desktop environment is in `.codex/environments/environment.toml`.
Select **Chatto** in the app's local environment settings. New worktrees use
the same setup commands as Conductor. The **Chatto**, **Full dev stack**,
**Vite frontend**, **Storybook**, and **Docs website** actions run the
corresponding `mise` tasks in the integrated terminal.

Start an action, then open its URL in the app's browser. With the default
local settings, Chatto uses `http://chatto.local.localhost:4000` and Authling
uses `http://authling.local.localhost:4002`. Storybook and the docs website
show their URLs in the terminal.

This configuration does not allocate ports or hostnames for each worktree.
The development stack uses base port `4000` and workspace name `local` outside
Conductor. Run one such stack at a time, or set a distinct `CONDUCTOR_PORT`
value for each workspace before starting its actions. `mise` uses this value
for the ports and for the `ws<port>` workspace label of the hostnames. Conductor's preview URL list, `.worktreeinclude` handling, Git
settings, and PR prompt are not part of the Codex environment configuration.

## Developing Outside of Conductor

Use `mise` for local tool versions and tasks. To run the regular development
stack outside Conductor, as described in
[Local Development Stack](#local-development-stack):

```sh
mise dev
```

To run the Vite frontend development server with hot module replacement:

```sh
mise dev-frontend
```

To run the docs website development server:

```sh
mise dev-docs-website
```

To check SPDX/REUSE license metadata:

```sh
mise license-check
```

To format changed JavaScript or TypeScript files in the root pnpm workspace,
pass their paths to Prettier. Use the check command to verify the result:

```sh
mise x -- pnpm format -- path/to/file.ts
mise x -- pnpm format:check -- path/to/file.ts
```

Prettier uses the nearest configuration file. The frontend keeps its Svelte and
Tailwind plugin settings in `apps/frontend/.prettierrc`. Authling uses its own
pnpm workspace and toolchain.

Pull requests check formatting only in files changed since the merge base with
the target branch. To run the same check locally, use:

```sh
mise x -- pnpm format:changed
mise x -- pnpm format:changed -- origin/release-0.5
```

The default base is `origin/main`. Fetch the base branch first. The local check
includes staged and unstaged changes to tracked files; stage new files to include
them. It uses the nearest Prettier configuration and the root `.prettierignore`.
Deleted files, symlinks, and file types that Prettier does not support are skipped.
The check does not change files. A formatting-configuration change does not cause
a full-repository check.

To check for unused files, dependencies, and duplicate exports in the root pnpm
workspace, run `mise knip`. CI runs the same check. `knip.jsonc` records entry
points that tools load by path and explains exceptions for external commands
and dynamic dependencies. Check references before removing a reported file.
Unused export and type checks remain disabled because libraries expose APIs
to consumers outside this repository. Authling has a separate workspace and
is not included in this check.

`mise dev` and `mise dev-full` use Conductor's allocated port block and fall
back to base port `4000` outside Conductor. Paseo's **dev** service overrides
Chatto's port and public URL and disables the NATS TCP listener, as described
above. `mise dev-frontend` uses the base port plus one.
Storybook starts at port `6006` and the docs website at port `4321`. Both
select the next free port when another workspace uses it. `mise dev` runs
`mise run chatto run`, which you can also run directly.
Pass explicit CLI arguments after the task name, for example
`mise chatto version`.

### Local Chatto Data

Stop development servers and builds before running `mise clean`. It removes
Chatto binaries, release output, embedded frontend copies, frontend and Storybook
builds, E2E binaries, docs output, mobile web copies, and the root workspace
packages' build output. It also removes generated SvelteKit and Astro state
and the frontend build-completion marker. The next build recreates these files
or restores them from the build cache.

The task preserves development data, backups, environment files, generated
source committed to Git, test reports, dependency and Turbo caches, and native
Swift/Xcode build caches. It preserves the rest of `.context/`, including mobile
native builds.
Authling is separate: run `mise clean` from `authling/` to remove its binaries,
browser assets, and generated E2E files. Neither clean task resets application
data.

`cli/chatto.toml` is the development configuration of `mise dev`,
`mise dev-full`, and `mise chatto`. The `chatto` task sets the values that
depend on the workspace: ports, URLs, data paths, and TestBot. `mise dev-full`
also enables email and LiveKit and adds the Authling login provider. The
development stack keeps embedded NATS data in `cli/data/nats/` and the search
index in `cli/data/search/`. Set `CHATTO_DEV_DATA_ROOT` to an absolute path to
use a different data directory.

Older worktrees can have embedded NATS data in `cli/data/jetstream/`. Stop all
Chatto processes before you migrate this data. If
`cli/data/nats/jetstream/` does not exist, preserve the old store and copy it
to the new location:

```sh
mkdir -p cli/data/nats
cp -a cli/data/jetstream cli/data/nats/
```

Start Chatto and check the data before you remove the old
`cli/data/jetstream/` directory. If both JetStream directories already contain
data, do not merge them. Preserve both directories and select the store that
contains the data that you need.

## Local Bootstrap Users

On the first start of an empty server, `mise dev` and `mise dev-full` create
these users from `cli/chatto.toml`. They also create TestBot, which replies
only while the Runling bot of `mise dev-full` runs.

| Login   | Email               | Password    | Role  |
| ------- | ------------------- | ----------- | ----- |
| `alice` | `alice@example.com` | `foobar123` | owner |
| `bob`   | `bob@example.com`   | `foobar123` | user  |

Use `alice` when you need server administration access.

## CI Job Selection

CI selects product jobs from the changed paths. Pull requests use the complete
PR diff; pushes use the exact before and after commits. The `changes` job
matches the paths against the filters in `.github/workflows/ci.yml`.
`tools/ci-select-jobs.mjs` combines the filter results into the job outputs.

- Sweet notes in any `.sweet/` directory and generated `CHANGELOG.md` files
  do not select product jobs or Authling image builds. Release preparation
  still runs for Sweet notes on `main`.
- Chatto checks have two groups. Go sources, protobufs, Docker files, and
  frontend build settings select the server tests and Go lint. Frontend
  sources, workspace packages, protobufs, and Docker files select the
  workspace type checks, lint, and unit tests. A change in one of the two
  groups selects the browser tests.
- Ordinary frontend source, translations, and tests do not select the Go
  jobs or native desktop packaging.
- Desktop shell files, the frontend desktop bridge, and desktop test scripts
  select the full desktop platform matrix.
- Frontend build settings, scripts and static assets, shared client packages,
  and protobufs select one desktop build for each operating system in a pull
  request: Linux, Linux arm64, macOS, and Windows. The macOS Intel and
  universal builds and the native capture helper test run after the merge.
- Shared build and dependency configuration selects all products. Release
  version files and package manifests still select their product checks.
- A release pull request that changes only release files selects no product
  jobs. The checks ran on `main` before, and run again on `main` after the
  merge, before CI makes a tag. If you push another change to a release
  branch, CI selects jobs as for an ordinary pull request.
- `NOTICE`, `LICENSES/`, the Sweet Release configuration, and the workflows
  that do not run product jobs select no product jobs.
- Workflow/tooling checks, license checks, and PR formatting checks run
  independently of product selection.

A pull request that changes the workflow selects all jobs. Thus, its CI run
cannot show a filter that selects too few jobs. When you change the filters
or the selection rules, add a case to `tools/ci-selection.test.mjs`, then run
`mise lint-actions` and `node --test tools/ci-selection.test.mjs`. When you
add a version file to a `.sweet.yml` manifest, add it to the `non-release`
filter. Inspect the **Select jobs** step in CI to see the selection of a run.

## Repository Tooling Tests

Run `mise test-repo-tooling` to test repository checks, release policy,
build-output cleanup, development launchers, CHIEF schemas, and Slack
import tooling. The task installs workspace dependencies and discovers
`tools/*.test.mjs` files automatically. It runs Node test files one at a time,
then runs the launcher shell test and the Python suites through
`mise test-interchange` and `mise test-slack`.

Slack scripts, tests, documentation, and Slack-specific assets are in
`tools/slack/`. The Slack task also checks converted Markdown with the
frontend's Markdown engine and link policy.

CI and `mise test` use this same task. Add new Node tooling tests as
`tools/<name>.test.mjs` so both commands include them. The focused tasks, such
as `mise test-dev-tooling` and `mise test-clean`, remain available.

## Synthetic Test Data

See [Generate Test Data](#generate-test-data) to populate a running
development server. For e2e setup, use the shared helpers:

```ts
import { seedData, loginSeededUser } from './fixtures/seed';
import * as routes from './routes';

const scene = await seedData(page.request, {
  seed: 42,
  users: 3,
  rooms: 2,
  messages: 20,
  threadReplies: 5
});
await loginSeededUser(page.request, { id: scene.rooms[0].memberIds[0] });
await page.goto(routes.room(scene.rooms[0].id));
```

The helper returns when the generated data is ready to read. Each room’s
`memberIds` lists its final generated members. Use the returned IDs and text
in assertions. Create the session before loading the app, with a fresh
browser context for each viewer. These HTTP helpers require a `test_endpoints`
build; release builds exclude them.

Seed the starting state, then perform the action under test in the browser.
For live-delivery tests, connect the receiver before sending the new message.
Keep the normal login flow when testing authentication. The performance fixture
retains its separate, fixed workload.

## E2E Shards

CI runs the non-media e2e tests on eight runners. Each runner uses four workers.
The shard script collects the current suite, sorts tests by file and source
line, then assigns consecutive tests to different runners. This spreads large
groups of slow tests across the runners without a stored timing database.
Tests must run independently; do not use this split for serial suites.

To run the first CI shard locally, start in `apps/frontend/`:

```sh
mise x -- node scripts/run-e2e-shard.mjs 1/8 --grep-invert @ffmpeg
```

Add `--list` to inspect the selection without starting test servers. The media
and performance suites keep their separate CI jobs. CI uploads an
`e2e-timings-N-of-8` JSON artifact for each shard, including successful runs.
Compare the slowest test step and complete job across repeated runs; summed
test durations alone do not measure CI wall time.

The inactive-server notification tests advance the browser clock past the
background poll interval. They wait for real projection catch-up and socket
closure before and after the advance. Keep server requests and message delivery
real when adding tests that control browser time.

## Release notes

Releasable packages use Sweet Release. Add a change note in each affected
release unit with user-visible changes:

```sh
mise x -- sweet change .                   # Chatto, including client and desktop
mise x -- sweet change packages/runling
mise x -- sweet change authling
```

Choose `fix` for a patch release, `feature` for a minor release, or `breaking`
for a breaking change. While these packages are below 1.0, breaking changes use
a minor release. In Chatto, use `performance` for a faster or lighter server or
client, and `polish` for a small visible change that most readers can skip,
such as spacing, colours, or wording. Both use a patch release.

For a change that most Chatto members or operators will want to know about, also
add a `highlight` note in one or two short sentences. A highlight does not
change the version; the `feature` or `fix` note of the same change does. The
generated release pages show highlights first. When an upgrade requires action, add an `upgrade` note that gives the action and when to take it. This note does not change the version. Generated release pages show these notes immediately after the highlights. Help → What's new in the app
lists stable releases and the current prerelease cycle, with highlights and a link to each GitHub release. See [FDR-060](docs/fdr/FDR-060-release-highlights.md). Describe the changed behavior and any required action. Commit
the package's `.sweet/*.md` file with the change. Internal changes do not need
a release note. Commit titles do not supply release notes.

Changes to Sweet notes, manifests, repository configuration, or the preparation
workflow on `main` create or update one release PR per package. Run the Prepare
releases workflow manually to refresh a PR after unrelated changes or retry a
failure. Correct release content on `main`; generated PR edits can be replaced.

After all selected CI checks pass, CI tags each release commit in the full push
range. The same CI run then publishes each tagged version. A manual tag push
starts no build. The migration manifests record existing versions without
creating replacement tags.

Inspect pending notes with `mise x -- sweet status`. In a clean checkout, run
`mise x -- sweet bump <package-path>` to preview a release and inspect the diff.
This changes files but does not commit or publish them. See
[the release guide](docs/RELEASING.md) for tag names, publication, and limits.

### Writing change notes

Write each Sweet note as a changelog entry for the affected reader: a member,
administrator, operator, or integration author.

- Describe what the reader will notice after the upgrade. Use “Reply now opens
  the existing thread” rather than an implementation instruction such as
  “Route replies into threads”.
- For a fix, name the problem the reader experienced. For example: “Fixed
  thread suggestions pointing to old conversations while browsing history.”
- Use one note per meaningful change, usually one or two short sentences.
  Group supporting changes, such as a button label, with the behavior they
  support when that detail is useful.
- If a change amends an existing unreleased note in the same release unit,
  you can update that note or combine the notes and remove duplicates. Describe
  the final behavior. Preserve required upgrade actions and the release type
  needed for the combined change. Do not rewrite published release notes.
- Include conditions only when readers need them to understand the change.
  Always state required upgrade actions.
- Keep implementation details, test results, and exhaustive exceptions in the
  PR or decision record.
- Describe the final behavior. Do not list each correction made while the
  feature was developed.

For example:

> When the latest room message has a thread, Chatto now asks whether you want
> to continue it or start a new conversation. Replies to a specific message
> keep their chosen destination.

Before you commit a note, ask: “Does this help the reader understand what
changed for them after upgrading?” Shorten or omit text that does not.
