---
data:
  kind: lesson
  tags:
    - frontend
    - rtl
    - rooms
id: k8r4p
title: Truncate vertical matrix labels in their own text direction
---

A Latin name in an Arabic matrix can lose its start and show the `#` or `@` at the end. Set `dir="auto"` on the element that contains the name. Keep the layout direction on the [heading wrapper](../apps/frontend/src/lib/ui/matrix/MatrixColumnHeading.svelte). The [permission test](../apps/frontend/src/lib/components/rbac/SubjectPermissionsMatrix.svelte.spec.ts) checks that the Latin label has a computed direction of `ltr` inside an RTL container.

For a name with an icon, limit the inline size of the flex container and let the text shrink. In [RoomName](../apps/frontend/src/lib/components/chat/RoomName.svelte), `max-inline-full` and `min-inline-0` apply to the height in vertical text and the width in horizontal text. A width limit alone lets the outer heading clip the name without an ellipsis. In a [browser test](../apps/frontend/src/lib/components/settings/NotificationPolicySettings.svelte.spec.ts), check that the inner text has `text-overflow: ellipsis` and that its `scrollHeight` exceeds its `clientHeight` for a long vertical name.
