---
data:
  kind: lesson
id: c5cyn
title: An EVT append timeout can leave a committed asset reference
---

After uploading an asset, a missing append acknowledgement does not prove that the write failed. Immediate cleanup can delete a referenced object. [Emoji storage](../cli/internal/core/emoji_storage.go) schedules a check before upload, waits beyond the command deadline, and catches up with the aggregate before comparing the current asset ID. [The registration test](../cli/internal/core/custom_emojis_test.go) checks that the committed image survives this job.
