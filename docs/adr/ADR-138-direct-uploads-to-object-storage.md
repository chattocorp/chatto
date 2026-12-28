# ADR-138: Optional Direct Uploads to Object Storage

**Date:** 2026-12-23

## Status

Accepted.

## Context

Clients upload attachments in sequential chunks through `AssetUploadService`. Chatto stores each chunk in the NATS object store. At completion, it reads all chunks back, verifies the SHA-256 digest of the file and writes the file to the configured backend (ADR-021).

An upload of approximately 100 MB to a server with S3 storage took 49 seconds on 2026-12-23. The chunk requests took 39 seconds, almost all of it to send bytes. Completion took 9.5 seconds. One connection to that server reached 20 to 36 Mbit/s, and four connections reached 37 to 42 Mbit/s. Browsers send all requests to one HTTP/2 origin on one connection, so parallel chunks through Chatto (#3188) would probably not remove this limit.

Many servers use only the NATS object store. They must keep working without a new dependency or setting. Clients also connect to servers with other versions and other storage backends.

## Decision

Keep chunked uploads through Chatto as the route that every server supports. Add direct multipart uploads to S3 as an optional route. The server selects the route for each upload.

### Route selection

The client states in `CreateUpload` that it can upload directly. The server selects the direct route only if all of these conditions are true:

- The client offered it.
- `storage_backend` is `s3` and the new setting `core.assets.s3.direct_uploads` is `true`. The default is `false`.
- The S3 endpoint uses HTTPS.
- S3 lists the unfinished uploads of the new key, starts the multipart upload and lists its parts without an error. Cleanup needs the first operation, so Chatto tries it before it enqueues the cleanup job. A missing permission thus selects the chunked route before the client sends any bytes.
- The file is larger than one maximum chunk (10 MiB).
- The content type is outside `image/*`, `application/pdf` and `text/plain`. Chatto checks these types before storage (FDR-008). Checking the frame count of an animation can require the complete file. Routing PDF and plain text files through Chatto avoids a separate S3 read and lets Chatto set the checked type when it writes the object.

In all other cases, the server returns a chunked session, as it does today. The upload session records its route, and the route never changes. A change of `direct_uploads` affects only new sessions. If the storage backend, bucket or path prefix changes, or the endpoint no longer uses HTTPS, open direct sessions can no longer get part URLs or complete.

New protobuf fields and methods are additive. An older server ignores the offer and returns a chunked session. An older client does not make the offer. The Operator API keeps the chunked route.

### API contract

The schema review settles the final names. These rules apply:

- The response puts all parameters of the direct route, such as the part size and the part count, in one optional message. Its presence identifies the route.
- `UploadChunk` on a direct session and a request for part URLs on a chunked session return `FailedPrecondition`.
- On a direct session, `committed_offset` and `max_chunk_size` are zero. The client reports progress from its own completed parts.
- `asset_id` stays empty until completion on both routes, although the server allocates it earlier on the direct route.

### Direct route

1. `CreateUpload` checks permissions, size and content type as today. It allocates the asset ID, enqueues the cleanup job, starts a multipart upload at the final object key with the canonical content type and returns the part size. S3 uses this type when Chatto redirects a browser to the object. The part size is the same for all parts except the last. It obeys the S3 limits: at least 5 MiB for each part except the last, and at most 10,000 parts.
2. A new method returns signed `PUT` URLs for a small batch of part numbers. It checks the session owner and the attachment permission again. Each URL signs the exact content length of its part and expires after 15 minutes.
3. The client sends one part first. It adds parallel parts only while parts finish quickly. All files that upload together on one connection share a limit of four parts. It requests a new URL for a part that fails or whose URL expires.
4. `CompleteUpload` checks permissions again and reads all pages of the part list from S3. It stops if the storage configuration changed, because the asset would not be readable. It continues only if the parts are contiguous and their total size equals the declared size. It completes the multipart upload with the ETags from that list. Then it records the pending asset.

The client does not report ETags, so the bucket does not have to expose the `ETag` header. Messages, authorization, delivery and video processing do not change after completion.

A direct session expires 24 hours after its creation, and nothing extends it. A slow upload thus needs no renewal, and no client can keep an upload open without limit. The chunked route keeps its shorter expiry, which each chunk extends.

### Completion and retries

A completion can stop after S3 completes the object and before Chatto records the asset. Two completions can also run at the same time. These rules make completion safe to repeat:

- If S3 reports that the multipart upload does not exist, Chatto checks the final object key. It continues if the object exists with the declared size.
- Chatto appends the asset creation fact only if the asset aggregate is empty. After a conflict, it returns the existing asset if that asset is live, and an error if it is deleted. A late retry can thus not restore a deleted asset.
- `CompleteUpload` has a fixed deadline of two minutes. It never deletes the object, because a missing append acknowledgement does not prove that the write failed.

### Fallback

A direct upload can fail because of CORS rules, a firewall or an endpoint that browsers cannot reach. Browsers report all of these as the same network error. If the first part fails after its retries, the client cancels the session and starts a new one without the offer. It then does not offer direct uploads on that server connection again, at the latest until the app restarts. The first part also fails if it takes more than 60 seconds, because chunks serve such a slow connection better. If a later part fails after its retries, the upload fails, as a chunked upload does.

This behavior belongs in `@chatto/client`, so bots and other frontends use it too.

### Integrity

Chatto does not receive the bytes of a direct upload. It verifies the part list and the total size, but it does not verify the digest of the file. The required HTTPS endpoint protects each part in transit. The asset record omits `sha256` for direct uploads, because a recorded digest must be a verified digest. The comment on `AssetCreatedEvent.sha256` must state this case.

`CreateUpload` continues to require the digest, because the client does not know the route before the response. A later change can remove this cost.

### Cleanup

S3 keeps the parts of an unfinished multipart upload until it is completed or aborted. After the session expires, no Chatto record refers to them, so a reconciliation pass over Chatto state cannot find them. Therefore, each direct upload has one durable job (ADR-123), as image uploads for custom emoji do (ADR-135).

- `CreateUpload` checks the permission to list multipart uploads and then enqueues the job before it starts the multipart upload. The payload contains the asset ID, the bucket and the physical object key, which includes the path prefix. It cannot contain the S3 upload ID, which does not exist yet.
- The job starts 25 hours after creation. At that time, the session has expired, and no completion or signed URL can still be active.
- The job reads the asset aggregate from EVT. If the aggregate contains an asset record, normal asset deletion owns the object. If it does not, the job deletes the object.
- The job lists the multipart uploads for the exact object key and aborts each one. It repeats the abort until the part list of that upload is empty or S3 reports that the upload does not exist, because one abort can miss a part that is still in transfer.
- The job uses the bucket and physical key in its payload, so it also works after a change of the storage backend or path prefix. The S3 endpoint and credentials with access to that bucket must stay configured.
- The job type joins the shared cleanup pool and its existing consumer. No stable release contains that pool yet, so this type must ship in the same stable release (ADR-123). If the pool ships first, the consumer needs a new version.

`CancelUpload` also aborts the multipart upload, but only as a best effort. The job remains responsible. If a cancellation and a completion run at the same time and the completion wins, the result is an unattached pending asset, which expires as it does today.

### Operator requirements

Chatto already redirects video, audio and other large passive files to signed S3 URLs (ADR-047). Browsers thus already need access to the endpoint for these files, and the storage provider already receives the IP addresses of members who open them. Direct uploads add these requirements:

- The bucket needs a CORS rule that permits `PUT` and the `Content-Type` header. Members can use clients from other origins, so the rule must permit all origins. The signed URL grants the access, and the request has no cookies.
- The credentials must permit multipart uploads, including the actions to list and abort them.
- The storage provider also receives the IP addresses of members who upload files. The storage guide must explain this effect, so that operators can tell their members.
- A bucket lifecycle rule that aborts old multipart uploads is useful as a second safeguard. Its age must be at least two days, so that it cannot stop an active upload.

The setting is off by default because existing buckets do not have the CORS rule.

## Alternatives

- **Parallel chunks through Chatto (#3188).** All servers would benefit, but the chunks would share one HTTP/2 connection. The final copy would remain.
- **Stream chunks from Chatto to an S3 multipart upload.** This removes most of the completion time without a new client contract. It does not make the transfer faster. It remains an option for servers that keep direct uploads off.
- **One signed `PUT` for the complete file.** This is simpler, but one failure restarts the file and one connection limits the speed.
- **Direct uploads for all S3 servers by default.** Each upload would first fail on servers without the CORS rule. It would also share the IP addresses of uploaders without a decision by the operator.

## Consequences

- Servers with NATS storage and S3 servers with default settings do not change. They need no new configuration and get no faster transfer.
- Direct uploads can use more than one connection and do not need the final copy. This gain is an estimate. Measure it before the setting is recommended. An S3 endpoint that uses HTTP/2 can also put all parts on one connection.
- Uploaded bytes no longer use the bandwidth, memory and temporary NATS storage of Chatto. The upload admission limits (FDR-008) do not apply to parts.
- Chatto must maintain and test two upload routes.
- An abandoned upload can use storage for approximately 25 hours. Each direct upload also keeps one job for that time. There is no limit for open direct sessions of one user yet.
- Very slow connections can be better served by chunks, which can be as small as 64 KiB. A part has at least 5 MiB, and a failed part restarts from its beginning.
- A signed part URL stays valid until it expires, even if the member loses access. It can only write one part of an unfinished upload. The member cannot complete the upload without permission.
- Encryption of uploads by the server (#100) is not possible on the direct route. There is no current plan for it. Such a feature would need the chunked route or encryption by the client.
