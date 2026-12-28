# Instructions for Agents Working in `proto/`

## Schema Design Review

Review the source schema before you generate code or implement consumers.
Repeat the review on the final diff against the target branch. Include
internal events, stored records and transient messages as well as public APIs.

1. **Identify the contract.** Who writes and reads the message? Where does
   it persist, who can see it, and how long must readers support it? Follow
   [ADR-045](../docs/adr/ADR-045-public-api-stability-tiers.md) and
   [core package ownership](chatto/core/AGENTS.md#package-ownership).
2. **Model values as units.** Search related schemas for the same concept.
   Group fields that travel together and share an invariant in a named
   message. For example, use `EncryptedData` for ciphertext and its nonce
   and `WrappedContentKey` for the KMS result and key reference. Reuse a type
   only when meaning, visibility and lifecycle agree. Keep unrelated storage
   and API contracts independent.
3. **Check valid states.** Walk through a real example of each operation or
   event transition. List which fields must be present, absent or mutually
   exclusive. Use enums for closed sets and define how readers handle zero
   and unknown values. Use `oneof` for exclusive payloads. Document and
   validate invariants that the schema cannot express.
4. **Check evolution.** Compare field numbers, types, names, presence and
   enum values with the target branch and supported stored schemas. Apply
   the [compatibility rules](#compatibility) for wire, generated-source and
   storage compatibility. Keep public, private and stored payloads separate.
   Remove superseded fields and
   fallback code from the same unmerged change. Handle local development
   data separately and flag any risk before a reset or migration.
5. **Verify the contract.** Read the final message definitions together
   without the generated diff. Check that names, units and comments explain
   their use. Fix design issues before handoff. Regenerate bindings, run Buf
   lint and the applicable compatibility checks, and test the actual readers
   and writers, including replay for stored events.

## Public API Protos

Follow the local package instructions and `chatto-api-rules` for public APIs.
Use `chatto-api-compatibility` when reviewing API changes. Check canonical
resources, RPC semantics, update masks and consistent access and absence
rules across clients. Check public comments, generated bindings and references.

- `chatto.realtime.v1.RealtimeEvent.event` is the public realtime catalogue.
  Every member uses a dedicated payload from
  `chatto/realtime/v1/events.proto`. Do not import core EVT or private pubsub
  payload messages into the public union. A client-facing `PubSubEvent` variant
  can reference the public payload in the other direction.
- Write comments for API users, not Chatto maintainers.
- Add useful comments to each public service, RPC, message, enum, enum value,
  and important field.
- Explain what a call reads or changes, required IDs, pagination or cursor
  rules, required authorization, and important response behavior.
- For APIs that require periodic refresh or expire automatically, document the
  refresh interval, expiry duration, who owns the timer, and how clients stop
  or clear the state. Include these rules in the public API reference;
  internal docs and frontend constants are not sufficient.
- Keep field comments short for generated tables. Put longer behavior notes on
  messages or RPCs.
- Do not put maintainer workflow text, such as "run codegen", in comments that
  appear in public documentation.

## Compatibility

- Compare with the target branch. Remove fields introduced and removed in
  the same unmerged change without reservations. The following compatibility
  rules apply to existing contracts.
- Follow [`chatto/core/AGENTS.md`](chatto/core/AGENTS.md) for internal package
  ownership and storage compatibility. Put new durable `Event` payloads in the
  applicable `chatto/core/evt/v1/*_events.proto` file. Put client-facing
  pubsub payloads in `chatto/realtime/v1/events.proto` and reference them from
  the restricted `PubSubEvent` union. Keep private pubsub control payloads in
  `chatto/core/pubsub/v1/event.proto`.
- Protobuf file placement affects generated source and descriptor names. Do not
  move a stored symbol only to reorganize it. A transient symbol that is in the
  wrong package can move as an approved source-breaking change. Do not keep a
  dead alias only for generated-source compatibility. Do not create a general
  `deprecated.proto` file.
- The public auth, discovery, integration, admin, and realtime `v1` packages
  are experimental while Chatto is pre-1.0. Prefer compatibility. A breaking
  change requires explicit user approval, a design benefit, a compatibility
  plan, generated-client and documentation updates, release-note guidance, and
  the `api-breaking-change` PR label. Apply [ADR-045](../docs/adr/ADR-045-public-api-stability-tiers.md)
  to client compatibility. For server version changes, follow the
  [threshold policy](../.agents/skills/chatto-api-compatibility/SKILL.md#server-version-thresholds).
- Except for projection snapshots described below, do not renumber fields that
  can be persisted or consumed by clients.
- Except for projection snapshots, do not change a field type at an existing
  tag. Add a new tag instead.
- When removing a public field present on the target branch, reserve its old tag and name.
- Except for projection-owned snapshot payloads, do not remove fields from
  persisted messages. Reserving the old tag and name preserves wire safety but
  does not satisfy Chatto's source-compatibility or storage-contract policy.
- Projection-owned payload messages in
  `chatto/core/projection/v1/projection_snapshots.proto` are disposable,
  contract-scoped caches. Their fields may be removed, renumbered, or retyped
  because the reachable-schema fingerprint automatically selects a new
  contract namespace. The file is intentionally exempt from the general
  storage compatibility check. Keep only each projection's current snapshot
  schema, and bump the manual semantics token when restore equivalence changes
  without a protobuf schema change.
- Renames are wire-safe but code-breaking; update generated consumers in the
  same change.
- Persisted protobufs in `EVT`, `NOTIFICATIONS`, `RUNTIME_STATE`,
  `ENCRYPTION_KEYS`, and object metadata need additive evolution plus
  repair/migration code when existing data changes shape. Volatile protobuf
  values in `MEMORY_CACHE` must remain readable after an upgrade.
- Public cursor fields are confidential, integrity-protected tokens. Never
  serialize raw or reversibly encoded NATS/JetStream stream identities,
  subjects, sequences, revisions, or consumer positions into them. Explicit,
  owner-only broker diagnostics and event-log inspection messages may expose
  clearly named operational details; do not reuse those shapes as client or
  integration contracts.

## Presence And API Shape

- For resource actions follow the [availability rules](../.agents/skills/chatto-api-rules/availability.md).
  Commands must recheck policy and authorization. Unknown states never grant access.
- Design for all clients. Use List, Get, BatchGet, Create, Update and Delete
  where applicable. Use domain verbs for distinct semantics. Prefer bounded
  batch hydration. Reserve includes maps for measured hot paths.
- Return canonical resources when cost and visibility permit. Document why
  narrower shapes differ. Use request messages containing only accepted fields.
- Use optional scalars for meaningful absence and message presence for missing
  resources. Avoid parallel presence flags. Use explicit fields for a closed
  set of capabilities and keyed rows for extensible sets.
- When a response contains at most one result and each case carries the same
  payload, prefer one result field with an enum that identifies how to
  interpret it. Use a `oneof` when the cases need different payloads. Use
  separate fields when both values can be meaningful in the same response.
- When one operation targets the same resource by multiple equivalent
  identifiers, use a request `oneof`; do not use parallel optional/string
  identifier fields. Split into separate RPCs only when authorization,
  visibility, absence semantics, response shape, or performance behavior differ.
- Use patch semantics with an update mask for resource Update RPCs. Name
  full replacement operations Replace.
- Keep authorization, visibility, and absence boundaries consistent across
  related APIs. A `List*` result should not reveal resource state that the
  matching `Get*` or `BatchGet*` contract then refuses to hydrate, unless that
  redacted/indicator state is explicitly modeled.
- Singular `Get*` methods return `NOT_FOUND` when absence is the error result.
  `BatchGet*` and list methods may omit missing or inaccessible resources, but
  document that behavior on the RPC.
- Keep client adapters in `packages/chatto-client/src/api`.

## Code Generation

- Run `mise codegen-proto` for public and internal `.proto` changes.
  Follow the [tooling rules](../CONTRIBUTING.md#tooling-rules) for exclusive access.
- Commit all generated Go/TypeScript bindings and docs-website ConnectRPC
  reference outputs.
- `mise codegen-proto` does not remove stale generated Go files. When a symbol
  moves to another protobuf source file, remove obsolete Go output files and
  verify that the generated packages compile.
- New public services also need generated docs grouping in
  `tools/split-connectrpc-docs.mjs`; the splitter fails codegen when a service
  is not assigned to a reference page.
- New generated reference pages need docs sidebar entries in
  `apps/docs-website/astro.config.mjs`.
