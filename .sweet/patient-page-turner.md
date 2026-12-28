---
type: fix
---

Fixed a rare delay of up to 20 seconds when the server read event history while a message body was being erased. If NATS does not deliver the complete history, the read now fails instead of returning only a part.
