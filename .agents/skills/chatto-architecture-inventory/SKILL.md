---
name: chatto-architecture-inventory
description: Maintain the Chatto runtime inventory in docs/architecture/ when runtime structures change, or audit it when requested.
---

# Chatto Architecture Inventory

Read [the inventory index](../../../docs/architecture/INDEX.md). It defines
the categories and documentation boundaries. Read only the categories relevant
to the task. Run a complete audit only when requested.

Update affected inventory files by default. For a review, audit, or request
for proposals, report findings without edits unless the user also requests
fixes. Report code defects separately; inventory work does not authorize
implementation changes.

## Source Checks

Paths below are relative to the repository root.

| Category | Check against |
| --- | --- |
| Runtime components | Core construction, runtime units, service and worker constructors; record ownership and lifecycle. |
| Projections | Projector registration, `Subjects()`, `projection_subjects_test.go`, and snapshot code; distinguish registered projectors from nested read models. |
| NATS resources | Stream, KV, and Object Store creation calls; record retention, storage, backup status, and owner. |
| Subjects and events | Subject helpers, persisted protobuf variants, and live publishers; check event tokens and aggregate subjects. |
| Runtime state | KV operations and object-key construction; record encoding, TTL, backup status, and security properties. |
| Durable effects | Workers and recovery tests; check durable triggers, retries, restart recovery, duplicate delivery, and multiple replicas. |
| Interfaces | Declared protobuf services, `API.Handlers()`, `API.OperatorHandlers()`, and HTTP mounts; check authentication and listener boundaries. |

## Editing And Verification

- The inventory covers the Chatto server only. Do not add client runtimes,
  browser behavior, or development tools. Follow the inventory rules in the
  index.
- An entry is one row or one line: the name, a source link, and a short
  clause. Do not add paragraphs. The inventory answers "what exists and where
  is it". It does not describe how a component works.
- Before you write a sentence, find its correct home. Feature behavior goes
  into an FDR. A decision and its reason go into an ADR. An invariant, a
  lifecycle rule, or a tuning value goes into a comment on the code that
  keeps it. Public API details go into protobuf comments. The realtime
  protocol is in the protobuf comments and the public realtime guide.
- Link to source code and relevant decisions. Do not copy tables from other
  categories or reproduce the generated per-RPC reference.
- Prefer lists to wide tables. Prettier pads every table cell to the widest
  cell in its column.
- Replace stale facts in place. Keep compatibility details only while they
  affect current behavior or stored data.
- Distinguish unavailable operational data from a healthy zero value.
- Keep retired resources out of the current resource inventory.
- Update the index when categories change. Keep `docs/ARCHITECTURE.md` as a
  short link to the inventory.
- A list between `<!-- inventory:NAME -->` markers is checked against the
  code by a `TestInventory…` Go test. The index lists the checked lists. After
  you change a checked list or its code source, run the test of the package
  that owns the source, for example
  `mise x -- go test ./internal/evtstream -run TestInventory -timeout 60s`
  from `cli/`. To check a new list, add markers and a test that calls
  `inventorydoc.Check`.
- Verify changed claims against code and check source and document links.
- Report the categories checked and any unresolved findings. Do not describe
  a partial check as a complete audit.
