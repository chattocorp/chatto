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

[ContextMenu](../apps/frontend/src/lib/ui/ContextMenu.svelte) defaults to `scrollDismissal="user"`. For a menu that follows an element, pass the element as `anchor`. A saved rectangle cannot tell the menu that its trigger moved or disappeared. For a fixed rectangle, use `scrollDismissal="all"`. A pointer menu stays at its screen point. Its owner must still close it when the target disappears.

To check the behavior, [open the menu in a full timeline](../apps/frontend/e2e/message-kebab-menu.test.ts), post from a second session, verify that the timeline moved and use an action on the original message. Also navigate into a thread with browser history. An inert room can still paint its popover above the thread, so check that the popover left the DOM.
