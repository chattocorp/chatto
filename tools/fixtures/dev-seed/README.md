# Development Seed Data

`seed.yaml` is the curated dataset that `mise dev` adds on its first start.
`[bootstrap].fixture` in `cli/chatto.toml` selects it. Only development builds
with the `bootstrap` build tag read it.

## When It Applies

Chatto applies the fixture during startup, after the bootstrap users. It also
applies the fixture to a server that already has data. It skips the fixture
when the first login in `users` already exists. To apply a changed fixture,
stop the stack and run `mise reset`, or change the first login.

A failure is logged and does not stop the server. Writes before the failure
stay in place. The first login is created early, so the next start skips the
fixture and does not complete a partial seed. Run `mise reset` to apply it
again.

## Format

```yaml
users:
  - login: maya # required, unique
    display_name: Maya Okafor # required
    avatar: ../profile-photos/female/01.jpg # relative to this file
    timezone: Europe/Berlin # IANA zone; shared on the profile
    bio: | # Markdown
      Designer.
    status: { emoji: '🌴', text: 'On holiday' }

rooms:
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

Message authors and reactors join the room automatically. Members join a few
minutes before the first conversation, so the room timeline starts with the
joins. Messages and reactions keep their back-dated times. A time that would be
later than the seeding time is moved to just before it.

All people in the fixture are fictional. Use photos from `../profile-photos`.

`branding/` holds the server logo and banner. They are AI-generated (Recraft
v4.1 and ByteDance Seedream 5 Pro, through ElevenLabs) and under CC0-1.0.
The logo is a square crop; the banner is 1200 × 675 and Chatto crops it to the
banner shape.
