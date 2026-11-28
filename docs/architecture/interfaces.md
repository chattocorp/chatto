# Interface Inventory

This inventory lists the interfaces that a Chatto server mounts and the source
that owns each one. The generated
[ConnectRPC API reference](../../apps/docs-website/src/content/docs/reference/connectrpc-api/index.mdx)
is authoritative for individual RPCs, request and response messages, and method
behavior. The public
[realtime protocol guide](../../apps/docs-website/src/content/docs/guides/integrations/realtime-protocol.mdx)
and the `chatto.realtime.v1` protobuf comments are authoritative for the
realtime protocol.

## ConnectRPC services

The public listener mounts every handler that `connectapi.API.Handlers()` in
[`api.go`](../../cli/internal/connectapi/api.go) returns, under
`/api/connect/{service}/`. Each handler has an `AuthPolicy`:

- `public`: the HTTP edge does not authenticate the caller.
- `authenticated_user`: the edge authenticates with `connectrpc.com/authn`
  before protobuf decoding and validation. Method authorization stays in the
  core operation models.

Services, each with its policy:

<!-- inventory:connectrpc-services -->

- `chatto.auth.v1.ExternalIdentityAuthService`: `public`
- `chatto.auth.v1.PushSubscriptionCleanupService`: `public`
- `chatto.auth.v1.ServerSetupService`: `public`
- `chatto.discovery.v1.ServerDiscoveryService`: `public`
- `grpc.reflection.v1.ServerReflection`: `public`
- `grpc.reflection.v1alpha.ServerReflection`: `public`
- `chatto.api.v1.AssetService`: `authenticated_user`
- `chatto.api.v1.AssetUploadService`: `authenticated_user`
- `chatto.api.v1.BotService`: `authenticated_user`
- `chatto.api.v1.MessageSearchService`: `authenticated_user`
- `chatto.api.v1.MessageService`: `authenticated_user`
- `chatto.api.v1.MyAccountService`: `authenticated_user`
- `chatto.api.v1.NotificationPolicyService`: `authenticated_user`
- `chatto.api.v1.NotificationService`: `authenticated_user`
- `chatto.api.v1.PermissionService`: `authenticated_user`
- `chatto.api.v1.PushNotificationService`: `authenticated_user`
- `chatto.api.v1.RoleService`: `authenticated_user`
- `chatto.api.v1.RoomDirectoryService`: `authenticated_user`
- `chatto.api.v1.RoomInvitationService`: `authenticated_user`
- `chatto.api.v1.RoomService`: `authenticated_user`
- `chatto.api.v1.ServerService`: `authenticated_user`
- `chatto.api.v1.ThreadService`: `authenticated_user`
- `chatto.api.v1.UserService`: `authenticated_user`
- `chatto.api.v1.ViewerService`: `authenticated_user`
- `chatto.api.v1.VoiceCallService`: `authenticated_user`
- `chatto.admin.v1.AdminDiagnosticsService`: `authenticated_user`
- `chatto.admin.v1.AdminEventLogService`: `authenticated_user`
- `chatto.admin.v1.AdminInvitationCodeService`: `authenticated_user`
- `chatto.admin.v1.AdminJobService`: `authenticated_user`
- `chatto.admin.v1.AdminOAuthClientService`: `authenticated_user`
- `chatto.admin.v1.AdminPermissionService`: `authenticated_user`
- `chatto.admin.v1.AdminRoleService`: `authenticated_user`
- `chatto.admin.v1.AdminRoomLayoutService`: `authenticated_user`
- `chatto.admin.v1.AdminServerService`: `authenticated_user`
- `chatto.admin.v1.AdminUserService`: `authenticated_user`

<!-- /inventory:connectrpc-services -->

The methods of the `chatto.admin.v1` services check administrative permissions.
The reflection services publish the descriptors of the services in
`publicReflectionServiceNames`
([`reflection.go`](../../cli/internal/connectapi/reflection.go)).

## Operator services

`connectapi.API.OperatorHandlers()` returns the `chatto.operator.v1` services.
The server mounts them only on the configured Unix socket, never on the public
listener:

<!-- inventory:operator-services -->

- `chatto.operator.v1.OperatorUserService`: accounts and external identities.
- `chatto.operator.v1.OperatorRoomService`: channel lookup, creation, and
  membership add.
- `chatto.operator.v1.OperatorAssetService`: attachment upload for a mapped
  author.
- `chatto.operator.v1.OperatorMessageService`: historical messages, threads,
  and reactions.

<!-- /inventory:operator-services -->

`chatto.operator.v1.OperatorSeedService` creates synthetic data. It is compiled
only with the `bootstrap` or `test_endpoints` build tag.

## HTTP routes

The `setup*Routes` functions in
[`cli/internal/http_server/`](../../cli/internal/http_server/) register these
routes on the public listener.

Realtime, ConnectRPC, and discovery:

- `GET /api/realtime`: protobuf realtime WebSocket.
- `GET`, `POST /api/connect/{service}/{method}`: ConnectRPC, gRPC, and gRPC-Web.
- `GET /.well-known/chatto`: `ServerDiscoveryService.GetServer` JSON, through
  the same handler.
- `GET /.well-known/chatto/shields/{name}`: public status badges (FDR-029).
- `GET`, `HEAD /.well-known/change-password`: redirect to the account settings
  page.

Authentication (`/auth`):

- `GET browser/csrf`: CSRF proof for a cookie session.
- `POST login`, `POST browser/login`: password login with a bearer session or a
  cookie session.
- `POST logout`, `POST browser/logout`: end a bearer session or a cookie
  session.
- `POST browser/session/renew`: renew a cookie session.
- `POST revoke-token`: revoke one bearer token.
- `POST browser/revoke-bearer-session`: remove stored origin bearer authority
  and keep the cookie session.
- `POST register`, `POST register/verify-code`: send and verify an email
  registration code.
- `POST register/complete`, `POST browser/register/complete`: create the
  account with a bearer session or a cookie session.
- `GET`, `POST browser/registration-invitation`: check, or validate and bind, an
  invitation code for registration.
- `POST verify-email/request-code`, `POST verify-email/confirm-code`: verify an
  email address of the signed-in account.
- `POST forgot-password`, `POST reset-password`: password reset by email.
- `GET providers/{providerID}`, `GET providers/{providerID}/callback`: external
  provider login.
- `GET providers/{providerID}/reverify`: fresh-authentication reverification.
- `GET providers/{providerID}/client-metadata.json`: previous public client ID
  of an AT Protocol provider.
- `GET oidc`, `GET oidc/callback`: legacy single-OIDC routes; mounted only with
  a legacy OIDC configuration.

OAuth:

- `GET /oauth/authorize`, `POST /oauth/token`: Authorization Code with S256
  PKCE and the rotating refresh grant.
- `GET /oauth/consent/request`, `POST /oauth/consent/approve`,
  `POST /oauth/consent/deny`: consent for an authorization.
- `GET /.well-known/oauth-authorization-server`: RFC 8414 metadata.
- `GET /oauth/client-metadata.json`: CIMD document of this server as an OIDC
  client; mounted only when a provider uses this URL as its client ID.
- `GET /oauth/frontend-client-metadata.json`: CIMD document of the bundled
  frontend.
- `GET /oauth-client-metadata.json`: AT Protocol client metadata; mounted only
  when an AT Protocol provider is configured.

MCP:

- `/mcp`: MCP Streamable HTTP. The
  [MCP reference](../../apps/docs-website/src/content/docs/reference/mcp.mdx)
  lists the tools.
- `GET /.well-known/oauth-protected-resource/mcp`: RFC 9728 metadata.
- Both return `404` unless `[mcp].enabled` is true.

Assets:

- `GET /assets/server/{path}`: public server assets and their transforms.
- `GET /assets/remote/{preset}/{signature}?url={source}`: signed remote images
  (ADR-128).
- `GET /assets/files/{assetID}` and
  `GET /assets/files/{assetID}/image/{dimensions}/{fit}`: protected attachments
  and image transforms.
- `GET /assets/hls/{assetID}/master.m3u8`,
  `.../renditions/{rendition}/playlist.m3u8`, and
  `.../renditions/{rendition}/segments/{segment}`: protected HLS video.

Webhooks, health, and frontend:

- `POST /webhooks/incoming/{credential}`: bot incoming webhook, with an
  optional `room_id` query parameter.
- `POST /webhooks/livekit`: LiveKit events; mounted only when LiveKit is
  configured.
- `GET /healthz`, `GET /readyz`: liveness and readiness probes.
- `GET`, `HEAD /`, `/favicon`, and `/apple-touch-icon`: bundled frontend. Other
  unknown paths get the frontend fallback page; reserved paths, such as
  unknown `/.well-known` resources, return `404`.

The metrics listener is separate. It serves the configured metrics path, and
`/debug/pprof/*` when `metrics.pprof` is set. Builds with the `test_endpoints`
tag also mount `/auth/test/*` and `/webhooks/test/*`.

## Trusted NATS services

- `svc.chatto_ext.search.v1.query`, `.status`, and `.status.startup`: the
  message search provider contract
  ([`search/contract.go`](../../cli/internal/search/contract.go), ADR-055).
  NATS account permissions control access. An extension provider gets only
  its configured service subjects and the upstream Core subjects that it needs.
- ADR-053 reserves `svc.chatto.>` for Chatto services. No service uses it now.

## Access rules

- Browser authentication mutations require JSON and an exact same-origin
  request. A browser-auth mode header, if present, must select cookies.
  Renewal and logout also require signed double-submit CSRF proof while a valid
  cookie authority exists. These routes never return bearer credentials.
- Programmatic authentication routes never create, read, or clear browser
  authentication cookies. `POST /oauth/token` also accepts form encoding.
- The realtime WebSocket accepts a bearer access token in `RealtimeSubscribe`
  or a same-origin cookie session (FDR-023).
- An incoming webhook credential can only post messages through the normal
  message operation. It cannot authenticate ConnectRPC or realtime requests,
  and the webhook route does not accept a bot API key.
- MCP accepts an OAuth bearer bound to the exact requested origin with MCP
  scopes, or a current bot API key. Each tool call also uses the normal
  operation authorization (FDR-043).
- `/assets/server/*` serves only positively classified public server assets
  (see `cli/AGENTS.md`).
- `/assets/remote/*` serves only preset and source URL pairs that the server
  signed with `core.assets.signing_secret`.
- Protected attachments accept a signed `access` ticket, a cookie session, or a
  bearer token. Each request checks room membership again before it resolves
  storage.
- Protected HLS accepts a source-video `access` ticket. Each playlist and
  segment request checks room membership and the durable HLS manifest again.
- The frontend CIMD route publishes metadata only when the request host
  matches `webserver.url` or an exact non-wildcard `webserver.allowed_origins`
  entry.
- The operator API relies on Unix-socket filesystem permissions.
- The HTTP edge does not trust forwarded protocol headers.
  `webserver.trusted_proxies` controls client IP attribution and the realtime
  same-origin comparison, not public URLs.

## Related

- Source: [`connectapi/api.go`](../../cli/internal/connectapi/api.go),
  [`http_server/connect.go`](../../cli/internal/http_server/connect.go),
  [`http_server/auth.go`](../../cli/internal/http_server/auth.go),
  [`http_server/realtime.go`](../../cli/internal/http_server/realtime.go),
  [`http_server/mcp.go`](../../cli/internal/http_server/mcp.go),
  [`mcpserver/handler.go`](../../cli/internal/mcpserver/handler.go), and
  [`proto/chatto/`](../../proto/chatto/).
- Decisions: [ADR-044](../adr/ADR-044-connectrpc-service-conventions.md),
  [ADR-045](../adr/ADR-045-public-api-stability-tiers.md),
  [ADR-053](../adr/ADR-053-versioned-nats-service-namespaces.md),
  [ADR-079](../adr/ADR-079-renewable-bearer-sessions.md),
  [ADR-084](../adr/ADR-084-separate-internal-protobufs-by-storage-contract.md),
  and [ADR-085](../adr/ADR-085-agent-integration-through-mcp.md).
- Realtime delivery: [ADR-049](../adr/ADR-049-process-wide-realtime-event-hub.md),
  [ADR-091](../adr/ADR-091-semantic-realtime-events-with-bounded-resume.md),
  [ADR-093](../adr/ADR-093-use-a-public-realtime-event-union.md),
  [ADR-094](../adr/ADR-094-separate-durable-and-pubsub-event-envelopes.md), and
  [FDR-045](../fdr/FDR-045-realtime-event-stream.md).
