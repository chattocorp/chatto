# Talk to ChattoBot

This static SvelteKit app uses `@chatto/client`. A visitor signs in through Chatto with an AT Protocol handle. Chatto can use an existing account session instead. Check the account menu before you send a report.

The app joins the public channel and checks that the bot is a member. The first message starts a thread. Each message mentions the bot. Everyone in the room can read the thread and reply in Chatto.

## Configuration

Set these public values before you build. Do not put secrets in them.

| Variable               | Default                   | Use                                                                     |
| ---------------------- | ------------------------- | ----------------------------------------------------------------------- |
| `PUBLIC_APP_ORIGIN`    | `http://localhost`        | Set this to the deployed HTTPS origin without a path or trailing slash. |
| `PUBLIC_CHATTO_SERVER` | `https://chat.chatto.run` | Chatto server origin                                                    |
| `PUBLIC_CHATTO_ROOM`   | `bug-reports`             | Exact public channel name without `#`                                   |
| `PUBLIC_CHATTO_BOT`    | `ChattoBot`               | Bot login without `@`                                                   |

The server must support AT Protocol sign-in, public OAuth clients and message creation with an idempotency key. The account needs permission to list, join, read and post in the channel and its threads. Enable threads and run a bot that answers mentions.

## Local development

Run these commands from the repository root. Select a free port if your workspace does not supply one.

```sh
mise x -- pnpm install
mise x -- pnpm --filter @chatto/bug-reports dev --port "${GEORDI_PORT:-4174}"
```

Open the localhost URL. Allow site data and the sign-in popup. The server must enable `auth.loopback_client_enabled` for `chatto://loopback`. Otherwise, deploy a public HTTPS preview with its own origin. If you close the popup, select **Cancel**. A provider can prevent the browser from reporting that the window closed.

## Static deployment

Replace the example origin with the address of the site.

```sh
PUBLIC_APP_ORIGIN=https://reports.example mise x -- pnpm --filter @chatto/bug-reports build
```

Serve `examples/bug-reports/build/` at the root of a dedicated origin. Set the HTTP response header `Content-Security-Policy: frame-ancestors 'none'` on all pages. Browsers ignore this directive in the static page’s metadata. SvelteKit includes the other policy directives and hashes in the files. No application server or client secret is necessary. Serve `/oauth/client-metadata.json` directly with status 200 and type `application/json`. Its client ID must match its public URL. Serve `/servers/callback?mode=popup` from `servers/callback.html` without a redirect. Keep the query in the browser. Exclude query strings from access logs. See [ADR-071](../../docs/adr/ADR-071-cimd-identified-open-oauth-clients.md).

## Privacy and recovery

- The static host sees your IP address and the callback request. Chatto receives your handle, account details, messages and IP address.
- Chatto contacts your handle domain, the PLC directory or your DID web host, and your personal data server (PDS). They see the Chatto server address. The PDS provides your public profile and avatar. Its authorization service sees your IP address when you approve sign-in.
- ChattoBot is an AI assistant. Its AI provider processes messages that it answers. External links open only when you follow them. The destination sees your IP address.
- This browser stores the Chatto session and current conversation ID in local storage. The session includes the server address, account summary and renewable credentials. Scripts on this origin can read them. SvelteKit keeps scroll and navigation state in tab storage. Drafts stay in memory. If sign-in expires during a send, sign in with the same account in this tab to recover the text. Check Chatto before you send it again.
- Reloading restores the session. The tabs on this origin share one session. A new sign-in requests revocation of the previous session and signs the other tabs out. If the server rejects renewal, the app removes the session. Sign in with the same account to reopen the selected conversation. A loopback session lasts at most 24 hours. **Sign out** requests revocation and clears the local session and conversation ID even if the request fails. It leaves the thread and the separate Chatto browser session on the server.
- Open **Conversations** to switch threads or start a new one. The list includes only threads you still follow that you started with the bot mention in this room. See [FDR-044](../../docs/fdr/FDR-044-my-threads.md). Without a saved ID, the app opens the most recently active match. Starting a new conversation does not post a message until you send one.
- A send times out after 30 seconds. **Try again** reuses the same send for up to 30 minutes. If a response is lost, check Chatto before you remove the message or start a separate send.
