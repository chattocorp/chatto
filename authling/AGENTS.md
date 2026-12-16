# Instructions for Agents Working in `authling/`

## Product boundary

Keep Authling a standalone, self-hosted OpenID Connect provider. Each operator
chooses trusted issuers. Store only identity, credential, session, signing key
and OIDC state. Use OIDC when it meets the requirement. Check implemented
behavior before documenting it.

- Authling has its own Go module, executable, configuration, HTTP surface,
  lifecycle, data model, documentation, version, changelog, and releases.
- The primary deployment model is a standalone Authling process. Keep future
  process-level embedding possible with dependency-injected composition. Do not
  build or couple to an embedding mode without a specific requirement.
- Authling always uses credentials for its own NATS account. It must never
  share a Chatto application's NATS account, even if both runtimes eventually
  occupy one operating-system process.
- Keep Authling-owned files beneath `authling/` unless a root-level integration
  is strictly necessary for workspace, CI, release, instruction, or shared
  framework purposes. Do not add dependencies on Chatto repository layout that
  would obstruct moving this subtree to its own repository.
- Authling must not import `github.com/chattocorp/chatto/cli/internal/...`,
  Chatto domain packages, Chatto protobuf event envelopes, or Chatto application
  configuration.
- Do not copy Chatto subjects, stream or bucket names, event types, aggregate
  boundaries, runtime-state keys, or diagnostic identities into Authling.
- Use [shared modules](../pkg/AGENTS.md) for reusable mechanics. Keep
  Authling policy, configuration and data formats here. Keep this module
  buildable and testable with GOWORK=off.

## Documentation

Use the [Authling index](docs/README.md), its glossary, ADRs, FDRs and
runtime inventory. Keep TODO.md current. Only shared decisions belong in
root docs. Put product skills in `../.agents/skills/authling-<name>/SKILL.md`
with matching names and scope. Do not substitute similarly named Chatto skills.

## Security

- Treat Authling as security-critical infrastructure. Authentication,
  authorization, consent, redirect handling, issuer metadata, signing keys,
  tokens, recovery, and account linking need explicit threat analysis and
  adversarial tests.
- Never log raw email addresses, login identifiers, provider subjects, tokens,
  authorization codes, passwords, recovery material, signing keys, raw IP
  addresses, or full query strings.
- Persist durable identity facts as events and short-lived credentials or
  workflow state as runtime state, once those stores exist. Do not infer
  Authling's exact subjects or resources from Chatto.
- Use least privilege by default. Fail closed when identity, key, issuer, or
  authorization state is unavailable.
- Read and write runtime state only through the bound handles from
  `storage.OpenStores`. Their `Get` reads through the stream leader. Use
  `UpdateWithTTL` and `DeleteAt` for revision-checked writes; do not publish
  raw `$KV` messages. Classify an OCC conflict with
  `jetstreamutil.IsSequenceConflict`: a replicated stream reports a conflict
  with a write in progress with a code that matches `jetstream.ErrKeyExists`
  only for `Create`. On a replicated stream, a `Create` that replaces a
  removal marker reports a conflict with a code that does not match
  `jetstream.ErrKeyExists`.
- Follow the repository-wide storage rules in
  [ADR-114](../docs/adr/ADR-114-jetstream-storage-conventions.md). Authling
  applies them as follows:
  - `internal/storage` declares the resource names and configurations.
  - Key prefixes use kebab-case. Build keys from secret or personal input
    with `storage.DigestKey`, which uses an unpadded base64url HMAC.
  - Use `storage.IncrementCounter` and `storage.ReadCounter` for rate-limit
    counters.
  - Known exceptions: runtime records and key-vault records are JSON. These
    shapes are persisted contracts.
  - Known gaps: no test pins the resource configurations, and Authling has
    no operator diagnostics for its durable consumer.

## Identity Events And Recovery

- Treat `authling.core.v1.Event` and every reachable event payload as a
  persisted storage contract. Existing fields and oneof tags must never be
  removed, renumbered, reused, or incompatibly retyped. New event variants
  require historical-replay and mixed-version rollout reasoning.
- Durable, PII-free identity and security facts belong in `AUTHLING_EVT`.
  Expiring OTP digests, recovery bearers, attempt counters, delivery limits,
  and other workflow coordination belong in `AUTHLING_RUNTIME_STATE`, not
  permanent event history. Encrypt workflow records; rate-limit counters
  hold only counts and are not encrypted.
- Never put raw email addresses, login identifiers, provider subjects, IP
  addresses, user agents, OTPs, recovery bearers, reset links, or equivalent
  sensitive material in event envelopes, event payloads, subjects, runtime
  keys, URLs, or logs. Correlate related durable facts with opaque identifiers.
- When auditability requires an event before an external effect, commit the
  event before creating the dependent workflow or performing that effect.
  State precisely what the event proves, such as request acceptance rather
  than successful email delivery.
- Commands that append to an existing aggregate must use subject-level OCC.
  After a conflict, wait for and re-read the authoritative projection, then
  decide from the command's semantic preconditions. An audit-only event may
  advance an aggregate tail without changing its credential or identity state.
- A command whose semantic precondition can be advanced by events on multiple
  subjects must capture and wait for every relevant projection boundary before
  evaluating that precondition. If an atomic cross-subject batch materializes
  in stages, the command must also reject the interval while dependent state is
  staged but not yet active. Add an adversarial interleaving test that proves
  the command cannot commit history that fails ordered live projection or cold
  replay.
- Projectors must validate and deterministically replay every historical event.
  An audit-only event may intentionally leave the materialized account model
  unchanged, but it must not be silently ignored or weaken replay validation.
- Account recovery and identity mutations must explicitly define their effect
  on stable account IDs and OIDC `sub` values, verified identifiers, Authling
  browser sessions, issued OIDC tokens, and relying-party sessions.
- Enumeration resistance covers the complete observable flow, including HTTP
  status, browser copy, delivery behavior, storage failures, and timing where
  practical. Do not preserve attacker-controlled failures permanently merely
  to make them auditable; use bounded operational or runtime state instead.

## Releases And Compatibility

- Authling's Sweet manifest is `.sweet.yml`, its version target is
  `version.go`, its changelog is `CHANGELOG.md`, and its tags use
  `authling/v<version>`. The slash follows Go's nested-module tag convention.
- When CI tags an Authling version, the same CI run starts its container image
  workflow. GitHub release notes and image publication are separate jobs; check
  both before announcing a release.
- Authling releases are independent from Chatto releases. An Authling-only
  commit must not require a Chatto release.
- Treat persisted identity data, signing-key references, issuer identifiers,
  OIDC subjects, and published protocol behavior as compatibility-sensitive.
  Add migration and mixed-version reasoning before changing them.

## Tooling and verification

Run mise tasks here. Keep tasks in this module. Use `mise codegen` after
protobuf or templ edits and commit generated files. Use `mise lint` and
`mise test` to check both standalone and workspace builds. Use `mise test-e2e`
for browser flows and `mise build` for the workspace build.

Use Tailwind component classes in `web/src/app.css` for repeatable patterns.
Keep layout in templ. Cover pointer, hover, focus-visible, disabled and
light and dark states.

Run the lowest test layer that can find the failure. Add integration and
protocol tests when behavior crosses HTTP, OIDC, NATS, JetStream, cryptographic,
or process-lifecycle boundaries. Browser end-to-end tests use a dedicated
Authling process, Mailpit process, port range, and temporary data directory for
each test. Do not use development state or share a process between tests.
Persisted-event and recovery changes require relevant malformed-event,
historical replay or restart, OCC conflict, enumeration-resistance, and
PII/recovery-material leakage tests.
