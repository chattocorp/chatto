# Instructions for Agents Working in `pkg/natsruntime/`

Follow [the shared rules](../AGENTS.md) and
[ADR-058](../../docs/adr/ADR-058-application-neutral-embedded-nats-runtime.md).

## Boundary

- This module owns only embedded NATS process lifecycle mechanics: creation,
  startup readiness, failure cleanup, in-process connection options, and
  shutdown.
- Applications own their configuration schemas, defaults, listeners,
  authentication, monitoring, logging, storage paths, and deployment policy.
- Do not import Chatto or Authling packages.
- Keep the API small over `nats-server`. Do not copy all its options into a
  second configuration model.
