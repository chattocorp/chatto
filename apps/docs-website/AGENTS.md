# Instructions for Agents Working in `apps/docs-website/`

Write for self-hosting operators. Keep API guides in Developers. Member
walkthroughs belong in app help or the feature record. Keep the existing
phone installation guide. The repository and images are public. Omit
instructions for private repository or registry access.
Keep internal history and maintainer instructions out of published pages.

## Human-Authored Pages

The landing page (`src/content/docs/index.mdx`), Introduction
(`getting-started/introduction.mdx`), Quick Start
(`getting-started/quick-start.mdx`), and release pages through 0.5.0 are
human-authored. Agents can suggest changes. Edit these pages only when the user
explicitly requests edits to them. Report a required correction instead of
changing a protected page as part of a routine feature update.

Release pages and links come from the root Sweet Release changelog.
Put highlights and required upgrade actions in the package notes.

## Navigation

Reuse an existing guide for the same task. List guides in `astro.config.mjs`.
Generated API pages use the automatic reference group. Preserve incoming
links and fragments when moving pages, especially from protected pages.

## Reader-facing changes

- Update `guides/integrations/api-compatibility.mdx` only when the general
  compatibility policy or the steps to check support or upgrade change.
  Update the API overview generator in `tools/split-connectrpc-docs.mjs`
  when its summary changes.
- Document optional features and their discovery IDs in the API reference
  or the relevant task guide. A feature missing on older servers does not
  need its own section in the compatibility guide. Put required migration
  steps in release notes. Link to a version-specific guide for long migrations.
- New or changed environment variables/TOML options: update
  `src/content/docs/reference/environment-variables.mdx`.
- Update guides and references affected by changed defaults or deployment.
- Generate realtime docs from the public `RealtimeEvent` union and dedicated
  payloads. Keep private storage details out. Update guides only when API
  users need to act differently.
- Do not add instructions to upgrade all replicas for a routine feature.
  Operators already keep replicas on a consistent version. Add rollout
  instructions only when an upgrade needs a special order, downtime, an
  irreversible migration, or another action beyond a normal deployment.

## Style

Lead with the action. Use second person, present tense and short examples.
Prefer built-in Starlight components for steps, callouts, tabs and links.
Use base text size except for metadata and labels.

## Terminology

- Use "server" or "Chatto server" for a deployment.
- Use "server process" or "replica" for one running binary behind a load
  balancer.
- Keep literal config names containing `instance` unchanged.
- Use "calls" or "voice and video calls", not "voice calls" alone.
- Do not recommend MinIO. Prefer Cloudflare R2, Wasabi, Backblaze B2, or AWS S3
  in examples.
- Use `example.com` placeholder domains and `<generate-me>` for secrets.

## Diagrams

- Put SVG architecture diagrams in `src/assets/`. Import them with `?raw` for
  animation.
- Support light and dark mode in SVG styles.
- Use muted service-box colors. Keep connection and dot styles consistent with
  existing diagrams.
- Use smooth `animateMotion` easing for moving dots. Do not use linear motion.
