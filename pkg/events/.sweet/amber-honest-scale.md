---
type: fix
---

`EstimatedBytes` of the `intern` tables is now much closer to the memory that they really use. It follows the sizes that the Go allocator and Go maps use, including spare capacity.
