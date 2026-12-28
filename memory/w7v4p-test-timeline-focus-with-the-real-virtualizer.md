---
data:
  kind: lesson
  tags:
    - frontend
    - timeline
    - accessibility
id: w7v4p
title: Test timeline focus with the real virtualizer
---

An unchanged event key cannot keep a message mounted when Virtua drops its index from the rendered range. To distinguish this from a change to the loaded window, watch the original element's `isConnected` and `document.activeElement`. Scroll back and compare the node and its `data-timeline-key`. A different node for the same key without a history request can indicate virtualization.

Use the real virtualizer as in [the EventList tests](../apps/frontend/src/routes/chat/%5BserverId%5D/%5BroomId%5D/timeline/EventList.actionOverlays.svelte.spec.ts). The shared mock does not exercise `keepMounted`. Check that a nearby row unmounts and that the focused row can unmount after focus moves.

Use a native key press such as `userEvent.keyboard('{Tab}')` to move between controls in the same off-screen row. A call to `.focus()` alone can hide a failure because Svelte can update between `focusout` and `focusin` during a native key press. Also test window blur, which can send `focusout` with no related target while the control remains the document's active element.

For a menu, check Escape with the row in view before testing a burst of messages. Move focus into the menu first. The timeline has two jobs: keep the original control mounted and return focus when the menu releases it. A manual popover can close with focus on the document body even if the control is still connected. Check that the composer keeps focus after an outside click.

For a floating menu, capture `navigationVisits` when the menu opens and check it after `tick()` and one animation frame before returning focus. The root layout ends the visit in `beforeNavigate`. A command can remove the menu before the shell calls `dismissFloatingMenus()`. TipTap focuses the editor on the next frame. In both cases an earlier return can briefly focus the trigger. Count focus events on the trigger because a final focus check misses this change.

Put lost-focus recovery in the shared menu. An opt-in prop leaves the same bug in callers that were missed, such as a user profile or an entity link. Test a point menu as well as a menu anchored to a button.
