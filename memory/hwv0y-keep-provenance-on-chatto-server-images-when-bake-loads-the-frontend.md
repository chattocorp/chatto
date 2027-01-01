---
data:
  kind: gotcha
  tags:
    - ci
    - docker
id: hwv0y
title: Keep provenance on Chatto server images when Bake loads the frontend
---

In [CI](../.github/workflows/ci.yml), docker/bake-action@v7 skips automatic provenance for all targets when one target uses the Docker exporter. The amd64 frontend uses that exporter for the read-only test. Keep explicit provenance and the run URL as the builder ID on the server targets in [main.hcl](../docker/main.hcl). Check the resolved Bake targets and the attestation manifests in both server archives. Setting provenance for all targets also affects the Docker exporter, which cannot load the resulting image index.
