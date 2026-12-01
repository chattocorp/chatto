# Instructions for Agents Working in `apps/whatto-chatto/`

Whatto Chatto is the public website that explains how Chatto works and why.
It is a static SvelteKit site with Tailwind 4 and Iconify icons.

## Audience

- Write for a person who wants to understand Chatto: a new contributor, an
  integrator, or an interested operator. Do not assume that the reader knows
  NATS, event sourcing, or the Chatto source code.
- Tasks of operators belong in `apps/docs-website/`, not here.

## Content

- The overview page gives the short version first and the detail after it.
  Its text is in `src/lib/tour.ts`.
- Each statement of the overview names the records that support it. The build
  and the tests fail when the overview names a record that does not exist or
  that is superseded. Correct the text or the reference. Do not remove the
  check.
- Each deep-dive chapter is one Markdown file in `src/content/deep-dives/`.
  The file name gives the position and the address of the chapter. The
  frontmatter has `title`, `summary`, and `icon`. The body uses only `##`
  headings, and its last section is `## Read the code`.
- A chapter names a record as plain text, such as `ADR-034`. The site makes
  the link. A chapter links to a repository file with the `repo:` scheme and
  the path from the repository root. The build fails when a chapter names a
  superseded record. `tools/whatto-chatto-links.test.mjs` fails when a `repo:`
  path does not exist. It runs for each pull request.
- `src/content/review-lock.json` holds a review stamp for the overview and for
  each chapter: the hash of each record that the page names. A test fails when
  a record changes or when the page names a different set of records. Then
  compare the page with the record, correct the page, and run
  `pnpm review:stamp <page>`. Do not stamp a page that you did not read. See
  the `chatto-whatto-review` skill.
- Before you write or change an explanation, read the records that it names
  and the related code. `docs/architecture/INDEX.md` is the system map.
- The record pages and the glossary page show `docs/adr/`, `docs/fdr/`, and
  `docs/GLOSSARY.md`. Do not copy their text into this app. To change a record
  or a term, change the file in `docs/`.
- The `INDEX.md` files are the authority for the title, the status, and the
  date of a record.

## Design-system tour

- The tour at `/design-system` shows real components of the Chatto web app.
  A demo in `src/lib/design/demos/` imports them through the `$chatto` alias,
  which is `apps/frontend/src/lib`. Do not copy a component or its styles into
  this app.
- Each demo is a page below `/design-system/frame/`, shown in an iframe. Only
  these pages load `src/frame.css`, which imports the stylesheet of the web
  app. The iframe keeps those styles apart from the styles of this site. Do
  not import `frame.css` or a web app component in a page of the site itself.
- Select components that need only Svelte and the web app's own `$lib`
  modules. A component that needs a session, a store of `@chatto/client`, or
  a route does not belong in the tour.
- The text of the tour is in `src/lib/design/tour.ts`. Its rules come from
  `apps/frontend/DESIGN_SYSTEM.md`, which is the authority. Read the section
  of the guide before you write or change a rule.
- The controls of the tour set the same root attributes as the web app:
  `data-theme`, `data-accent`, `data-light-tone`, `data-dark-tone`, and
  `--depth-level`. Keep `src/lib/design/settings.svelte.ts` in agreement with
  `apps/frontend/src/app.html`.
- The tour is a selection. Storybook is the catalogue of all components.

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

- The site is at `https://whatto.chatto.run`. It has one channel: each push
  to `main` that changes an input of the site publishes a new image, and the
  production cluster deploys the newest image.
- `Dockerfile` builds the site and puts it in an nginx image.
  `.github/workflows/build-whatto-image.yml` publishes
  `ghcr.io/chattocorp/whatto-chatto` with a tag of the form
  `main-<time>-<commit>`. The manifests for the cluster are in the
  `chattocorp/clusters` repository.
- `Dockerfile.dockerignore` is an allowlist. When the build needs a new
  directory of the repository, add it there and to the `paths` of the
  workflow.
- `nginx.conf` sets the cache rules and the security headers. The
  design-system tour shows pages of the site in frames, so `X-Frame-Options`
  must stay `SAMEORIGIN`.
- `tools/test-whatto-image.sh <image>` starts an image and checks the
  responses of the web server. The workflow runs it for a pull request that
  changes the image build.

## Commands

- `mise dev-whatto-chatto` starts the development server.
- `pnpm og:render` writes `static/og.png` from the built page `/og-image`.
- `pnpm review:stamp <page>` writes the review stamp of `overview`, of a
  chapter slug, or of `all`.
- `pnpm turbo run check test build --filter=whatto-chatto` runs the checks
  that CI runs.
