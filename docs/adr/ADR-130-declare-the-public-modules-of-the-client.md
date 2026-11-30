# ADR-130: Declare the Public Modules of `@chatto/client`

**Date:** 2026-11-30

## Status

Accepted. Amends [ADR-111](ADR-111-move-client-state-into-chatto-client.md).

## Context

[ADR-111](ADR-111-move-client-state-into-chatto-client.md) exported each
module of `@chatto/client` as `@chatto/client/<path>` through one wildcard
export. At that time, the package was not published, and the ADR stated that
its module paths were not a stable public API.

Each Chatto release now publishes the package to npm. The release build makes
the published exports from the exports of the workspace manifest. Thus, npm
consumers could import each of the 137 compiled modules, including the client
runtime, recovery, the realtime transport, and session persistence. A change
to one of these internal modules could break an integration, and nothing
showed a maintainer which modules an integration can use.

Code outside the package imports approximately 100 of the modules. The
bundled frontend imports 96 of them in approximately 1,000 import statements.
The examples, ChattoBot, and the experimental second frontend import others.
The package README and the release notes name some module paths, for example
`@chatto/client/auth/oauth`. The frontend specs mock client modules by their
paths.

## Decision

The `exports` map in `packages/chatto-client/package.json` lists each public
module. It has no wildcard export. A module without a line in the map is
private to the package.

- The same map applies to the workspace and to npm. The release build makes
  the published exports from it. The module resolver of each consumer
  enforces the list, so a workspace consumer cannot import a module that an
  npm consumer cannot import.
- The test helpers in `./testing/` are the one exception. The release does
  not contain them, so the release build removes their exports. They are
  available in the workspace only.
- The first list contains the modules that code or documentation outside the
  package used on the date of this decision. The other 34 modules became
  private.
- To make a module public, add its line to the map. Do this when code
  outside the package needs the module.
- To make a module private, remove its line. This is a breaking change for
  npm consumers, and it needs a release note.
- The root entry, `./svelte`, `./reactivity`, `./types`, and `./types/admin`
  are the primary API. The other module paths are public, but they can change
  before 1.0.

We rejected two alternatives:

- **A small number of entry modules that export everything.** The frontend
  would change approximately 1,000 imports, and its specs could no longer
  mock one client module.
- **A wildcard export with exclusions**, for example an `internal/` directory
  with a `null` target. A new module would be public before a maintainer
  decides that it must be.

## Consequences

- Private modules can change without a compatibility review of their import
  paths.
- A new client module that a consumer imports needs a line in the map.
  Without it, the resolver reports that the package does not export the path.
- An npm consumer that imported a private module must use a public module.
- The package test installs the release tarball, imports each public module,
  and makes sure that Node rejects each other compiled module.
