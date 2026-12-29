# Glossary

The canonical vocabulary for Chatto: UI surfaces, product concepts, authorization terms, and backend infrastructure. One line per entry (occasionally one short paragraph) — just enough to recognize the word and know where to read more.

This document is **also a naming surface**: when we need a name for a thing we're building, we add it here first. That's how vocabulary stays consistent across code, UI, docs, and conversation.

This is **not** a tutorial, design doc, or API reference. If a concept needs more than a paragraph, link to the relevant [FDR](fdr/INDEX.md), [ADR](adr/INDEX.md), [`AGENTS.md`](../AGENTS.md) and directory-specific `AGENTS.md` files, or [architecture inventory](architecture/INDEX.md) rather than inlining.

Entries within each section are ordered by **conceptual flow** — foundational terms first, derivatives after — not alphabetically. See [`.agents/skills/glossary/SKILL.md`](../.agents/skills/glossary/SKILL.md) for the maintenance workflow.

## UI

Names for visible surfaces and component groupings. When a name here disagrees with a file or component name in the codebase, the glossary wins — the file is the one that should rename.

**Application Header** — Global bar across the top of the client. Client-wide navigation, notifications, and meta controls live on the left; the active server's message of the day occupies the centre; version and session controls live on the right. Implemented in `apps/frontend/src/lib/ui/AppHeader.svelte`.

**App Preferences** — User choices that the current app applies to every registered server. They include appearance, thread presentation, language, message editor, emoji skin tone, and send-key behavior. The Application Header gear opens Overview in unified Settings for the active authenticated server. The App preferences group also contains Language and Composer. With no authenticated server, the same Settings sidebar and Overview show only App preferences that do not need a session. App Preferences do not sync to another browser or device. See [FDR-002](fdr/FDR-002-replies-and-threads.md), [FDR-021](fdr/FDR-021-admin-dashboard.md), [FDR-022](fdr/FDR-022-user-profile.md), and [FDR-032](fdr/FDR-032-message-formatting.md).

**User Preferences** — A user's choices for one server. They include time and region settings and notification behavior. The server can sync a preference, or the app can store it with a key for each server. The term identifies the user and server scope, not the storage method. The unified Settings sidebar puts these pages in the Your account group. See [FDR-012](fdr/FDR-012-notifications.md) and [FDR-022](fdr/FDR-022-user-profile.md).

**Server Configuration** — Permission-gated settings that change a server or its managed resources. Server Configuration is different from one user's User Preferences. The unified Settings sidebar puts these pages in the Server configuration group. See [FDR-020](fdr/FDR-020-server-branding-and-configuration.md) and [FDR-021](fdr/FDR-021-admin-dashboard.md).

**Server Gutter** — Narrow leftmost column listing the user's servers, with the add-server button at the bottom. Metaphor borrowed from the gutter in a text editor: a thin marginal strip. Implemented in `apps/frontend/src/lib/ServerGutter.svelte`.

**Server Sidebar** — The wider sidebar to the right of the Server Gutter. It controls the position, mobile slide, size, and current-user footer of a server pane. Settings uses the same shell without the server footer when no server is authenticated. The sidebar contains the server banner and room list or the unified Settings navigation. Implemented in `apps/frontend/src/lib/components/ServerSidebar.svelte`.

**Server Menu** — Menu of actions on one server, such as Server information, Mark as read, and Sign out. Right-click or long-press a Server Gutter icon, or select the server name in the Server Sidebar header, to open it. Implemented in `apps/frontend/src/lib/components/ServerActionsMenu.svelte`.

**Room invitation** — A request for an existing human server member to join a channel room in a room group. It appears in the room list and welcome screen, expires after seven days, and grants membership only after acceptance. All current room members can see pending invitees and their invitation expiry. Only the sender and recipient can read the invitation. It is distinct from a server invite link. See [FDR-051](fdr/FDR-051-room-invitations.md).

**Room directory** — The **Rooms** page at `/chat/{server}/rooms`, which the sidebar **Rooms** entry opens. It lists visible channel rooms by room group, in a panel for each room group. With search text, it shows one ranked list of matching rooms instead. It has a membership filter, **Join**, **Join all**, a **New room** action where the viewer has `room.create` and a **Group settings** button where the viewer has `room.manage`. The server Overview shows a short list of rooms to join from it. It is different from the server read model `RoomDirectoryReadModel`. See [FDR-017](fdr/FDR-017-room-groups-and-sidebar-layout.md).

**Room View** — The main central area showing the current room: message list plus the composer at the bottom. Not "the chat area" — _Room View_ is the canonical name.

**Message Header** — Line above a non-compact message body that contains the author identity, time, and other message metadata.

**Message Meta Bar** — Compact row beneath a message showing state and secondary actions such as thread status, reactions, and pin status.

**Room Sidebar** — Right-hand pane scoped to the current room. Hosts room-specific extras such as the member list today and future surfaces like files or calls. Implemented in `apps/frontend/src/routes/chat/[serverId]/[roomId]/sidebar/RoomSidebar.svelte`.

**Member List** — Room Sidebar panel that lists and searches the members of the current room.

**User Page** — A user's page at `/chat/<server>/user/<userId>`. It shows their profile and the viewing user's direct conversation with them. See [FDR-007](fdr/FDR-007-direct-messages.md).

**Profile View** — Complete public user profile shown in the current Room Sidebar: the Profile Header, the profile commands, and collapsible sections for the bio and details. Context-menu profiles are temporary subviews of the Member List, with a back arrow to return to Members. One-to-one DMs also provide a profile through their header and desktop default view. See [FDR-022](fdr/FDR-022-user-profile.md).

**Composer** — The message input at the bottom of the Room View. Includes text input, attachment picker, emoji picker, mentions autocomplete.

**Pane Header** — The top bar of a content pane (Room View, settings page, admin page, etc.). Carries the title, optional subtitle, optional back arrow, and icon-only action buttons via the `actions` snippet. Chunky labelled buttons belong in the body, not here. See [`AGENTS.md`](../AGENTS.md).

**Quick Switcher** — Cmd-K / Ctrl-K palette for jumping between rooms, DMs, servers, and Notifications. It also finds messages, users, and rooms to join. Distinct from the Server Gutter — both let you change server, but the Quick Switcher is keyboard-first and searchable. See [FDR-015](fdr/FDR-015-quick-switcher.md).

**About** — Public Markdown text on a human or bot account's profile. The API field is `bio`. See [FDR-022](fdr/FDR-022-user-profile.md).

**Profile Card** — Compact user profile shown in a popover on pointer devices or a bottom sheet on touch devices. It contains the Profile Header and the profile commands. The bio, verified identities, and profile details appear only in the Profile View. See [FDR-022](fdr/FDR-022-user-profile.md).

**Profile Header** — The top of the Profile Card and the Profile View: the avatar on a blurred copy of itself with a presence badge, the display name and login, and one row each for the custom status and the roles. See [FDR-022](fdr/FDR-022-user-profile.md).

**Info Row** — A static row of information with a muted icon or an emoji, shaped like a menu entry so that it aligns with commands. See `InfoRow` in [`apps/frontend/DESIGN_SYSTEM.md`](../apps/frontend/DESIGN_SYSTEM.md).

**Role Badge** — Compact label that identifies one of a user's assigned roles. A server operator selects which roles provide badges. See [FDR-001](fdr/FDR-001-roles-and-permissions.md) and [FDR-022](fdr/FDR-022-user-profile.md).

**Slideover** — A pane that slides in over existing content (e.g. settings, thread view on mobile). Distinct from a modal: dismissable by navigation, not by an explicit close.

**Hint** — Inline informational callout used in admin/settings panels to introduce or contextualise a control. Use instead of nesting an outer Panel around a self-contained matrix.

**Panel** — Bordered card used across instance-admin (`/chat/[serverId]/admin/*`) and per-server settings pages. Shared visual chrome for administrative interfaces. See [`cli/AGENTS.md`](../cli/AGENTS.md).

**Hover Lift** — Shared motion cue that raises an interactive card or visual choice slightly while the pointer hovers over it. Appearance swatches, server cards, and Settings Overview cards use it. It stays still with reduced motion. See [the design system](../apps/frontend/DESIGN_SYSTEM.md#hover-lift).

**Inset Frame** — Shared visual treatment for context menus, palettes, dialog trays, and previews: a filled outer rim around inset content. `inset-frame` defines the border, corners, fill, and default rim; `inset-content` defines the inner surface. Consumer variants add layout and elevation. See [the design system](../apps/frontend/DESIGN_SYSTEM.md#inset-frame).

**Preview Actions** — The one place for the actions of a preview, such as an image, file, or link preview: a small pill in the top end corner of its frame. It shows on hover or keyboard focus, and always for touch input. It never covers text. `PreviewToolbar` renders it. See [the design system](../apps/frontend/DESIGN_SYSTEM.md#preview-actions).

## Product

**First-run setup** — Web flow that gives a new server a name and a local owner
account. Completion is permanent. Existing servers do not enter this flow.
See [FDR-047](fdr/FDR-047-first-run-setup.md).

User-facing concepts. If a user might say the word, it goes here.

**Server** — Top-level Chatto deployment: one process, one NATS account, one membership boundary. Formerly called _Instance_ in the codebase. See [ADR-029](adr/ADR-029-instance-to-server-rename.md).

**Neighbor** — Chatto server that another server advertises in its public directory. A Neighbor has a canonical origin. It is a recommendation, not a trust or reciprocal relationship. See [FDR-042](fdr/FDR-042-chatto-neighbors.md).

**Neighborhood** — Servers that one Chatto server discovers through its Neighbors: each direct Neighbor, plus servers that a mutually advertising Neighbor mutually recommends, to at most two mutual hops. The server discovers its Neighborhood in the background and publishes a cached result. See [FDR-042](fdr/FDR-042-chatto-neighbors.md) and [ADR-106](adr/ADR-106-server-side-neighborhood-discovery.md).

**Known Server** — A server that the user explicitly found by address and that the client remembers on the device as a discovery source. This does not register the server, create a session, or add it to the Server Gutter. See [FDR-042](fdr/FDR-042-chatto-neighbors.md).

**Server Directory** — Client page at `/chat/servers` that shows registered servers, known servers, and their cached Neighborhoods in one grid, in that order. The Server Gutter opens this page. Address lookup adds a known server; modal lookup also registers and opens it when compatible sign-in is available. Only registered and explicitly discovered servers supply discovery results. Selecting a card's recommendation line opens all its sources in a dialog. See [FDR-042](fdr/FDR-042-chatto-neighbors.md).

**Feature maturity** — The stage of a feature in a Chatto release. It describes stability and support. Server capabilities and local opt-ins determine availability separately. See [FDR-072](fdr/FDR-072-feature-catalog.md), [FDR-031](fdr/FDR-031-client-server-compatibility-discovery.md) and [FDR-059](fdr/FDR-059-client-experimental-features.md).

**Client application** — Browser, desktop, mobile app, or integration that a user authorizes to access a Chatto server; its stable identity comes from CIMD or a built-in registration. A client appears in server administration after completing at least one user-approved authorization. Administrators may label it trusted or block it, but trust never replaces user consent. See [ADR-071](adr/ADR-071-cimd-identified-open-oauth-clients.md) and [FDR-023](fdr/FDR-023-authentication-and-sessions.md).

**MCP server** — Optional Chatto public HTTP integration that lets an agent host discover and call bounded user-scoped tools through the Model Context Protocol. It has no Operator API authority. See [FDR-043](fdr/FDR-043-model-context-protocol-integration.md) and [ADR-085](adr/ADR-085-agent-integration-through-mcp.md).

**MCP scope** — OAuth grant ceiling for one class of MCP tools, such as `chatto:rooms:read` or `chatto:messages:write`. It limits delegated agent authority in addition to normal Chatto permissions and resource visibility. It is not an RBAC permission.

**Deactivated account** — An account that retains its data and assigned roles but cannot use the server. Reactivation permits new sign-ins; old human sessions stay invalid. See [FDR-018](fdr/FDR-018-account-lifecycle.md).

**Bot account** — Passwordless user identity for an integration, explicitly owned by a human and marked as a bot. It receives only directly configured permissions, capped by the owner's current authority. See [FDR-038](fdr/FDR-038-bot-accounts.md).

**Bot API key** — One of a bot account's named, non-expiring bearer credentials. Chatto shows the raw key only when it creates the key and stores only its durable verifier. Each key can be revoked independently. See [FDR-038](fdr/FDR-038-bot-accounts.md).

**Bot incoming webhook** — Named HTTP credential that allows an external system to post a message as a bot. A bot can have multiple incoming webhooks. Chatto shows each action-limited URL only when it creates that webhook. A manager replaces a webhook when the manager creates a new one, moves the caller, and revokes the old one. Each webhook has independent revocation and last-use metadata. It cannot authenticate the normal API or realtime connection. See [FDR-038](fdr/FDR-038-bot-accounts.md) and [ADR-083](adr/ADR-083-action-limited-bot-incoming-webhooks.md).

**GenUI (Generative UI)** — A versioned JSON format that an application uses to describe a view. Chatto renders the components. The application defines what each action does. See the [draft v1 specification](../schema/genui/v1/README.md).

**Primary email** — The verified email that a user selects for
account-directed email. The first verified email becomes primary, and adding
another address does not change the selection. See
[FDR-018](fdr/FDR-018-account-lifecycle.md).

**Atmosphere account** — An account on an AT Protocol service, such as Bluesky. This is the default label for an `atproto` login provider. Users enter their handle, such as `alice.bsky.social`, to sign in. The server can show a linked handle as a verified identity. See [FDR-058](fdr/FDR-058-atproto-sign-in.md) and [ADR-124](adr/ADR-124-atproto-handle-verification-needs-an-issuer.md).

**Invitation Code** — A code that permits one new account on an invite-only server. Administrators issue and revoke codes, with optional expiry. Validation does not consume the code; successful account creation does. See [FDR-036](fdr/FDR-036-invite-links.md).

**Space** — Legacy tier between server and room. Being consolidated into the server concept; in most deployments there is exactly one space per server (the _primary space_). See [ADR-027](adr/ADR-027-instance-space-server-consolidation.md).

**Primary Space** — Transitional config-designated "the one space that matters" within a server. Bridge construct used while Instance + Space collapse into Server. See [ADR-027](adr/ADR-027-instance-space-server-consolidation.md).

**Room** — A channel or DM. Where messages live. Identified by `(serverId, roomId)`.

**Room Format** — The channel setting that determines how Chatto presents the room. Chat opens the timeline. Call opens the wide call pane and keeps the timeline available. Forum lists titled topics. See [FDR-019](fdr/FDR-019-room-lifecycle.md).

**Forum** — The Room Format in which each root message starts a titled thread, called a topic. A Forum room always uses Threading Mode Required and has no channel echoes. See [FDR-070](fdr/FDR-070-forum-rooms.md).

**Room notice** — One current Markdown notice for a channel room's members. A correction preserves device-local dismissals; explicit republishing makes the notice appear again. See [FDR-054](fdr/FDR-054-room-notices.md).

**Default room** — A public channel that eligible people join automatically when Chatto creates their account. They can leave at any time. See [FDR-019](fdr/FDR-019-room-lifecycle.md).

**Universal room** — Channel room that behaves as joined for every server member currently eligible to join it, without writing per-user membership events. See [FDR-019](fdr/FDR-019-room-lifecycle.md).

**Private room** — Channel room that people cannot join on their own. It stays private for its lifetime. A person joins by accepting an invitation or when a manager adds them. Room discovery shows it to members and recipients with a pending invitation. It is not secret from people who manage it or edit permissions. By default, members can read conversations started after their invitation or, for a direct manager add, after they join. A current member with full history access can share earlier conversations. See [FDR-019](fdr/FDR-019-room-lifecycle.md).

**Conversation** — Private room without a room group, for a few people. A person who can start DMs can create one. The creator has no special rights. Human members can add people immediately and remove other members. Conversations have no invitations. The sidebar lists conversations with the DMs. A conversation has no name. Its title comes from the names of its members. Elsewhere, "conversation" can also mean a message and its thread. See [ADR-134](adr/ADR-134-conversations-are-private-rooms-without-a-group.md).

**Room removal** — A moderator removes a current user from a channel room and records a reason. The user can rejoin when normal room permissions allow it, unless the moderator also applies a suspension. Universal rooms require a suspension. See [FDR-019](fdr/FDR-019-room-lifecycle.md).

**Room suspension** — A block on rejoining a channel room after a moderator removes the user. It ends at a set time or when a moderator lifts it; an indefinite suspension has no set end time. See [FDR-019](fdr/FDR-019-room-lifecycle.md).

**Room Group** — Named collection of rooms within a server, with its own per-group permission overrides. Managers arrange its rooms and sidebar links on the **Layout** tab of the group settings. See [ADR-031](adr/ADR-031-room-group-centric-acl.md) and [FDR-017](fdr/FDR-017-room-groups-and-sidebar-layout.md).

**Sidebar Link** — Operator-managed link shown in the Server Sidebar inside a Room Group, ordered alongside rooms and stored as a durable group aggregate fact. See [FDR-017](fdr/FDR-017-room-groups-and-sidebar-layout.md).

**DM (Direct Message)** — Private conversation between users, modelled as a room with `kind: dm`. See [FDR-007](fdr/FDR-007-direct-messages.md).

**Message** — A user-posted entry in a room. Root messages live at the top level; thread replies hang off a root.

**Slow Mode** — Per-channel pacing rule that limits each non-exempt member to one new message per configured interval across roots and threads. `room.manage` and `message.manage` bypass it; edits and other message interactions do not affect its timer. See [FDR-035](fdr/FDR-035-slow-mode.md).

**Thread** — Reply chain rooted at a message. See [FDR-002](fdr/FDR-002-replies-and-threads.md).

**Thread Title** — An optional name of a thread, encrypted with the content key of the root author. A thread in a Forum room must have one. See [FDR-070](fdr/FDR-070-forum-rooms.md).

**Threading Mode** — Per-channel policy for creating threads and placing replies: Required, Encouraged, Enabled, or Disabled. It governs new writes without hiding or rewriting historical threads. See [FDR-002](fdr/FDR-002-replies-and-threads.md).

**Echo** — Reposting a thread reply back to its parent channel so non-thread participants see it. Gated by `message.echo`. See [FDR-003](fdr/FDR-003-thread-reply-echo.md).

**Reaction** — Emoji attached to a message by a user. See [FDR-005](fdr/FDR-005-reactions.md).

**Mention** — `@handle` syntax in a message that notifies referenced users, pingable roles, or virtual room groups such as `@all` and `@here`. See [FDR-006](fdr/FDR-006-mentions.md).

**Notification** — Persistent user-scoped attention created for activity such as a DM, root room message, reply, mention, followed conversation, or reaction. Unread occurrences carry an independent Ambient or Important visual level; notifications remain visible after being read and can be deleted independently of room read state. See [FDR-012](fdr/FDR-012-notifications.md).

**Notification Group** — Client-side presentation row that combines related notification occurrences by conversation or target while retaining their exact underlying activity and jump targets. It is not a server-side resource. See [ADR-077](adr/ADR-077-persistent-notification-list.md).

**Notification Delivery Mode** — Per-cause notification preference with one of four effective values: Off, Unread dot, In-app notification, or Push notification. Unread dot adds only a neutral unread dot. In-app notification creates an in-app item and can play the configured local sound. Push notification also permits push delivery. See [FDR-012](fdr/FDR-012-notifications.md).

**Push Subscription** — One browser's Web Push registration for one account on one server, stored by that server. Each server has its own subscription in each browser. A subscription expires 180 days after its most recent save; the client saves it again while the device uses Chatto. See [FDR-013](fdr/FDR-013-web-push-notifications.md).

**Message Read Cursor** — Per-user position of the last root message read in a room. It places the New messages separator. It does not create a room dot; notification policy controls room attention separately. See [FDR-012](fdr/FDR-012-notifications.md).

**Asset** — An uploaded or generated file stored by Chatto; it may exist before or independently of a message. See [FDR-008](fdr/FDR-008-file-attachments-and-video.md).

**Attachment** — An asset attached to one message. See [FDR-008](fdr/FDR-008-file-attachments-and-video.md).

**Link Preview** — Auto-generated preview card for URLs in messages. See [FDR-009](fdr/FDR-009-link-previews.md).

**Typing Indicator** — Ephemeral "X is typing…" signal. Published internally as a pubsub event and exposed as a cursorless realtime event. It is never persisted. See [FDR-010](fdr/FDR-010-typing-indicators.md).

**Presence** — A user's online/away/offline state. See [FDR-011](fdr/FDR-011-user-presence.md).

**Voice Call** — Real-time audio call attached to a room. See [FDR-016](fdr/FDR-016-voice-calls.md).

**Jump to Present** — UI affordance that returns the Room View to the latest message after scrolling back through history. See [FDR-014](fdr/FDR-014-jump-to-present.md).

**Last-Room Memory** — The system that remembers which room a user was last in per-server. See [FDR-026](fdr/FDR-026-last-room-memory.md).

## Authorization

Chatto's RBAC model. Read top-to-bottom — terms build on each other.

**RBAC (Role-Based Access Control)** — The model: roles bundle permissions, users hold roles, and direct user decisions can grant or deny exceptions. See [ADR-040](adr/ADR-040-permission-only-rbac-with-owner-override.md) and [ADR-052](adr/ADR-052-subject-specific-rbac-with-everyone-baseline.md).

**Role** — Named bundle of permissions, assignable to users. System roles are seeded; custom roles can be created. Role names share the message-mention namespace with user logins, and each role can be marked pingable to allow `@role` pings.

**Permission** — Capability gate with an opaque, stable identifier, for example `message.post` or `role.assign`. Punctuation does not define authority. The catalog in `cli/internal/core/permission.go` defines scope and explicit inclusion.

**Privileged Mode** — A fixed 15-minute window in which one human session can use grants from selected protected roles. The user starts it with the padlock button for the current server and chooses the roles to activate. API fields such as `requires_shield_mode` and some code use the former name, Shield Mode. Do not use that name in user-facing text. See [ADR-096](adr/ADR-096-session-scoped-privileged-mode.md), [ADR-105](adr/ADR-105-privileged-mode-gates-owner-override.md), and [FDR-046](fdr/FDR-046-privileged-mode.md).

**Position** — Numeric display/order value for a role. `everyone` = 0, `moderator` = 100, `admin` = 900, `owner` = 1000. Custom roles slot in the gaps. Position is not an authorization rank.

**Effective owner** — A user with the durable `owner` role. A verified email listed in `owners.emails` causes Chatto to materialize this role. Effective owners are entitled to every known RBAC permission virtually. The owner override is effective only when the user selects `owner` in privileged mode. Without it, an owner has only the permissions of their other roles, direct grants, and `everyone`. DM contents remain protected by participation checks at the API boundary.

**Owner** — Top system role (position 1000). Conferred through role assignment or through verified `owners.emails` configuration.

**Admin** — System role (position 900). Broad administrative defaults, still subject to explicit RBAC decisions unless the user is also an effective owner.

**Moderation case** — All reports about one message, references to the reported versions and the single decision that closes the case. See [FDR-068](fdr/FDR-068-message-reports.md).

**Moderator** — System role (position 100). Moderation permissions, no administrative reach.

**Everyone** — Implicit virtual role (position 0) held by every authenticated user. Its nearest decision is the scoped permission baseline. A direct-user or named-role allow overrides an `everyone` deny only at the same or a nearer scope; a named/direct deny always wins.

**Scope** — Tier at which a permission is configured: Server, Direct messages,
Room group, or Room. A channel check uses Room, Room group, then Server. A DM
check uses Direct messages, then Server. Each direct user or named role
contributes only its nearest explicit decision. See
[ADR-095](adr/ADR-095-direct-message-permission-scope-and-threads.md).

**Request-time authorization** — Command authorization decision that becomes final after Chatto confirms that its projected RBAC, room-group, user, and other declared inputs did not change during evaluation. A later concurrent authorization change does not cancel the command; domain invariants use OCC separately. See [ADR-087](adr/ADR-087-request-time-authorization-with-aggregate-occ.md).

**Interaction relationship** — Derived account-to-thread authorization relationship created when the account authors a room root, another account directly mentions it, or it receives a DM from another account. DM recipients are the other participants at the time of the post. With current room membership and `message.read-interactions`, the relationship permits the complete thread. See [FDR-039](fdr/FDR-039-message-access-and-interactions.md) and [ADR-082](adr/ADR-082-derive-thread-interactions-from-message-facts.md).

**User-level decision** — Permission grant or deny attached directly to a user, not via a role. It participates alongside named-role decisions, so a user deny blocks named-role grants while a named-role deny blocks a user grant. Used for suspensions and ad-hoc grants.

**DM Privacy Boundary** — The fixed participant set that controls DM discovery
and access. Membership is necessary but not sufficient for message content.
Normal `message.*` permissions apply through the Direct messages scope.
`room.*` permissions do not apply. Ownership does not grant access to another
person's DM. See
[ADR-095](adr/ADR-095-direct-message-permission-scope-and-threads.md).

## Backend

**Background job** — Durable asynchronous work with an identity, execution state, and attempt budget. Failed jobs remain available for inspection and eligible manual retry. See [FDR-056](fdr/FDR-056-background-jobs.md).

Infrastructure jargon. If only contributors say the word, it goes here.

**ChattoCore** — Go package (`cli/internal/core`) that owns domain models, projections, and NATS access. Low-level helpers are not public transport entry points and may assume their caller has already authorized the operation; public ConnectRPC paths should delegate to core operation models that own authorization before domain state changes. See [ADR-044](adr/ADR-044-connectrpc-service-conventions.md).

**System actor** — Synthetic actor ID used when Chatto itself, bootstrap code, or trusted operator automation performs a domain write. It is not a login-capable user account.

**Remote image proxy** — Server route that serves images from other hosts, such as provider avatars and Neighborhood logos, so the browser does not contact those hosts. The server fetches each image and resizes it to a preset (`avatar` or `banner`) with the image transform pipeline, which caches the result in `ASSET_CACHE`. It serves only the combinations of preset and source URL that it signed itself, at `/assets/remote/{preset}/...`. Implemented in `cli/internal/core/remoteimage` and `cli/internal/http_server/remote_images.go`. See [ADR-128](adr/ADR-128-remote-image-proxy.md).

**Admin API** — Public ConnectRPC administrative surface in `chatto.admin.v1`. On the public web listener it uses normal user authentication and RBAC. It is separate from the local Operator API. See [FDR-028](fdr/FDR-028-operator-api-and-cli.md).

**Operator API** — Root-equivalent local ConnectRPC surface in `chatto.operator.v1`, served only on the configured Unix socket. Socket filesystem permissions are the access boundary; anyone who can connect to the socket can perform operator actions as the system actor. See [FDR-028](fdr/FDR-028-operator-api-and-cli.md).

**Operator socket** — Unix socket configured by `[operator_api].socket_path` / `CHATTO_OPERATOR_API_SOCKET_PATH`. `chatto operator ...` uses it to send root-equivalent commands to the already-running Chatto process without opening a second store writer.

**NATS** — Messaging system Chatto uses for pubsub and persistence. Runs embedded in the single binary by default.

**JetStream** — NATS's persistence layer (streams + KV buckets). Chatto's primary data store. See [ADR-001](adr/ADR-001-nats-jetstream-as-primary-data-store.md).

**Loom Architecture** — Repository-wide event-sourced architecture used by Chatto, built around one authoritative event log, disposable materializations, and durable outcomes. See [ADR-073](adr/ADR-073-define-the-loom-architecture.md).

**Stream** — JetStream append-only log. Chatto's event-sourcing stream is `EVT`, which stores durable domain facts. See [ADR-033](adr/ADR-033-event-sourced-state-with-projections.md) and the [NATS resource inventory](architecture/nats-resources.md).

**KV (Key-Value Bucket)** — JetStream-backed key/value store. Chatto uses several current buckets, especially `RUNTIME_STATE`, `MEMORY_CACHE`, and `ENCRYPTION_KEYS`; event-sourced domain state is sourced from `EVT`. See [ADR-033](adr/ADR-033-event-sourced-state-with-projections.md).

**Rate limiter** — The shared `pkg/ratelimit` module. It limits how often one key can do one action, with named rate-limit buckets. Chatto declares its buckets in `cli/internal/core/rate_limits.go`. See [ADR-131](adr/ADR-131-shared-rate-limiter.md).

**Rate-limit bucket** — One named limit of the rate limiter, such as `auth.login_attempt`. It applies one policy, a burst and a refill interval, to each key. It is not a KV bucket: a shared rate-limit bucket keeps its records in the `MEMORY_CACHE` KV bucket. See [ADR-131](adr/ADR-131-shared-rate-limiter.md).

**Local backend / Shared backend** — Where a rate-limit bucket keeps its state. A local bucket keeps it in process memory, so each replica counts on its own; use it for limits that protect capacity. A shared bucket keeps it in a KV bucket, so the limit holds for all replicas and after restarts; use it for limits that protect accounts. See [ADR-131](adr/ADR-131-shared-rate-limiter.md).

**Client network** — The address group that rate limits use for one client: the IPv4 address, or the `/64` prefix of an IPv6 address, after trusted-proxy resolution. Rate-limit keys contain only an HMAC of it. See [FDR-023](fdr/FDR-023-authentication-and-sessions.md).

**Login-attempt limit** — The two rate limits on password logins: a strict limit per submitted identifier and client network, and a looser limit per submitted identifier. Each attempt uses a unit before the password check, also a correct one. See [FDR-023](fdr/FDR-023-authentication-and-sessions.md).

**Subject** — NATS message topic. Current durable facts use `evt.{aggregateType}.{aggregateId}.{eventType}`; pubsub uses `live.sync.…`; committed EVT facts are internally republished on `live.evt.…`. See [`cli/AGENTS.md`](../cli/AGENTS.md) and the [subject and event inventory](architecture/subjects-and-events.md#evt-subject-patterns).

**Event** — `evtv1.Event` envelope and payload that describe one durable Chatto
domain fact. EVT stores this value. See
[ADR-094](adr/ADR-094-separate-durable-and-pubsub-event-envelopes.md).

**CHIEF (Chatto Import/Export Format)** — The versioned JSON format for transferring channel history between platforms. See the [v1 specification](interchange/v1.md).

**CHIEF archive** — Portable catalogs, an ordered event file, and local
asset bytes for transferring supported channel history. Its draft contract is
separate from EVT and server backups. See [the format specification](interchange/v1.md).

**CHIEF event** — A source historical fact or an explicit final-state
snapshot in a CHIEF archive. Historical facts retain known occurrence
times. Snapshots preserve state without inventing timeline activity. They are
not raw EVT events. See [ADR-119](adr/ADR-119-portable-history-interchange.md).

**Materialization** — Loom term for disposable state derived from the event log; Chatto projections are materializations and may live in RAM, NATS, local storage, or an external store. See [ADR-073](adr/ADR-073-define-the-loom-architecture.md).

**Projection** — Derived read model rebuilt from `EVT` and owned independently by each consuming process. Persistence is optional: a projection may cold-replay every time, use an encrypted snapshot, or checkpoint a disposable local index and EVT cutoff for tail replay. `EVT` remains the source of truth. See [ADR-033](adr/ADR-033-event-sourced-state-with-projections.md) and [ADR-054](adr/ADR-054-optional-projection-persistence.md).

**Search index generation** — One complete Bleve index directory of the bundled search provider, with its own checkpoint. The **serving index** is the generation that answers queries. A **replacement index** is a generation that the provider builds from `EVT` while the serving index continues to answer, then switches to atomically after validation. See [FDR-057](fdr/FDR-057-search-during-index-rebuild.md).

**Projector** — Runtime engine that consumes events and owns replay, readiness, failure, one apply barrier, and the applied sequence frontier for one projection. See [ADR-088](adr/ADR-088-componentized-projections-behind-one-apply-barrier.md).

**Componentized projection** — Projection that combines related projection components behind one projector, apply barrier, and sequence frontier. See [ADR-088](adr/ADR-088-componentized-projections-behind-one-apply-barrier.md).

**Projection component** — Focused reducer, read model, and optional snapshot codec inside a componentized projection. It does not own an independent consumer or sequence frontier while it is part of that projection. See [ADR-088](adr/ADR-088-componentized-projections-behind-one-apply-barrier.md).

**Server Content View** — Chatto's named componentized projection for process-local, sequence-consistent client-readable state derived from `EVT`. It includes focused room, timeline, call, asset, thread, reaction, configuration, user-profile, content-key, RBAC, and mentionable components. Authentication, presence, read markers, notifications, invitations, OAuth clients, and search remain outside the view. See [ADR-089](adr/ADR-089-server-content-view.md).

**Projection snapshot cohort** — Complete persisted snapshot generation whose manifest binds separately stored projection-component payloads to the same event-log identity and cutoff. Chatto restores all required components or cold-replays the complete componentized projection. See [ADR-088](adr/ADR-088-componentized-projections-behind-one-apply-barrier.md).

**Stalled projection** — Projection that has matching events to apply but has committed no progress for its stall threshold (five minutes by default). An idle projection that has applied every matching event is not stalled, and each commit restarts the interval. A stalled search index makes its provider report `DEGRADED`. See [`docs/architecture/projections.md`](architecture/projections.md).

**Outcome** — Loom term for reliable asynchronous work caused by a committed event and performed by a durable worker, such as sending an email or updating another system. See [ADR-073](adr/ADR-073-define-the-loom-architecture.md).

**Notification Occurrence** — Projected current state of one exact recipient-specific notification signal. It is Unread or Read until deletion or expiry removes it; minimal lifecycle facts prevent dismissed activity from being recreated. Identity is deterministic per recipient, source event, and signal kind. See [ADR-076](adr/ADR-076-deterministic-notification-occurrences.md).

**Notification Signal** — Immutable event-shaped notification cause whose protobuf variant owns its exact destination and cause-specific data. Signals live in the bounded `NOTIFICATIONS` event stream rather than permanent `EVT`. See [ADR-076](adr/ADR-076-deterministic-notification-occurrences.md).

**Renewable session** — One human bearer login with short-lived access tokens, a single-use rotating refresh credential, and a session window that advances automatically while the client is active. Sessions of the loopback client keep a fixed window of at most 24 hours instead. Its stable `RUNTIME_STATE` record is the revocation authority for every access generation; it is not called a token family in Chatto vocabulary. See [ADR-079](adr/ADR-079-renewable-bearer-sessions.md) and [FDR-023](fdr/FDR-023-authentication-and-sessions.md).

**Auth generation** — Per-user authentication epoch derived from durable user events. Cookie sessions, bearer tokens, and OAuth authorization codes are valid only when their stored generation matches the user's current generation. See [FDR-023](fdr/FDR-023-authentication-and-sessions.md).

**Strict auth generation check** — Auth generation check that first reads from the `EVT` stream leader the newest position of each subject of the user that can change the result, then waits until the User Auth projection of the replica has applied them. A revocation that a different replica wrote cannot be missed. See [`docs/architecture/projections.md`](architecture/projections.md).

**Auth generation check window** — Time (60 seconds) during which the read-only first pass of request validation on a replica accepts a runtime credential from its local User Auth projection after a strict auth generation check accepted that user, or after the replica took a replica proof. Only an acceptance can come from the local projection; every other answer runs the strict check. The window ends early when the replica has no NATS connection, has not completed reconnect recovery, or its User Auth projector failed or is stalled. See [ADR-127](adr/ADR-127-bounded-staleness-for-credential-validation.md).

**Replica proof** — One check by a replica that its Users and User Auth projections have applied the newest event, of every user, that can change an auth generation. The replica reads the positions from the `EVT` stream leader with subject filters for all users. Inside the auth generation check window, a replica proof permits the local read for all users, as an accepting strict auth generation check does for one user. See [ADR-127](adr/ADR-127-bounded-staleness-for-credential-validation.md), section 8.

**External identity** — Provider-issued account identity linked to a user, keyed by verified issuer/provider namespace plus provider subject rather than email. See [FDR-023](fdr/FDR-023-authentication-and-sessions.md).

**Fresh-auth re-verification** — A new sign-in through an OIDC provider that is already linked to the account. It marks the current session fresh for sensitive account operations and does not create a session. Chatto rejects an identity of another account and a provider sign-in that happened before the attempt. See [FDR-023](fdr/FDR-023-authentication-and-sessions.md).

**Verified identity** — A public identity that a Chatto server associates with a member through a verification method. Members trust the server operator for this association. See [FDR-058](fdr/FDR-058-atproto-sign-in.md) and [ADR-124](adr/ADR-124-atproto-handle-verification-needs-an-issuer.md).

**CIMD (Client ID Metadata Document)** — Public OAuth client metadata served at the client's URL identifier and used by Chatto to bind that client identity to exact callbacks without prior operator registration. See [ADR-071](adr/ADR-071-cimd-identified-open-oauth-clients.md).

**Loopback client** — The opt-in built-in OAuth client `chatto://loopback`. The bundled frontend uses it when it runs on a loopback origin, such as a local development stack, and signs in to a server that is not local. Any local process can present it, so it is unverified. See [FDR-023](fdr/FDR-023-authentication-and-sessions.md).

**Pubsub Event** — A non-durable `pubsubv1.PubSubEvent` envelope published on
`live.sync.>` through NATS Core. Its client-facing variants reference public
realtime payloads. Private control variants can keep private payloads. It is not
stored in EVT. Durable Events reach the internal live ingress separately through
EVT republish on `live.evt.>`. See
[ADR-094](adr/ADR-094-separate-durable-and-pubsub-event-envelopes.md).

**Public Realtime Event** — Fresh authorized `RealtimeEvent` value for bots,
integrations, alternate clients, and the bundled frontend. Its explicit event
union and dedicated payloads in `events.proto` form the public event catalogue.
Its names and compact field numbers do not expose whether an internal source
is EVT or pubsub. Public payload field numbers are independent from EVT. A
client-facing Pubsub Event can reuse the public payload type. An optional cursor
remains outside the payload union. Internal variants and storage-only fields do
not exist in the public schema. The server can add authorized public-only
plaintext fields. Raw
EVT bytes, subjects, stream identities, and sequence numbers are not public
API. See
[ADR-093](adr/ADR-093-use-a-public-realtime-event-union.md) and
[FDR-045](fdr/FDR-045-realtime-event-stream.md).

**Client Projection** — Authenticated, server-scoped current state that a client
builds from an exact realtime snapshot and maintains with Public Realtime
Events plus targeted resource reads. It is a convergence view, not an audit
log. It does not replace the resource-oriented `chatto.api.v1` API for
explicit reads, commands, pagination, and history. See
[ADR-091](adr/ADR-091-semantic-realtime-events-with-bounded-resume.md) and
[ADR-093](adr/ADR-093-use-a-public-realtime-event-union.md) and
[ADR-094](adr/ADR-094-separate-durable-and-pubsub-event-envelopes.md).

**Chatto client** — The framework-neutral client package `@chatto/client`
(`packages/chatto-client/`), and an instance that `createClient()` creates.
An instance is isolated: it owns its servers, sessions, Client Projections,
and Client runtime. Each server of an instance is one `Server` object with
its reactive data, its Store boundary events, and its requests; a bot and the
bundled frontend use the same type. The client keeps server data only; a
host keeps its UI state. The bundled frontend has one instance; a bot creates
its own. `@chatto/client/svelte` adapts the package to Svelte. See
[ADR-111](adr/ADR-111-move-client-state-into-chatto-client.md).

**Store boundary event** — An event of one server of a Chatto client that
reports a privacy or authorization boundary, such as a projection reset, a
lost room, a deleted account, a changed authority, or an ended session. A host
that copies server data clears the copy at these events. See
[ADR-111](adr/ADR-111-move-client-state-into-chatto-client.md).

**Client runtime** — Background work of one Chatto client instance: recovery
of discovery and saved sessions, realtime ownership, and remote session
termination. It keeps the realtime transports of the client's live servers
open: every server of a bot client, or the active server of an application.
See
[ADR-111](adr/ADR-111-move-client-state-into-chatto-client.md).

**Realtime Resource Boundary** — Exact EVT boundary `E` for one authorized
realtime snapshot. The server sends later authorized public events only after
that snapshot. A client can also use the opaque
Resume Cursor for `E` as the
minimum consistency token for a targeted ConnectRPC read. See
[ADR-093](adr/ADR-093-use-a-public-realtime-event-union.md).

**Resume Cursor** — Authenticated, encrypted token for bounded recovery after a
recent realtime disconnect. It is bound to the viewer, subscription scope, and
stream incarnation. It also supplies a minimum EVT content boundary for a
ConnectRPC request. It does not expose its position or promise historical
resource reads. It expires after
15 minutes. When safe resume is not possible, Chatto uses the subscription's
snapshot or live-only fallback. See
[ADR-091](adr/ADR-091-semantic-realtime-events-with-bounded-resume.md) and
[FDR-045](fdr/FDR-045-realtime-event-stream.md).

**Republish** — JetStream feature that mirrors accepted stream messages onto another NATS subject. Chatto uses it to expose committed EVT facts on `live.evt.>`; `myEvents` treats that as an internal feed, not a client contract. See [`cli/AGENTS.md`](../cli/AGENTS.md).

**OCC (Optimistic Concurrency Control)** — Publishing with an expected stream sequence so concurrent writers cannot commit from stale aggregate state. See [ADR-016](adr/ADR-016-occ-for-message-publishing.md) and [ADR-087](adr/ADR-087-request-time-authorization-with-aggregate-occ.md).

**Nanoid** — Short URL-safe unique ID format. All Chatto entities are prefixed (`usr_…`, `rm_…`, `srv_…`). See [ADR-022](adr/ADR-022-nanoid-with-entity-prefixes.md).

**Crypto-shredding** — Deleting a user's data by destroying the app-owned DEK refs and KMS wrapping-key refs that protect their encrypted content rather than mutating storage. See [ADR-007](adr/ADR-007-per-user-encryption-with-crypto-shredding.md).

**Bot outbound webhook** — One HTTP destination configured by a bot manager for direct mentions
and direct messages. Chatto retries delivery within operator limits and records
terminal failures when possible. Pending deliveries and retries live in memory
and are lost on restart. The receiver uses the
stable delivery ID to detect repeats.
See [FDR-038](fdr/FDR-038-bot-accounts.md) and
[ADR-097](adr/ADR-097-durable-outbound-bot-webhooks.md).

**Operational Log (LOG)** — Retained diagnostic records shared by Chatto server
replicas. LOG uses typed protobufs and an operator-configured age limit. It is
not domain history or recovery state. See [ADR-098](adr/ADR-098-retained-operational-log.md).
