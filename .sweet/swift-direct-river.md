---
type: performance
---

Operators with S3 storage can let clients upload files larger than 10 MiB directly to S3 instead of through Chatto. Set `core.assets.s3.direct_uploads = true` and add a CORS rule to the bucket. The storage provider then receives the IP addresses of members who upload files. The setting is off by default. Servers without S3 storage do not change.
