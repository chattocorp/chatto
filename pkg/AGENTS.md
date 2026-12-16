# Shared Go modules

Apply these rules and the module's local instructions. Read the
[Chatto](../cli/AGENTS.md) or [Authling](../authling/AGENTS.md) instructions
when changing that product's integration.

- Keep each module independently versioned and buildable. Its pre-1.0 API
  can change. Check callers before changing exported behavior.
- Keep source, tests, documentation and license metadata under Apache-2.0.
- Never import either application. Applications own their schemas, policy,
  storage names, configuration and composition. Use independent test fixtures.

## Verification

From the repository root, run `mise lint-<module>`, `mise test-<module>`
and `mise license-check`. For changes to shared behavior or exported APIs,
also run `mise test-cli` and `(cd authling && mise test)` for the products
that consume the module. Check module dependencies outside the workspace
when a local override could hide a missing dependency.
