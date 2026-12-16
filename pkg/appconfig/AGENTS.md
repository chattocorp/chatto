# Instructions for Agents Working in `pkg/appconfig/`

Follow [the shared rules](../AGENTS.md) and
[ADR-061](../../docs/adr/ADR-061-application-neutral-configuration-loading.md).

## Boundary

- This module owns only TOML file selection and decoding followed by
  struct-tagged environment-variable overrides.
- Applications own their configuration types, field and environment names,
  defaults, normalization, validation, compatibility aliases, generated
  examples, and command-line flag policy.
- Preserve consumer compatibility through explicit loader options. Do not
  tighten or relax a product's unknown-field or missing-file behavior as a
  side effect of framework work.
- Do not import Chatto or Authling packages or encode either product's paths,
  prefixes, schemas, or policies.
