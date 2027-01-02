---
data:
  kind: knowledge
id: rv1c1
title: Room invitations share the server content view lifecycle
---

Room invitations share the ServerContentView projector, apply barrier and snapshot cohort with room membership. [Projection wiring](../cli/internal/core/projection_wiring.go) binds the invitation handle to that shared projector. Registration invitation capabilities remain independent.

Directory reads wait for current content outside a read transaction. Inside [ReadServerContentView](../cli/internal/core/server_content_view.go), they reuse the captured generation through `RoomModel.waitForContentCurrent`; waiting for newer facts while holding the same apply barrier would block their application. Only reuse a context for the same projector.

Include a pending invitation when counting requests for a room directory read.
[CanAccept](../cli/internal/core/room_invitations.go) must use the captured permission
and account flags in that view. Calling `authorizeAtStableInputs` there can wait
for a later RBAC event that the same read prevents the projector from applying.
Invitation commands still need their own checks. Verify with
[TestMyEventsHubSnapshotWithPendingInvitation](../cli/internal/core/my_events_hub_test.go).

The [room invitation snapshot](../cli/internal/core/room_invitation_projection_snapshot.go) preserves the latest selected invitation ID for each room and recipient, including terminal and expired rows. Do not reconstruct that index from timestamps or map iteration. Verify nested-read readiness, selection and admission history with [room invitation tests](../cli/internal/core/room_invitations_test.go).

Badge reads can also run inside a content-view read when the server builds a
room list. Pass the caller's context to [withCurrent](../cli/internal/core/notification_decision_projection.go).
The apply barrier is not reentrant. A new read with a fresh context would
wait for itself. Verify the nested read in
[TestExpiredBadgeSourceGivesNoAttention](../cli/internal/core/notification_materializer_test.go).
