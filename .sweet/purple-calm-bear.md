---
type: feature
---

Self-hosted Docker deployments can follow `ghcr.io/chattocorp/chatto:stable` to get final releases that the Chatto maintainers select. New releases, including patches, leave `stable` unchanged until the maintainers promote a version.

The `next` Docker tag follows the highest published Chatto version, including prereleases. A final release replaces its prereleases, and a hotfix on an older line cannot move `next` back.
