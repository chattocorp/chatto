---
data:
  kind: gotcha
id: 7srme
title: Mount group-readable secrets for the Chatto service user
---

When the Chatto image starts as root, docker/docker-entrypoint.sh uses `su-exec chatto:chatto` to change users. A supplementary pod group alone cannot give the service access to a group-readable secret after this change. Match PGID to the file group, or run as non-root with runAsUser and fsGroup as in examples/k8s/chatto.yaml.
