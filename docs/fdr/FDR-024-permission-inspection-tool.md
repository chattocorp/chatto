# FDR-024: Permission Inspection Tool

**Status:** Active
**Last reviewed:** 2026-12-29

## Overview

Administrative API clients can inspect why a specific user has or does not
have each permission at a selected scope. The response surfaces the
direct-user, named-role, and `everyone` decisions that contribute to the check,
with the winning decision highlighted. On servers with local assignments, a role manager can select a different
person in the **Roles** tab of a room or group and choose **Explain permissions**.
The view lists the covering assignments separately from the permission
decisions. Expand a permission to see which decision won and where it was set.
The picker excludes bots. The API also supports inspection of bots.

## Behavior

- `AdminPermissionService.ExplainPermissions` accepts a target user and a
  server, direct message or room scope. It returns every applicable permission.
  A room check uses all assignments that cover that room.
- On servers that advertise `scopedRoleAssignments`, `ExplainPermissions`
  also accepts an assignment scope for a group, grouped room or thread.
  The result echoes the scope and lists each covering assignment, even
  when its role has no decision. Each role contributes only once.
  For a bot these are the assignments of its human owner. It does not expose
  assignments in siblings or descendants. Thread explanations show only
  thread actions (FDR-001). A reply grant can show `message.post` in
  `included_by`. A thread assignment adds no decision level. Inspect the
  room for changes to a root or a reply with a visible echo.
- The ConnectRPC permission-inspection API keeps inspection in the RBAC
  administration namespace and requires `role.manage`.
- The trace lists the nearest applicable decision for the direct user and each named role that covers the target. It also includes the nearest `everyone` baseline entry.
- Denies win across direct-user and named-role entries. A named/direct allow wins over an `everyone` deny only at the same or a nearer scope; otherwise the nearer baseline row is marked as winning.
- Each trace entry shows: the subject (a role name, or "user" for user-level overrides), the scope (server / room group / room / user), the decided state (allow / deny / none), and whether this is the entry that won.
- If no role or override produced a decision, the resulting state is "none" — which the API boundary treats as deny by default.
- An owner explanation shows the owner override only when it applies to the inspected user in the request. An inspector checks a different user, so the trace for an owner shows their ordinary decisions. See ADR-105.
- Human explanations apply the same privileged-mode gate as permission checks.
  When the only grant comes from an inactive protected role, the result is deny and the
  winning trace entry is `@privileged-mode`. The trace retains the underlying
  grant. An inspector's session does not activate the target user's permissions.
  Bot owner ceilings continue to use the owner's entitlement without this gate.

## Design Decisions

### 1. Trace, not just final decision

**Decision:** The tool returns the complete set of effective subject entries, not just the boolean outcome. Less-specific entries shadowed by the same subject's nearer decision are omitted; the `everyone` baseline is retained so operators can see whether its scope applied.
**Why:** "Did the resolver allow this?" is a question the resolver itself answers. "Why?" requires showing the decision path so operators can spot misconfigurations — e.g., "this user gets `message.post` because their custom role has it granted at server scope, even though we denied it on `everyone`". A boolean wouldn't help debug a misconfig.
**Tradeoff:** Bigger response payloads. Acceptable for an admin tool that's used sparingly.

### 2. Admin-only, no self-inspection

**Decision:** Every explanation requires RBAC-editor authority (`role.manage`).
The target cannot inspect itself through this administrative operation.
**Why:** The trace would leak which roles a user holds and the structure of the permission tree. Useful information to a malicious actor probing what they're up against. Restricting to admins keeps that surface inside the trust boundary.
**Tradeoff:** A delegated user-permission editor who lacks `role.manage` cannot
inspect the full resolver trace. Users who need an explanation must ask an
RBAC editor.

### 3. Probe-resistant error responses

**Decision:** When inspecting a room scope, a missing or inaccessible room returns `ErrPermissionDenied`, not a 404 "room not found".
**Why:** A 404 leaks the existence-or-not of room IDs to anyone with access to the inspector. The permission-denied response is identical for "no such room" and "you can't see this room", so admins can't accidentally enumerate rooms via the tool.
**Tradeoff:** API clients cannot distinguish a mistyped room ID from an
inaccessible room. They should select room IDs from an authorized room list.

### 4. Same resolver code path as runtime permission checks

**Decision:** The explainer uses the same resolver as the permission check. It records the decisions for each permission that applies at the target.
**Why:** A separate "documentation" version of the resolver would drift from the real one. Anytime the real resolver gets a new short-circuit, optimization, or scope, the documentation version would be wrong until someone remembered to update it. Shared code = the trace is always the truth.
**Tradeoff:** The resolver has to support a "trace mode" that adds branching. The branching is small and well-isolated.

### 5. Trace surfaces stable scope tokens

**Decision:** Trace entries identify the decision level separately from the
assignment. For example, a role assigned in one room can contribute a
`SERVER` allow. A local owner override has no permission matrix entry.
Its decision level is `UNSPECIFIED`. Use the assignment list to see where
the owner holds the role (ADR-133).
**Why:** API clients should not have to translate internal resolver phases or
storage identifiers into operator-facing scope names.
**Tradeoff:** The UI must use the same vocabulary or translate these
stable API values explicitly.

## Permissions

- `role.manage` — inspection at all supported scopes.

## Related

- **ADRs:** ADR-031 (room-group-centric ACL), ADR-040 (permission-only RBAC with owner override), ADR-052 (subject-specific RBAC with an everyone baseline), ADR-105 (privileged mode gates the owner override)
- **FDRs:** FDR-001 (Roles & Permissions), FDR-017 (Room Groups & Sidebar Layout), FDR-021 (Admin Dashboard & System Monitoring)
