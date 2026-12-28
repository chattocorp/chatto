# Room Finder

A standalone TypeScript app that uses Chatto for sign-in and live room data.
It has its own pages and uses only public `@chatto/client` imports. The
example uses the workspace package until a release includes `createBrowserAuth`.
Run it from this checkout. To copy it later, replace `workspace:*` with a
published version that includes the browser controller.

## Run locally

From the repository root, start [Chatto](../../CONTRIBUTING.md) and complete
its initial setup. Use the full stack for email registration or Authling.

```sh
mise dev-full
```

In another terminal, run the app.

```sh
mise x -- pnpm --filter @chatto/example-web-app dev
```

Open the exact address Vite prints. The default is `http://127.0.0.1:4173`
outside Geordi. The app uses the workspace Chatto URL from mise. To use
another server, set `CHATTO_URL` before starting Vite. For a Geordi Chatto
task, use its exact `http://localhost:<port>` address as `CHATTO_URL`.

Choose **Sign in**, a provider such as Authling if configured, or **Create
account** if the server allows direct registration. Chatto can still show
login, account confirmation and consent pages in the popup. The server
controls admission and invitations. Cancelling leaves the main page open.

## How it works

- [config.ts](config.ts) derives both the browser settings and the public
  OAuth client metadata from one app origin. [vite.config.ts](vite.config.ts)
  serves `/client.json` in development and writes it during the build.
- [callback.ts](callback.ts) runs in a separate popup page. It handles launch
  and callback delivery without starting another client.
- [main.ts](main.ts) opens the popup directly from a click, restores the
  session on reload and follows the current verified server. A reactive
  effect lists channels and filters them locally. DMs and private
  conversations are excluded. Sign-out clears the directory.

To check the live update, create a visible room in Chatto while the example
is open. The room should appear without a reload. Search for its name, reload
to check session restoration, then sign out and reload again.

## Deploy

Use two distinct origins without paths. Both settings are public. Never put
secrets in them.

| App origin   | Chatto server                                                                                                                   |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------- |
| Local HTTP   | Use a loopback Chatto server that can reach the app directly. Container loopback usually points to the container itself.        |
| Public HTTPS | Use an HTTPS endpoint reachable from Chatto. For a remote server and a local app, use a public HTTPS tunnel to the built files. |

```sh
APP_ORIGIN=https://rooms.example.org CHATTO_URL=https://chat.example.org mise x -- pnpm --filter @chatto/example-web-app build
```

For a tunnel, use its public HTTPS origin as `APP_ORIGIN` for both build
and preview. Forward the tunnel to the local address Vite prints.

```sh
APP_ORIGIN=https://rooms.example.org CHATTO_URL=https://chat.example.org mise x -- pnpm --filter @chatto/example-web-app preview
```

Serve `examples/web-app/dist/` at the root of the configured app origin.
Serve `/client.json` directly as JSON and `/callback.html` as its own page.
Disable query logging on the callback route. Rebuild when either origin changes.

The app host, Chatto and any selected provider receive the browser's IP
address. Chatto fetches the metadata from the app host. The callback receives
an authorization result. The opening page exchanges it with Chatto.
Device storage keeps bearer credentials in local storage, readable by scripts
on this origin. Use a dedicated origin, trust every script on it and run one
device-storage client per page. Signing out of this app does not sign the
user out of their identity provider.
