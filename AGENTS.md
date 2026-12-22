# Instructions for Agents

Follow the `AGENTS.md` files along each affected path. The nearest file
gives the specific rules for its scope. Load only relevant guides.

## Scope

- Chatto owns the server, CLI, bundled frontend, client and public protocols.
- [Authling](authling/AGENTS.md) is an independent identity provider here
  temporarily. Keep it easy to move. Run its mise tasks from `authling/`.
- [Runling](packages/runling/AGENTS.md) is an independent workflow library,
  CLI and console. Keep both products independent of Chatto and each other.
  Each product owns its records and glossary. Root decisions apply to the
  other products only when they explicitly cover the repository.
- [Shared Go modules](pkg/AGENTS.md) contain application-neutral mechanics.
- Skills with the `chatto-` prefix apply to Chatto. Treat skills in
  `skills-lock.json` as dependencies. Change them upstream and reinstall.

## Working rules

- Make reversible choices within scope. Ask only when a material decision
  needs the user or an action requires permission.
- Before changing behavior or architecture, check the relevant tests and
  decisions. For Chatto, start at the [ADR](docs/adr/INDEX.md) and
  [FDR](docs/fdr/INDEX.md) indexes. Cite decisions that explain a design
  choice or conflict.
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

## Tooling

- Prefer mise tasks. Use `mise x -- ...` for individual tools. Keep scratch
  files in the worktree's ignored `.context/` directory. Avoid fixed paths in `/tmp`.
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
  or the Runling bot. Stop the stack before handoff. Verify browser changes
  in a browser. Use research tools for public documentation.

## Chatto

- Use [Means](memory/MEANS.md) as the only Chatto memory. Before planning,
  implementation, debugging or review, read the collection guide, run
  `mise memory search "term"` and read matches with `mise memory show <id>`.
  Check them against current code and tests. Save durable lessons and
  correct errors when edits are allowed. For read-only work, report corrections. If Means fails,
  search the Markdown files and report pending writes.
- Use `chatto-client-placement` before adding or moving client or frontend code.
  Behavior a bot or another frontend needs belongs in `@chatto/client`.
  The client must never depend on the frontend.
- Use `chatto-code-review` for all Chatto reviews, including self-review.
  Include `chatto-frontend-review` for `apps/frontend/`.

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
- Raise the connection floor only as a last resort, including prereleases.
  First consider a compatible design, existing APIs or deferral. Avoid complex
  workarounds. Document the incompatibility, rejected alternatives, oldest
  working release and required upgrade in the PR. Use that release as the
  floor. See [FDR-031](docs/fdr/FDR-031-client-server-compatibility-discovery.md).
- Test and explain any threshold change, including decreases. Label changes
  to `MINIMUM_SUPPORTED_SERVER_VERSION` with `server-compatibility:full-support`
  and `MINIMUM_CONNECTABLE_SERVER_VERSION` with `server-compatibility:connection-floor`.
  Apply both labels when both change.

### Documentation

- Update FDRs for behavior, ADRs for architectural decisions and the
  [glossary](docs/GLOSSARY.md) for terms. For server runtime, route, effect,
  aggregate, subject or state key changes, use `chatto-architecture-inventory`.
- Update [operator docs](apps/docs-website/AGENTS.md) only when readers must
  learn or do something different. Respect human-authored pages. Document
  required API migrations and keep generated references current.
- Use `chatto-whatto-review` when described behavior changes or a review
  stamp fails. Compare the page with the record before updating the stamp.
- Final release notes cover changes since the previous stable release.
  For Chatto releases and hotfixes use `chatto-release-checklist`. Verify
  automatic stable promotion. Never set `stable` manually.

## Delivery

- For user-visible changes, follow [Sweet Release](CONTRIBUTING.md#writing-change-notes)
  in each affected release unit. Check pending notes first. Update the existing
  note for the feature or run `mise x -- sweet change <package-path>`. Keep
  each paragraph and list item on one line. Preserve required upgrade actions
  and release type. Omit unreleased migrations and leave published notes alone.
- Use Conventional Commits for commits and PR titles. Mark only actual
  breaking changes with `!`. Open ready-for-review
  PRs unless asked for a draft. For Chatto use `chatto-pr-checklist`.
  Summarize what changed, why and verification in bullets. Link relevant
  records and issues. Use closing keywords for resolved issues.
- Link issues and PRs in chat. Use full URLs in milestone descriptions.
