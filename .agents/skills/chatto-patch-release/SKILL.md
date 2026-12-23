---
name: chatto-patch-release
description: Backport fixes to a Chatto maintenance branch and prepare a patch release, such as 0.6.1, when `main` already contains changes for the next minor version. Use when asked for a patch release, a hotfix release, a backport, or work on a `release-[0-9]*` branch.
---

# Chatto Patch Release

Read [Maintenance branches](../../../docs/RELEASING.md#maintenance-branches)
first. That section holds the rules of the release workflow. This skill gives
the procedure. It applies to Chatto, not to the other release units.

In the examples, `X.Y` is the minor version, such as `0.6`, and `X.Y.Z` is the
patch version to release.

## 1. Decide if a patch release is correct

- Run `mise x -- sweet status` on `main`. If the pending notes select a patch,
  no maintenance branch is necessary: release from `main`.
- If `main` selects a minor version, release the fixes from a maintenance
  branch. Do not change note types or the Sweet configuration to get a patch
  version from `main`.

## 2. Select the changes

List the candidates with `git log --oneline --no-merges vX.Y.0..origin/main`
and read the notes in `.sweet/`.

Backport:

- `fix` changes, with security and privacy fixes first.
- `polish` changes that the user requests.

Do not backport:

- `feature` and `breaking` changes. They select a minor version.
- A fix for a feature that the maintenance branch does not contain.
- A change that API clients or operators must adapt to, also when its note
  has the type `fix`. Examples are a different sign-out scope and a removed
  forced reconnect.
- A change that adds events or changes stored records, unless the user
  accepts this for a patch.
- `performance` changes and refactors, unless the user requests them.

Give the user the two lists and the reason for each exclusion before
publication.

## 3. Prepare the branches

1. If `release-X.Y` does not exist, create it at the last tag of that minor
   version, with a push of its own. CI does not tag the push that creates a
   branch.

   ```sh
   git push origin 'vX.Y.0^{commit}:refs/heads/release-X.Y'
   ```

   Use the name `release-X.Y`. The release workflow accepts only
   `release-[0-9]*`.

2. Make sure that the tag contains the maintenance-branch release workflow:
   `git show vX.Y.0:.github/workflows/ci.yml` must list `release-[0-9]*`
   below `on.push.branches`. A branch without this workflow publishes nothing.
3. Create a work branch from `release-X.Y`, for example `backport-X.Y.Z`.

## 4. Cherry-pick

Apply the commits in the sequence in which they merged into `main`, with
`git cherry-pick -x`. The `-x` option records the source commit.

- Keep the sequence. A commit can apply cleanly only after an earlier
  backport.
- If a conflict is in a file that the maintenance branch does not contain,
  remove the file from the pick. Make sure that the remaining change is
  complete without it.
- If a conflict needs a new design, stop and do not backport the commit.
  Report it.
- Each backported commit brings its Sweet note. Do not write new notes for
  backports. Remove a note, or the part of a note, that describes a change
  that the pick does not contain.

Then run `mise x -- sweet status`. Chatto must select `X.Y.Z`. If it selects a
minor version, a `feature` or `breaking` note is on the branch.

## 5. Verify

- Run the tests of the changed packages. Do not run the full suites on the
  workstation of the user.
- Open a pull request from the work branch against `release-X.Y`. The pull
  request is for review and for the full CI run. State the backported
  changes, the excluded changes, and the conflict resolutions.
- Wait until all checks of the pull request pass.

## 6. Merge and release

Do not use the merge button for the backport PR. The repository permits only squash merges, and
a squash loses the individual backports and their source commits. The
`release-*` ruleset permits a fast-forward push and blocks force pushes and
deletion.

1. Check that the maintenance branch has the Prepare releases workflow for
   `release-X.Y`. If necessary, backport the workflow first. This can open a
   release PR for fixes already on the branch.
2. Push only the reviewed backports that passed CI. The `release-*` ruleset
   has no required checks.

   ```sh
   git push origin HEAD:release-X.Y
   ```

   GitHub marks the backport PR as merged. Prepare releases opens or updates
   the Chatto release PR against `release-X.Y`.
3. Check that the release PR includes all selected fixes, the expected version
   files and the new `CHANGELOG.md` section. Wait for checks to pass. When
   authorized to release, merge the release PR. CI checks the release commit,
   makes the tag and starts publication.
4. When the run reaches **Review deployments**, stop. Give the user the tag
   and a link to the run. The user approves signing and publication. See
   [chatto-release-checklist](../chatto-release-checklist/SKILL.md).

## 7. After publication

- Check the publication targets with
  [chatto-release-checklist](../chatto-release-checklist/SKILL.md). If a later
  minor version is already stable, the patch must not move Latest, the
  `latest` image tags, the npm `latest` tag, Homebrew, or the stable
  documentation. If a higher version is public, even a prerelease, verify
  that both `next` image tags still point to that higher version.
- Check [stable image promotion](../../../docs/RELEASING.md#stable-image-promotion)
  on `main`, even for a release from an older branch. The highest final
  patch on the selected line qualifies immediately. A patch on an older
  line must not move `stable` back. Verify the automatic rollout without
  setting `stable` manually.
- Bring the release record to `main` with a normal pull request:
  - Add the `## X.Y.Z` section of `CHANGELOG.md` at its position in version
    sequence.
  - Remove from `.sweet/` the notes that the patch release consumed. If not,
    the next minor release lists these changes again.
  - Do not change the version files on `main`.
- Keep `release-X.Y` for later patch releases.

## Report

State the selected and excluded changes, the conflict resolutions, the checks
run and their results, the tag, the run link, and each publication target as
verified, pending, failed, or not applicable. Do not claim a complete release
before the user approved publication and the targets are verified.
