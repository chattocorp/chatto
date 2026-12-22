# Docker Assets

This directory contains Docker build assets used by CI and release automation.

## Files

- `Dockerfile.goreleaser` builds the backend release image that GoReleaser
  publishes as `ghcr.io/chattocorp/chatto`. The release image uses
  `/config/chatto.toml` as its default config path and `/data` as the embedded
  NATS data directory. It defaults the runtime user to `1000:1000` and supports
  `PUID`/`PGID` environment variables for matching host volume ownership.
- `docker-entrypoint.sh` is copied into the backend release image. It applies
  the runtime user/group and drops privileges before starting the `chatto`
  binary. It does not recursively change ownership of mounted operator
  directories.
- `nats-wrapper.sh` makes the bundled NATS CLI use Chatto's runtime NATS
  environment without writing a CLI context. Explicit `NATS_URL` or
  `NATS_CONTEXT` settings leave connection configuration under operator control.
- `nats-wrapper_test.sh` verifies the wrapper's derived connection settings and
  explicit operator overrides.
- `Dockerfile.frontend.prebuilt` packages the already-built frontend static
  files into the release-only `ghcr.io/chattocorp/chatto-client` image.
- `*.dockerignore` files are scoped to individual root-context Dockerfiles.
  Keep them next to the Dockerfile they apply to instead of recreating a broad
  root `.dockerignore`.

Copyable deployment examples still live under `examples/`, for example
`examples/dockercompose/`.

## Standalone frontend OAuth identity

Set `CHATTO_FRONTEND_ORIGIN=https://app.chatto.run` on the `chatto-client`
container to enable remote Chatto sign-in. Use the public HTTPS origin, with
an optional port. DNS hostnames are supported; IPv6 literals are not.
Do not include credentials, a path, a query, or a fragment. A trailing slash
is accepted. Startup converts the hostname to lowercase and removes port 443.

The entrypoint writes `/var/run/chatto-frontend/oauth/frontend-client-metadata.json`
before it starts Nginx, and Nginx serves it at
`/oauth/frontend-client-metadata.json`. The file identifies the frontend and
registers its `/servers/callback?mode=popup` callback. It contains no secrets.
Remote Chatto servers must be able to fetch this public HTTPS URL.

An invalid value stops startup. An unset or empty value removes the generated
metadata file and leaves static serving enabled; the metadata URL returns 404.
Use a different origin for each deployment. No image rebuild is needed.

## Standalone frontend preconfigured servers

Set these variables on the `chatto-client` container to give each user a list
of Chatto servers:

| Variable                         | Default | Use                                                                        |
| -------------------------------- | ------- | -------------------------------------------------------------------------- |
| `CHATTO_FRONTEND_SERVERS`        | Empty   | Comma-separated HTTPS origins that the frontend adds to the user's servers |
| `CHATTO_FRONTEND_SERVERS_LOCKED` | `false` | `true`: users cannot add servers and cannot remove the servers in the list |

For example:

```sh
docker run \
  -e CHATTO_FRONTEND_ORIGIN=https://chat.example.com \
  -e CHATTO_FRONTEND_SERVERS=https://sales.example.com,https://support.example.com \
  -e CHATTO_FRONTEND_SERVERS_LOCKED=true \
  ghcr.io/chattocorp/chatto-client
```

**Tell your users about the connections.** At each page load, the browser
contacts every server in the list before the user does anything. Each of these
servers receives the user's IP address, also when the user never signs in to it.

Each origin follows the same rules as `CHATTO_FRONTEND_ORIGIN`. Startup removes
spaces around entries, removes duplicates, and keeps the order. An empty lock
value counts as `false`. Startup stops in these cases:

- An entry is invalid or empty. A comma at the end of the list also makes an
  empty entry. The error gives the position of the entry, not its value.
- Two origins have the same hostname and different ports. The frontend
  identifies each server by its hostname, so it cannot tell them apart.
- The lock value is not `true` or `false`.
- The lock is `true` and the list is empty.

Before you deploy the list, check these conditions for sign-in:

- Each origin must be the origin of the `webserver.url` setting of that
  server. With a different address, such as an alias, sign-in fails.
- Set `CHATTO_FRONTEND_ORIGIN`. Without it, startup shows a warning and users
  cannot sign in to the servers.
- Each server must be able to fetch the client metadata of the frontend at a
  public network address. Servers reject private addresses, so users cannot
  sign in from a frontend that has only a private address. See
  [issue #4126](https://github.com/chattocorp/chatto/issues/4126). Exception:
  a frontend that is open on a loopback address, such as `localhost`, can sign
  in to servers that enable `auth.loopback_client_enabled`.

The frontend adds missing servers at each page load, signed out. Without the
lock, a server that a user removes stays removed on that device until the user
adds it again. With the lock, the frontend always adds it again.

The lock changes only the interface of this frontend. It is not access control:
users can connect to any server with a different frontend. Use the settings of
each server to control who can sign in.

When you remove a server from the list, it stays on devices that already have
it. Users can remove it, also when the list is locked. The same applies to
servers that users added before you locked the list.

These settings apply only to the `chatto-client` image. They do not change the
frontend that a Chatto server includes, or the desktop and mobile apps.

## Standalone frontend link previews

The entrypoint also writes the page title, description, OpenGraph tags, and
Twitter card tags into `200.html` before it starts Nginx. Link previews then
show the frontend in chat apps and social networks. The defaults describe
Chatto. Set these variables to change them:

| Variable                      | Default                     | Use                                                      |
| ----------------------------- | --------------------------- | -------------------------------------------------------- |
| `CHATTO_FRONTEND_TITLE`       | `Chatto`                    | Page title and `og:title`                                |
| `CHATTO_FRONTEND_DESCRIPTION` | A short Chatto description  | Page description and `og:description`                    |
| `CHATTO_FRONTEND_IMAGE`       | `/icons/social-preview.png` | `og:image`: an HTTPS URL, or a path that starts with `/` |

Crawlers require an absolute image URL. A path is resolved against
`CHATTO_FRONTEND_ORIGIN`. Without an origin, the page has no `og:url` and only
an HTTPS URL gives an image. Startup HTML-escapes all values. An invalid image
value stops startup.

The image keeps the unmodified document in `/usr/share/nginx/200.html.template`.
Each start renders `/var/run/chatto-frontend/200.html` from it again, so a
restart with different values replaces the earlier tags.

## Standalone frontend on a read-only root file system

The entrypoint writes only to `/var/run/chatto-frontend`. The web root stays
unchanged. To run the container with a read-only root file system, mount
writable temporary file systems at the paths that Nginx itself needs:

```sh
docker run --read-only --tmpfs /var/cache/nginx --tmpfs /var/run ghcr.io/chattocorp/chatto-client
```

Run `sh docker/frontend-entrypoint_test.sh` to check metadata generation,
preconfigured servers, link-preview rendering, input validation, restart
cleanup, and command forwarding. Run
`sh docker/frontend-image_test.sh <image>` to check a built image on a
read-only root file system. CI runs it on the amd64 image before it publishes
a main-branch or release image.
