# Poll Bot

This example uses the public `@chatto/client` API and one realtime connection.
It needs no AI service, callback server or frontend changes. Only the bot uses
SQLite. Chatto keeps the latest shared and personal views.

## Run

1. Use a Chatto server and client with `messageUIForms` support. Older clients
   can show this example's UI-only reply as a deleted message.
2. Create a dedicated bot account (for example `pollbot`) and an API key.
   Add the bot to the room. Grant it `message.read`, `message.post-in-thread`
   and `genui.publish`. Its owner must also have those permissions in the
   room. Use `room.list` and `room.join` if needed to find and join the room.
   Voters need membership and read access. They need no GenUI grant.
3. Put these settings in `examples/poll-bot/.env`. Protect the file and
   the database directory. The configured server receives the bot host's
   IP address, key and requests.

```dotenv
POLL_BOT_URL=https://chat.example
POLL_BOT_API_KEY=replace-with-the-bot-key
POLL_BOT_DB=polls.sqlite
```

From the repository root with the repository's mise tools installed, run

```sh
mise x -- pnpm install --frozen-lockfile
mise x -- pnpm --filter @chatto/example-poll-bot start
```

Wait for `Poll Bot ready`. Use one process and one persistent database per
server and bot. The default database is `polls.sqlite` in the example directory.

## Try it with two people

1. Alice sends `@pollbot` by itself. Use the actual bot login.

2. Open the thread as Alice and Bob. Only Alice sees the setup form.
   Enter a question, Pizza and Sushi. Select **Add option** and enter
   Burgers. Only **Create poll** sends the entries to the bot and publishes
   the question and choices in the same reply. **Cancel** retracts it.
   The original one-line syntax also works (`@pollbot Lunch? | Pizza | Sushi`).
3. Alice chooses Pizza. She sees the counts and her choice. Bob still sees
   only the voting buttons. Bob chooses Sushi. Both see one vote for each
   and their own choice.
4. Alice selects **Change vote**. Her vote still counts. **Cancel** returns
   to current results. Choosing Burgers replaces her vote for Pizza. No
   click posts a new message.
5. Reload both clients. Stop the bot. Results stay visible, but a click can
   time out without confirmation. Restart with the same database. Check
   that a new vote change preserves both votes. Delete the reply as a
   moderator and check that both sets of controls disappear.

Use 2–10 distinct choices of at most 80 Unicode characters each. The JSON
array of the question and choices must fit in 600 UTF-8 bytes. The example
stops accepting new voters at 24 to bound the size of each update. Existing
voters can still change their votes.

If a voter leaves or deletes their account, their vote still counts.
Their user ID and choice stay in SQLite until the poll or database is removed.
The bot normally publishes all results together. When Chatto denies a
batch, the bot splits it to skip inaccessible recipients. Remaining voters
can then see updates at slightly different times.

## Storage and recovery

The client keeps unsent text in memory. A page reload drops it. SQLite keeps
the setup message, requester and option count so a restart can restore the
form. The bot knows how each person voted. SQLite stores the question,
choices, user IDs, selections, editing state and opaque IDs for duplicate
detection in plain text. The bot deletes its poll when it receives a retraction
or UI removal. A missing snapshot ends the poll, even after a restart. If it misses that event, local data can remain.
Remove the database when you retire the demo.

Chatto sends clicks over realtime without a permanent callback history.
A lost click cannot be recovered from Chatto. The bot commits each received
vote and interaction ID together before publishing the new views. After a
failed write, it rebuilds all views on restart or the next interaction.
It never infers votes from a displayed tally. If the database is lost or
the bot stops between posting and saving a new poll, remove that poll and
start another. A missing local poll ignores clicks.

## Verify

```sh
mise x -- pnpm --filter @chatto/example-poll-bot check
mise x -- pnpm --filter @chatto/example-poll-bot test
mise x -- pnpm --filter chatto-frontend exec playwright test e2e/poll-bot.test.ts --workers=1
```
