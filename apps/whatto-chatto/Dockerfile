FROM node:24-alpine AS build

WORKDIR /app

RUN corepack enable

COPY package.json pnpm-lock.yaml pnpm-workspace.yaml .npmrc ./
COPY patches patches
COPY apps/whatto-chatto/package.json apps/whatto-chatto/package.json
COPY apps/frontend/package.json apps/frontend/package.json
COPY packages/api-types/package.json packages/api-types/package.json
COPY packages/chatto-client/package.json packages/chatto-client/package.json
COPY packages/translatto/package.json packages/translatto/package.json
# The design-system tour compiles components and styles of the web app. Those
# files load their packages from the web app, so its dependencies are
# necessary too. The install scripts of the packages are not: the build
# prepares SvelteKit itself.
RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile --ignore-scripts \
      --filter whatto-chatto... --filter chatto-frontend...

# The Dockerfile allowlist selects the sources: the app, the records and the
# glossary in `docs/`, and the web app source for the design-system tour.
COPY . .
# Use the filtered install above. pnpm can start a full install before a script.
RUN cd apps/frontend && npx svelte-kit sync && cd ../whatto-chatto && npm run build

FROM nginxinc/nginx-unprivileged:1.29-alpine

COPY apps/whatto-chatto/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/apps/whatto-chatto/build /usr/share/nginx/html
COPY LICENSES/Apache-2.0.txt /usr/share/doc/whatto-chatto/LICENSE
COPY NOTICE /usr/share/doc/whatto-chatto/NOTICE

EXPOSE 8080
