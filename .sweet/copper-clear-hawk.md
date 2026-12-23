---
type: feature
---

Botto can post GitHub push summaries as short root messages and a detailed thread reply with a source link in a configured Chatto room. The webhook verifies signatures, filters the repository and branch, saves queued work, and prevents replayed deliveries from creating duplicate posts. Uncertain sends require operator review. Configure the dedicated listener and webhook secret to enable announcements.

Conversation agents now have read-only access to Chatto MCP. The host continues to deliver thread replies and progress messages; agents cannot use MCP to post extra messages or perform other Chatto writes.

Botto can start and supervise an optional Cloudflare Tunnel connector with the webhook listener. The connector restarts after failure and stops with Botto, using a scoped token from local configuration.

Announcement sessions support operator-owned prompt files and selected MCP connections without owner-only tools. Botto supplies the changed Sweet Release notes at the exact new commit to Klaus. Klaus uses their paths and contents to summarize project scope, benefits, and upgrade guidance, with GitHub read tools available for clarification. Channel updates start with **✅ Just merged:** and identify the affected projects in a short benefit summary. The thread explains observable behavior, practical impact, and required upgrade actions. It omits internal implementation inventories.

Channel summaries are limited to 400 characters. Root and reply deliveries have separate durable receipts, so a restart resumes a pending reply without repeating the channel post.

Botto can also announce published GitHub releases and prereleases in the configured room. Enable `releases` and set `release_prompt_file` in the existing announcement configuration. Klaus posts a short project and version summary with an inline release link, then highlights and useful upgrade guidance in a thread. Duplicate deliveries and release edits do not produce new posts; promotion from prerelease to stable can produce one new announcement.

Klaus checks GitHub changes before starting an announcement agent and skips channel announcements unless the push adds a Sweet Release highlight note. The required path pattern is configurable. Failed or incomplete GitHub reads stay queued for retry. Botto saves skipped decisions without posting a root message or reply, including across restart and redelivery. Published release announcements are unchanged.

Botto follows human replies in threads it opens for announcements, without requiring another mention. Participation survives restarts, and existing confirmed announcement threads are registered on startup. Klaus treats reports of missed messages as uncertain behavior to investigate instead of inventing routing explanations.

Enable `thread_replies` to let Klaus notify the original reporting thread when an owner-authorized issue has a verified fix on the configured branch. Issue origins and delivery receipts use a dedicated Means collection, selected with `followup_memory`. The host checks existing receipts before sending and records delivery state. Uncertain sends stay held for owner review. Later pushes can catch up on missed notifications, including pushes without new release notes. A fix notification does not imply that the change is released or deployed.

Issue-thread notifications reject message bodies that contain only destination metadata before sending. Rejected metadata-only messages do not consume the delivery key. Notification instructions also require complete final text and prohibit placeholder or test sends.

Klaus posts merge summaries only for newly added Sweet Release notes of type `highlight`, and uses only those highlights for the summary. Other note types, edits to existing notes, and deletions do not trigger a channel post. Issue-fix notices in the original reporting threads still run on pushes without highlights. Published release announcements are unchanged.

Set `release_room_id` to send published release announcements to a different room from merge summaries. Pending replies keep the destination of their root message, and past releases are not posted again.

Botto’s conversation prompt treats completed requests as a reason to stay silent. Thanks, status confirmations, and side conversations do not require another reply. New requests, corrections, and information needed for unfinished work still receive attention.

Botto starts its typing indicator when the model generates reply text. Thinking, research, and reaction-only or silent turns no longer show typing.

Botto stays online if an announcement agent finishes without a valid response. The queued announcement retries after 30 seconds.
