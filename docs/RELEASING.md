# Releases

All releasable packages use Sweet Release. Markdown notes select the next
version and supply its changelog. Commits do not select releases. See
[ADR-122](adr/ADR-122-changeset-driven-releases.md).

## Release units

| Package path          | Tag prefix            | Version targets                          |
| --------------------- | --------------------- | ---------------------------------------- |
| `.`                   | `v`                   | Chatto server, client, frontend, desktop |
| `authling`            | `authling/v`          | `version.go`                             |
| `packages/runling`    | `runling/v`           | `package.json`, `version.txt`            |
| `packages/translatto` | `translatto/v`        | `package.json`, `version.txt`            |
| `pkg/events`          | `pkg/events/v`        | Package manifest                         |
| `pkg/appconfig`       | `pkg/appconfig/v`     | Package manifest                         |
| `pkg/datacrypto`      | `pkg/datacrypto/v`    | Package manifest                         |
| `pkg/jetstreamutil`   | `pkg/jetstreamutil/v` | Package manifest                         |
| `pkg/jobs`            | `pkg/jobs/v`          | Package manifest                         |
| `pkg/natsruntime`     | `pkg/natsruntime/v`   | Package manifest                         |
| `pkg/ratelimit`       | `pkg/ratelimit/v`     | Package manifest                         |

Each unit owns `.sweet.yml`, `.sweet/` notes, and `CHANGELOG.md`. The client,
frontend, and desktop belong to the root release unit; they do not have separate
Sweet manifests. Dependency updates and consumer release notes remain explicit.

## Prepare and tag releases

Add notes with `mise x -- sweet change <package-path>`. `fix` selects a patch,
`feature` and `breaking` select a minor while versions are below 1.0. Review
this policy before any package reaches 1.0. `chore` alone does not release.

Before you write a note, read the pending notes in `.sweet/`. Each pending
note describes a change that no release contains yet. If a change modifies a
feature that has a pending note, update that note instead of adding a note. Do not write compatibility, upgrade, or downgrade text about versions
that were never released. You can combine unreleased notes and remove
duplicates. Preserve the final behavior, required upgrade actions, and release
type needed for the combined change. Do not rewrite published release notes. See
[Writing change notes](../CONTRIBUTING.md#writing-change-notes).

The Prepare releases workflow runs on `main` and `release-X.Y` when notes,
manifests, Sweet configuration, or the workflow change. On `main`, Sweet's
pinned reusable workflow creates one PR per package. On a maintenance branch,
the workflow prepares only a Chatto patch for that line. To refresh a PR or
retry a failure, run the workflow manually on the target branch.
A release PR consumes notes, updates version targets, and adds a changelog entry.
A release PR that changes only these release files runs no product jobs in CI.
The full checks run on the target branch after the merge, before CI makes the tag. See
[CI Job Selection](../CONTRIBUTING.md#ci-job-selection).

After all selected CI jobs succeed, the `release` job in CI calls
`release-gate.yml`. Its `tag` job calls Sweet's `tag.yml` for the push's
complete before/after range. Tags point to the commits that introduced each
version. Tags are never moved. The job pushes tags with `GITHUB_TOKEN`, so a tag
push starts no workflow. The same CI run publishes the tagged versions: the
`publish-releases` job of the gate calls `publish-releases.yml`, which starts
one publication job for each release unit from Sweet's tag outputs.

The publication call chain is `ci.yml` → `release-gate.yml` →
`publish-releases.yml` → `release.yml` → `npm.yml`. Keep these rules when you
change it:

- `ci.yml` must stay the top-level workflow. npm trusted publishing trusts
  workflow `ci.yml`, and the signing environments allow only the `main` and
  `release-[0-9]*` branches.
- Each call on the chain to `release.yml` must use `secrets: inherit`. If not,
  the environment secrets, such as the desktop signing keys, are empty
  ([actions/runner#4453](https://github.com/actions/runner/issues/4453)).
- A job that needs other jobs must have a status function, such as
  `!cancelled()`, in its condition. If not, any skipped job before it also
  skips it.
- GitHub allows ten levels of workflows, including the top-level caller, and
  50 different called workflows. The chain has five levels.

`tools/release-policy.test.mjs` checks these rules.

| Release unit          | Publication                                                 |
| --------------------- | ----------------------------------------------------------- |
| `.` (Chatto)          | `release.yml`, and the TestFlight and Play uploads          |
| `authling`            | `build-authling-image.yml`, and a GitHub release with notes |
| `packages/runling`    | `npm.yml`, and a GitHub release with notes                  |
| `packages/translatto` | `npm.yml`, and a GitHub release with notes                  |
| `pkg/*`               | A GitHub release with notes                                 |

`build-authling-image.yml` builds the Authling image for `linux/amd64` and
`linux/arm64`, each on a runner of that architecture, and checks the executable
in each image. Then it publishes one multi-platform image. CI also calls it for
each change that selects the Authling jobs, and `tag` waits for this build. A
push to `main` publishes the commit image and moves `dev`. A release publishes
`<version>`, and moves `latest` only for the highest stable version.

To retry a failed tag push or publication, rerun the failed jobs of the original
CI run. Existing matching tags are kept, so the tag job pushes only the missing
tags and returns the same outputs. A later push does not recover an earlier
failed range. CI never cancels or replaces a push run, because each run owns
its commit range. A manual tag push starts no build. If a newer version of the
same package was released after the failure, rerun all jobs instead: the tag
job then computes `highest` again, so the retry does not move `latest` back.

Each publication job uses the newest version of its package in the push. If one
push has two release commits of the same package, CI publishes only the newer
version and shows a warning for the older tag.

Each Sweet tag entry has `prerelease` and `highest` fields. `prerelease` is true
for a version with a prerelease suffix. `highest` is true when the version is
the highest stable version of its package. The publication jobs use these
fields for release channels. They do not compare tags and version files again:
Sweet made the tag from the committed version files of a checked commit.

The migration commit is a baseline for all nine manifests. It must not tag
existing versions again. Packages at `0.0.0` remain unreleased until a bump.
The Prepare releases workflow uses the `RELEASE_PLEASE_PAT` secret to create
release PRs, so the PRs start CI. Tagging and publication do not use it.
No release-please action or configuration remains.

All Sweet references in the workflows use the same Sweet Release commit. This
commit is not a Sweet release: it adds the tag outputs and
`sweet github release`. Steps that use `sweet github release` build the Sweet
CLI from that commit, because the `mise.toml` version does not have this
command. Move all references to the next Sweet release tag when it is available.

## Prereleases

To release prereleases of a package, set `prerelease: <label>` in its
`.sweet.yml`, for example `prerelease: beta`. Remove the label to release the
final version. Sweet finalizes a prerelease manifest version that has no label
on its next bump. The publication workflows accept prerelease versions.

## Chatto development versions

Mise sets `CHATTO_DEVELOPMENT_VERSION` from the root `.sweet.yml`. Pending
change notes do not affect this value.

- If `version` is a prerelease, keep its major, minor, and patch numbers.
  For example, `0.7.0-beta.3` becomes `0.7.0-dev`.
- If `version` is stable and the manifest has a `prerelease` key, increase
  the minor number by one and set the patch number to zero. On `main`,
  `0.6.0` becomes `0.7.0-dev`.
- If `version` is stable and the manifest has no `prerelease` key, increase
  the patch number by one. On `release-0.6`, `0.6.1` becomes `0.6.2-dev`.

Commit images and manual desktop verification builds append `+` and the
first 12 characters of the commit SHA to the development version.

## GitHub Latest release

Only the highest stable Chatto version claims **Latest**. `sweet github release`
creates each GitHub release as a draft, with the title `<name> <version>` and the
matching Sweet changelog entry. It publishes the draft, marks prerelease versions
as prereleases, and makes only the highest stable version of the root package
Latest. Component releases never claim Latest.

The Chatto job publishes its release after all artifacts are complete. The
`components` job publishes the notes of all other tags in the push. Authling and
npm artifacts have separate jobs; a component GitHub release does not prove that
its artifact publication succeeded. Check both jobs.

A rerun reuses a draft and replaces its assets. A published release stays
unchanged. Do not change published tag targets or rebuild a version with new
content.

## Chatto image release streams

The server (`ghcr.io/chattocorp/chatto`) and frontend
(`ghcr.io/chattocorp/chatto-client`) use the same three release streams.

| Tag      | What sets it                                                                                                                                              |
| -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `next`   | [Next image promotion](../.github/workflows/promote-next-images.yml) selects the highest published Chatto version, including prereleases.                 |
| `latest` | Release publication sets it only for the highest final Chatto version. A patch for an older line leaves it unchanged.                                     |
| `stable` | [Automatic promotion](../.github/workflows/promote-stable-images.yml) selects the highest patch of the highest release line that is at least 14 days old. |

The [stable documentation site](#documentation-channels) follows the highest
final release independently of image promotion.

### Next image promotion

**Promote Chatto next images** runs after GitHub publishes a Chatto release,
after maintenance branch CI and manual publication runs, and daily at 04:37 UTC.
To retry, run it from `main`. Each run waits for the previous promotion to finish
before it [checks published releases](../tools/release/promote-next-images.sh).

The highest semantic version wins regardless of publication date. For example,
`0.7.0-beta.2` stays ahead of a later `0.6.10` hotfix. The final `0.7.0` then
replaces `0.7.0-beta.2`. Drafts and releases of other products do not qualify.

The workflow checks both versioned images before it moves `next` on the frontend
and then the server. It stops before writing if either tag already points to
a higher version. If you retry an old prerelease, use the CI workflow on
`main`. Older maintenance branches can still contain publication scripts that
set `next` directly for prereleases.

### Stable image promotion

**Promote Chatto stable images** checks for updates when GitHub publishes a
final Chatto release and daily at 04:17 UTC. It also runs from `main` when CI
finishes a maintenance branch push or a manual publication from `main`. This
covers hotfixes from older branches that lack the promotion workflow. CI can
fail after publication, so the check reads published releases even if CI fails.
It never uses code or artifacts from the triggering run.

If promotion fails, retry the workflow on `main` after you fix the cause.
All runs use the same [selection rule](../tools/release/promote-stable-images.sh).

1. Group published final Chatto releases (`vX.Y.Z`) by major and minor version
   (`X.Y`). Exclude drafts and prereleases.
2. Select the highest line whose first final release has been public for at
   least 14 full days. Use GitHub's `published_at` time. If no line qualifies,
   leave the images unchanged.
3. Select the highest patch in that line, even if it was just published.

For example, during the first 14 days after `0.7.0`, a new `0.6.10` hotfix
can move `stable` from `0.6.9` to `0.6.10`. If `0.7.2` is the highest patch
when the wait ends, the next check moves `stable` directly to `0.7.2`.

Before it writes any tags, the workflow checks that each platform of both
images has the selected final version in its OCI version label. It checks
the GitHub release again to exclude drafts and prereleases.

The workflow adds `stable-<version>` and moves `stable` on the published
frontend and server images, in that order. The server's versioned promotion tag
tells Flux that both images are ready. Each tag uses the digest of its version
tag. A retry preserves tags that already have that digest. The workflow stops
if a versioned promotion tag has a different digest or `stable` already points
to a later version. If you withdraw a release that `stable` already uses,
checks can fail until an eligible version catches up. Publish a corrected
patch on that line to move forward. The workflow never downgrades `stable`.

#### Verify the managed stable stream

Promotion and deployment are automatic. During a release or hotfix, do not
move image tags by hand, edit the cluster version files, patch a ConfigMap,
or force Flux to reconcile. A new final release can update `latest` while
`stable` stays on the previous line.

1. Check the promotion run and the expected version above. In each image
   repository, compare the digests of `stable`, `stable-X.Y.Z`, and `X.Y.Z`.
2. If you have cluster access, check staging and production separately.
   Flux selects the highest final `stable-X.Y.Z` server tag by semantic
   version and commits it to Git. Kustomize writes `X.Y.Z` to
   `data.chatto-stable` in both copies of the `chatto-versions` ConfigMap.
3. Check instances on `channel: stable` without a version pin. The operator
   can report the new version while the old pods still serve requests.
   Check rollout health and the image digest of each pod that serves the
   active service. Verify `profile.version` at `/.well-known/chatto`.

Report a pending rollout or missing access separately from image publication.
For a mismatch, identify the last successful step. Use the cluster release
stream runbook for an explicitly requested rollback.

## iOS TestFlight

For each Chatto `v*` tag, CI also starts the independent `Publish iOS to
TestFlight` workflow as a manual run on the tag. That workflow keeps its own run
number for the iOS build number. It rebuilds the bundled frontend and uploads a
signed device build. Configure
its `mobile-testflight` environment and Apple credentials as described in the
[mobile release guide](../apps/mobile/README.md#automated-testflight-updates).
A successful server or desktop release does not confirm a TestFlight upload.
The workflow can also run manually from `main`.

## Android Play internal testing

For each Chatto `v*` tag, CI also starts the independent `Publish Android to
Play internal testing` workflow as a manual run on the tag. That workflow keeps
its own run number for the Android version code. It rebuilds the bundled
frontend and releases a bundle signed with the upload key to the internal
testing track. Configure its `mobile-play` environment and Google credentials
as described in the
[mobile release guide](../apps/mobile/README.md#automated-play-internal-testing-updates).
A successful server or desktop release does not confirm a Play upload. The
workflow can also run manually from `main`.

## Maintenance branches

Each maintenance branch needs its own copy of the updated Prepare releases
workflow. Backport the workflow to existing branches. That push can open a PR
for pending fixes. The PR uses `sweet/maintenance-release-X.Y` as its head and
`release-X.Y` as its base. Review the version, notes and checks before merging.
Merging the release PR starts CI to tag and publish the patch.

Create the branch with a separate push first: CI does not tag the
push that creates a branch. `highest` keeps a maintenance version from moving
Latest, `latest` image tags, the npm `latest` tag, Homebrew, and the stable
documentation. The environments `chatto-release`, `desktop-signing`, and
`desktop-windows-signing` must allow the `release-[0-9]*` branches. Do not use
`release-*`: it also matches the old, unprotected release-please branches. Do not use old
commit footers to request releases. A branch that does not contain this release
workflow does not publish its tags.

For the complete backport and patch release procedure, see the
[chatto-patch-release](../.agents/skills/chatto-patch-release/SKILL.md) skill.

## Publication approval

The Chatto release requests all environment approvals at the start. In
**Review deployments**, select `chatto-release`, `desktop-signing`, and
`desktop-windows-signing`, then approve them together. The `approve-release`
job and the desktop signing jobs have no build dependencies, so all three
environments are available in the same review stage.

This review authorizes both signing and publication. The workflow then builds
server archives, server and frontend container images, and signed desktop
packages. The build jobs save these files as workflow artifacts. They do not
upload release assets or push release images to GHCR.

After the approval job, all builds, and desktop assembly succeed, the `release`
job continues automatically. It checks the archive checksums, uploads the
assets to the draft release, pushes the saved container images, and publishes
the GitHub Release. Every release gets its version image tags. A separate
workflow then checks `next`. A stable release gets the server's `<major>.<minor>` tag. The
highest stable version also gets `latest`, then updates Homebrew and starts the
stable documentation build. There is no second
approval to make the GitHub Release public. Publication credentials are
repository secrets; do not move them into `chatto-release`, because the
publication job does not enter that environment. Signing secrets and Windows
OIDC configuration remain in their existing environments. Keep the required
reviewers on all three environments. The release jobs run in the CI run of a
branch push, so the environments must allow `main` and the `release-[0-9]*`
branches. Manual desktop verification builds also use `main`.

The same `approve-release` job also gates the client npm publication. Client
publication waits for the server build and desktop assembly to succeed.

All npm packages publish through `npm.yml` in the `npm` environment. Prereleases
use the npm `next` tag. The highest stable version uses `latest`, and an older
stable version uses `maintenance`. npm trusted publishing checks the workflow
that started the run, not the reusable workflow. Thus the trusted publisher of
`@chatto/client`, `runling`, and `@chatto/translatto` is owner `chattocorp`,
repository `chatto`, workflow `ci.yml`, and environment `npm`. Run `npm.yml`
manually to check and save a package tarball without publishing it.

Publication across GitHub and GHCR is not atomic. If publication fails, some
images or assets can already be available. Rerun the failed jobs on the same
CI run to reuse the saved artifacts; they are retained for seven days. Uploads
replace the assets of a draft, and image pushes can be repeated. A published
GitHub release stays unchanged. A retry of
an environment-protected job can require approval again. Do not rebuild a
published version to change its contents.

## Publish a release tag again

Use this procedure when the CI run of a tag can no longer publish it. For
example, the run failed and a fix to the release workflows is now on `main`.
Rerunning the old run uses the old workflows, so start a new run:

1. In GitHub Actions, open the `ci` workflow and select **Run workflow**.
2. Select the `main` branch. For a maintenance tag, you can also select its
   `release-[0-9]*` branch. Runs from other refs stop before they publish.
3. Enter the existing tag, for example `v0.6.0-beta.4`.
4. Select **mobile** only to upload TestFlight and Play internal testing builds
   for a Chatto tag. Each run uploads new builds.
5. Approve the environments, as for a release from a push.

The run does no CI checks: the tagged commit passed them before CI made the
tag. The `describe-tag` job of `release-gate.yml` makes sure that the tag exists on origin, that it
matches exactly one Sweet package, and that its commit is on `main` or a
`release-[0-9]*` branch. Then it gives `publish-releases` the same entry as
Sweet's `tag.yml`, with `prerelease`, and with `highest` for the tags on origin
at the time of the run. The run uses the same trusted npm publisher (`ci.yml`,
environment `npm`) and the same signing environments as a release from a push.

The workflows and the publication scripts come from the selected branch. The
builds use the tagged commit. A run publishes the same version again only where
this is safe:

- A GitHub release in draft is reused. A published GitHub release stays
  unchanged.
- A container image version tag that exists already keeps its image. This
  includes the Chatto server and frontend images and the Authling release
  image. Publication sets tags such as `latest` again from the existing image.
  [Next image promotion](#next-image-promotion) checks all published Chatto
  releases again, so a retry on `main` cannot move `next` back.
- An npm version with the same tarball content is skipped. An npm version with
  other content stops the run with an error, because npm versions never change.
  In that case, release a new version.
- The desktop builds are built and signed again. Only a draft release receives
  them.
- Homebrew and the stable documentation update only for the highest stable
  Chatto version, as for a release from a push.

## Documentation channels

The public documentation has two independently deployed channels:

- `https://docs.chatto.run` serves the highest stable Chatto release.
- `https://dev-docs.chatto.run` serves the newest documentation build from
  `main`.

Relevant pushes to `main` publish an immutable docs image tagged as
`main-<UTC timestamp>-<short SHA>`. Flux deploys the newest sortable tag to the
development docs site. The site identifies itself as unreleased, displays the
source revision, and opts out of search indexing.

After the highest stable `vX.Y.Z` release completes successfully, the release
workflow builds the docs from that exact tag and publishes
`ghcr.io/chattocorp/chatto-docs:vX.Y.Z`. Flux selects the highest stable SemVer
tag for `docs.chatto.run`. Prerelease tags never update the stable docs site.

Stable docs images are immutable release snapshots. Corrections to the stable
documentation ship with the next Chatto patch release rather than replacing an
existing `vX.Y.Z` image.

## Runling releases

Runling is versioned independently under `packages/runling/`. Its releases
use `runling/vX.Y.Z` tags. The `npm.yml` workflow tests the npm tarball before
publishing it. For the one-time npm trusted
publisher setup and local verification commands, see
[Runling development and releases](../packages/runling/README.md#monorepo-development-and-releases).

## Chatto Desktop releases

Chatto Desktop shares the server and frontend version, release commit, and
`vX.Y.Z` tag. The root Sweet manifest updates both package versions
and `cli/version.go`. Desktop-only changes contribute to the root changelog
and the next Chatto release. The old desktop changelog and
`chatto-desktop/v*` tags are historical records, not a separate release stream.

Merging a Chatto release PR starts CI, which creates the shared tag after
checks pass. The same CI run starts the release workflow. It checks and builds
macOS, Windows, and Linux bundles from the tagged commit, signs and notarises the macOS bundle, signs and verifies
every Windows executable, requires the expected ChattoCorp publisher on the
main application, and uploads archives and SHA-256 checksums to that release.
Windows releases also include a per-user `*_Windows_X64_Setup.exe` installer.
Its installer and embedded uninstaller are signed and verified before upload.
The ZIP remains available. See the desktop README for installation and the
interactive Windows verification checklist; PR builds are unsigned.
Publication waits for server and desktop builds, including signing, to succeed.
If signing fails, retry the failed jobs on the same CI run. A signing
outage blocks publication. Linux and ordinary CI artifacts remain unsigned
experimental builds.
Windows and macOS use separate protected signing environments. Signing-service
provisioning, protected-environment settings, renewal, and emergency revocation
are documented in [`apps/desktop/README.md`](../apps/desktop/README.md).

Release desktop builds use the exact shared version for the shell and frontend.
Manual verification builds keep the checked-in package version for native
packaging. The frontend displays the
[development version and commit SHA](#chatto-development-versions).
Matching release versions do not require matching client and server versions;
the existing client-server compatibility rules still apply. See
[ADR-118](adr/ADR-118-synchronized-chatto-desktop-releases.md).

Before a release, the release workflow can verify the complete desktop
packaging path without creating a release or building a Chatto server image.
Run the `release` workflow manually, select the `desktop` target, and optionally
provide a branch, tag, or commit reachable from `origin/main` or an
`origin/release-*` branch in the `ref`
input. Signed desktop builds reject other commits before running repository
code or requesting signing credentials. The workflow builds and packages all
three platforms, generates the same checksum file used by a release, and
uploads the assembled files as a seven-day verification artifact.

Release commits are on `main` or a `release-*` branch, so the same check
passes for them. Do not rerun old tags to add synchronized desktop assets.
