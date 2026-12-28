---
title: The public API
summary: Why one set of Protocol Buffers files defines every request and every live event, and what this gives to apps, bots, and upgrades.
icon: icon-[lucide--file-code-2]
---

Chatto has one public API. The bundled web app uses it, the example bots use it, and your own bot or frontend can use it. No private API for the web app exists.

Protocol Buffers files define this API (ADR-042). Protocol Buffers, or protobuf, is a language for data schemas and a compact binary format. A `.proto` file gives each message, each field, and each service method. Tools make code for many programming languages from these files.

## Why protobuf

Chatto used GraphQL before. A public, self-hosted product needs a contract that stays usable when the client and the server have different versions. ADR-042 gives the reasons for the change. Protobuf has these advantages:

- **The schema is the contract.** The `.proto` files are the single source. The Go server code, the TypeScript client types, and the API reference come from them. They cannot disagree.
- **Fields have numbers.** The binary format identifies a field by its number, not by its name. A program skips a field number that it does not know. Thus a new server can add a field, and an old client continues to work.
- **Compact and fast.** A binary message is smaller than the same data in JSON, and it decodes faster. This is important for a chat app that receives many events.
- **One format inside and outside.** Chatto stores its facts as protobuf (ADR-008). The same tools, rules, and checks apply to storage and to the API.
- **Rules in the schema.** A field can carry a validation rule, such as a minimum length or a maximum number of items. The server checks these rules before it runs the operation.
- **Comments are the documentation.** The comments in the public `.proto` files become the reference on the documentation website. Write them for the reader of the API.

This is a part of a real request message:

```proto
message CreateMessageRequest {
  // Required. Room where the message should be created.
  string room_id = 1 [(buf.validate.field).string.min_len = 1];
  // Message body text. Required unless attachment_asset_ids is non-empty.
  string body = 2;
  // Event ID of the thread root message when posting a thread reply.
  string thread_root_event_id = 4;
}
```

The numbers `1`, `2`, and `4` are the field numbers. A number that a released version used stays with its field.

## Two transports, one schema

Requests use ConnectRPC (ADR-042). ConnectRPC calls a protobuf service method with an ordinary HTTP `POST`. Reads, commands, and admin operations use it. Live events use a WebSocket with binary protobuf frames. A different chapter explains the realtime connection.

ConnectRPC accepts binary protobuf and JSON. The web app sends binary. A bot that uses an API key through `@chatto/client` sends JSON. You can also call the API with `curl`, without generated code:

```bash
curl -s https://chat.example.com/api/connect/chatto.discovery.v1.ServerDiscoveryService/GetServer \
  -H 'Content-Type: application/json' \
  -H 'Connect-Protocol-Version: 1' \
  -d '{}'
```

Both encodings use the same messages and the same rules. Thus Chatto does not need a separate REST API for simple integrations.

## Storage messages are not API messages

Chatto has two kinds of protobuf messages:

- **Storage messages** describe the facts in `EVT` and the other stored records. A stored fact stays in the log for the life of the server, so its fields can never change meaning (ADR-008). Each storage package names the place and the rules of its records (ADR-084).
- **Public messages** describe what a client sends and receives. Their packages are below `proto/chatto/api/`, `admin/`, `auth/`, `discovery/`, and `realtime/`.

The server never sends a stored fact to a client. It maps the fact to a public message (ADR-093). This separation gives three advantages:

- The public API can change its shape without a change to stored data.
- A storage field, such as an encrypted body or an internal pointer, cannot go to a client by accident. It does not exist in the public schema.
- A new internal fact does not make the public API larger. A public event exists only when somebody adds it on purpose.

The cost is mapping code between the two kinds of messages.

## One vocabulary for every service

All public services follow one set of conventions (ADR-044). When you know one service, you can guess the next one:

- `List`, `Get`, `BatchGet`, `Create`, `Update`, and `Delete` are the normal verbs, for example `ListRooms`, `GetRoom`, and `CreateRoom`. Other verbs, such as `ArchiveRoom` or `MarkRoomAsRead`, are only for actions that are not normal changes.
- An `Update` request has a field mask. The mask names the fields that the request changes. Thus a client can clear a field, and a field that it does not name stays as it is.
- `BatchGet` methods let a client read many resources in one request, so it does not need one request for each ID.
- A `Get` of a resource that does not exist returns `NOT_FOUND`. The common error codes are part of the contract.
- The server checks the credential first, then the validation rules, then the operation.

A service is a thin transport layer. The operation itself, with its permission checks, is in the core of the server (ADR-044). Thus each transport gets the same behavior.

## Who makes the request?

New CLI commands use the same ConnectRPC services as other clients (ADR-139). The deprecated `chatto operator` commands still use a private socket until 0.8.0. Chatto distinguishes a person, a bot and the system. A person can use a session or a personal API key. The `ApiKeyService` manages keys for people and bots.

A system key has no account. The server checks its configured address ranges and permits only specific methods. On those methods, the system bypasses permission checks. Rules such as keeping the last sign-in method still apply. The server records the configured key name on writes (FDR-073).

## Packages and promises

The public API has separate packages for separate purposes (ADR-045):

| Package               | Purpose                                                   |
| --------------------- | --------------------------------------------------------- |
| `chatto.discovery.v1` | Calls before sign-in, such as the server name and version |
| `chatto.auth.v1`      | Sign-in flows that use a short-lived token                |
| `chatto.api.v1`       | The normal API for apps and bots                          |
| `chatto.admin.v1`     | Server administration                                     |
| `chatto.realtime.v1`  | The frames of the realtime connection                     |

Chatto is before version 1.0, so the API is experimental. Compatibility is preferred, but not guaranteed. A breaking change must be intentional, and the release notes must describe the migration (ADR-045).

A machine checks this. For each pull request, CI compares the `.proto` files with the main branch. It uses the Buf tool, which finds changes such as a removed field or a changed field type. A break of a public package needs a label on the pull request. The check of the storage packages always runs.

## Different versions of client and server

A self-hosted server can be older or newer than the app that connects to it. The server reports its version through `ServerDiscoveryService.GetServer`. Each client decides which server versions it supports (FDR-031). The bundled app checks two limits. The lower limit lets it connect. The higher limit is the oldest version that supports all features. Between the two limits, Server information lists the affected features and the version that each one needs. The server does not decide which clients it accepts, because it cannot know the clients of the future.

When `ListFeatures` includes product IDs, Server information also shows the product catalog. The app groups capabilities by product and shows the maturity that the server reports. The list describes the release. A server can disable a feature in the list.

Additive evolution makes this possible. An older client ignores new fields. A newer client finds that a field is absent and uses a fallback. For example, the settings overview uses the feature maturity from the selected server's `ListFeatures` response. If the server omits the field or the client does not recognise its value, the app uses its own catalog.

## Read the code

- [proto/chatto/api/v1/](repo:proto/chatto/api/v1): the normal public API.
- [proto/chatto/realtime/v1/realtime.proto](repo:proto/chatto/realtime/v1/realtime.proto): the frames of the realtime connection.
- [proto/AGENTS.md](repo:proto/AGENTS.md): the rules for the shape and the compatibility of the API.
- [proto/buf.gen.yaml](repo:proto/buf.gen.yaml): the code and the documentation that the `.proto` files generate.
- [cli/internal/connectapi/](repo:cli/internal/connectapi): the ConnectRPC services of the server.
- [packages/api-types/](repo:packages/api-types): the generated TypeScript types.
