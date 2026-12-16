---
type: feature
---

Self-hosted Docker deployments can follow `ghcr.io/chattocorp/chatto:stable` to get the highest patch of the highest release line that is at least 14 days old. The wait starts with the first final release of each major/minor line. Patches in an eligible line have no additional delay.

The `next` Docker tag follows the highest published Chatto version, including prereleases. A final release replaces its prereleases, and a hotfix on an older line cannot move `next` back.
