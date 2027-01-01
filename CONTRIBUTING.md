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

## Tooling Rules

- Keep `-trimpath` in Go flags. Do not set user-wide Go flags or use
  `t.Parallel()`. Let Go run packages with its default concurrency.
- Each pnpm package needs a `check` script covering source, tests and examples.
  Use `mise check-workspace` or `mise x -- pnpm turbo run check --filter=...<package>`
  for a package and its dependents. A trailing `...` selects dependencies
  instead. Use `pnpm -w turbo` in package scripts.
  Workspace API types, Translatto and Chatto client exports need a compiling loader.
- Run `mise codegen-proto` separately from builds, `mise test-cli` and other
  readers of `packages/api-types`. It replaces the generated files.
- Start Chatto with `mise dev` or `mise dev-full` for email, LiveKit, Authling
  or the Runling bot. Stop the stack before handoff.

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
request helpers and message loop for bots. The bundled frontend and the
example bots in `examples/` use it.
The independent [Runling](packages/runling/README.md) workflow and agent
orchestrator lives in `packages/runling/` and is published to npm as `runling`.
It keeps its own version and MIT license. The Chatto bot uses this local package.
Use `mise check-runling`, `mise test-runling`, and `mise test-runling-package`
to verify it without running the complete Chatto test suite.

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

The Geordi workflow in `.geordi.yml` follows the phases of the `bazinga` skill
(`.agents/skills/bazinga/SKILL.md`). Start it from the Workflow tab of a
workspace. When you change the phases, update the skill and the workflow
steps together.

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

On its first start, `mise dev` adds a server logo and banner, profiles for
`alice` and `bob`, and 24 fictional people with photos, bios, shared time zones,
and some custom statuses. It also creates six channel rooms and one Call room.
Five of the six channels have conversations from the last five days, including
threads, reactions, Markdown, and mentions. The dataset is in
`tools/fixtures/dev-seed/seed.yaml`, and `[bootstrap].fixture` in
`cli/chatto.toml` selects it. Chatto applies it once, also to existing
development data, and skips it when its first login already exists. To apply
it again, stop the stack and run `mise reset`. The 24 fictional people have
no password.

To test room creation as a member, sign in as `bob`. Both `alice` and `bob`
join the public `community-chat` room so **Community Rooms** appears in their
sidebar. Select **+** beside the group, then **Create room**. The `everyone`
role has `room.create` in this group only. Members can manage their own new
rooms but cannot manage the group or change the Universal setting.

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

To run the Whatto Chatto development server:

```sh
mise dev-whatto-chatto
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
back to base port `4000` outside Conductor. `mise dev-frontend` uses the base
port plus one.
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
  still runs for Sweet notes on `main` and `release-X.Y`.
- Chatto checks have two groups. Go sources, protobufs, Docker files, and
  frontend build settings select the server tests and Go lint. Frontend
  sources, workspace packages, protobufs, and Docker files select the
  workspace type checks, lint, and unit tests. A change in one of the two
  groups selects the browser tests.
- Ordinary frontend source, translations, and tests do not select the Go
  jobs or native desktop packaging.
- Desktop shell files, the frontend desktop bridge, and desktop test scripts
  select shell tests and native hotkey checks on Linux, macOS, and Windows.
  Changes to the macOS capture helper also select its Swift tests.
- Frontend build settings, scripts and static assets, shared client packages,
  and protobufs select desktop checks on a push. Pull requests for these
  shared inputs use browser checks.
- The [nightly workflow](.github/workflows/desktop-nightly.yml) packages all
  six variants from `main`. To verify packaging changes before a merge, run
  **Nightly desktop packaging** manually on the branch. Release builds
  package the tagged version before publication.
- Shared build and dependency configuration selects all products. Release
  version files and package manifests still select their product checks.
- A release pull request that changes only release files selects no product
  jobs. CI runs the checks on the target branch after the merge, before
  it makes a tag. If you push another change to a release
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
build-output cleanup, the development environment, CHIEF schemas, and Slack
import tooling. The task installs workspace dependencies and discovers
`tools/*.test.mjs` files automatically. It runs Node test files one at a time,
then runs the development environment shell test and the Python suites through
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

CI runs the non-media e2e tests on ten runners. Each runner uses four workers.
The shard script collects the current suite, sorts tests by file and source
line, then assigns consecutive tests to different runners. This spreads large
groups of slow tests across the runners without a stored timing database.
Tests must run independently. Do not use this split for serial suites.
Shards build Authling and Runling only for their tests. On pushes to `main`,
shard 1 also builds Authling to keep the shared Go build cache warm.
Update `shardBuildEnv` when adding or moving tests that need these builds.

To run the first CI shard locally, start in `apps/frontend/`:

```sh
mise x -- node scripts/run-e2e-shard.mjs 1/10 --grep-invert @ffmpeg
```

Add `--list` to inspect the selection without starting test servers. The media
and performance suites keep their separate CI jobs. CI uploads an
`e2e-timings-N-of-10` JSON artifact for each shard, including successful runs.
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
workflow create or update one release PR per package on `main`. On
[maintenance branches](docs/RELEASING.md#maintenance-branches), only Chatto
patches qualify. Run Prepare releases on the target branch to refresh a PR
or retry a failure. Correct release content on the target branch because a
refresh can replace edits to the generated PR.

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

- Keep each paragraph and list item on one line.
- Describe what the reader will notice after the upgrade. Use “Reply now opens
  the existing thread” rather than an implementation instruction such as
  “Route replies into threads”.
- For a fix, name the problem the reader experienced. For example: “Fixed
  thread suggestions pointing to old conversations while browsing history.”
- Use one note per meaningful change, usually one or two short sentences.
  Group supporting changes, such as a button label, with the behavior they
  support when that detail is useful.
- Before you write a note, read the pending notes in `.sweet/`. Each pending
  note describes a change that no release contains yet. If a change modifies a
  feature that has a pending note, update that note instead of adding a note. Do not write compatibility, upgrade, or downgrade text about versions
  that were never released. You can combine unreleased notes and remove
  duplicates. Describe the final behavior. Preserve required upgrade actions and the release type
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
