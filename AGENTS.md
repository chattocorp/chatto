# Instructions for Agents

Follow each affected path's `AGENTS.md`. The nearest file gives local rules.
Use [bazinga](.agents/skills/bazinga/SKILL.md) for delivery, planning or review.
Load only relevant guides.

## Scope

- Keep [Authling](authling/AGENTS.md) (identity provider hosted here temporarily) and
  [Runling](packages/runling/AGENTS.md) (workflow library, CLI and console)
  independent of Chatto and each other. Keep Authling movable and run its
  mise tasks from `authling/`. Each product owns its glossary and decisions.
  Only explicit repository-wide decisions cross products.
- Keep [shared Go modules](pkg/AGENTS.md) application-neutral.
  Change skills in `skills-lock.json` upstream and reinstall.

## Working rules

- Make reversible choices. Ask for material decisions, required approvals
  and permission for irreversible actions. Before behavior or architecture
  changes, check relevant tests and decisions. Cite decisions behind choices or conflicts.
- Never log personal data, login identifiers, tokens, provider subjects, secrets,
  auth codes, reset links, raw IP addresses or full query strings. Avoid
  unnecessary external connections. Tell users which services receive
  their data, including their IP address.
- Document public APIs, important fields, invariants and lifecycle rules.
  Update relevant tests. Verify at the layer that can catch the regression
  and state any gaps. Fix warnings. Discuss rare exceptions before suppression.
- Use ASD-STE100 Simplified Technical English for documentation. Follow the
  product glossary. Preserve license boundaries in [REUSE.toml](REUSE.toml)
  and SPDX metadata. Run `mise license-check` for new files or license changes.
  Update `NOTICE` for changes to bundled dependencies or assets.
- Prefer mise tasks and `mise x -- ...`. Keep scratch files in `.context/`.
  Avoid fixed `/tmp` paths. Follow [tooling rules](CONTRIBUTING.md#tooling-rules)
  for Go, pnpm, code generation and local servers. Verify browser changes
  in a browser. Use research tools for public documentation.

## Chatto

These rules and `chatto-*` skills cover the server, CLI, bundled frontend,
client and public protocols.

- Before planning, implementation, debugging or review, read and follow
  [Means](memory/MEANS.md), the only Chatto memory. Search and read matches.
  Save durable lessons and correct errors when edits are allowed.
- Start decisions at the [ADR](docs/adr/INDEX.md) and [FDR](docs/fdr/INDEX.md)
  indexes. Update ADRs for architecture, FDRs for behavior and the
  [glossary](docs/GLOSSARY.md) for terms.
- Before adding or moving client or frontend code use `chatto-client-placement`.
  Put behavior needed by bots or other frontends in `@chatto/client`.
  The client must never depend on the frontend.
- For server runtime, route, effect, aggregate, subject or state key changes
  use `chatto-architecture-inventory`.
- Update [operator docs](apps/docs-website/AGENTS.md) only when readers
  must learn or do something different.
  Respect human-authored pages. Document required API migrations and refresh generated references.
- Use `chatto-whatto-review` for described behavior changes or failed stamps.
  Compare page and record before stamping.
- Use `chatto-code-review` for every review, including self-review.
  For releases and hotfixes follow `chatto-release-checklist`. Never set `stable` manually.

### Chatto Replica Lag And Mixed-Version Rollouts

Check eventual consistency and mixed server versions silently. Raise a concern
only when a realistic code path leads to severe harm such as unauthorized
access, permanent data loss, corruption or prolonged outage. Explain why
catch-up, retry or rollout completion cannot prevent it. Omit routine warnings
and extra coordination for brief stale reads or temporary feature differences.

### Compatibility

- For every Chatto `.proto` change, including internal events, follow the
  [schema design review](proto/AGENTS.md#schema-design-review) before code
  generation and again during self-review.
- Protect existing data and supported upgrades. Follow ADR-045 and
  [protocol rules](proto/AGENTS.md) for public and stored contracts.
- For server version thresholds follow the
  [connection policy](.agents/skills/chatto-api-compatibility/SKILL.md#server-version-thresholds)
  before changing values.

## Delivery

- For user-visible changes follow [Sweet Release](CONTRIBUTING.md#release-notes)
  in each affected unit. Check pending notes first.
- Use Conventional Commits for commits and PR titles. Reserve `!` for breaking changes.
  Open ready-for-review PRs unless asked for drafts. For Chatto use `chatto-pr-checklist`.
- Summarize what changed, why and verification in bullets. Link relevant
  records and issues. Use closing keywords for resolved issues.
- Link issues and PRs in chat. Use full URLs in milestone descriptions.
