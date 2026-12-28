# Instructions for Agents Working in `apps/whatto-chatto/`

Explain how Chatto works for new contributors, integrators and operators.
Keep operator tasks in `apps/docs-website/`.

## Content

- Edit the overview in `src/lib/tour.ts`. Deep dives live in
  `src/content/deep-dives/`. Their filenames determine order and URL.
  Use title, summary and icon frontmatter, level-two headings and a final
  `Read the code` section. Use plain record IDs and `repo:` links.
- Check relevant records and source before editing. Use `chatto-whatto-review`
  for content checks and stamps. Only stamp pages you have checked. Keep
  link and supersession checks enabled. Record and glossary pages use the
  originals in `docs/`. Indexes supply titles, status and dates.

## Design-system tour

- Use real `$chatto` components without session, client store or route
  dependencies. Load them and `src/frame.css` only in the tour iframe
  routes under `/design-system/frame/`.
- Base `src/lib/design/tour.ts` on `apps/frontend/DESIGN_SYSTEM.md`. Match
  theme attributes in `src/lib/design/settings.svelte.ts` to the frontend's
  `src/app.html`.

## Code

- Modules in `src/lib/server/` run only at build time. They read the Markdown
  files with `import.meta.glob`. A component can import their types, but not
  their values.
- `src/lib/server/markdown.ts` converts links between repository files to site
  links or GitHub links. Raw HTML in Markdown stays disabled, because the
  pages show the rendered text with `{@html}`.
- Colours are the variables in `src/app.css`. They follow the colour scheme
  of the system. Check a visual change in the light scheme and the dark scheme.
- Chips and badges use tinted fills, not outlines.

## Link preview image

- `src/lib/shell/Meta.svelte` writes the title, the description, and the Open
  Graph tags of each page. Each page of the site uses it. The address in the
  tags comes from `ORIGIN` in `src/lib/site.ts`.
- All pages use one preview image, `static/og.png` (1200 by 630 pixels). Its
  source is the page `src/routes/og-image/+page.svelte`, which has fixed
  colours.
- To change the image, change that page, then run `pnpm build` and
  `pnpm og:render`. The script takes a picture of the built page with the
  Chromium of Playwright. Commit the new `static/og.png`.

## Deployment

Changes on main publish automatically. Add new build inputs to both
`Dockerfile.dockerignore` and the paths in `.github/workflows/build-whatto-image.yml`.
Keep `X-Frame-Options` at `SAMEORIGIN` for the tour. Verify the image with
`tools/test-whatto-image.sh <image>`.

## Commands

- `mise dev-whatto-chatto` starts the development server.
- `pnpm og:render` writes `static/og.png` from the built page `/og-image`.
- `pnpm review:stamp <page>` writes the review stamp of `overview`, of a
  chapter slug, or of `all`.
- `pnpm turbo run check test build --filter=whatto-chatto` runs the checks
  that CI runs.
