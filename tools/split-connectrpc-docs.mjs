import { renderDiscoverySections } from './render-discovery-docs.mjs';
import { mkdir, readFile, readdir, unlink, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(scriptDir, '..');
const rawReferencePaths = [
  path.join(repoRoot, 'apps/docs-website/src/generated/connectrpc-api/auth.raw.mdx'),
  path.join(repoRoot, '.context/proto-docs/discovery.json'),
  path.join(repoRoot, 'apps/docs-website/src/generated/connectrpc-api/api.raw.mdx'),
  path.join(repoRoot, 'apps/docs-website/src/generated/connectrpc-api/admin.raw.mdx'),
  path.join(repoRoot, 'apps/docs-website/src/generated/connectrpc-api/realtime.raw.mdx')
];
const legacyRawReferencePath = path.join(
  repoRoot,
  'apps/docs-website/src/generated/connectrpc-api/index.raw.mdx'
);
const staleRawReferencePaths = [legacyRawReferencePath];
const outputDir = path.join(
  repoRoot,
  'apps/docs-website/src/content/docs/reference/connectrpc-api'
);
const realtimeProtoDir = path.join(repoRoot, 'proto/chatto/realtime/v1');

const categories = [
  {
    title: 'chatto.auth.v1',
    services: [
      {
        name: 'ServerSetupService',
        slug: 'server-setup',
        title: 'Server Setup',
        description: 'Public first-run server setup and initial owner creation.'
      },
      {
        name: 'ExternalIdentityAuthService',
        slug: 'external-identity-auth',
        title: 'External Identity Auth',
        description: 'Public external-identity confirmation and capability-token auth-flow RPCs.'
      },
      {
        name: 'PushSubscriptionCleanupService',
        slug: 'push-subscription-cleanup',
        title: 'Push Subscription Cleanup',
        description: 'Public capability-authenticated cleanup for exact browser push subscriptions.'
      }
    ]
  },
  {
    title: 'chatto.discovery.v1',
    services: [
      {
        name: 'ServerDiscoveryService',
        slug: 'server-discovery',
        title: 'Server Discovery',
        description: 'Unauthenticated server metadata, branding, and login discovery RPCs.'
      }
    ]
  },
  {
    title: 'chatto.api.v1',
    services: [
      {
        name: 'AssetService',
        slug: 'assets',
        title: 'Assets',
        description: 'Room-scoped asset metadata and signed URL read RPCs.'
      },
      {
        name: 'AssetUploadService',
        slug: 'asset-uploads',
        title: 'Asset Uploads',
        description: 'Chunked room-scoped attachment upload RPCs.'
      },
      {
        name: 'PermissionService',
        slug: 'permissions',
        title: 'Effective Permissions',
        description: 'Read-only effective permissions for bot and human accounts.'
      },
      {
        name: 'CustomEmojiService',
        slug: 'custom-emojis',
        title: 'Custom Emoji',
        description: 'List and manage server emoji and their images.'
      },
      {
        name: 'BotService',
        slug: 'bots',
        title: 'Bots',
        description: 'Bot account lifecycle and API-key management RPCs.'
      },
      {
        name: 'ModerationService',
        slug: 'moderation',
        title: 'Moderation',
        description: 'Report messages and review private moderation cases.'
      },
      {
        name: 'MessageService',
        slug: 'messages',
        title: 'Messages',
        description:
          'Message creation, editing, deletion, composer link-preview, reaction, and attachment RPCs.'
      },
      {
        name: 'MessageSearchService',
        slug: 'message-search',
        title: 'Message Search',
        description: 'Authorized full-text message search and provider availability RPCs.'
      },
      {
        name: 'MyAccountService',
        slug: 'account',
        title: 'My Account',
        description:
          'Self-service account, profile, presence, status, external identity, and settings RPCs for the authenticated user.'
      },
      {
        name: 'NotificationService',
        slug: 'notifications',
        title: 'Notifications',
        description: 'Exact notification occurrence listing, read, and deletion RPCs.'
      },
      {
        name: 'NotificationPolicyService',
        slug: 'notification-policies',
        title: 'Notification Policies',
        description:
          'Server, room-group, and room notification delivery policy RPCs for the authenticated viewer.'
      },
      {
        name: 'PushNotificationService',
        slug: 'push-notifications',
        title: 'Push Notifications',
        description: 'Web Push subscription RPCs.'
      },
      {
        name: 'RoleService',
        slug: 'roles',
        title: 'Roles',
        description: 'Authenticated role catalog read RPCs.'
      },
      {
        name: 'RoomDirectoryService',
        slug: 'room-directory',
        title: 'Room Directory',
        description: 'Room navigation, room group, and room viewer-state RPCs.'
      },
      {
        name: 'RoomService',
        slug: 'rooms',
        title: 'Rooms',
        description:
          'Room lifecycle, timeline, read-state, membership, direct-message, typing indicator, and moderation RPCs.'
      },
      {
        name: 'RoomInvitationService',
        slug: 'room-invitations',
        title: 'Room Invitations',
        description: 'Invitations to channel rooms.'
      },
      {
        name: 'ServerService',
        slug: 'server',
        title: 'Server',
        description: 'Authenticated server MOTD and runtime configuration RPCs.'
      },
      {
        name: 'ThreadService',
        slug: 'threads',
        title: 'Threads',
        description: 'Thread timeline, read-state, follow, and followed-thread listing RPCs.'
      },
      {
        name: 'UserService',
        slug: 'users',
        title: 'Users',
        description: 'Authenticated server-wide user directory RPCs.'
      },
      {
        name: 'ViewerService',
        slug: 'viewer',
        title: 'Viewer',
        description: 'Authenticated viewer profile, preferences, and capability RPCs.'
      },
      {
        name: 'VoiceCallService',
        slug: 'calls',
        title: 'Calls',
        description: 'Voice and video call state and token RPCs.'
      }
    ]
  },
  {
    title: 'chatto.admin.v1',
    services: [
      {
        name: 'AdminInvitationCodeService',
        slug: 'admin-invitation-codes',
        title: 'Admin Invitation Codes',
        description: 'Single-use invitation-code administration RPCs.'
      },
      {
        name: 'AdminOAuthClientService',
        slug: 'admin-oauth-clients',
        title: 'Admin OAuth Clients',
        description: 'Recorded OAuth-client authorization and policy administration RPCs.'
      },
      {
        name: 'AdminJobService',
        slug: 'admin-jobs',
        title: 'Admin Jobs',
        description: 'Background job inspection and retry RPCs.'
      },
      {
        name: 'AdminDiagnosticsService',
        slug: 'admin-diagnostics',
        title: 'Admin Diagnostics',
        description: 'System diagnostics RPCs.'
      },
      {
        name: 'AdminEventLogService',
        slug: 'admin-event-log',
        title: 'Admin Event Log',
        description: 'Audit event log read RPCs.'
      },
      {
        name: 'AdminPermissionService',
        slug: 'admin-permissions',
        title: 'Admin Permissions',
        description: 'Permission matrix, explanation, and override administration RPCs.'
      },
      {
        name: 'AdminRoleService',
        slug: 'admin-roles',
        title: 'Admin Roles',
        description: 'Role catalog and role definition administration RPCs.'
      },
      {
        name: 'AdminRoomLayoutService',
        slug: 'admin-room-layout',
        title: 'Admin Room Layout',
        description: 'Room group, sidebar layout, and sidebar link administration RPCs.'
      },
      {
        name: 'AdminServerService',
        slug: 'admin-server',
        title: 'Admin Server',
        description: 'Server profile, branding, and security administration RPCs.'
      },
      {
        name: 'AdminUserService',
        slug: 'admin-users',
        title: 'Admin Users',
        description: 'User identity, member detail, role assignment, and username-cooldown RPCs.'
      }
    ]
  }
];

const servicePages = categories.flatMap((category) => category.services);

function frontmatter(title, description) {
  return `---\ntitle: ${title}\ndescription: ${description}\neditUrl: false\n---\n\n`;
}

function generatedNotice() {
  return '{/* Generated from proto/chatto/{auth,discovery,api,admin,realtime}/v1/*.proto. Do not edit directly. */}\n\n';
}

function parseAnchoredSections(source, heading) {
  const pattern = new RegExp(`<a id="([^"]+)"></a>\\n\\n${heading} ([^\\n]+)\\n`, 'g');
  const matches = [...source.matchAll(pattern)];
  const sections = new Map();
  for (let i = 0; i < matches.length; i += 1) {
    const match = matches[i];
    const next = matches[i + 1];
    sections.set(match[2], {
      name: match[2],
      anchor: match[1],
      content: source.slice(match.index, next?.index ?? source.length).trimEnd()
    });
  }
  return sections;
}

function rewriteServiceTypeLinks(section) {
  return section
    .replace(
      /\]\(#(chatto-(?:auth|discovery|api|admin)-v1-[^)]+)\)/g,
      '](/reference/connectrpc-api/types/#$1)'
    )
    .replace(
      /`chatto\.(auth|discovery|api|admin)\.v1\.([A-Za-z][A-Za-z0-9_]*)`/g,
      (_match, pkg, typeName) =>
        `[\`chatto.${pkg}.v1.${typeName}\`](/reference/connectrpc-api/types/#chatto-${pkg}-v1-${typeName})`
    );
}

function rewriteRealtimeExternalLinks(section) {
  return section.replace(
    /\]\(#(chatto-(?:auth|discovery|api|admin)-v1-[^)]+)\)/g,
    '](/reference/connectrpc-api/types/#$1)'
  );
}

function dedupeInlineMethodTypes(content) {
  const pattern = /<a id="([^"]+)"><\/a>\n\n(#{1,6}) ([^\n]+)\n/g;
  const matches = [...content.matchAll(pattern)];
  const seenInlineTypeAnchors = new Set();
  let output = '';
  let cursor = 0;

  for (let i = 0; i < matches.length; i += 1) {
    const match = matches[i];
    const start = match.index;
    const end = matches[i + 1]?.index ?? content.length;
    const anchor = match[1];
    const headingLevel = match[2];
    const title = match[3];
    const inlineTypeMatch = title.match(/^(Input|Result): (.+)$/);

    output += content.slice(cursor, start);
    if (headingLevel === '####' && inlineTypeMatch && seenInlineTypeAnchors.has(anchor)) {
      const [, kind, typeName] = inlineTypeMatch;
      output += `#### ${kind}: [${typeName}](#${anchor})\n\nUses the same ${kind.toLowerCase()} shape documented above.\n\n`;
    } else {
      output += content.slice(start, end);
      if (headingLevel === '####' && inlineTypeMatch) {
        seenInlineTypeAnchors.add(anchor);
      }
    }
    cursor = end;
  }

  output += content.slice(cursor);
  return output;
}

function isRealtimeType(section) {
  return section.anchor.startsWith('chatto-realtime-v1-');
}

async function collectRealtimeEventTypeNames() {
  const names = new Set(['RealtimeEvent']);
  const entries = await readdir(realtimeProtoDir, { withFileTypes: true });
  const eventFiles = entries.filter(
    (entry) => entry.isFile() && /(?:^|_)events\.proto$/.test(entry.name)
  );

  for (const entry of eventFiles) {
    const source = await readFile(path.join(realtimeProtoDir, entry.name), 'utf8');
    for (const match of source.matchAll(/^(?:message|enum)\s+([A-Za-z][A-Za-z0-9_]*)\s*\{/gm)) {
      names.add(match[1]);
    }
  }

  return names;
}

function renderPage(title, description, body) {
  return `${frontmatter(title, description)}${generatedNotice()}${body.trim()}\n`;
}

function renderLanding() {
  const lines = [
    'Chatto exposes a protobuf-first integration API over ConnectRPC at `/api/connect`. Use it for bots, integrations, admin tooling, and alternate clients that need the same public contract as the bundled web app.',
    '',
    'ConnectRPC lets the same generated protobuf service work with the Connect, gRPC, and gRPC-Web protocols. For simple debugging you can also call unary RPCs as JSON over HTTP.',
    '',
    '## Endpoint Shape',
    '',
    'Every ConnectRPC service method is mounted below `/api/connect`:',
    '',
    '```txt',
    'https://chat.example.com/api/connect/<fully-qualified-service>/<method>',
    '```',
    '',
    'Replace `chat.example.com` with the host of the Chatto server you want to interact with.',
    '',
    'For example, public server discovery is:',
    '',
    '```txt',
    'POST /api/connect/chatto.discovery.v1.ServerDiscoveryService/GetServer',
    '```',
    '',
    '`chatto.discovery.v1` server discovery is unauthenticated. Most other documented ConnectRPC services require an `Authorization: Bearer <token>` header or a browser session when called by the bundled web client.',
    '',
    '### Public Discovery With GET',
    '',
    'Open this URL to get the public server discovery JSON. No authentication or query parameters are required:',
    '',
    '```txt',
    'https://chat.example.com/.well-known/chatto',
    '```',
    '',
    'This URL returns the same response as `ServerDiscoveryService.GetServer`. It supports cross-origin reads and `ETag` revalidation with `If-None-Match`.',
    '',
    'ConnectRPC methods that support GET also accept an omitted `message` parameter for an empty request when `encoding=json` or `encoding=proto` and no `compression` parameter is set:',
    '',
    '```txt',
    'https://chat.example.com/api/connect/chatto.discovery.v1.ServerDiscoveryService/GetServer?connect=v1&encoding=json',
    '```',
    '',
    'For request fields, supply the encoded `message` parameter. Required fields and authentication rules still apply. Methods that do not support GET still require POST.',
    '',
    '## Resource Updates',
    '',
    'Resource `Update*` methods use `update_mask` to select editable fields. Unselected fields stay unchanged. A selected field without a value resets to its default or absence, subject to validation. Selected lists replace the previous list, including with an empty list.',
    '',
    'In JSON, use a comma-separated camelCase string: `{"updateMask":"timezone,shareTimezone","timezone":null,"shareTimezone":false}`. Generated clients use snake_case paths in `FieldMask.paths`. An omitted mask selects populated fields; an explicit empty mask is invalid. Prefer explicit paths to `*`, which selects all editable fields.',
    '',
    '## Authentication And Permissions',
    '',
    '[ServerDiscoveryService.GetServer](/reference/connectrpc-api/server-discovery/#chatto-discovery-v1-ServerDiscoveryService-GetServer) is public so clients can discover branding, registration state, and login providers before a user signs in.',
    '',
    '`chatto.auth.v1` external-identity confirmation calls are public but require short-lived capability tokens produced by the browser auth flow. See [External Login Providers](/guides/integrations/external-login-providers/) for login-provider discovery and sign-in configuration.',
    '',
    'Most `chatto.api.v1` calls require an authenticated user. Non-browser clients should send `Authorization: Bearer <token>`; browser clients can use the active Chatto session.',
    '',
    '`chatto.admin.v1` calls require authentication. Mutating calls and sensitive reads require the relevant server permission; a few catalog/layout reads are intentionally available to any authenticated user so clients can render assigned roles and sidebar layout. See [Permissions & Roles](/guides/operations/permissions/) for the permission model.',
    '',
    '## Packages And Namespaces',
    '',
    'The API is split by who uses each part and how clients connect to it.',
    '',
    '**`chatto.discovery.v1`**',
    '',
    '- **Transport:** ConnectRPC unary RPCs.',
    '- **Covers:** Pre-authentication bootstrap, such as server metadata and login discovery.',
    '- **Contract:** Public discovery API for clients that do not have a normal Chatto session yet.',
    '',
    '**`chatto.auth.v1`**',
    '',
    '- **Transport:** ConnectRPC unary RPCs.',
    '- **Covers:** Public external-identity confirmation steps backed by short-lived capability tokens.',
    '- **Contract:** Narrow auth-flow API for the bundled client and compatible login integrations.',
    '',
    '**`chatto.api.v1`**',
    '',
    '- **Transport:** ConnectRPC unary RPCs.',
    '- **Covers:** Normal authenticated client and integration behavior: profile reads, room navigation, messages, reactions, notifications, calls, attachments, and preferences.',
    '- **Contract:** Public client API for integrations, bots, alternate clients, and the bundled web app.',
    '',
    '**`chatto.admin.v1`**',
    '',
    '- **Transport:** ConnectRPC unary RPCs.',
    '- **Covers:** Server administration: settings, room layout, members, roles, permissions, diagnostics, and audit reads.',
    '- **Contract:** Public administrative API for tools used by server owners and administrators. Calls require authentication; mutating calls and sensitive reads require the relevant permission.',
    '',
    '**`chatto.realtime.v1`**',
    '',
    '- **Transport:** WebSocket protobuf frames at `/api/realtime`.',
    '- **Covers:** Realtime event delivery and client synchronization.',
    '- **Contract:** Public realtime wire protocol. It is documented separately because it is not a ConnectRPC service.',
    '',
    'This split makes it clear which calls are for ordinary client behavior, which calls are administrative, and which protocol handles live updates.',
    '',
    '## Reflection',
    '',
    'Chatto exposes unauthenticated gRPC-compatible reflection for the public ConnectRPC API:',
    '',
    '```txt',
    '/api/connect/grpc.reflection.v1.ServerReflection/ServerReflectionInfo',
    '/api/connect/grpc.reflection.v1alpha.ServerReflection/ServerReflectionInfo',
    '```',
    '',
    'Reflection lets tools resolve service and message descriptors without a local copy of the `.proto` files. Chatto limits reflection to public descriptors plus required imports.',
    '',
    'Because Chatto mounts ConnectRPC under `/api/connect`, use tools that accept a full Connect URL, such as `buf curl`. gRPC tools that only dial services at the host root need a proxy or path rewrite.',
    '',
    '## Usage Examples',
    '',
    '### Public JSON request with curl',
    '',
    'The Connect protocol accepts JSON for unary requests, which makes [ServerDiscoveryService.GetServer](/reference/connectrpc-api/server-discovery/#chatto-discovery-v1-ServerDiscoveryService-GetServer) easy to test with ordinary HTTP tools:',
    '',
    '```sh',
    'curl -X POST \\',
    '  -H "Content-Type: application/json" \\',
    '  -H "Connect-Protocol-Version: 1" \\',
    "  -d '{}' \\",
    '  https://chat.example.com/api/connect/chatto.discovery.v1.ServerDiscoveryService/GetServer',
    '```',
    '',
    '### Authenticated JSON request',
    '',
    'Use the short-lived access token from a renewable bearer session for external clients. Persist and rotate its refresh credential as described in [Using the Chatto API](/guides/integrations/chatto-api/). This example calls [ViewerService.GetViewer](/reference/connectrpc-api/viewer/#chatto-api-v1-ViewerService-GetViewer).',
    '',
    '```sh',
    'curl -X POST \\',
    '  -H "Content-Type: application/json" \\',
    '  -H "Connect-Protocol-Version: 1" \\',
    '  -H "Authorization: Bearer $CHATTO_TOKEN" \\',
    "  -d '{}' \\",
    '  https://chat.example.com/api/connect/chatto.api.v1.ViewerService/GetViewer',
    '```',
    '',
    '### Reflection-backed protobuf call with buf curl',
    '',
    '`buf curl` uses protobuf schemas and can speak the Connect, gRPC, or gRPC-Web protocols. It accepts request data as protobuf JSON for CLI ergonomics, then uses reflection to resolve the request and response types. This example calls [ServerDiscoveryService.GetServer](/reference/connectrpc-api/server-discovery/#chatto-discovery-v1-ServerDiscoveryService-GetServer) over the Connect protocol:',
    '',
    '```sh',
    'buf curl --protocol connect \\',
    "  -d '{}' \\",
    '  https://chat.example.com/api/connect/chatto.discovery.v1.ServerDiscoveryService/GetServer',
    '```',
    '',
    'For a local plaintext server, use HTTP/2 prior knowledge. You can also switch to gRPC protobuf framing with `--protocol grpc`:',
    '',
    '```sh',
    'buf curl --http2-prior-knowledge \\',
    '  --protocol grpc \\',
    "  -d '{}' \\",
    '  http://localhost:4000/api/connect/chatto.discovery.v1.ServerDiscoveryService/GetServer',
    '```',
    '',
    'Add `-v` to see the reflection request before the actual RPC. The first request resolves the schema through `/api/connect/grpc.reflection.v1.ServerReflection/ServerReflectionInfo`; the second request calls your target service.',
    '',
    '### Raw binary protobuf request',
    '',
    'Generated clients and `buf curl` are usually easier, but unary Connect calls can also use raw protobuf wire bytes. Send `Content-Type: application/proto`; the request body is the serialized protobuf request message, and the response body is the serialized protobuf response message.',
    '',
    '[ServerDiscoveryService.GetServer](/reference/connectrpc-api/server-discovery/#chatto-discovery-v1-ServerDiscoveryService-GetServer) has an empty request message, so an empty binary body is valid:',
    '',
    '```sh',
    'curl -X POST \\',
    '  -H "Content-Type: application/proto" \\',
    '  --data-binary "" \\',
    '  --output get-server.bin \\',
    '  https://chat.example.com/api/connect/chatto.discovery.v1.ServerDiscoveryService/GetServer',
    '```',
    '',
    '`get-server.bin` contains a protobuf-encoded `GetServerResponse`. Decode it with generated code or a protobuf tool that has the Chatto schema.',
    '',
    '### Generated TypeScript client',
    '',
    'Generated clients use `/api/connect` as their base URL. The client appends the service and method path. Set `useBinaryFormat: true` when you want the Connect-Web client to send and receive binary protobuf instead of JSON.',
    '',
    '```ts',
    'import { createClient } from "@connectrpc/connect";',
    'import { createConnectTransport } from "@connectrpc/connect-web";',
    'import { ServerDiscoveryService } from "./gen/chatto/discovery/v1/server_connect";',
    '',
    'const transport = createConnectTransport({',
    '  baseUrl: "https://chat.example.com/api/connect",',
    '  useBinaryFormat: true,',
    '});',
    '',
    'const discovery = createClient(ServerDiscoveryService, transport);',
    'const server = await discovery.getServer({});',
    '```',
    '',
    'For authenticated calls, pass request headers through the generated client call options:',
    '',
    '```ts',
    'const viewer = await viewerClient.getViewer({}, {',
    '  headers: { Authorization: `Bearer ${token}` },',
    '});',
    '```',
    '',
    '## Responses And Errors',
    '',
    'Commands that only acknowledge success return a named empty response (`{}` in JSON). Use RPC completion to detect success. Fields that report an actual change, state, or count remain part of the response.',
    '',
    'Successful unary JSON calls return the protobuf response message as JSON. Field names use protobuf JSON casing, such as `publicProfile` and `directRegistrationEnabled`.',
    '',
    'Use the [ProtoJSON mapping](https://protobuf.dev/programming-guides/json/) when you read or write JSON directly:',
    '',
    '| Protobuf type | JSON representation |',
    '| --- | --- |',
    '| 64-bit integer | Decimal string, such as `"123"`. |',
    '| 32-bit integer | Number, such as `123`. |',
    '| `google.protobuf.Timestamp` | RFC 3339 string, such as `"2026-09-10T12:00:00Z"`. |',
    '| Enum | Symbolic protobuf name; unknown numeric values can appear as numbers. |',
    '| `bytes` | Base64 string. |',
    '| `google.protobuf.FieldMask` | Comma-separated paths in lower camel case, such as `"displayName,avatarAssetId"`. |',
    '',
    'For example, `PageInfo.total_count` appears as `"totalCount": "123"`. Do not convert arbitrary 64-bit values to JavaScript `Number`; use `BigInt` or keep the decimal string to preserve precision.',
    '',
    'Default values without explicit presence are normally omitted. A present `optional` field can contain its default value, including `false`. JSON `null` means unset on input; it does not by itself request a stored-field reset. Update endpoints use `updateMask` to select fields to set or reset. Follow the endpoint documentation for reset behavior.',
    '',
    'ProtoJSON integrations that need to tolerate future additive oneof variants must configure their decoder to ignore unknown fields. In particular, Notifications 2.0 may add new `NotificationSignal` variants; strict generated JSON clients must be regenerated before receiving such a variant. Binary protobuf is recommended when forward-compatible unknown-field retention is required.',
    '',
    'Successful binary protobuf calls return the serialized protobuf response message with `Content-Type: application/proto`.',
    '',
    'Failed calls return Connect errors with stable codes. Common codes include:',
    '',
    '- `unauthenticated` - the call needs a signed-in user or bearer token.',
    '- `permission_denied` - the user is authenticated but lacks the required permission.',
    '- `not_found` - a singular lookup target does not exist.',
    '- `invalid_argument` - the request message failed validation, including an unknown permission identifier.',
    '- `failed_precondition` - the operation is blocked by current state, such as the username-change cooldown.',
    '- `unimplemented` - the serving version does not understand a requested resource variant.',
    '',
    'Generated clients expose those codes through their Connect client error helpers. Plain HTTP tools receive a Connect error response with an HTTP status mapped from the Connect code.',
    '',
    '## Versioning And Stability',
    '',
    'Package names such as `chatto.auth.v1`, `chatto.discovery.v1`, `chatto.api.v1`, and `chatto.admin.v1` identify the current protobuf wire namespaces that clients integrate with.',
    '',
    'Chatto is still pre-1.0, so any release may change the public API in ways that require client changes. The `v1` suffix is part of the current wire name, not a compatibility guarantee. Pin an exact server version, test integrations against the exact upgrade candidate, and read [API Compatibility](/guides/integrations/api-compatibility/) before upgrading.',
    '',
    'Use `ServerDiscoveryService.GetServer` to inspect the server release, then apply an explicit table of releases your integration supports. If you call the API directly, ignore unknown fields and enum values when possible. Treat documented error codes and permission requirements as part of the experimental integration contract.',
    '',
    'The realtime protocol is versioned separately as `chatto.realtime.v1` because it is a WebSocket protocol rather than a ConnectRPC service.',
    '',
    '## Reference Pages',
    '',
    'Use the service pages below for request and response fields. Shared messages and enums are collected in [Shared Types And Enums](/reference/connectrpc-api/types/).',
    '',
    '## ConnectRPC Services',
    '',
    ...categories.flatMap((category) => [
      `### ${category.title}`,
      '',
      ...category.services.map(
        (service) =>
          `- [${service.name}](/reference/connectrpc-api/${service.slug}/) - ${service.description}`
      ),
      ''
    ]),
    '',
    '## Shared References',
    '',
    '- [Shared Types And Enums](/reference/connectrpc-api/types/) - common message and enum definitions used by service responses.',
    '- [Realtime WebSocket Protocol](/reference/connectrpc-api/realtime/) - `chatto.realtime.v1` binary protobuf frames and public event variants exchanged at `/api/realtime`.'
  ];
  return renderPage('API Overview', "Overview of Chatto's public protobuf API.", lines.join('\n'));
}

function renderServicePage(service, serviceSections) {
  const serviceContent = serviceSections.get(service.name).rendered
    ? serviceSections.get(service.name).content
    : dedupeInlineMethodTypes(rewriteServiceTypeLinks(serviceSections.get(service.name).content));
  const body = [
    `Chatto exposes this service below \`/api/connect\`.`,
    '',
    'Shared message and enum definitions are documented in [Shared Types And Enums](/reference/connectrpc-api/types/).',
    '',
    serviceContent
  ];
  return renderPage(service.name, service.description, body.join('\n\n'));
}

function renderTypesPage(typeSections, enumSections) {
  const normalTypes = [...typeSections.entries()]
    .filter(([, section]) => !isRealtimeType(section))
    .map(([, section]) => section.content);
  const normalEnums = [...enumSections.entries()]
    .filter(([, section]) => !isRealtimeType(section))
    .map(([, section]) => section.content);

  const body = [
    'Shared message and enum definitions used by the ConnectRPC service pages.',
    '',
    '## Supporting Types',
    '',
    ...normalTypes,
    '',
    '## Enums',
    '',
    ...normalEnums
  ];

  return renderPage(
    'Shared Types And Enums',
    'Generated shared message and enum reference for Chatto ConnectRPC services.',
    body.join('\n\n')
  );
}

function renderRealtimePage(typeSections, enumSections, eventTypeNames) {
  const realtimeTypes = [...typeSections.values()].filter(isRealtimeType);
  const realtimeEnums = [...enumSections.values()].filter(isRealtimeType);
  const eventTypes = realtimeTypes.filter((section) => eventTypeNames.has(section.name));
  const eventEnums = realtimeEnums.filter((section) => eventTypeNames.has(section.name));
  const protocolTypes = realtimeTypes.filter((section) => !eventTypeNames.has(section.name));
  const protocolEnums = realtimeEnums.filter((section) => !eventTypeNames.has(section.name));

  eventTypes.sort((left, right) => {
    if (left.name === 'RealtimeEvent') return -1;
    if (right.name === 'RealtimeEvent') return 1;
    return 0;
  });

  const renderSections = (sections) =>
    sections.map((section) => rewriteRealtimeExternalLinks(section.content));

  const body = [
    'Chatto exposes realtime updates at `GET /api/realtime` using binary protobuf frames from `chatto.realtime.v1`.',
    '',
    'Read the [Realtime Protocol Overview](/guides/integrations/realtime-protocol/) before you implement the connection lifecycle, snapshot processing, event processing, targeted cursor-bounded reads, or reconnect behavior. Follow [Use Realtime From TypeScript](/guides/integrations/realtime-protocol/#use-realtime-from-typescript) for a complete browser example.',
    '',
    'This page separates protocol frames from the public event catalogue. The [`RealtimeEvent`](#chatto-realtime-v1-RealtimeEvent) section lists every public event variant.',
    '',
    'Realtime frames are documented separately from ConnectRPC services because they are exchanged over a long-lived WebSocket session rather than `/api/connect` RPC methods.',
    '',
    '## Protocol Frames',
    '',
    'These messages and enums control the WebSocket lifecycle, snapshots, recovery, liveness, errors, and closure.',
    '',
    ...renderSections(protocolTypes),
    '',
    ...renderSections(protocolEnums),
    '',
    '## Event Catalogue',
    '',
    'These messages and enums define the authorized semantic events that the server can deliver. An event can contain a resume cursor when the server can replay it. Other events are cursorless.',
    '',
    ...renderSections(eventTypes),
    '',
    ...renderSections(eventEnums)
  ];

  return renderPage(
    'Realtime WebSocket Protocol',
    'Generated protobuf frame and event reference for the Chatto realtime WebSocket API.',
    body.join('\n\n')
  );
}

function collectAnchors(content) {
  return new Set([...content.matchAll(/<a id="([^"]+)"><\/a>/g)].map((match) => match[1]));
}

function collectDuplicateAnchors(content) {
  const seen = new Set();
  const duplicates = new Set();
  for (const match of content.matchAll(/<a id="([^"]+)"><\/a>/g)) {
    const anchor = match[1];
    if (seen.has(anchor)) {
      duplicates.add(anchor);
    } else {
      seen.add(anchor);
    }
  }
  return duplicates;
}

function collectLocalLinks(content) {
  return [...content.matchAll(/\]\(#([^)]+)\)/g)].map((match) => match[1]);
}

function collectTypePageLinks(content) {
  return [...content.matchAll(/\]\(\/reference\/connectrpc-api\/types\/#([^)]+)\)/g)].map(
    (match) => match[1]
  );
}

function validateGeneratedPages(pages) {
  const typeAnchors = collectAnchors(pages.get('types.mdx') ?? '');
  const problems = [];
  for (const [filename, content] of pages.entries()) {
    const anchors = collectAnchors(content);
    for (const anchor of collectDuplicateAnchors(content)) {
      problems.push(`${filename} contains duplicate local anchor #${anchor}`);
    }
    for (const anchor of collectLocalLinks(content)) {
      if (!anchors.has(anchor)) {
        problems.push(`${filename} links to missing local anchor #${anchor}`);
      }
    }
    for (const anchor of collectTypePageLinks(content)) {
      if (!typeAnchors.has(anchor)) {
        problems.push(`${filename} links to missing shared type anchor #${anchor}`);
      }
    }
  }
  if (problems.length > 0) {
    throw new Error(`Generated API docs contain broken links:\n${problems.join('\n')}`);
  }
}

async function removeStaleGeneratedPages(expectedFilenames) {
  let entries = [];
  try {
    entries = await readdir(outputDir, { withFileTypes: true });
  } catch (error) {
    if (error.code !== 'ENOENT') {
      throw error;
    }
  }

  for (const entry of entries) {
    if (!entry.isFile() || !entry.name.endsWith('.mdx') || expectedFilenames.has(entry.name)) {
      continue;
    }
    const fullPath = path.join(outputDir, entry.name);
    const content = await readFile(fullPath, 'utf8');
    if (content.includes(generatedNotice().trim())) {
      await unlink(fullPath);
    }
  }
}

const serviceSections = new Map();
const typeSections = new Map();
const enumSections = new Map();
for (const rawReferencePath of rawReferencePaths) {
  const raw = await readFile(rawReferencePath, 'utf8');
  if (rawReferencePath.endsWith('.json')) {
    const sections = renderDiscoverySections(JSON.parse(raw));
    for (const [name, section] of sections.services) serviceSections.set(name, section);
    for (const [name, section] of sections.types) typeSections.set(name, section);
    for (const [name, section] of sections.enums) enumSections.set(name, section);
    continue;
  }
  const supportingStart = raw.indexOf('\n## Supporting Types\n');
  const enumsStart = raw.indexOf('\n## Enums\n');
  if (enumsStart !== -1 && supportingStart !== -1 && enumsStart < supportingStart) {
    throw new Error(
      `Generated Enums section appears before Supporting Types in ${rawReferencePath}.`
    );
  }

  const serviceEnd =
    supportingStart === -1 ? (enumsStart === -1 ? raw.length : enumsStart) : supportingStart;
  const typeEnd = enumsStart === -1 ? raw.length : enumsStart;
  const serviceSource = raw.slice(0, serviceEnd);
  const typeSource = supportingStart === -1 ? '' : raw.slice(supportingStart, typeEnd);
  const enumSource = enumsStart === -1 ? '' : raw.slice(enumsStart);

  for (const [name, section] of parseAnchoredSections(serviceSource, '##')) {
    serviceSections.set(name, section);
  }
  for (const [, section] of parseAnchoredSections(typeSource, '###')) {
    typeSections.set(section.anchor, section);
  }
  for (const [, section] of parseAnchoredSections(enumSource, '###')) {
    enumSections.set(section.anchor, section);
  }
}

const mappedServices = new Set(servicePages.map((service) => service.name));
const generatedServices = new Set(serviceSections.keys());
const missing = [...mappedServices].filter((service) => !generatedServices.has(service));
const unmapped = [...generatedServices].filter((service) => !mappedServices.has(service));
if (missing.length > 0 || unmapped.length > 0) {
  throw new Error(
    [
      missing.length > 0 ? `Missing generated services: ${missing.join(', ')}` : '',
      unmapped.length > 0 ? `Unmapped generated services: ${unmapped.join(', ')}` : ''
    ]
      .filter(Boolean)
      .join('\n')
  );
}

const generatedPages = new Map([['index.mdx', renderLanding()]]);
for (const service of servicePages) {
  generatedPages.set(`${service.slug}.mdx`, renderServicePage(service, serviceSections));
}
generatedPages.set('types.mdx', renderTypesPage(typeSections, enumSections));
const realtimeEventTypeNames = await collectRealtimeEventTypeNames();
generatedPages.set(
  'realtime.mdx',
  renderRealtimePage(typeSections, enumSections, realtimeEventTypeNames)
);

validateGeneratedPages(generatedPages);

await mkdir(outputDir, { recursive: true });
await removeStaleGeneratedPages(new Set(generatedPages.keys()));
for (const staleRawReferencePath of staleRawReferencePaths) {
  try {
    await unlink(staleRawReferencePath);
  } catch (error) {
    if (error.code !== 'ENOENT') {
      throw error;
    }
  }
}
for (const [filename, content] of generatedPages.entries()) {
  await writeFile(path.join(outputDir, filename), content);
}
