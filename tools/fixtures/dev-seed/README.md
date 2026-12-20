# Development Seed Data

`seed.yaml` defines the Call room and curated dataset for `mise dev`.
`[bootstrap].fixture` in `cli/chatto.toml` selects it. Only development builds
with the `bootstrap` build tag read it.

## When It Applies

Chatto reads the fixture during startup, after the bootstrap users. It
creates the Call room if its name is available. Members join it by choice.
If a room already has that name, it keeps its settings.

The first login in `users` marks the curated dataset as applied. Chatto skips
that dataset on later starts once the account exists. To apply a changed
dataset, stop the stack and run `mise reset`, or change the first login.
This also applies to Community Rooms. A restart does not add the group to
an already seeded server or overwrite later permission changes.

A failure is logged and does not stop the server. Writes before the failure
stay in place. The first login is created early, so the next start skips the
fixture and does not complete a partial seed. Run `mise reset` to apply it
again.

## Format

```yaml
call_room:
  name: voice-lounge
  description: Drop in for a call.

users:
  - login: maya # required, unique
    display_name: Maya Okafor # required
    avatar: ../profile-photos/female/01.jpg # relative to this file
    timezone: Europe/Berlin # IANA zone; shared on the profile
    bio: | # Markdown
      Designer.
    status: { emoji: '🌴', text: 'On holiday' }

rooms:
  - name: community-chat
    community_group: Community Rooms
    members: [alice, bob]

  - name: design # a numeric suffix is added if the name exists
    description: Design talk
    members: [alice, maya] # missing existing accounts are skipped
    conversations:
      - ago: 2d3h # first message, before the seeding time
        messages:
          - from: maya
            text: Hello!
            reactions: { '🎉': [alice] }
            replies: # one thread level
              - from: alice
                text: Hi!
          - from: alice
            after: 5m # gap to the previous message (default 1m)
            text: Second message
```

Rooms with the same `community_group` share a new group. The fixture grants
`everyone` only `room.create` in that group. Rooms without this field use the
default group. Include `bob` in `members` so this ordinary member sees the
group in the sidebar and can use **+** to create a room.

Message authors and reactors join the room automatically. Members join a few
minutes before the first conversation, so the room timeline starts with the
joins. Messages and reactions keep their back-dated times. A time that would be
later than the seeding time is moved to just before it.

All people in the fixture are fictional. Use photos from `../profile-photos`.

`branding/` holds the server logo and banner. They are AI-generated (Recraft
v4.1 and ByteDance Seedream 5 Pro, through ElevenLabs) and under CC0-1.0.
The logo is a square crop; the banner is 1200 × 675 and Chatto crops it to the
banner shape.
