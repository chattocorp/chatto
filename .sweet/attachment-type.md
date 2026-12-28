---
type: fix
---

Chatto corrects mislabeled images on upload and keeps their original bytes and filenames. Files that fail the PDF or plain text check remain available as generic files. New PDF and plain text uploads always pass through Chatto, even when direct S3 uploads are enabled.
