# GenUI v1 (draft)

A GenUI document describes one complete view. An application can create it
with ordinary JSON. Start with the [voting view](examples/poll-voting.json)
and the [results view](examples/poll-results.json). The same document can
appear on different surfaces. Its container supplies identity, audience,
revision, delivery, lifetime and fallback text.

The [JSON Schema](document.schema.json) uses Draft 2020-12. Apply the
additional limits below. This draft can change during the Poll Bot prototype.
Freeze v1 before public release. After that, new fields and components need
a new version.

## Components

Set `version` to the number `1`. Set `root` to one component. Each component
has a `type`. The client controls styling, spacing, focus and layout.

| Type      | Required fields         | Behavior                                                                                                                                                      |
| --------- | ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `stack`   | `children`              | Arrange the children vertically in array order.                                                                                                               |
| `row`     | `children`              | Arrange the children horizontally in reading order. Wrap when space runs out.                                                                                 |
| `text`    | `text`                  | Show 1–4096 Unicode code points. The optional `variant` is `body` (default), `heading`, `muted` or `code`.                                                    |
| `button`  | `label`, `action`       | Use a native button. The optional `variant` is `default`, `primary` or `danger`. When `disabled` is true, prevent activation. It defaults to false.           |
| `meter`   | `label`, `value`, `max` | Show the current value and maximum. Expose both to assistive technology. Require `0 <= value <= max` and `max > 0`. Use text for an empty poll with no votes. |
| `divider` | None                    | Separate adjacent sections.                                                                                                                                   |

Layouts need at least one child. The optional `gap` is `none`, `small`,
`medium` (default) or `large`. Use a visible, descriptive label of up to
128 Unicode code points as the accessible name of each button and meter.
Display all strings literally. Never interpret markup, run code, create
automatic links or load resources from the document.

## Actions and replacement

Each button has an `action` object. Give it a case-sensitive `id` of 1–64
ASCII letters, digits, underscores or hyphens. IDs must be unique across
the document, including disabled buttons. Optional `data` is an opaque JSON
object. It can contain nested values. Anyone who receives the document
can read it. Never include secrets.

A replacement supersedes the whole view. Discard old controls and apply
defaults to omitted fields. No fields merge. Resolve an action ID against
the authorized revision that contained it. Use the data from that view.
A reused ID in another revision does not authorize an old action.

## Validation

1. Limit the received UTF-8 JSON text to 32,768 bytes, including whitespace.
   The server rejects duplicate keys, malformed Unicode and invalid JSON.
   Limit JSON depth to 64 (document at zero, add one per property or array
   element). Use finite binary64 numbers. Send exact large identifiers as strings.
2. Check the version. Limit the component tree to 100 nodes and eight levels,
   counting the root as one node at level one.
3. Validate against the schema. Reject unknown types and fields. Check action
   ID uniqueness and meter ranges across the validated tree.
4. Limit each action's `data` to 2,048 UTF-8 bytes after compact encoding.
   Use Go `encoding/json.Marshal` escaping. For JavaScript, count the bytes
   of `JSON.stringify` with six-byte Unicode escapes for `<`, `>`, `&`,
   U+2028 and U+2029. Count negative zero as two bytes (`-0`).

Reject an invalid publication in full. If a reader encounters an invalid or
unsupported document, show the container's fallback without interactive
controls. Never display a partial view or include input in diagnostics.

## Conformance

Both suites read the examples, [invalid documents](invalid.json) and
[boundary cases](cases.json). Replace each `@` in a case template with
`count` copies of `repeat` before parsing. The Go suite also checks raw
input that loses information when parsed by JavaScript.

From the repository root, run the Go check without caching because the
fixtures live outside the Go module.

```sh
(cd cli && mise x -- go test -count=1 -timeout 30s ./internal/genui)
mise x -- pnpm --filter @chatto/client exec vitest run src/genui.test.ts
```
