---
data:
  kind: gotcha
  tags:
    - frontend
    - timeline
    - menus
id: x7s3p
title: Timeline scroll can dismiss floating menus
---

At the bottom of a full timeline, a new post or a size change can move the scroll position without user input. The default [FloatingPopover](../apps/frontend/src/lib/ui/FloatingPopover.svelte) listener closes the popover on any outside scroll. This can close a menu even when its owner stays mounted.

For a menu that should stay at the same screen point during automatic scrolling, use `scrollDismissal="user"` as in [MessageActionOverlays](../apps/frontend/src/routes/chat/%5BserverId%5D/%5BroomId%5D/messages/MessageActionOverlays.svelte). The owner must still close it when the target disappears. To check the behavior, [open the menu in a full timeline](../apps/frontend/e2e/message-kebab-menu.test.ts), post from a second session, verify that the timeline moved and use an action on the original message.
