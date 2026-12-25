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

Forms extend draft v1. The current server and public client reject them.
The existing message UI capability covers only the six original components.
Until the server, client and renderer support submissions together, use
the original subset. Require explicit server support before sending forms.
There is no per-reader version negotiation. Older readers reject the whole
view and use the fallback. If v1 freezes first, forms need a new version.

## Components

Set `version` to the number `1`. Set `root` to one component. Each component
has a `type`. The client controls styling, spacing, focus and layout.

| Type       | Required fields         | Behavior                                                                                                                                                      |
| ---------- | ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `stack`    | `children`              | Arrange the children vertically in array order.                                                                                                               |
| `row`      | `children`              | Arrange the children horizontally in reading order. Wrap when space runs out.                                                                                 |
| `text`     | `text`                  | Show 1–4096 Unicode code points. The optional `variant` is `body` (default), `heading`, `muted` or `code`.                                                    |
| `button`   | `label`, `action`       | Use a native button. The optional `variant` is `default`, `primary` or `danger`. When `disabled` is true, prevent activation. It defaults to false.           |
| `meter`    | `label`, `value`, `max` | Show the current value and maximum. Expose both to assistive technology. Require `0 <= value <= max` and `max > 0`. Use text for an empty poll with no votes. |
| `form`     | `id`, `children`        | Group fields and actions vertically.                                                                                                                          |
| `input`    | `name`, `label`         | Edit one line of plain text.                                                                                                                                  |
| `textarea` | `name`, `label`         | Edit multiple lines of plain text.                                                                                                                            |
| `divider`  | None                    | Separate adjacent sections.                                                                                                                                   |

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

## Forms (draft only)

A form arranges its children like a stack. Use up to four forms in a
document. Give each a unique `id`. Do not nest forms. A field belongs
to its enclosing form, even inside a row or stack. Allow up to 32 fields
per form, including disabled fields. Each field needs a unique `name`
within that form. Both IDs and names start with an ASCII letter followed
by up to 63 ASCII letters, digits, underscores or hyphens. Case matters.

Use a visible field `label` with the same rules as a button label.
Optional `description` and `error` each allow 512 Unicode code points.
Use `placeholder` for a short example (up to 256). It cannot replace the
label. Use plain text throughout. Never ask for passwords or secrets.

- `input` accepts one line of up to 1,024 code points. Reject CR and LF.
- `textarea` accepts up to 8,000 code points. Use LF for line breaks.
  Reject CR. Optional `rows` is an integer from 2 to 16 (default 4).
- `minLength` defaults to zero. `maxLength` defaults to the field limit.
  Both are integers. Require a positive maximum at most the field limit
  and a minimum between zero and the maximum. Count Unicode code points.
- `value` supplies the initial text (default empty). It must fit the
  maximum and follow the line break rules. It can be incomplete.
  `required` and `disabled` both default to false.

### Submit one form

Only a button inside a form can set `action.submit`. The enclosing form
is the only possible target. Action IDs stay unique across the document.

| `action.submit` | Effect                                                                         |
| --------------- | ------------------------------------------------------------------------------ |
| Omitted         | Send no fields. Skip field validation, for example on Cancel.                  |
| `draft`         | Send a complete snapshot. Allow incomplete entries, for example on Add option. |
| `validate`      | Send a complete snapshot only after all enabled fields pass validation.        |

For both submission modes, require exactly one string per enabled field,
including empty optional values. Reject missing, duplicate, disabled and
unknown names. Enforce the field maximum and line break rules. Limit the
sum of the UTF-8 byte lengths of all submitted names and values to 32,768.
Keep text exactly as entered. Do not trim or normalize it.

For `validate`, each required field must contain a character that matches
the schema's non-blank label pattern. Check `minLength` for every nonempty
value. An empty optional value passes. The client and server apply the
same checks. The application still checks its own rules.

Compare [Create poll](examples/poll-create.json) with
[Add option](examples/poll-add-option.json) and
[field errors](examples/poll-errors.json). The [feedback example](examples/feedback.json)
shows independent forms. A replacement changes the document. Local edits
have a separate [lifecycle](../../../docs/adr/ADR-139-message-genui-latest-views.md#form-state-and-submission).

## Validation

1. Limit the received UTF-8 JSON text to 32,768 bytes, including whitespace.
   The server rejects duplicate keys, malformed Unicode and invalid JSON.
   Limit JSON depth to 64 (document at zero, add one per property or array
   element). Use finite binary64 numbers. Send exact large identifiers as strings.
2. Check the version. Limit the component tree to 100 nodes and eight levels,
   counting the root as one node at level one.
3. Validate against the schema. Reject unknown types and fields. Check action
   ID uniqueness, meter ranges and the form rules across the validated tree.
4. Limit each action's `data` to 2,048 UTF-8 bytes after compact encoding.
   Use Go `encoding/json.Marshal` escaping. For JavaScript, count the bytes
   of `JSON.stringify` with six-byte Unicode escapes for `<`, `>`, `&`,
   U+2028 and U+2029. Count negative zero as two bytes (`-0`).

Reject an invalid publication in full. If a reader encounters an invalid or
unsupported document, show the container's fallback without interactive
controls. Never display a partial view or include input in diagnostics.

## Conformance

Both suites read the examples, [invalid documents](invalid.json), [boundary cases](cases.json) and [form cases](forms.json). Replace each `@` in a case template with
`count` copies of `repeat` before parsing. Omitted values default to zero and the empty string. The Go suite also checks raw
input that loses information when parsed by JavaScript.

From the repository root, run the Go check without caching because the
fixtures live outside the Go module.

```sh
(cd cli && mise x -- go test -count=1 -timeout 30s ./internal/genui)
mise x -- pnpm --filter @chatto/client exec vitest run src/genui.test.ts
```
